package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"viewer/internal/archive"
	"viewer/internal/auth"
	"viewer/internal/fsutil"
	"viewer/internal/media"
	"viewer/internal/mounts"
	"viewer/internal/share"
	"viewer/internal/trash"
	"viewer/internal/upload"
)

const (
	maxTextPreviewBytes = 1024 * 1024     // 1 MiB
	maxTextSaveBytes    = 5 * 1024 * 1024 // 5 MiB
)

type Config struct {
	DataDir    string
	CacheDir   string
	ConfigDir  string
	DeleteMode string // "trash" or "permanent"
	ShowHidden bool
	ReadOnly   bool
}

type Server struct {
	cfg         Config
	mounts      *mounts.Registry
	auth        *auth.Manager
	thumbnailer *media.Thumbnailer
	trash       *trash.Manager
	shares      *share.Manager
	uploads     *upload.Manager
	bfs         *fsutil.BFSManager
	shortcuts   *shortcutStore
}

func NewServer(cfg Config, mountReg *mounts.Registry, authMgr *auth.Manager, trashMgr *trash.Manager, shareMgr *share.Manager, uploadMgr *upload.Manager) *Server {
	if cfg.DeleteMode != "permanent" {
		cfg.DeleteMode = "trash"
	}
	shortcutsPath := ""
	if cfg.ConfigDir != "" {
		shortcutsPath = filepath.Join(cfg.ConfigDir, "shortcuts.json")
	}
	return &Server{
		cfg:         cfg,
		mounts:      mountReg,
		auth:        authMgr,
		thumbnailer: media.NewThumbnailer(cfg.CacheDir),
		trash:       trashMgr,
		shares:      shareMgr,
		uploads:     uploadMgr,
		bfs:         fsutil.NewBFSManager(),
		shortcuts:   newShortcutStore(shortcutsPath),
	}
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	// Public auth & share link routes
	mux.HandleFunc("GET /api/auth/me", s.handleAuthMe)
	mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /s/{token}", s.handlePublicSharePage)
	mux.HandleFunc("POST /s/{token}/unlock", s.handlePublicShareUnlock)
	mux.HandleFunc("GET /s/{token}/raw", s.handlePublicShareRaw)
	mux.HandleFunc("GET /s/{token}/zip", s.handlePublicShareZip)

	// Protected API routes
	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/config", s.handleConfig)
	protected.HandleFunc("GET /api/tree", s.handleTree)
	protected.HandleFunc("GET /api/dirs", s.handleDirs)
	protected.HandleFunc("GET /api/files", s.handleFiles)
	protected.HandleFunc("GET /api/info", s.handleFileInfo)
	protected.HandleFunc("GET /api/raw", s.handleRaw)
	protected.HandleFunc("GET /api/preview", s.handlePreview)
	protected.HandleFunc("GET /api/text", s.handleText)
	protected.HandleFunc("GET /api/thumb", s.handleThumb)
	protected.HandleFunc("GET /api/archive/list", s.handleArchiveList)
	protected.HandleFunc("GET /api/archive/entry", s.handleArchiveEntry)
	protected.HandleFunc("GET /api/duplicates", s.handleDuplicates)
	protected.HandleFunc("GET /api/stats", s.handleStats)
	protected.HandleFunc("GET /api/trash", s.handleTrashList)
	protected.HandleFunc("GET /api/trash/thumb", s.handleTrashThumb)
	protected.HandleFunc("GET /api/shares", s.handleListShares)
	protected.HandleFunc("POST /api/shares", s.handleCreateShare)
	protected.HandleFunc("DELETE /api/shares/{token}", s.handleRevokeShare)
	protected.HandleFunc("GET /api/shortcuts", s.handleListShortcuts)
	protected.HandleFunc("POST /api/shortcuts", s.handleUpsertShortcut)
	protected.HandleFunc("DELETE /api/shortcuts", s.handleDeleteShortcut)

	// Mutating endpoints (blocked when READ_ONLY=true)
	protected.HandleFunc("POST /api/edit/rename", s.requireWritable(s.handleRename))
	protected.HandleFunc("POST /api/edit/bulk-rename", s.requireWritable(s.handleBulkRename))
	protected.HandleFunc("POST /api/edit/rotate", s.requireWritable(s.handleRotate))
	protected.HandleFunc("POST /api/edit/text", s.requireWritable(s.handleSaveText))
	protected.HandleFunc("POST /api/edit/move", s.requireWritable(s.handleMove))
	protected.HandleFunc("POST /api/edit/delete", s.requireWritable(s.handleDelete))
	protected.HandleFunc("POST /api/folders", s.requireWritable(s.handleCreateFolder))
	protected.HandleFunc("POST /api/folders/rename", s.requireWritable(s.handleRenameFolder))
	protected.HandleFunc("POST /api/folders/move", s.requireWritable(s.handleMoveFolder))
	protected.HandleFunc("POST /api/folders/delete", s.requireWritable(s.handleDeleteFolder))
	protected.HandleFunc("POST /api/upload", s.requireWritable(s.handleUpload))
	protected.HandleFunc("POST /api/upload/init", s.requireWritable(s.handleUploadInit))
	protected.HandleFunc("PATCH /api/upload/{id}", s.requireWritable(s.handleUploadChunk))
	protected.HandleFunc("POST /api/upload/{id}/complete", s.requireWritable(s.handleUploadComplete))
	protected.HandleFunc("DELETE /api/upload/{id}", s.requireWritable(s.handleUploadCancel))
	protected.HandleFunc("POST /api/trash/restore", s.requireWritable(s.handleTrashRestore))
	protected.HandleFunc("POST /api/trash/purge", s.requireWritable(s.handleTrashPurge))
	protected.HandleFunc("POST /api/trash/empty", s.requireWritable(s.handleTrashEmpty))

	// Admin user & permission management routes
	protected.HandleFunc("GET /api/admin/users", s.requireAdmin(s.handleAdminListUsers))
	protected.HandleFunc("POST /api/admin/users", s.requireAdmin(s.handleAdminCreateUser))
	protected.HandleFunc("PUT /api/admin/users/{username}", s.requireAdmin(s.handleAdminUpdateUser))
	protected.HandleFunc("DELETE /api/admin/users/{username}", s.requireAdmin(s.handleAdminDeleteUser))
	protected.HandleFunc("GET /api/admin/dirs", s.requireAdmin(s.handleAdminAllDirs))
	protected.HandleFunc("GET /api/admin/tree", s.requireAdmin(s.handleAdminTree))
	protected.HandleFunc("POST /api/admin/mounts/{id}/rename", s.requireAdmin(s.handleAdminRenameMount))

	mux.Handle("/api/", s.auth.Middleware(protected))
}

