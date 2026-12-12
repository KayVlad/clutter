package api

import (
	"archive/zip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"viewer/internal/auth"
	"viewer/internal/fsutil"
	"viewer/internal/media"
	"viewer/internal/share"
)

func (s *Server) handleFileInfo(w http.ResponseWriter, r *http.Request) {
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

	entry := fsutil.BuildFileEntry(cleanRel, info)
	includeHash := r.URL.Query().Get("hash") == "1"
	meta := media.ExtractMetadata(r.Context(), absPath, entry.Category, entry.Ext, includeHash)

	writeJSON(w, http.StatusOK, map[string]any{
		"entry": entry,
		"meta":  meta,
	})
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path           string `json:"path"`
		ExpiresInHours int    `json:"expiresInHours"` // 0 = never
		Password       string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(req.Path)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if absPath == "" {
		writeError(w, http.StatusBadRequest, "select a mount or folder to share")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "file or folder not found")
		return
	}

	u := auth.UserFromContext(r.Context())
	if info.IsDir() {
		if !u.HasDirAccess(cleanRel) {
			writeError(w, http.StatusForbidden, "no permission for this folder")
			return
		}
	} else {
		if cleanRel == "" || !u.CanAccessFile(cleanRel) {
			writeError(w, http.StatusForbidden, "no permission for this file")
			return
		}
	}

	creator := "guest"
	if u != nil && u.Username != "" {
		creator = u.Username
	}
	sh, err := s.shares.Create(cleanRel, info.IsDir(), creator, req.ExpiresInHours, req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"share": sh.Public(),
		"url":   "/s/" + sh.Token,
	})
}

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	filterPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if filterPath != "" {
		if filterPath == "/" {
			filterPath = ""
		} else {
			_, _, _, cleanRel, _, err := s.mounts.Resolve(filterPath)
			if err != nil {
				handleFSError(w, err)
				return
			}
			filterPath = cleanRel
		}
	}
	username := ""
	isAdmin := true
	if u != nil {
		username = u.Username
		isAdmin = u.IsAdmin()
	}
	list := s.shares.List(username, isAdmin, filterPath)
	writeJSON(w, http.StatusOK, map[string]any{"shares": list})
}

