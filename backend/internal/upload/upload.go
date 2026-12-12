package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"viewer/internal/fsutil"
	"viewer/internal/trash"
)

const (
	DefaultChunkSize = 4 * 1024 * 1024 // 4 MiB
	metaFileName     = "meta.json"
	partFileName     = "data.part"
)

var (
	ErrNotFound       = errors.New("upload session not found")
	ErrForbidden      = errors.New("upload session belongs to another user")
	ErrOffsetMismatch = errors.New("upload offset mismatch")
	ErrSizeExceeded   = errors.New("upload exceeds declared total size")
	ErrIncomplete     = errors.New("upload is not complete yet")
)

type Session struct {
	ID           string `json:"uploadId"`
	Owner        string `json:"owner"`
	TargetDir    string `json:"targetDir"`
	Filename     string `json:"filename"`
	TotalSize    int64  `json:"totalSize"`
	LastModified int64  `json:"lastModified"`
	Offset       int64  `json:"offset"`
	ChunkSize    int64  `json:"chunkSize"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

type Manager struct {
	baseDir string
	mu      sync.Mutex
	locks   map[string]*sync.Mutex
}

func NewManager(baseDir string) *Manager {
	_ = os.MkdirAll(baseDir, 0o755)
	return &Manager{
		baseDir: baseDir,
		locks:   make(map[string]*sync.Mutex),
	}
}

func (m *Manager) lockFor(id string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.locks[id]; ok {
		return l
	}
	l := &sync.Mutex{}
	m.locks[id] = l
	return l
}

func (m *Manager) StartCleanup(ctx context.Context, maxAge time.Duration) {
	if maxAge <= 0 {
		maxAge = 24 * time.Hour
	}
	m.PruneStale(maxAge)
	ticker := time.NewTicker(6 * time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.PruneStale(maxAge)
			}
		}
	}()
}

func (m *Manager) PruneStale(maxAge time.Duration) int {
	entries, err := os.ReadDir(m.baseDir)
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(m.baseDir, e.Name())
		info, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if os.RemoveAll(dir) == nil {
				removed++
			}
		}
	}
	return removed
}

func (m *Manager) Init(owner, targetDir, filename string, totalSize, lastModified int64) (Session, bool, error) {
	if totalSize < 0 {
		return Session{}, false, errors.New("invalid total size")
	}
	if err := fsutil.ValidateSingleName(filename); err != nil {
		return Session{}, false, errors.New("invalid filename")
	}

	// Deterministic ID per (owner, targetDir, filename, totalSize, lastModified) enables automatic resume
	fp := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d|%d", owner, targetDir, filename, totalSize, lastModified)))
	id := hex.EncodeToString(fp[:12])

	l := m.lockFor(id)
	l.Lock()
	defer l.Unlock()

	sessDir := filepath.Join(m.baseDir, id)
	metaPath := filepath.Join(sessDir, metaFileName)
	partPath := filepath.Join(sessDir, partFileName)

	// Check if an existing matching session can be resumed
	if existing, err := readMeta(metaPath); err == nil && existing.Owner == owner && existing.TotalSize == totalSize {
		var curOffset int64
		if st, err := os.Stat(partPath); err == nil {
			curOffset = st.Size()
		}
		if curOffset <= totalSize {
			existing.Offset = curOffset
			existing.ChunkSize = DefaultChunkSize
			existing.UpdatedAt = time.Now().UnixMilli()
			_ = writeMeta(metaPath, existing)
			return existing, curOffset > 0, nil
		}
	}

	_ = os.RemoveAll(sessDir)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		return Session{}, false, err
	}
	if f, err := os.Create(partPath); err != nil {
		_ = os.RemoveAll(sessDir)
		return Session{}, false, err
	} else {
		_ = f.Close()
	}

	now := time.Now().UnixMilli()
	sess := Session{
		ID:           id,
		Owner:        owner,
		TargetDir:    targetDir,
		Filename:     filename,
		TotalSize:    totalSize,
		LastModified: lastModified,
		Offset:       0,
		ChunkSize:    DefaultChunkSize,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := writeMeta(metaPath, sess); err != nil {
		_ = os.RemoveAll(sessDir)
		return Session{}, false, err
	}
	return sess, false, nil
}

func (m *Manager) AppendChunk(id, owner string, expectedOffset int64, body io.Reader) (Session, error) {
	if !isValidSessionID(id) {
		return Session{}, ErrNotFound
	}
	l := m.lockFor(id)
	l.Lock()
	defer l.Unlock()

	sessDir := filepath.Join(m.baseDir, id)
	metaPath := filepath.Join(sessDir, metaFileName)
	partPath := filepath.Join(sessDir, partFileName)

	sess, err := readMeta(metaPath)
	if err != nil {
		return Session{}, ErrNotFound
	}
	if sess.Owner != owner {
		return Session{}, ErrForbidden
	}

	st, err := os.Stat(partPath)
	if err != nil {
		return Session{}, ErrNotFound
	}
	curOffset := st.Size()
	sess.Offset = curOffset
	if expectedOffset != curOffset {
		return sess, ErrOffsetMismatch
	}

	remaining := sess.TotalSize - curOffset
	if remaining < 0 {
		return sess, ErrSizeExceeded
	}

	f, err := os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return sess, err
	}
	written, copyErr := io.Copy(f, io.LimitReader(body, remaining+1))
	closeErr := f.Close()
	if copyErr != nil {
		return sess, copyErr
	}
	if closeErr != nil {
		return sess, closeErr
	}
	if curOffset+written > sess.TotalSize {
		_ = os.Truncate(partPath, curOffset)
		return sess, ErrSizeExceeded
	}

	sess.Offset = curOffset + written
	sess.UpdatedAt = time.Now().UnixMilli()
	_ = writeMeta(metaPath, sess)
	return sess, nil
}

type PathResolver func(rel string) (absPath, cleanRel string, err error)

func (m *Manager) Complete(id, owner, dataDir string) (fsutil.FileEntry, error) {
	return m.CompleteWithResolver(id, owner, func(rel string) (string, string, error) {
		return fsutil.ResolveSafe(dataDir, rel)
	})
}

func (m *Manager) CompleteWithResolver(id, owner string, resolve PathResolver) (fsutil.FileEntry, error) {
	if !isValidSessionID(id) {
		return fsutil.FileEntry{}, ErrNotFound
	}
	l := m.lockFor(id)
	l.Lock()
	defer l.Unlock()

	sessDir := filepath.Join(m.baseDir, id)
	metaPath := filepath.Join(sessDir, metaFileName)
	partPath := filepath.Join(sessDir, partFileName)

	sess, err := readMeta(metaPath)
	if err != nil {
		return fsutil.FileEntry{}, ErrNotFound
	}
	if sess.Owner != owner {
		return fsutil.FileEntry{}, ErrForbidden
	}
	st, err := os.Stat(partPath)
	if err != nil {
		return fsutil.FileEntry{}, ErrNotFound
	}
	if st.Size() != sess.TotalSize {
		return fsutil.FileEntry{}, ErrIncomplete
	}

	dstAbs, dstRel, err := pickUniqueTarget(resolve, sess.TargetDir, sess.Filename)
	if err != nil {
		return fsutil.FileEntry{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		return fsutil.FileEntry{}, err
	}
	if err := trash.MoveFile(partPath, dstAbs); err != nil {
		return fsutil.FileEntry{}, err
	}
	_ = os.RemoveAll(sessDir)

	info, err := os.Stat(dstAbs)
	if err != nil {
		return fsutil.FileEntry{}, err
	}
	return fsutil.BuildFileEntry(dstRel, info), nil
}

func (m *Manager) Cancel(id, owner string) error {
	if !isValidSessionID(id) {
		return ErrNotFound
	}
	l := m.lockFor(id)
	l.Lock()
	defer l.Unlock()

	sessDir := filepath.Join(m.baseDir, id)
	sess, err := readMeta(filepath.Join(sessDir, metaFileName))
	if err != nil {
		return ErrNotFound
	}
	if sess.Owner != owner {
		return ErrForbidden
	}
	return os.RemoveAll(sessDir)
}

func pickUniqueTarget(resolve PathResolver, dirRel, filename string) (string, string, error) {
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
		abs, cleanRel, err := resolve(candRel)
		if err != nil {
			return "", "", err
		}
		if _, err := os.Stat(abs); errors.Is(err, os.ErrNotExist) {
			return abs, cleanRel, nil
		}
	}
	return "", "", errors.New("could not find available destination filename")
}

func isValidSessionID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func readMeta(p string) (Session, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return Session{}, err
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return Session{}, err
	}
	return s, nil
}

func writeMeta(p string, s Session) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}