func prefixPath(mountID, subRel string) string {
	if mountID == "" {
		return subRel
	}
	if subRel == "" {
		return mountID
	}
	return mountID + "/" + subRel
}

func prefixFileEntries(mountID string, files []fsutil.FileEntry) {
	if mountID == "" {
		return
	}
	for i := range files {
		files[i].Path = prefixPath(mountID, files[i].Path)
		files[i].Dir = prefixPath(mountID, files[i].Dir)
	}
}

func permFilterForMount(r *http.Request, mountID string) *fsutil.PermFilter {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		return nil
	}
	if mountID == "" {
		return &fsutil.PermFilter{
			CanAccessDir: u.HasDirAccess,
			IsDirVisible: u.IsDirVisible,
		}
	}
	return &fsutil.PermFilter{
		CanAccessDir: func(sub string) bool { return u.HasDirAccess(prefixPath(mountID, sub)) },
		IsDirVisible: func(sub string) bool { return u.IsDirVisible(prefixPath(mountID, sub)) },
	}
}

func (s *Server) requireWritable(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.ReadOnly {
			writeError(w, http.StatusForbidden, "viewer is running in read-only mode")
			return
		}
		if u := auth.UserFromContext(r.Context()); u != nil && !u.CanEdit {
			writeError(w, http.StatusForbidden, "your account does not have edit permission")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	u, ok := s.auth.CheckRequest(r)
	if !ok || u == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":       s.auth.Enabled(),
			"authenticated": false,
			"username":      "",
			"role":          "",
			"canEdit":       false,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        s.auth.Enabled(),
		"authenticated":  true,
		"username":       u.Username,
		"role":           u.Role,
		"canEdit":        u.CanEdit,
		"allAccess":      u.AllAccess,
		"allowedFolders": u.AllowedFolders,
		"deniedFolders":  u.DeniedFolders,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.auth.Enabled() {
		u, _ := s.auth.Authenticate("", "")
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated": true,
			"username":      u.Username,
			"role":          u.Role,
			"canEdit":       u.CanEdit,
		})
		return
	}
	if !s.auth.AllowAttempt(r) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, wait a minute")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u, ok := s.auth.Authenticate(req.Username, req.Password)
	if !ok {
		s.auth.RecordFailure(r)
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	s.auth.IssueSession(w, u.Username)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      u.Username,
		"role":          u.Role,
		"canEdit":       u.CanEdit,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, _ *http.Request) {
	s.auth.ClearSession(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	items, _, _ := s.trash.List()
	visibleTrash := 0
	for _, it := range items {
		if userCanAccessTrashItem(u, it) {
			visibleTrash++
		}
	}
	userCanEdit := u == nil || u.CanEdit
	visibleMounts := make([]mounts.Mount, 0)
	if s.mounts.IsMulti() {
		for _, m := range s.mounts.List() {
			if u.IsDirVisible(m.ID) {
				visibleMounts = append(visibleMounts, m)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleteMode":         s.cfg.DeleteMode,
		"showHidden":         s.cfg.ShowHidden,
		"readOnly":           s.cfg.ReadOnly || !userCanEdit,
		"globalReadOnly":     s.cfg.ReadOnly,
		"userCanEdit":        userCanEdit,
		"isAdmin":            u.IsAdmin(),
		"authEnabled":        s.auth.Enabled(),
		"hasFfmpeg":          media.HasFfmpeg(),
		"hasPdftoppm":        media.HasPdftoppm(),
		"trashRetentionDays": s.trash.RetentionDays(),
		"trashCount":         visibleTrash,
		"multiMount":         s.mounts.IsMulti(),
		"mounts":             visibleMounts,
		"mountLabels":        s.mounts.LabelsSnapshot(),
	})
}

func userCanAccessTrashItem(u *auth.User, it trash.Item) bool {
	if u == nil {
		return true
	}
	if it.IsDir {
		return u.HasDirAccess(it.OriginalPath)
	}
	return u.CanAccessFile(it.OriginalPath)
}

func (s *Server) handleTree(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	mountRoot, subRel, _, cleanRel, m, err := s.mounts.Resolve(rel)
	if err != nil {
		handleFSError(w, err)
		return
	}
	u := auth.UserFromContext(r.Context())
	if cleanRel != "" && !u.IsDirVisible(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}

	// Spindown-safe virtual root: list configured mounts + cached outer folder names purely from memory (zero disk I/O!)
	if s.mounts.IsMulti() && cleanRel == "" {
		ms := s.mounts.List()
		nodes := make([]fsutil.DirNode, 0, len(ms))
		for _, mt := range ms {
			if !u.IsDirVisible(mt.ID) {
				continue
			}
			var cachedChildren []fsutil.DirNode
			if cached, ok := s.mounts.GetCachedTopDirs(mt.ID); ok {
				cachedChildren = make([]fsutil.DirNode, 0, len(cached))
				for _, c := range cached {
					childVirt := mt.ID + "/" + c.Name
					if !u.IsDirVisible(childVirt) {
						continue
					}
					cachedChildren = append(cachedChildren, fsutil.DirNode{
						Name:        c.Name,
						Path:        childVirt,
						HasChildren: c.HasChildren,
						IsMount:     false,
						ReadOnly:    mt.ReadOnly,
						FromCache:   true,
					})
				}
			}
			nodes = append(nodes, fsutil.DirNode{
				Name:           mt.ID,
				Label:          mt.Name,
				Path:           mt.ID,
				HasChildren:    true,
				IsMount:        true,
				ReadOnly:       mt.ReadOnly,
				CachedChildren: cachedChildren,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path":     "",
			"children": nodes,
		})
		return
	}

	mountID := ""
	if m != nil {
		mountID = m.ID
	}
	nodes, allDirs, err := fsutil.ListSubdirsDetailed(mountRoot, subRel, s.cfg.ShowHidden, permFilterForMount(r, mountID))
	if err != nil {
		handleFSError(w, err)
		return
	}
	if m != nil {
		if subRel == "" {
			// Refresh cached top-level folder names while this mount is already awake
			cached := make([]mounts.CachedDir, 0, len(allDirs))
			for _, d := range allDirs {
				cached = append(cached, mounts.CachedDir{Name: d.Name, HasChildren: d.HasChildren})
			}
			s.mounts.UpdateTopDirs(m.ID, cached)
		}
		for i := range nodes {
			nodes[i].Path = prefixPath(m.ID, nodes[i].Path)
		}
	} else if cleanRel == "" {
		for i := range nodes {
			if nodes[i].IsMount {
				nodes[i].Label = s.mounts.LabelFor(nodes[i].Path, nodes[i].Name)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     cleanRel,
		"children": nodes,
	})
}

func (s *Server) handleDirs(w http.ResponseWriter, r *http.Request) {
	// Spindown-safe: in multi-mount mode never walk all mounts; return visible mount IDs only.
	if s.mounts.IsMulti() {
		u := auth.UserFromContext(r.Context())
		ms := s.mounts.List()
		dirs := make([]string, 0, len(ms))
		for _, mt := range ms {
			if u.IsDirVisible(mt.ID) {
				dirs = append(dirs, mt.ID)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"dirs": dirs})
		return
	}
	dirs, err := fsutil.ListAllDirs(s.cfg.DataDir, s.cfg.ShowHidden, permFilterForMount(r, ""))
	if err != nil {
		handleFSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dirs": dirs})
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rel := q.Get("path")
	mountRoot, subRel, _, cleanRel, m, err := s.mounts.Resolve(rel)
	if err != nil {
		handleFSError(w, err)
		return
	}
	u := auth.UserFromContext(r.Context())
	if cleanRel != "" && !u.IsDirVisible(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}

	rec := q.Get("recursive") == "1" || strings.EqualFold(q.Get("recursive"), "true")
	seed, _ := strconv.ParseInt(q.Get("seed"), 10, 64)

	var typesList []string
	noneFilter := false
	if rawTypes := strings.TrimSpace(q.Get("types")); rawTypes != "" {
		if strings.EqualFold(rawTypes, "none") {
			noneFilter = true
		} else {
			for _, part := range strings.Split(rawTypes, ",") {
				p := strings.TrimSpace(part)
				if p != "" {
					typesList = append(typesList, p)
				}
			}
		}
	}

	// Spindown-safe virtual root: list configured mounts from memory without waking any drives!
	if s.mounts.IsMulti() && cleanRel == "" {
		queryLower := strings.ToLower(strings.TrimSpace(q.Get("q")))
		all := make([]fsutil.FileEntry, 0)
		for _, mt := range s.mounts.List() {
			if !u.IsDirVisible(mt.ID) {
				continue
			}
			if queryLower != "" && !strings.Contains(strings.ToLower(mt.Name), queryLower) && !strings.Contains(strings.ToLower(mt.ID), queryLower) {
				continue
			}
			all = append(all, fsutil.FileEntry{
				Name:     mt.Name,
				Path:     mt.ID,
				Dir:      "",
				IsDir:    true,
				Category: "folder",
				IsMount:  true,
				ReadOnly: mt.ReadOnly,
			})
		}
		counts := map[string]int{
			"all":    len(all),
			"folder": len(all),
			"image":  0,
			"video":  0,
			"audio":  0,
			"doc":    0,
			"other":  0,
		}
		allowFolders := !noneFilter
		if allowFolders && len(typesList) > 0 {
			allowFolders = false
			for _, t := range typesList {
				lt := strings.ToLower(t)
				if lt == "all" || lt == "folder" {
					allowFolders = true
					break
				}
			}
		} else if allowFolders {
			catFilter := strings.ToLower(strings.TrimSpace(q.Get("type")))
			if catFilter != "" && catFilter != "all" && catFilter != "folder" {
				allowFolders = false
			}
		}
		filtered := make([]fsutil.FileEntry, 0, len(all))
		if allowFolders {
			filtered = all
		}
		resp := map[string]any{
			"path":             "",
			"recursive":        rec,
			"recursiveSkipped": rec,
			"files":            filtered,
			"counts":           counts,
			"total":            len(filtered),
		}
		if rec {
			resp["notice"] = "Select a mount to browse recursively (keeps sleeping drives spun down)"
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	mountID := ""
	if m != nil {
		mountID = m.ID
	}

	// Recursive browsing uses breadth-first (layered) pause-and-resume pagination
	if rec {
		cursor := strings.TrimSpace(q.Get("cursor"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		pageRes, err := s.bfs.NextPage(fsutil.BFSRequest{
			OwnerKey:   uploadOwner(r),
			Root:       mountRoot,
			SubRel:     subRel,
			VirtualRel: cleanRel,
			MountID:    mountID,
			Cursor:     cursor,
			PageSize:   limit,
			Opts: fsutil.ListOptions{
				Recursive:  true,
				Category:   q.Get("type"),
				Types:      typesList,
				NoneFilter: noneFilter,
				Query:      q.Get("q"),
				Sort:       q.Get("sort"),
				Order:      q.Get("order"),
				Seed:       seed,
				ShowHidden: s.cfg.ShowHidden,
				Perms:      permFilterForMount(r, mountID),
			},
		})
		if err != nil {
			if errors.Is(err, fsutil.ErrCursorExpired) {
				writeError(w, http.StatusGone, err.Error())
				return
			}
			handleFSError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pageRes)
		return
	}

	res, err := fsutil.ListFiles(mountRoot, subRel, fsutil.ListOptions{
		Recursive:  false,
		Category:   q.Get("type"),
		Types:      typesList,
		NoneFilter: noneFilter,
		Query:      q.Get("q"),
		Sort:       q.Get("sort"),
		Order:      q.Get("order"),
		Seed:       seed,
		ShowHidden: s.cfg.ShowHidden,
		Perms:      permFilterForMount(r, mountID),
	})
	if err != nil {
		handleFSError(w, err)
		return
	}
	if m != nil {
		res.Path = cleanRel
		prefixFileEntries(m.ID, res.Files)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(rel)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid file path")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}

	f, err := os.Open(absPath)
	if err != nil {
		handleFSError(w, err)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	_, _, mimeType := media.Classify(info.Name())
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")

	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", info.Name()))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", info.Name()))
	}

	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(rel)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid file path")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}

	content, truncated, size, err := media.ReadTextPreview(absPath, maxTextPreviewBytes)
	if err != nil {
		handleFSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      cleanRel,
		"content":   content,
		"truncated": truncated,
		"size":      size,
	})
}

func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(rel)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid file path")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}

	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	cat, ext, _ := media.Classify(info.Name())
	thumbPath, serveRawSVG, err := s.thumbnailer.GetOrCreate(r.Context(), absPath, info, cat, ext)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if serveRawSVG {
		f, err := os.Open(absPath)
		if err != nil {
			handleFSError(w, err)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return
	}

	f, err := os.Open(thumbPath)
	if err != nil {
		handleFSError(w, err)
		return
	}
	defer f.Close()
	tInfo, err := f.Stat()
	if err != nil {
		handleFSError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, tInfo.Name(), tInfo.ModTime(), f)
}

func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	newName := strings.TrimSpace(req.NewName)
	if err := fsutil.ValidateSingleName(newName); err != nil {
		writeError(w, http.StatusBadRequest, "invalid filename")
		return
	}

	_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(req.Path)
	if err != nil || srcRel == "" || srcAbs == "" {
		writeError(w, http.StatusBadRequest, "invalid source path")
		return
	}
	if srcM != nil && srcM.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(srcRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}

	srcInfo, err := os.Stat(srcAbs)
	if err != nil || srcInfo.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	dirRel := path.Dir(srcRel)
	dstRel := newName
	if dirRel != "." && dirRel != "" {
		dstRel = dirRel + "/" + newName
	}

	_, _, dstAbs, cleanDstRel, _, err := s.mounts.Resolve(dstRel)
	if err != nil {
		handleFSError(w, err)
		return
	}

	if srcAbs == dstAbs {
		writeJSON(w, http.StatusOK, map[string]any{
			"entry": fsutil.BuildFileEntry(srcRel, srcInfo),
		})
		return
	}

	if _, err := os.Stat(dstAbs); err == nil {
		writeError(w, http.StatusConflict, "a file with that name already exists")
		return
	}

	if err := os.Rename(srcAbs, dstAbs); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("rename failed: %v", err))
		return
	}
	s.thumbnailer.Invalidate(srcAbs, srcInfo)

	newInfo, err := os.Stat(dstAbs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read renamed file")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"from":  srcRel,
		"entry": fsutil.BuildFileEntry(cleanDstRel, newInfo),
	})
}

func (s *Server) handleRotate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		Direction string `json:"direction"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var cw bool
	switch strings.ToLower(req.Direction) {
	case "cw", "right":
		cw = true
	case "ccw", "left":
		cw = false
	default:
		writeError(w, http.StatusBadRequest, "direction must be 'cw' or 'ccw'")
		return
	}

	_, _, absPath, cleanRel, m, err := s.mounts.Resolve(req.Path)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid file path")
		return
	}
	if m != nil && m.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}

	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	_, ext, _ := media.Classify(info.Name())
	if err := media.RotateImageFile(absPath, ext, cw); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.thumbnailer.Invalidate(absPath, info)

	newInfo, err := os.Stat(absPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not stat rotated file")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"entry": fsutil.BuildFileEntry(cleanRel, newInfo),
	})
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths     []string `json:"paths"`
		Path      string   `json:"path"`
		TargetDir string   `json:"targetDir"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	paths := req.Paths
	if len(paths) == 0 && req.Path != "" {
		paths = []string{req.Path}
	}
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}

	_, _, dstDirAbs, dstDirRel, dstM, err := s.mounts.Resolve(req.TargetDir)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if dstDirAbs == "" {
		writeError(w, http.StatusBadRequest, "select a mount as move destination")
		return
	}
	if dstM != nil && dstM.ReadOnly {
		writeError(w, http.StatusForbidden, "destination mount is read-only")
		return
	}
	u := auth.UserFromContext(r.Context())
	if !u.HasDirAccess(dstDirRel) {
		writeError(w, http.StatusForbidden, "no permission for target folder")
		return
	}
	dstDirInfo, err := os.Stat(dstDirAbs)
	if err != nil || !dstDirInfo.IsDir() {
		writeError(w, http.StatusNotFound, "target folder does not exist")
		return
	}

	type movedItem struct {
		From  string           `json:"from"`
		Entry fsutil.FileEntry `json:"entry"`
	}
	type itemErr struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}

	moved := make([]movedItem, 0, len(paths))
	errs := make([]itemErr, 0)

	for _, p := range paths {
		_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(p)
		if err != nil || srcRel == "" || srcAbs == "" {
			errs = append(errs, itemErr{Path: p, Error: "invalid source path"})
			continue
		}
		if srcM != nil && srcM.ReadOnly {
			errs = append(errs, itemErr{Path: p, Error: "source mount is read-only"})
			continue
		}
		if !u.CanAccessFile(srcRel) {
			errs = append(errs, itemErr{Path: p, Error: "no permission"})
			continue
		}
		srcInfo, err := os.Stat(srcAbs)
		if err != nil || srcInfo.IsDir() {
			errs = append(errs, itemErr{Path: p, Error: "file not found"})
			continue
		}

		baseName := filepath.Base(srcAbs)
		dstRel := baseName
		if dstDirRel != "" {
			dstRel = dstDirRel + "/" + baseName
		}
		_, _, dstAbs, cleanDstRel, _, err := s.mounts.Resolve(dstRel)
		if err != nil {
			errs = append(errs, itemErr{Path: p, Error: "invalid destination"})
			continue
		}
		if srcAbs == dstAbs {
			moved = append(moved, movedItem{From: srcRel, Entry: fsutil.BuildFileEntry(srcRel, srcInfo)})
			continue
		}
		if _, err := os.Stat(dstAbs); err == nil {
			errs = append(errs, itemErr{Path: p, Error: "destination file already exists"})
			continue
		}
		if err := trash.MoveFile(srcAbs, dstAbs); err != nil {
			errs = append(errs, itemErr{Path: p, Error: err.Error()})
			continue
		}
		s.thumbnailer.Invalidate(srcAbs, srcInfo)
		newInfo, err := os.Stat(dstAbs)
		if err != nil {
			errs = append(errs, itemErr{Path: p, Error: "moved but failed to stat"})
			continue
		}
		moved = append(moved, movedItem{From: srcRel, Entry: fsutil.BuildFileEntry(cleanDstRel, newInfo)})
	}

	status := http.StatusOK
	if len(moved) == 0 && len(errs) > 0 {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{
		"moved":  moved,
		"errors": errs,
	})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
		Path  string   `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	paths := req.Paths
	if len(paths) == 0 && req.Path != "" {
		paths = []string{req.Path}
	}
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}

	type itemErr struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	deleted := make([]string, 0, len(paths))
	trashIDs := make([]string, 0, len(paths))
	errs := make([]itemErr, 0)

	u := auth.UserFromContext(r.Context())
	for _, p := range paths {
		_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(p)
		if err != nil || srcRel == "" || srcAbs == "" {
			errs = append(errs, itemErr{Path: p, Error: "invalid path"})
			continue
		}
		if srcM != nil && srcM.ReadOnly {
			errs = append(errs, itemErr{Path: p, Error: "mount is read-only"})
			continue
		}
		if !u.CanAccessFile(srcRel) {
			errs = append(errs, itemErr{Path: p, Error: "no permission"})
			continue
		}
		info, err := os.Stat(srcAbs)
		if err != nil || info.IsDir() {
			errs = append(errs, itemErr{Path: p, Error: "file not found"})
			continue
		}

		if s.cfg.DeleteMode == "permanent" {
			if err := os.Remove(srcAbs); err != nil {
				errs = append(errs, itemErr{Path: p, Error: err.Error()})
				continue
			}
		} else {
			item, err := s.trash.MoveToTrash(srcAbs, srcRel)
			if err != nil {
				errs = append(errs, itemErr{Path: p, Error: err.Error()})
				continue
			}
			trashIDs = append(trashIDs, item.ID)
		}
		s.thumbnailer.Invalidate(srcAbs, info)
		deleted = append(deleted, srcRel)
	}

	status := http.StatusOK
	if len(deleted) == 0 && len(errs) > 0 {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{
		"deleted":  deleted,
		"trashIds": trashIDs,
		"mode":     s.cfg.DeleteMode,
		"errors":   errs,
	})
}

func (s *Server) handleTrashList(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	allItems, _, err := s.trash.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]trash.Item, 0, len(allItems))
	var totalSize int64
	for _, it := range allItems {
		if userCanAccessTrashItem(u, it) {
			items = append(items, it)
			totalSize += it.Size
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":         items,
		"count":         len(items),
		"totalSize":     totalSize,
		"retentionDays": s.trash.RetentionDays(),
	})
}

func (s *Server) handleTrashThumb(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	payloadPath, item, info, err := s.trash.ResolvePayload(id)
	if err != nil {
		if errors.Is(err, trash.ErrInvalidID) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else {
			writeError(w, http.StatusNotFound, "trash item not found")
		}
		return
	}
	if !userCanAccessTrashItem(auth.UserFromContext(r.Context()), item) {
		writeError(w, http.StatusForbidden, "no permission for this trash item")
		return
	}

	thumbPath, serveRawSVG, err := s.thumbnailer.GetOrCreate(r.Context(), payloadPath, info, item.Category, item.Ext)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if serveRawSVG {
		f, err := os.Open(payloadPath)
		if err != nil {
			handleFSError(w, err)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return
	}

	f, err := os.Open(thumbPath)
	if err != nil {
		handleFSError(w, err)
		return
	}
	defer f.Close()
	tInfo, err := f.Stat()
	if err != nil {
		handleFSError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, tInfo.Name(), tInfo.ModTime(), f)
}

func (s *Server) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
		ID  string   `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ids := req.IDs
	if len(ids) == 0 && req.ID != "" {
		ids = []string{req.ID}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "no trash ids provided")
		return
	}
	u := auth.UserFromContext(r.Context())
	allowedIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, item, _, err := s.trash.ResolvePayload(id); err == nil && userCanAccessTrashItem(u, item) {
			allowedIDs = append(allowedIDs, id)
		}
	}
	if len(allowedIDs) == 0 {
		writeError(w, http.StatusForbidden, "no permission for selected trash items")
		return
	}
	restored, errs := s.trash.Restore(allowedIDs)
	status := http.StatusOK
	if len(restored) == 0 && len(errs) > 0 {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{
		"restored": restored,
		"errors":   errs,
	})
}