func (s *Server) handleRevokeShare(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if token == "" {
		writeError(w, http.StatusBadRequest, "share token required")
		return
	}
	u := auth.UserFromContext(r.Context())
	username := ""
	isAdmin := true
	if u != nil {
		username = u.Username
		isAdmin = u.IsAdmin()
	}
	if err := s.shares.Revoke(token, username, isAdmin); err != nil {
		switch {
		case errors.Is(err, share.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, share.ErrForbidden):
			writeError(w, http.StatusForbidden, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": token})
}

func shareUnlockCookieName(token string) string {
	return "clutter_share_" + token
}

func shareUnlockTokenValue(sh share.Share) string {
	sum := sha256.Sum256([]byte(sh.Token + "|" + sh.PasswordHash))
	return hex.EncodeToString(sum[:])
}

func isShareUnlocked(r *http.Request, sh share.Share) bool {
	if !sh.RequiresPassword() {
		return true
	}
	c, err := r.Cookie(shareUnlockCookieName(sh.Token))
	if err != nil || c.Value == "" {
		return false
	}
	expected := shareUnlockTokenValue(sh)
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(expected)) == 1
}

func (s *Server) handlePublicShareUnlock(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	sh, ok := s.shares.GetValid(token)
	if !ok {
		http.Error(w, "Share link not found or expired.", http.StatusNotFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form submission.", http.StatusBadRequest)
		return
	}
	password := r.FormValue("password")
	if !sh.CheckPassword(password) {
		renderSharePasswordPage(w, sh, "Incorrect password. Please try again.")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     shareUnlockCookieName(sh.Token),
		Value:    shareUnlockTokenValue(sh),
		Path:     "/s/" + sh.Token,
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/s/"+sh.Token, http.StatusSeeOther)
}

// handlePublicSharePage serves a standalone read-only preview page for a shared file or folder.
func (s *Server) handlePublicSharePage(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	sh, ok := s.shares.GetValid(token)
	if !ok {
		http.Error(w, "Share link not found or expired.", http.StatusNotFound)
		return
	}
	if !isShareUnlocked(r, sh) {
		renderSharePasswordPage(w, sh, "")
		return
	}

	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(sh.Path)
	if err != nil || absPath == "" {
		http.Error(w, "Shared item unavailable.", http.StatusNotFound)
		return
	}
	info, err := os.Stat(absPath)
	if err != nil {
		http.Error(w, "Shared item no longer exists.", http.StatusNotFound)
		return
	}

	if sh.IsDir || info.IsDir() {
		s.renderPublicFolderPage(w, r, sh, absPath)
		return
	}

	s.renderPublicFilePage(w, sh, absPath, cleanRel, info)
}

func (s *Server) renderPublicFolderPage(w http.ResponseWriter, r *http.Request, sh share.Share, shareRootAbs string) {
	sub := strings.TrimSpace(r.URL.Query().Get("sub"))
	targetAbs, cleanSub, err := fsutil.ResolveSafe(shareRootAbs, sub)
	if err != nil {
		http.Error(w, "Invalid folder path.", http.StatusForbidden)
		return
	}
	st, err := os.Stat(targetAbs)
	if err != nil || !st.IsDir() {
		http.Error(w, "Folder not found.", http.StatusNotFound)
		return
	}

	listRes, err := fsutil.ListFiles(shareRootAbs, cleanSub, fsutil.ListOptions{
		Recursive:  false,
		Sort:       "name",
		Order:      "asc",
		ShowHidden: s.cfg.ShowHidden,
	})
	if err != nil {
		http.Error(w, "Failed to read shared folder.", http.StatusInternalServerError)
		return
	}

	folderTitle := path.Base(sh.Path)
	if sh.Path == "" {
		folderTitle = "Shared Volume"
	} else if !strings.ContainsRune(sh.Path, '/') {
		folderTitle = s.mounts.LabelFor(sh.Path, folderTitle)
	}
	safeTitle := html.EscapeString(folderTitle)
	expNote := "No expiration"
	if sh.ExpiresAt != nil {
		expNote = "Expires " + time.UnixMilli(*sh.ExpiresAt).UTC().Format("2006-01-02 15:04 UTC")
	}

	// Build breadcrumbs
	var crumbs strings.Builder
	crumbs.WriteString(fmt.Sprintf(`<a href="/s/%s" style="color:#a5b4fc;text-decoration:none;font-weight:600;">%s</a>`, html.EscapeString(sh.Token), safeTitle))
	if cleanSub != "" {
		segs := strings.Split(cleanSub, "/")
		acc := ""
		for _, seg := range segs {
			if acc == "" {
				acc = seg
			} else {
				acc += "/" + seg
			}
			crumbs.WriteString(fmt.Sprintf(` <span style="color:#52525b;">/</span> <a href="/s/%s?sub=%s" style="color:#e4e4e7;text-decoration:none;">%s</a>`,
				html.EscapeString(sh.Token), url.QueryEscape(acc), html.EscapeString(seg)))
		}
	}

	// Build rows
	var rows strings.Builder
	if cleanSub != "" {
		parentSub := path.Dir(cleanSub)
		if parentSub == "." {
			parentSub = ""
		}
		parentHref := "/s/" + html.EscapeString(sh.Token)
		if parentSub != "" {
			parentHref += "?sub=" + url.QueryEscape(parentSub)
		}
		rows.WriteString(fmt.Sprintf(`<a href="%s" style="display:flex;align-items:center;gap:12px;padding:11px 16px;text-decoration:none;color:#a1a1aa;border-bottom:1px solid #27272a;"><span>↩</span><span>.. (parent folder)</span></a>`, parentHref))
	}

	for _, f := range listRes.Files {
		safeName := html.EscapeString(f.Name)
		if f.IsDir {
			href := fmt.Sprintf("/s/%s?sub=%s", html.EscapeString(sh.Token), url.QueryEscape(f.Path))
			rows.WriteString(fmt.Sprintf(
				`<a href="%s" style="display:flex;align-items:center;justify-content:space-between;gap:12px;padding:11px 16px;text-decoration:none;color:#f4f4f5;border-bottom:1px solid #27272a;"><span style="display:flex;align-items:center;gap:10px;min-width:0;"><span style="color:#fbbf24;">📁</span><span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500;">%s</span></span><span style="font-size:11px;color:#71717a;font-family:monospace;">FOLDER</span></a>`,
				href, safeName))
		} else {
			rawHref := fmt.Sprintf("/s/%s/raw?file=%s", html.EscapeString(sh.Token), url.QueryEscape(f.Path))
			dlHref := rawHref + "&download=1"
			rows.WriteString(fmt.Sprintf(
				`<div style="display:flex;align-items:center;justify-content:space-between;gap:12px;padding:10px 16px;border-bottom:1px solid #27272a;"><a href="%s" target="_blank" style="display:flex;align-items:center;gap:10px;min-width:0;flex:1;text-decoration:none;color:#e4e4e7;"><span style="color:#818cf8;">📄</span><span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">%s</span></a><span style="font-size:11px;color:#a1a1aa;font-family:monospace;flex-shrink:0;">%s</span><a href="%s" style="flex-shrink:0;background:#27272a;color:#e4e4e7;text-decoration:none;padding:5px 10px;border-radius:6px;font-size:11px;">Download</a></div>`,
				rawHref, safeName, formatHumanBytes(f.Size), dlHref))
		}
	}

	if len(listRes.Files) == 0 {
		rows.WriteString(`<div style="padding:36px;text-align:center;color:#71717a;font-size:13px;">This folder is empty.</div>`)
	}

	zipHref := "/s/" + html.EscapeString(sh.Token) + "/zip"
	if cleanSub != "" {
		zipHref += "?sub=" + url.QueryEscape(cleanSub)
	}

	page := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s — Shared via Clutter</title>
</head>
<body style="margin:0;min-height:100vh;background:#09090b;color:#f4f4f5;font-family:system-ui,-apple-system,sans-serif;display:flex;flex-direction:column;">
  <header style="display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px;padding:14px 20px;border-bottom:1px solid #27272a;background:#111114;">
    <div style="min-width:0;">
      <div style="font-size:14px;">%s</div>
      <div style="font-size:11px;color:#a1a1aa;margin-top:2px;">%d items · %s</div>
    </div>
    <a href="%s" style="flex-shrink:0;background:#4f46e5;color:#fff;text-decoration:none;padding:8px 14px;border-radius:8px;font-size:12px;font-weight:600;">Download as ZIP</a>
  </header>
  <main style="flex:1;padding:20px;max-width:960px;width:100%%;margin:0 auto;box-sizing:border-box;">
    <div style="background:#111114;border:1px solid #27272a;border-radius:12px;overflow:hidden;font-size:13px;">
      %s
    </div>
  </main>
</body>
</html>`, safeTitle, crumbs.String(), len(listRes.Files), html.EscapeString(expNote), zipHref, rows.String())

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(page))
}

func (s *Server) renderPublicFilePage(w http.ResponseWriter, sh share.Share, absPath, cleanRel string, info os.FileInfo) {
	entry := fsutil.BuildFileEntry(cleanRel, info)
	rawHref := "/s/" + html.EscapeString(sh.Token) + "/raw"
	dlHref := rawHref + "?download=1"
	safeName := html.EscapeString(entry.Name)
	sizeStr := formatHumanBytes(entry.Size)
	expNote := "No expiration"
	if sh.ExpiresAt != nil {
		expNote = "Expires " + time.UnixMilli(*sh.ExpiresAt).UTC().Format("2006-01-02 15:04 UTC")
	}

	var bodyHTML string
	switch entry.Category {
	case "image":
		bodyHTML = fmt.Sprintf(`<img src="%s" alt="%s" style="max-width:100%%;max-height:78vh;border-radius:12px;box-shadow:0 20px 50px rgba(0,0,0,.6);" />`, rawHref, safeName)
	case "video":
		bodyHTML = fmt.Sprintf(`<video src="%s" controls playsinline style="max-width:100%%;max-height:78vh;border-radius:12px;background:#000;"></video>`, rawHref)
	case "audio":
		bodyHTML = fmt.Sprintf(`<div style="width:100%%;max-width:480px;background:#18181b;border:1px solid #27272a;border-radius:16px;padding:28px;text-align:center;"><p style="font-size:15px;font-weight:600;margin:0 0 16px;">%s</p><audio src="%s" controls style="width:100%%;"></audio></div>`, safeName, rawHref)
	case "pdf":
		bodyHTML = fmt.Sprintf(`<iframe src="%s" title="%s" style="width:100%%;height:78vh;border:1px solid #27272a;border-radius:12px;background:#fff;"></iframe>`, rawHref, safeName)
	case "text", "markdown":
		txt, truncated, _, _ := media.ReadTextPreview(absPath, maxTextPreviewBytes)
		truncBadge := ""
		if truncated {
			truncBadge = `<div style="margin-bottom:8px;font-size:12px;color:#fbbf24;">Preview truncated at 1 MB — download for full file.</div>`
		}
		bodyHTML = fmt.Sprintf(`<div style="width:100%%;max-width:860px;max-height:78vh;overflow:auto;background:#18181b;border:1px solid #27272a;border-radius:12px;padding:20px;">%s<pre style="margin:0;white-space:pre-wrap;word-break:break-word;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12.5px;line-height:1.6;color:#e4e4e7;">%s</pre></div>`, truncBadge, html.EscapeString(txt))
	default:
		bodyHTML = fmt.Sprintf(`<div style="background:#18181b;border:1px solid #27272a;border-radius:16px;padding:32px;text-align:center;max-width:420px;width:100%%;"><p style="font-size:16px;font-weight:600;margin:0 0 8px;word-break:break-all;">%s</p><p style="color:#a1a1aa;font-size:13px;margin:0 0 20px;">%s · %s</p><a href="%s" style="display:inline-block;background:#4f46e5;color:#fff;text-decoration:none;padding:10px 18px;border-radius:10px;font-size:13px;font-weight:600;">Download file</a></div>`, safeName, sizeStr, html.EscapeString(entry.Mime), dlHref)
	}

	page := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s — Shared via Clutter</title>
</head>
<body style="margin:0;min-height:100vh;background:#09090b;color:#f4f4f5;font-family:system-ui,-apple-system,sans-serif;display:flex;flex-direction:column;">
  <header style="display:flex;align-items:center;justify-content:space-between;gap:12px;padding:12px 20px;border-bottom:1px solid #27272a;background:#111114;">
    <div style="min-width:0;">
      <div style="font-size:14px;font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;">%s</div>
      <div style="font-size:11px;color:#a1a1aa;">%s · %s</div>
    </div>
    <a href="%s" style="flex-shrink:0;background:#4f46e5;color:#fff;text-decoration:none;padding:8px 14px;border-radius:8px;font-size:12px;font-weight:600;">Download</a>
  </header>
  <main style="flex:1;display:flex;align-items:center;justify-content:center;padding:20px;">
    %s
  </main>
</body>
</html>`, safeName, safeName, sizeStr, html.EscapeString(expNote), dlHref, bodyHTML)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(page))
}

func renderSharePasswordPage(w http.ResponseWriter, sh share.Share, errMsg string) {
	errHTML := ""
	if errMsg != "" {
		errHTML = fmt.Sprintf(`<div style="margin-bottom:12px;padding:8px 12px;border-radius:8px;background:rgba(239,68,68,.15);border:1px solid rgba(239,68,68,.35);color:#fca5a5;font-size:12px;">%s</div>`, html.EscapeString(errMsg))
	}
	page := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Protected Share — Clutter</title>
</head>
<body style="margin:0;min-height:100vh;background:#09090b;color:#f4f4f5;font-family:system-ui,-apple-system,sans-serif;display:flex;align-items:center;justify-content:center;padding:20px;">
  <form method="POST" action="/s/%s/unlock" style="width:100%%;max-width:340px;background:#18181b;border:1px solid #27272a;border-radius:16px;padding:28px;">
    <h1 style="margin:0 0 6px;font-size:17px;">Password Protected Share</h1>
    <p style="margin:0 0 18px;font-size:12px;color:#a1a1aa;">Enter the password to access this shared item.</p>
    %s
    <input type="password" name="password" placeholder="Password" required autofocus style="width:100%%;box-sizing:border-box;padding:10px 12px;border-radius:8px;border:1px solid #3f3f46;background:#09090b;color:#f4f4f5;font-size:13px;margin-bottom:12px;" />
    <button type="submit" style="width:100%%;padding:10px 14px;border-radius:8px;border:none;background:#4f46e5;color:#fff;font-size:13px;font-weight:600;cursor:pointer;">Unlock</button>
  </form>
</body>
</html>`, html.EscapeString(sh.Token), errHTML)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(page))
}

func (s *Server) handlePublicShareRaw(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	sh, ok := s.shares.GetValid(token)
	if !ok {
		http.Error(w, "Share link not found or expired.", http.StatusNotFound)
		return
	}
	if !isShareUnlocked(r, sh) {
		http.Error(w, "Password required.", http.StatusUnauthorized)
		return
	}

	_, _, rootAbs, _, _, err := s.mounts.Resolve(sh.Path)
	if err != nil || rootAbs == "" {
		http.Error(w, "Shared item unavailable.", http.StatusNotFound)
		return
	}

	var targetAbs string
	if sh.IsDir {
		subFile := strings.TrimSpace(r.URL.Query().Get("file"))
		if subFile == "" {
			http.Error(w, "file parameter required for folder share", http.StatusBadRequest)
			return
		}
		abs, clean, err := fsutil.ResolveSafe(rootAbs, subFile)
		if err != nil || clean == "" {
			http.Error(w, "Invalid file path.", http.StatusForbidden)
			return
		}
		targetAbs = abs
	} else {
		targetAbs = rootAbs
	}

	info, err := os.Stat(targetAbs)
	if err != nil || info.IsDir() {
		http.Error(w, "Shared file not found.", http.StatusNotFound)
		return
	}

	cat, ext, mimeType := media.Classify(info.Name())
	if r.URL.Query().Get("download") != "1" {
		if cat == "image" && media.NeedsImagePreview(cat, ext) {
			if previewPath, err := s.thumbnailer.GetOrCreatePreview(r.Context(), targetAbs, info); err == nil {
				if pf, err := os.Open(previewPath); err == nil {
					defer pf.Close()
					if pInfo, err := pf.Stat(); err == nil {
						w.Header().Set("Content-Type", "image/jpeg")
						http.ServeContent(w, r, pInfo.Name(), pInfo.ModTime(), pf)
						return
					}
				}
			}
		}
		if cat == "video" && media.NeedsVideoTranscode(cat, ext) {
			_ = media.StreamTranscodedVideo(r.Context(), w, targetAbs)
			return
		}
	}

	f, err := os.Open(targetAbs)
	if err != nil {
		http.Error(w, "Failed to open shared file.", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", info.Name()))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", info.Name()))
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// handlePublicShareZip streams a shared folder directly as a ZIP archive without temp disk usage.
func (s *Server) handlePublicShareZip(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	sh, ok := s.shares.GetValid(token)
	if !ok || !sh.IsDir {
		http.Error(w, "Shared folder not found or expired.", http.StatusNotFound)
		return
	}
	if !isShareUnlocked(r, sh) {
		http.Error(w, "Password required.", http.StatusUnauthorized)
		return
	}

	_, _, shareRootAbs, _, _, err := s.mounts.Resolve(sh.Path)
	if err != nil || shareRootAbs == "" {
		http.Error(w, "Shared folder unavailable.", http.StatusNotFound)
		return
	}
	sub := strings.TrimSpace(r.URL.Query().Get("sub"))
	targetAbs, cleanSub, err := fsutil.ResolveSafe(shareRootAbs, sub)
	if err != nil {
		http.Error(w, "Invalid folder path.", http.StatusForbidden)
		return
	}
	st, err := os.Stat(targetAbs)
	if err != nil || !st.IsDir() {
		http.Error(w, "Folder not found.", http.StatusNotFound)
		return
	}

	zipName := path.Base(sh.Path)
	if cleanSub != "" {
		zipName = path.Base(cleanSub)
	}
	if zipName == "" || zipName == "." || zipName == "/" {
		zipName = "clutter-share"
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", zipName+".zip"))
	w.Header().Set("X-Content-Type-Options", "nosniff")

	zw := zip.NewWriter(w)
	defer zw.Close()

	_ = filepath.WalkDir(targetAbs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == targetAbs {
			return nil
		}
		name := d.Name()
		if name == fsutil.TrashDirName || (!s.cfg.ShowHidden && fsutil.IsHidden(name)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(targetAbs, p)
		if err != nil {
			return nil
		}
		// Never follow symlinks escaping targetAbs
		if _, _, err := fsutil.ResolveSafe(targetAbs, filepath.ToSlash(rel)); err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return nil
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		entryWriter, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		_, _ = io.Copy(entryWriter, f)
		_ = f.Close()
		return nil
	})
}

func formatHumanBytes(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	val := float64(b)
	for _, u := range units {
		val /= 1024
		if val < 1024 {
			return fmt.Sprintf("%.1f %s", val, u)
		}
	}
	return fmt.Sprintf("%.1f PB", val/1024)
}
