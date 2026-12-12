package main

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"viewer/internal/api"
	"viewer/internal/auth"
	"viewer/internal/media"
	"viewer/internal/mounts"
	"viewer/internal/share"
	"viewer/internal/trash"
	"viewer/internal/upload"
	"viewer/web"
)

func main() {
	port := envOr("PORT", "8080")
	dataDir := envOr("DATA_DIR", "/data")
	mountsEnv := strings.TrimSpace(os.Getenv("MOUNTS"))
	cacheDir := envOr("CACHE_DIR", "/cache")
	cacheMaxMB := envInt("CACHE_MAX_MB", 512)
	cacheMaxAgeDays := envInt("CACHE_MAX_AGE_DAYS", 60)
	configDir := strings.TrimSpace(os.Getenv("CONFIG_DIR"))
	trashDir := strings.TrimSpace(os.Getenv("TRASH_DIR"))
	trashRetentionDays := envInt("TRASH_RETENTION_DAYS", 30)
	deleteMode := strings.ToLower(envOr("DELETE_MODE", "trash"))
	showHidden := envBool("SHOW_HIDDEN", false)
	readOnly := envBool("READ_ONLY", false)

	authUser := envOr("AUTH_USERNAME", "admin")
	authPass := os.Getenv("AUTH_PASSWORD")
	authSecret := os.Getenv("AUTH_SECRET")
	cookieSecure := envBool("AUTH_COOKIE_SECURE", false)

	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		log.Fatalf("failed to ensure CACHE_DIR %q: %v", cacheDir, err)
	}
	if configDir == "" {
		if err := os.MkdirAll("/config", 0o755); err == nil {
			configDir = "/config"
		} else {
			configDir = filepath.Join(cacheDir, "config")
			_ = os.MkdirAll(configDir, 0o755)
		}
	} else if err := os.MkdirAll(configDir, 0o755); err != nil {
		log.Fatalf("failed to ensure CONFIG_DIR %q: %v", configDir, err)
	}

	mountReg, err := mounts.NewRegistry(dataDir, mountsEnv, filepath.Join(configDir, "mounts.json"))
	if err != nil {
		log.Fatalf("failed to parse MOUNTS: %v", err)
	}
	if !mountReg.IsMulti() {
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			log.Fatalf("failed to ensure DATA_DIR %q: %v", dataDir, err)
		}
	} else if trashDir == "" {
		// Keep trash off sleeping HDD pools by default when MOUNTS is used
		trashDir = filepath.Join(configDir, "trash")
	}

	trashMgr := trash.NewManager(dataDir, trashDir, trashRetentionDays)
	trashMgr.SetResolver(func(rel string) (string, string, error) {
		_, _, abs, clean, m, err := mountReg.Resolve(rel)
		if err != nil {
			return "", "", err
		}
		if abs == "" {
			return "", "", mounts.ErrVirtualRoot
		}
		if m != nil && m.ReadOnly {
			return "", "", os.ErrPermission
		}
		return abs, clean, nil
	})
	if deleteMode == "trash" {
		if err := trashMgr.EnsureDir(); err != nil {
			log.Fatalf("failed to ensure TRASH_DIR %q: %v", trashMgr.TrashDir(), err)
		}
	}

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	trashMgr.StartAutoPurge(runCtx)

	cachePruner := media.NewCachePruner(cacheDir, cacheMaxMB, cacheMaxAgeDays)
	cachePruner.Start(runCtx)

	shareMgr := share.NewManager(filepath.Join(configDir, "shares.json"))
	uploadMgr := upload.NewManager(filepath.Join(cacheDir, ".uploads"))
	uploadMgr.StartCleanup(runCtx, 24*time.Hour)

	authMgr, err := auth.NewManager(auth.Config{
		Username:     authUser,
		Password:     authPass,
		UsersFile:    filepath.Join(configDir, "users.json"),
		Secret:       authSecret,
		CookieSecure: cookieSecure,
	})
	if err != nil {
		log.Fatalf("failed to initialize auth manager: %v", err)
	}

	apiServer := api.NewServer(api.Config{
		DataDir:    dataDir,
		CacheDir:   cacheDir,
		ConfigDir:  configDir,
		DeleteMode: deleteMode,
		ShowHidden: showHidden,
		ReadOnly:   readOnly,
	}, mountReg, authMgr, trashMgr, shareMgr, uploadMgr)

	mux := http.NewServeMux()
	apiServer.RegisterRoutes(mux)

	// Serve embedded frontend SPA
	webFS, err := web.FS()
	if err != nil {
		log.Fatalf("failed to load embedded frontend: %v", err)
	}
	mux.Handle("/", spaHandler(webFS))

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		mountInfo := dataDir
		if mountReg.IsMulti() {
			var names []string
			for _, m := range mountReg.List() {
				names = append(names, m.ID+"="+m.Root)
			}
			mountInfo = "multi[" + strings.Join(names, ",") + "]"
		}
		log.Printf("clutter listening on :%s (storage=%s trash=%s retention=%dd cache=%s delete=%s readonly=%v auth=%v ffmpeg=%v pdftoppm=%v)",
			port, mountInfo, trashMgr.TrashDir(), trashMgr.RetentionDays(), cacheDir, deleteMode, readOnly, authMgr.Enabled(), media.HasFfmpeg(), media.HasPdftoppm())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	cancelRun()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func spaHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		if f, err := staticFS.Open(clean); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// Fallback to index.html for client-side routing
		indexBytes, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Frontend not built yet. Run frontend build or Docker build."))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