func (s *Server) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
		ID  string   `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ids := req.IDs
	if len(ids) == 0 && req.ID != "" {
		ids = []string{req.ID}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "no trash ids provided")
		return
	}
	u := auth.UserFromContext(r.Context())
	allowedIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, item, _, err := s.trash.ResolvePayload(id); err == nil && userCanAccessTrashItem(u, item) {
			allowedIDs = append(allowedIDs, id)
		}
	}
	if len(allowedIDs) == 0 {
		writeError(w, http.StatusForbidden, "no permission for selected trash items")
		return
	}
	purged, errs := s.trash.Purge(allowedIDs)
	status := http.StatusOK
	if len(purged) == 0 && len(errs) > 0 {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{
		"purged": purged,
		"errors": errs,
	})
}

func (s *Server) handleTrashEmpty(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	allItems, _, err := s.trash.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ids := make([]string, 0, len(allItems))
	for _, it := range allItems {
		if userCanAccessTrashItem(u, it) {
			ids = append(ids, it.ID)
		}
	}
	purged, _ := s.trash.Purge(ids)
	writeJSON(w, http.StatusOK, map[string]any{"purgedCount": len(purged)})
}

func (s *Server) refreshMountTopCacheIfDirect(cleanRel string) {
	if !s.mounts.IsMulti() || cleanRel == "" {
		return
	}
	mountID, rest, hasRest := strings.Cut(cleanRel, "/")
	if !hasRest || strings.ContainsRune(rest, '/') {
		return
	}
	mt, ok := s.mounts.Get(mountID)
	if !ok {
		return
	}
	_, allDirs, err := fsutil.ListSubdirsDetailed(mt.Root, "", s.cfg.ShowHidden, nil)
	if err != nil {
		return
	}
	cached := make([]mounts.CachedDir, 0, len(allDirs))
	for _, d := range allDirs {
		cached = append(cached, mounts.CachedDir{Name: d.Name, HasChildren: d.HasChildren})
	}
	s.mounts.UpdateTopDirs(mt.ID, cached)
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		writeError(w, http.StatusBadRequest, "folder path required")
		return
	}
	for _, seg := range strings.Split(strings.ReplaceAll(rawPath, "\\", "/"), "/") {
		if seg == "" {
			continue
		}
		if err := fsutil.ValidateSingleName(seg); err != nil {
			writeError(w, http.StatusBadRequest, "invalid folder name")
			return
		}
	}

	_, _, absPath, cleanRel, m, err := s.mounts.Resolve(rawPath)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return
	}
	if s.mounts.IsMulti() && !strings.ContainsRune(cleanRel, '/') {
		writeError(w, http.StatusBadRequest, "select a mount before creating a folder")
		return
	}
	if m != nil && m.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	parentRel := path.Dir(cleanRel)
	if parentRel == "." {
		parentRel = ""
	}
	if !auth.UserFromContext(r.Context()).HasDirAccess(parentRel) {
		writeError(w, http.StatusForbidden, "no permission to create folder here")
		return
	}
	if err := os.MkdirAll(absPath, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("could not create folder: %v", err))
		return
	}
	s.refreshMountTopCacheIfDirect(cleanRel)
	writeJSON(w, http.StatusCreated, map[string]any{"path": cleanRel})
}

func (s *Server) handleRenameFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	newName := strings.TrimSpace(req.NewName)
	if err := fsutil.ValidateSingleName(newName); err != nil {
		writeError(w, http.StatusBadRequest, "invalid folder name")
		return
	}
	_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(req.Path)
	if err != nil || srcRel == "" || srcAbs == "" {
		writeError(w, http.StatusBadRequest, "cannot rename root or invalid folder")
		return
	}
	if !auth.UserFromContext(r.Context()).HasDirAccess(srcRel) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}
	if s.mounts.IsProtectedMountRoot(srcRel, srcAbs) {
		writeError(w, http.StatusBadRequest, "cannot rename a mounted volume root (use Rename Mount Label instead)")
		return
	}
	if srcM != nil && srcM.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	info, err := os.Stat(srcAbs)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}

	parentRel := path.Dir(srcRel)
	dstRel := newName
	if parentRel != "." && parentRel != "" {
		dstRel = parentRel + "/" + newName
	}
	_, _, dstAbs, cleanDstRel, _, err := s.mounts.Resolve(dstRel)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if srcAbs == dstAbs {
		writeJSON(w, http.StatusOK, map[string]any{"from": srcRel, "path": srcRel, "name": newName})
		return
	}
	if _, err := os.Stat(dstAbs); err == nil {
		writeError(w, http.StatusConflict, "a file or folder with that name already exists")
		return
	}
	if err := os.Rename(srcAbs, dstAbs); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("rename folder failed: %v", err))
		return
	}
	s.refreshMountTopCacheIfDirect(srcRel)
	writeJSON(w, http.StatusOK, map[string]any{
		"from": srcRel,
		"path": cleanDstRel,
		"name": newName,
	})
}

func (s *Server) handleMoveFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path      string `json:"path"`
		TargetDir string `json:"targetDir"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(req.Path)
	if err != nil || srcRel == "" || srcAbs == "" {
		writeError(w, http.StatusBadRequest, "cannot move root or invalid folder")
		return
	}
	u := auth.UserFromContext(r.Context())
	if !u.HasDirAccess(srcRel) {
		writeError(w, http.StatusForbidden, "no permission for source folder")
		return
	}
	if s.mounts.IsProtectedMountRoot(srcRel, srcAbs) {
		writeError(w, http.StatusBadRequest, "cannot move a mounted volume root")
		return
	}
	if srcM != nil && srcM.ReadOnly {
		writeError(w, http.StatusForbidden, "source mount is read-only")
		return
	}
	srcInfo, err := os.Stat(srcAbs)
	if err != nil || !srcInfo.IsDir() {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}

	_, _, dstDirAbs, dstDirRel, dstM, err := s.mounts.Resolve(req.TargetDir)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if dstDirAbs == "" {
		writeError(w, http.StatusBadRequest, "select a mount as move destination")
		return
	}
	if dstM != nil && dstM.ReadOnly {
		writeError(w, http.StatusForbidden, "destination mount is read-only")
		return
	}
	if !u.HasDirAccess(dstDirRel) {
		writeError(w, http.StatusForbidden, "no permission for target folder")
		return
	}
	dstDirInfo, err := os.Stat(dstDirAbs)
	if err != nil || !dstDirInfo.IsDir() {
		writeError(w, http.StatusNotFound, "target folder does not exist")
		return
	}

	if dstDirRel == srcRel || strings.HasPrefix(dstDirRel, srcRel+"/") {
		writeError(w, http.StatusBadRequest, "cannot move a folder into itself or its subfolder")
		return
	}

	baseName := path.Base(srcRel)
	dstRel := baseName
	if dstDirRel != "" {
		dstRel = dstDirRel + "/" + baseName
	}
	_, _, dstAbs, cleanDstRel, _, err := s.mounts.Resolve(dstRel)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if srcAbs == dstAbs {
		writeJSON(w, http.StatusOK, map[string]any{"from": srcRel, "path": srcRel})
		return
	}
	if _, err := os.Stat(dstAbs); err == nil {
		writeError(w, http.StatusConflict, "a folder or file with that name already exists in target")
		return
	}
	if err := trash.MovePath(srcAbs, dstAbs); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("move folder failed: %v", err))
		return
	}
	s.refreshMountTopCacheIfDirect(srcRel)
	s.refreshMountTopCacheIfDirect(cleanDstRel)
	writeJSON(w, http.StatusOK, map[string]any{
		"from": srcRel,
		"path": cleanDstRel,
	})
}

