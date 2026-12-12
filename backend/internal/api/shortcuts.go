package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"viewer/internal/auth"
)

type Shortcut struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

type shortcutsFile struct {
	ByUser map[string][]Shortcut `json:"byUser"`
}

type shortcutStore struct {
	filePath string
	mu       sync.RWMutex
	byUser   map[string][]Shortcut
}

func newShortcutStore(filePath string) *shortcutStore {
	st := &shortcutStore{
		filePath: filePath,
		byUser:   make(map[string][]Shortcut),
	}
	if filePath != "" {
		if b, err := os.ReadFile(filePath); err == nil && len(b) > 0 {
			var sf shortcutsFile
			if json.Unmarshal(b, &sf) == nil && sf.ByUser != nil {
				st.byUser = sf.ByUser
			}
		}
	}
	return st
}

func (s *shortcutStore) list(userKey string) []Shortcut {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.byUser[userKey]
	out := make([]Shortcut, len(src))
	copy(out, src)
	return out
}

func (s *shortcutStore) upsert(userKey, cleanPath, label string) ([]Shortcut, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.byUser[userKey]
	found := false
	for i := range list {
		if list[i].Path == cleanPath {
			list[i].Label = label
			found = true
			break
		}
	}
	if !found {
		list = append(list, Shortcut{Path: cleanPath, Label: label})
	}
	s.byUser[userKey] = list
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := make([]Shortcut, len(list))
	copy(out, list)
	return out, nil
}

func (s *shortcutStore) remove(userKey, cleanPath string) ([]Shortcut, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.byUser[userKey]
	next := make([]Shortcut, 0, len(list))
	for _, sc := range list {
		if sc.Path != cleanPath {
			next = append(next, sc)
		}
	}
	s.byUser[userKey] = next
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	out := make([]Shortcut, len(next))
	copy(out, next)
	return out, nil
}

func (s *shortcutStore) saveLocked() error {
	if s.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(shortcutsFile{ByUser: s.byUser}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func (s *Server) handleListShortcuts(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	raw := s.shortcuts.list(uploadOwner(r))
	visible := make([]Shortcut, 0, len(raw))
	for _, sc := range raw {
		if sc.Path == "" || u.IsDirVisible(sc.Path) {
			visible = append(visible, sc)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"shortcuts": visible})
}

func (s *Server) handleUpsertShortcut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path  string `json:"path"`
		Label string `json:"label"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, absPath, cleanRel, _, err := s.mounts.Resolve(req.Path)
	if err != nil || cleanRel == "" || absPath == "" {
		writeError(w, http.StatusBadRequest, "invalid folder path for shortcut")
		return
	}
	u := auth.UserFromContext(r.Context())
	if !u.IsDirVisible(cleanRel) {
		writeError(w, http.StatusForbidden, "no permission for this folder")
		return
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		if !strings.ContainsRune(cleanRel, '/') {
			label = s.mounts.LabelFor(cleanRel, cleanRel)
		} else {
			label = path.Base(cleanRel)
		}
	}
	if len(label) > 64 {
		label = label[:64]
	}

	list, err := s.shortcuts.upsert(uploadOwner(r), cleanRel, label)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shortcuts": list})
}

func (s *Server) handleDeleteShortcut(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		writeError(w, http.StatusBadRequest, "path required")
		return
	}
	_, _, _, cleanRel, _, err := s.mounts.Resolve(rawPath)
	if err != nil {
		cleanRel = strings.Trim(strings.ReplaceAll(rawPath, "\\", "/"), "/")
	}
	list, err := s.shortcuts.remove(uploadOwner(r), cleanRel)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shortcuts": list})
}
