package api

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"viewer/internal/auth"
	"viewer/internal/mounts"
	"viewer/internal/upload"
)

func uploadOwner(r *http.Request) string {
	if u := auth.UserFromContext(r.Context()); u != nil && u.Username != "" {
		return u.Username
	}
	return "guest"
}

func (s *Server) handleUploadInit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetDir    string `json:"targetDir"`
		Filename     string `json:"filename"`
		TotalSize    int64  `json:"totalSize"`
		LastModified int64  `json:"lastModified"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, targetDirAbs, targetDirRel, m, err := s.mounts.Resolve(req.TargetDir)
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

	sess, resumed, err := s.uploads.Init(uploadOwner(r), targetDirRel, strings.TrimSpace(req.Filename), req.TotalSize, req.LastModified)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"uploadId":  sess.ID,
		"offset":    sess.Offset,
		"chunkSize": sess.ChunkSize,
		"totalSize": sess.TotalSize,
		"resumed":   resumed,
	})
}

func (s *Server) handleUploadChunk(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	offsetStr := strings.TrimSpace(r.Header.Get("Upload-Offset"))
	offset, err := strconv.ParseInt(offsetStr, 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "missing or invalid Upload-Offset header")
		return
	}

	sess, err := s.uploads.AppendChunk(id, uploadOwner(r), offset, r.Body)
	if err != nil {
		switch {
		case errors.Is(err, upload.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, upload.ErrForbidden):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, upload.ErrOffsetMismatch):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":  err.Error(),
				"offset": sess.Offset,
			})
		case errors.Is(err, upload.ErrSizeExceeded):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"uploadId":  sess.ID,
		"offset":    sess.Offset,
		"totalSize": sess.TotalSize,
	})
}

func (s *Server) handleUploadComplete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	entry, err := s.uploads.CompleteWithResolver(id, uploadOwner(r), func(rel string) (string, string, error) {
		_, _, abs, clean, m, err := s.mounts.Resolve(rel)
		if err != nil {
			return "", "", err
		}
		if abs == "" {
			return "", "", mounts.ErrVirtualRoot
		}
		if m != nil && m.ReadOnly {
			return "", "", errors.New("this mount is read-only")
		}
		return abs, clean, nil
	})
	if err != nil {
		switch {
		case errors.Is(err, upload.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, upload.ErrForbidden):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, upload.ErrIncomplete):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) handleUploadCancel(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.uploads.Cancel(id, uploadOwner(r)); err != nil {
		if errors.Is(err, upload.ErrForbidden) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": id})
}