func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(req.Path)
	if err != nil || srcRel == "" || srcAbs == "" {
		writeError(w, http.StatusBadRequest, "cannot delete root or invalid folder")
		return
	}
	if !auth.UserFromContext(r.Context()).HasDirAccess(srcRel) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}
	if s.mounts.IsProtectedMountRoot(srcRel, srcAbs) {
		writeError(w, http.StatusBadRequest, "cannot delete a mounted volume root")
		return
	}
	if srcM != nil && srcM.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	info, err := os.Stat(srcAbs)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}

	var trashID string
	if s.cfg.DeleteMode == "permanent" {
		if err := os.RemoveAll(srcAbs); err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("delete folder failed: %v", err))
			return
		}
	} else {
		item, err := s.trash.MoveToTrash(srcAbs, srcRel)
		if err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("trash folder failed: %v", err))
			return
		}
		trashID = item.ID
	}
	s.refreshMountTopCacheIfDirect(srcRel)
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": srcRel,
		"trashId": trashID,
		"mode":    s.cfg.DeleteMode,
	})
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(rel)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid file path")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	cat, ext, _ := media.Classify(info.Name())
	if cat == "image" && media.NeedsImagePreview(cat, ext) {
		previewPath, err := s.thumbnailer.GetOrCreatePreview(r.Context(), absPath, info)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		f, err := os.Open(previewPath)
		if err != nil {
			handleFSError(w, err)
			return
		}
		defer f.Close()
		pInfo, err := f.Stat()
		if err != nil {
			handleFSError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, pInfo.Name(), pInfo.ModTime(), f)
		return
	}

	if cat == "video" && media.NeedsVideoTranscode(cat, ext) {
		if err := media.StreamTranscodedVideo(r.Context(), w, absPath); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		}
		return
	}

	// Fallback to raw serving
	s.handleRaw(w, r)
}

