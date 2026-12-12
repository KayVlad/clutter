package api

import (
	"errors"
	"net/http"
	"strings"

	"viewer/internal/auth"
	"viewer/internal/fsutil"
	"viewer/internal/mounts"
)

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFromContext(r.Context())
		if !u.IsAdmin() {
			writeError(w, http.StatusForbidden, "admin permission required")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"users":   s.auth.Store().List(),
		"enabled": s.auth.Enabled(),
	})
}

func (s *Server) handleAdminAllDirs(w http.ResponseWriter, _ *http.Request) {
	// Spindown-safe: in multi-mount mode return only top-level mount IDs without waking drives.
	// Clients should prefer GET /api/admin/tree?path=... for lazy expansion.
	if s.mounts.IsMulti() {
		ms := s.mounts.List()
		dirs := make([]string, 0, len(ms))
		for _, m := range ms {
			dirs = append(dirs, m.ID)
		}
		writeJSON(w, http.StatusOK, map[string]any{"dirs": dirs})
		return
	}
	// Single-dir mode: admin permission tree returns real folders regardless of admin's own hidden folders
	dirs, err := fsutil.ListAllDirs(s.cfg.DataDir, s.cfg.ShowHidden, nil)
	if err != nil {
		handleFSError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dirs": dirs})
}

// handleAdminTree returns immediate children of path with NO permission filtering
// (so admins always see mounts/folders they hid from themselves) and ZERO disk I/O on unexpanded mounts.
func (s *Server) handleAdminTree(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Query().Get("path")
	mountRoot, subRel, _, cleanVirt, m, err := s.mounts.Resolve(rel)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if s.mounts.IsMulti() && cleanVirt == "" {
		ms := s.mounts.List()
		nodes := make([]fsutil.DirNode, 0, len(ms))
		for _, mt := range ms {
			nodes = append(nodes, fsutil.DirNode{
				Name:        mt.ID,
				Label:       mt.Name,
				Path:        mt.ID,
				HasChildren: true,
				IsMount:     true,
				ReadOnly:    mt.ReadOnly,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path":     "",
			"children": nodes,
		})
		return
	}

	nodes, err := fsutil.ListSubdirs(mountRoot, subRel, s.cfg.ShowHidden, nil)
	if err != nil {
		handleFSError(w, err)
		return
	}
	if m != nil {
		for i := range nodes {
			nodes[i].Path = prefixPath(m.ID, nodes[i].Path)
		}
	} else if cleanVirt == "" {
		for i := range nodes {
			if nodes[i].IsMount {
				nodes[i].Label = s.mounts.LabelFor(nodes[i].Path, nodes[i].Name)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":     cleanVirt,
		"children": nodes,
	})
}

func (s *Server) handleAdminRenameMount(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Label string `json:"label"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	label, err := s.mounts.RenameLabel(id, req.Label)
	if err != nil {
		if errors.Is(err, mounts.ErrMountNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          id,
		"label":       label,
		"mountLabels": s.mounts.LabelsSnapshot(),
	})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username       string   `json:"username"`
		Password       string   `json:"password"`
		Role           string   `json:"role"`
		CanEdit        bool     `json:"canEdit"`
		AllAccess      bool     `json:"allAccess"`
		AllowedFolders []string `json:"allowedFolders"`
		DeniedFolders  []string `json:"deniedFolders"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pub, err := s.auth.Store().Create(
		req.Username,
		req.Password,
		req.Role,
		req.CanEdit,
		req.AllAccess,
		req.AllowedFolders,
		req.DeniedFolders,
	)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrUserExists):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, auth.ErrInvalidUser):
			writeError(w, http.StatusBadRequest, "username must be 2-64 chars (no spaces/slashes) and password at least 4 chars")
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": pub})
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	targetUser := strings.TrimSpace(r.PathValue("username"))
	if targetUser == "" {
		writeError(w, http.StatusBadRequest, "username required")
		return
	}
	var req struct {
		Password       *string   `json:"password"`
		Role           *string   `json:"role"`
		CanEdit        *bool     `json:"canEdit"`
		AllAccess      *bool     `json:"allAccess"`
		AllowedFolders *[]string `json:"allowedFolders"`
		DeniedFolders  *[]string `json:"deniedFolders"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pub, err := s.auth.Store().Update(targetUser, auth.UpdateUserInput{
		Password:       req.Password,
		Role:           req.Role,
		CanEdit:        req.CanEdit,
		AllAccess:      req.AllAccess,
		AllowedFolders: req.AllowedFolders,
		DeniedFolders:  req.DeniedFolders,
	})
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrUserNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, auth.ErrLastAdmin), errors.Is(err, auth.ErrInvalidUser):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": pub})
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	targetUser := strings.TrimSpace(r.PathValue("username"))
	if targetUser == "" {
		writeError(w, http.StatusBadRequest, "username required")
		return
	}
	current := auth.UserFromContext(r.Context())
	if current != nil && strings.EqualFold(current.Username, targetUser) {
		writeError(w, http.StatusBadRequest, "cannot delete your own active account")
		return
	}
	if err := s.auth.Store().Delete(targetUser); err != nil {
		switch {
		case errors.Is(err, auth.ErrUserNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, auth.ErrLastAdmin):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": targetUser})
}