func (s *Server) handleArchiveList(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(rel)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid archive path")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this archive")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "archive not found")
		return
	}
	_, ext, _ := media.Classify(info.Name())
	entries, truncated, err := archive.List(absPath, ext)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      cleanRel,
		"entries":   entries,
		"truncated": truncated,
	})
}

func (s *Server) handleArchiveEntry(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	entryName := r.URL.Query().Get("entry")
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(rel)
	if err != nil || cleanRel == "" || absPath == "" || entryName == "" {
		writeError(w, http.StatusBadRequest, "invalid archive or entry path")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this archive")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "archive not found")
		return
	}
	_, ext, _ := media.Classify(info.Name())
	rc, entry, err := archive.OpenEntry(absPath, ext, entryName)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	defer rc.Close()

	baseName := path.Base(entry.Name)
	w.Header().Set("Content-Type", entry.Mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", baseName))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", baseName))
	}
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleDuplicates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rec := q.Get("recursive") == "1" || strings.EqualFold(q.Get("recursive"), "true")
	mountRoot, subRel, _, cleanVirt, m, err := s.mounts.Resolve(q.Get("path"))
	if err != nil {
		handleFSError(w, err)
		return
	}
	u := auth.UserFromContext(r.Context())
	if cleanVirt != "" && !u.IsDirVisible(cleanVirt) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}
	// Spindown-safe: require explicit mount selection in multi-mount mode
	if s.mounts.IsMulti() && cleanVirt == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":                  "",
			"recursive":             rec,
			"needsMountSelection":   true,
			"scannedFiles":          0,
			"totalGroups":           0,
			"totalReclaimableBytes": 0,
			"groups":                []fsutil.DuplicateGroup{},
		})
		return
	}
	mountID := ""
	if m != nil {
		mountID = m.ID
	}
	res, err := fsutil.FindDuplicates(mountRoot, subRel, rec, s.cfg.ShowHidden, permFilterForMount(r, mountID))
	if err != nil {
		handleFSError(w, err)
		return
	}
	if m != nil {
		res.Path = cleanVirt
		for i := range res.Groups {
			prefixFileEntries(m.ID, res.Groups[i].Files)
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	mountRoot, subRel, _, cleanVirt, m, err := s.mounts.Resolve(r.URL.Query().Get("path"))
	if err != nil {
		handleFSError(w, err)
		return
	}
	u := auth.UserFromContext(r.Context())
	if cleanVirt != "" && !u.IsDirVisible(cleanVirt) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}
	// Spindown-safe: require explicit mount selection in multi-mount mode
	if s.mounts.IsMulti() && cleanVirt == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":                "",
			"needsMountSelection": true,
			"totalFiles":          0,
			"totalBytes":          0,
			"byCategory":          map[string]fsutil.CategoryStat{},
			"folders":             []fsutil.FolderStat{},
			"largest":             []fsutil.FileEntry{},
		})
		return
	}
	mountID := ""
	if m != nil {
		mountID = m.ID
	}
	res, err := fsutil.ComputeStats(mountRoot, subRel, s.cfg.ShowHidden, permFilterForMount(r, mountID))
	if err != nil {
		handleFSError(w, err)
		return
	}
	if m != nil {
		res.Path = cleanVirt
		prefixFileEntries(m.ID, res.Largest)
		for i := range res.Folders {
			res.Folders[i].Path = prefixPath(m.ID, res.Folders[i].Path)
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSaveText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxTextSaveBytes+4096))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Content) > maxTextSaveBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "text exceeds 5 MB save limit")
		return
	}
	_, _, absPath, cleanRel, m, err := s.mounts.Resolve(req.Path)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid file path")
		return
	}
	if m != nil && m.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	if !auth.UserFromContext(r.Context()).CanAccessFile(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this file")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	cat, _, _ := media.Classify(info.Name())
	if cat != "text" && cat != "markdown" {
		writeError(w, http.StatusBadRequest, "inline editing is only supported for text and markdown files")
		return
	}

	tmp, err := os.CreateTemp(filepath.Dir(absPath), ".save-text-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(req.Content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.Chmod(tmpName, info.Mode().Perm())
	if err := os.Rename(tmpName, absPath); err != nil {
		_ = os.Remove(tmpName)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	newInfo, err := os.Stat(absPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "saved but failed to stat")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entry": fsutil.BuildFileEntry(cleanRel, newInfo),
	})
}

func (s *Server) handleBulkRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths       []string `json:"paths"`
		Mode        string   `json:"mode"` // prefix | suffix | replace | sequence
		Value       string   `json:"value"`
		ReplaceWith string   `json:"replaceWith"`
		StartIndex  int      `json:"startIndex"`
		PadWidth    int      `json:"padWidth"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "no files selected")
		return
	}
	if req.PadWidth < 1 {
		req.PadWidth = 3
	}
	if req.PadWidth > 8 {
		req.PadWidth = 8
	}
	if req.StartIndex < 0 {
		req.StartIndex = 1
	}

	type planItem struct {
		srcAbs  string
		srcRel  string
		srcInfo os.FileInfo
		dstAbs  string
		dstRel  string
	}
	plan := make([]planItem, 0, len(req.Paths))
	srcSet := make(map[string]bool, len(req.Paths))
	dstSeen := make(map[string]bool, len(req.Paths))

	u := auth.UserFromContext(r.Context())
	for i, rawPath := range req.Paths {
		_, _, srcAbs, srcRel, srcM, err := s.mounts.Resolve(rawPath)
		if err != nil || srcRel == "" || srcAbs == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid path: %s", rawPath))
			return
		}
		if srcM != nil && srcM.ReadOnly {
			writeError(w, http.StatusForbidden, fmt.Sprintf("mount is read-only: %s", srcRel))
			return
		}
		if !u.CanAccessFile(srcRel) {
			writeError(w, http.StatusForbidden, fmt.Sprintf("no permission for: %s", srcRel))
			return
		}
		info, err := os.Stat(srcAbs)
		if err != nil || info.IsDir() {
			writeError(w, http.StatusNotFound, fmt.Sprintf("file not found: %s", rawPath))
			return
		}

		base := path.Base(srcRel)
		ext := path.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		var newName string

		switch req.Mode {
		case "prefix":
			newName = req.Value + base
		case "suffix":
			newName = stem + req.Value + ext
		case "replace":
			if req.Value == "" {
				writeError(w, http.StatusBadRequest, "search text required for replace")
				return
			}
			newName = strings.ReplaceAll(stem, req.Value, req.ReplaceWith) + ext
		case "sequence":
			basePrefix := strings.TrimSpace(req.Value)
			if basePrefix == "" {
				basePrefix = "file_"
			}
			newName = fmt.Sprintf("%s%0*d%s", basePrefix, req.PadWidth, req.StartIndex+i, ext)
		default:
			writeError(w, http.StatusBadRequest, "invalid bulk rename mode")
			return
		}

		newName = strings.TrimSpace(newName)
		if err := fsutil.ValidateSingleName(newName); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("generated invalid name %q", newName))
			return
		}
		dirRel := path.Dir(srcRel)
		dstRel := newName
		if dirRel != "." && dirRel != "" {
			dstRel = dirRel + "/" + newName
		}
		_, _, dstAbs, cleanDstRel, _, err := s.mounts.Resolve(dstRel)
		if err != nil {
			handleFSError(w, err)
			return
		}
		if dstSeen[dstAbs] {
			writeError(w, http.StatusConflict, fmt.Sprintf("duplicate target name %q", cleanDstRel))
			return
		}
		dstSeen[dstAbs] = true
		srcSet[srcAbs] = true
		plan = append(plan, planItem{srcAbs: srcAbs, srcRel: srcRel, srcInfo: info, dstAbs: dstAbs, dstRel: cleanDstRel})
	}

	// Ensure no destination collides with an existing file outside this rename batch
	for _, p := range plan {
		if p.srcAbs == p.dstAbs {
			continue
		}
		if _, err := os.Stat(p.dstAbs); err == nil && !srcSet[p.dstAbs] {
			writeError(w, http.StatusConflict, fmt.Sprintf("target already exists: %s", p.dstRel))
			return
		}
	}

	// Two-phase rename via temp paths to safely handle swaps/overlaps inside the batch
	temps := make([]string, len(plan))
	for i, p := range plan {
		if p.srcAbs == p.dstAbs {
			continue
		}
		tmp := fmt.Sprintf("%s.bulktmp-%d", p.srcAbs, i)
		if err := os.Rename(p.srcAbs, tmp); err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("rename failed: %v", err))
			return
		}
		temps[i] = tmp
	}

	type renamedItem struct {
		From  string           `json:"from"`
		Entry fsutil.FileEntry `json:"entry"`
	}
	renamed := make([]renamedItem, 0, len(plan))
	for i, p := range plan {
		if temps[i] != "" {
			if err := os.Rename(temps[i], p.dstAbs); err != nil {
				writeError(w, http.StatusInternalServerError, fmt.Sprintf("finalize rename failed: %v", err))
				return
			}
			s.thumbnailer.Invalidate(p.srcAbs, p.srcInfo)
		}
		info, err := os.Stat(p.dstAbs)
		if err == nil {
			renamed = append(renamed, renamedItem{
				From:  p.srcRel,
				Entry: fsutil.BuildFileEntry(p.dstRel, info),
			})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{"renamed": renamed})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	_, _, targetDirAbs, targetDirRel, m, err := s.mounts.Resolve(r.URL.Query().Get("path"))
	if err != nil {
		handleFSError(w, err)
		return
	}
	if targetDirAbs == "" {
		writeError(w, http.StatusBadRequest, "select a mount before uploading")
		return
	}
	if m != nil && m.ReadOnly {
		writeError(w, http.StatusForbidden, "this mount is read-only")
		return
	}
	if !auth.UserFromContext(r.Context()).HasDirAccess(targetDirRel) {
		writeError(w, http.StatusForbidden, "no permission to upload to this folder")
		return
	}
	st, err := os.Stat(targetDirAbs)
	if err != nil || !st.IsDir() {
		writeError(w, http.StatusNotFound, "target folder does not exist")
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data upload")
		return
	}

	uploaded := make([]fsutil.FileEntry, 0)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("upload read error: %v", err))
			return
		}
		rawName := strings.TrimSpace(filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/")))
		if rawName == "" || rawName == "." || rawName == ".." {
			_ = part.Close()
			continue
		}
		if err := fsutil.ValidateSingleName(rawName); err != nil {
			_ = part.Close()
			continue
		}

		dstAbs, dstRel, err := s.pickUniqueFileTarget(targetDirRel, rawName)
		if err != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}

		out, err := os.OpenFile(dstAbs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if _, err := io.Copy(out, part); err != nil {
			_ = out.Close()
			_ = part.Close()
			_ = os.Remove(dstAbs)
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_ = out.Close()
		_ = part.Close()

		if info, err := os.Stat(dstAbs); err == nil {
			uploaded = append(uploaded, fsutil.BuildFileEntry(dstRel, info))
		}
	}

	if len(uploaded) == 0 {
		writeError(w, http.StatusBadRequest, "no valid files uploaded")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uploaded": uploaded})
}

func (s *Server) pickUniqueFileTarget(dirRel, filename string) (string, string, error) {
	ext := path.Ext(filename)
	stem := strings.TrimSuffix(filename, ext)
	for i := 0; i < 10000; i++ {
		candName := filename
		if i > 0 {
			candName = fmt.Sprintf("%s (%d)%s", stem, i+1, ext)
		}
		candRel := candName
		if dirRel != "" {
			candRel = dirRel + "/" + candName
		}
		_, _, abs, cleanRel, _, err := s.mounts.Resolve(candRel)
		if err != nil || abs == "" {
			return "", "", err
		}
		if _, err := os.Stat(abs); errors.Is(err, os.ErrNotExist) {
			return abs, cleanRel, nil
		}
	}
	return "", "", errors.New("could not find available filename for upload")
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func handleFSError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fsutil.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, fsutil.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, "not found")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
