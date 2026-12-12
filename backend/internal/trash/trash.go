package trash

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"viewer/internal/fsutil"
	"viewer/internal/media"
)

const metaFileName = "meta.json"

var (
	ErrInvalidID = errors.New("invalid trash item id")
	ErrNotFound  = errors.New("trash item not found")
)

type Item struct {
	ID           string `json:"id"`
	OriginalPath string `json:"originalPath"`
	OriginalDir  string `json:"originalDir"`
	Name         string `json:"name"`
	IsDir        bool   `json:"isDir"`
	Size         int64  `json:"size"`
	Category     string `json:"category"`
	Ext          string `json:"ext"`
	HasThumb     bool   `json:"hasThumb"`
	DeletedAt    int64  `json:"deletedAt"`           // unix ms
	ExpiresAt    *int64 `json:"expiresAt,omitempty"` // unix ms when retentionDays > 0
}

type storedMeta struct {
	ID           string `json:"id"`
	OriginalPath string `json:"originalPath"`
	Name         string `json:"name"`
	IsDir        bool   `json:"isDir,omitempty"`
	Size         int64  `json:"size"`
	Category     string `json:"category"`
	Ext          string `json:"ext"`
	DeletedAt    int64  `json:"deletedAt"`
}

type RestoredItem struct {
	ID           string            `json:"id"`
	IsDir        bool              `json:"isDir"`
	RestoredPath string            `json:"restoredPath"`
	Entry        *fsutil.FileEntry `json:"entry,omitempty"`
}

type ItemError struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type PathResolver func(rel string) (absPath, cleanRel string, err error)

type Manager struct {
	dataDir       string
	trashDir      string
	retentionDays int
	resolve       PathResolver
}

func NewManager(dataDir, trashDir string, retentionDays int) *Manager {
	if strings.TrimSpace(trashDir) == "" {
		trashDir = filepath.Join(dataDir, fsutil.TrashDirName)
	}
	return &Manager{
		dataDir:       dataDir,
		trashDir:      trashDir,
		retentionDays: retentionDays,
		resolve: func(rel string) (string, string, error) {
			return fsutil.ResolveSafe(dataDir, rel)
		},
	}
}

func (m *Manager) SetResolver(fn PathResolver) {
	if fn != nil {
		m.resolve = fn
	}
}

func (m *Manager) TrashDir() string {
	return m.trashDir
}

func (m *Manager) RetentionDays() int {
	return m.retentionDays
}

func (m *Manager) EnsureDir() error {
	return os.MkdirAll(m.trashDir, 0o755)
}

func (m *Manager) MoveToTrash(srcAbs, origRel string) (Item, error) {
	if err := m.EnsureDir(); err != nil {
		return Item{}, fmt.Errorf("could not create trash dir: %w", err)
	}
	info, err := os.Stat(srcAbs)
	if err != nil {
		return Item{}, err
	}

	isDir := info.IsDir()
	size := info.Size()
	if isDir {
		size = dirTotalSize(srcAbs)
	}

	now := time.Now().UTC()
	id := fmt.Sprintf("%s_%s", now.Format("20060102-150405"), randomHex(4))
	itemDir := filepath.Join(m.trashDir, id)
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		return Item{}, err
	}

	baseName := filepath.Base(srcAbs)
	payloadPath := filepath.Join(itemDir, baseName)
	if err := MovePath(srcAbs, payloadPath); err != nil {
		_ = os.RemoveAll(itemDir)
		return Item{}, err
	}

	cat, ext := "folder", ""
	if !isDir {
		cat, ext, _ = media.Classify(baseName)
	}
	meta := storedMeta{
		ID:           id,
		OriginalPath: origRel,
		Name:         baseName,
		IsDir:        isDir,
		Size:         size,
		Category:     cat,
		Ext:          ext,
		DeletedAt:    now.UnixMilli(),
	}
	if err := writeMeta(filepath.Join(itemDir, metaFileName), meta); err != nil {
		// Best-effort rollback if metadata cannot be written
		_ = MovePath(payloadPath, srcAbs)
		_ = os.RemoveAll(itemDir)
		return Item{}, err
	}

	return m.buildItem(meta), nil
}

func (m *Manager) List() ([]Item, int64, error) {
	entries, err := os.ReadDir(m.trashDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Item{}, 0, nil
		}
		return nil, 0, err
	}

	items := make([]Item, 0, len(entries))
	var totalSize int64

	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		item, _, err := m.readEntry(name, e.IsDir())
		if err != nil {
			continue
		}
		items = append(items, item)
		totalSize += item.Size
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].DeletedAt == items[j].DeletedAt {
			return items[i].ID > items[j].ID
		}
		return items[i].DeletedAt > items[j].DeletedAt
	})

	return items, totalSize, nil
}

func (m *Manager) ResolvePayload(id string) (string, Item, os.FileInfo, error) {
	if err := validateID(id); err != nil {
		return "", Item{}, nil, err
	}
	p := filepath.Join(m.trashDir, id)
	st, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", Item{}, nil, ErrNotFound
		}
		return "", Item{}, nil, err
	}
	item, payloadPath, err := m.readEntry(id, st.IsDir())
	if err != nil {
		return "", Item{}, nil, err
	}
	pInfo, err := os.Stat(payloadPath)
	if err != nil {
		return "", Item{}, nil, err
	}
	return payloadPath, item, pInfo, nil
}

func (m *Manager) Restore(ids []string) ([]RestoredItem, []ItemError) {
	restored := make([]RestoredItem, 0, len(ids))
	errs := make([]ItemError, 0)

	for _, id := range ids {
		if err := validateID(id); err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}
		entryPath := filepath.Join(m.trashDir, id)
		st, err := os.Stat(entryPath)
		if err != nil {
			errs = append(errs, ItemError{ID: id, Error: "item not found"})
			continue
		}
		item, payloadPath, err := m.readEntry(id, st.IsDir())
		if err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}

		dstRel, dstAbs, err := m.pickRestoreTarget(item.OriginalPath)
		if err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}

		if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}

		if err := MovePath(payloadPath, dstAbs); err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}

		// Clean up the trash item directory (or leftover metadata)
		if st.IsDir() {
			_ = os.RemoveAll(entryPath)
		}

		newInfo, err := os.Stat(dstAbs)
		if err != nil {
			errs = append(errs, ItemError{ID: id, Error: "restored but failed to stat"})
			continue
		}

		var entryPtr *fsutil.FileEntry
		if !newInfo.IsDir() {
			fe := fsutil.BuildFileEntry(dstRel, newInfo)
			entryPtr = &fe
		}

		restored = append(restored, RestoredItem{
			ID:           id,
			IsDir:        newInfo.IsDir(),
			RestoredPath: dstRel,
			Entry:        entryPtr,
		})
	}

	return restored, errs
}

func (m *Manager) Purge(ids []string) ([]string, []ItemError) {
	purged := make([]string, 0, len(ids))
	errs := make([]ItemError, 0)

	for _, id := range ids {
		if err := validateID(id); err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}
		entryPath := filepath.Join(m.trashDir, id)
		if _, err := os.Stat(entryPath); err != nil {
			errs = append(errs, ItemError{ID: id, Error: "item not found"})
			continue
		}
		if err := os.RemoveAll(entryPath); err != nil {
			errs = append(errs, ItemError{ID: id, Error: err.Error()})
			continue
		}
		purged = append(purged, id)
	}

	return purged, errs
}

func (m *Manager) Empty() (int, error) {
	entries, err := os.ReadDir(m.trashDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	count := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if err := os.RemoveAll(filepath.Join(m.trashDir, e.Name())); err == nil {
			count++
		}
	}
	return count, nil
}

// PurgeExpired permanently deletes trashed items older than retentionDays.
func (m *Manager) PurgeExpired(now time.Time) (int, error) {
	if m.retentionDays <= 0 {
		return 0, nil
	}
	cutoffMs := now.Add(-time.Duration(m.retentionDays) * 24 * time.Hour).UnixMilli()
	items, _, err := m.List()
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, it := range items {
		if it.DeletedAt <= cutoffMs {
			if err := os.RemoveAll(filepath.Join(m.trashDir, it.ID)); err == nil {
				purged++
			}
		}
	}
	return purged, nil
}

// StartAutoPurge runs an initial expiry sweep and repeats hourly until ctx is cancelled.
func (m *Manager) StartAutoPurge(ctx context.Context) {
	if m.retentionDays <= 0 {
		return
	}
	runSweep := func() {
		count, err := m.PurgeExpired(time.Now())
		if err != nil {
			log.Printf("trash auto-purge error: %v", err)
		} else if count > 0 {
			log.Printf("trash auto-purge removed %d expired item(s) (retention=%dd)", count, m.retentionDays)
		}
	}

	runSweep()

	ticker := time.NewTicker(1 * time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runSweep()
			}
		}
	}()
}

func (m *Manager) pickRestoreTarget(origRel string) (string, string, error) {
	abs, cleanRel, err := m.resolve(origRel)
	if err != nil || cleanRel == "" {
		return "", "", errors.New("invalid original restore path")
	}
	if _, err := os.Stat(abs); errors.Is(err, os.ErrNotExist) {
		return cleanRel, abs, nil
	}

	dir := path.Dir(cleanRel)
	base := path.Base(cleanRel)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)

	for i := 1; i <= 9999; i++ {
		suffix := " (restored)"
		if i > 1 {
			suffix = fmt.Sprintf(" (restored %d)", i)
		}
		candidateName := stem + suffix + ext
		candidateRel := candidateName
		if dir != "." && dir != "" {
			candidateRel = dir + "/" + candidateName
		}
		candAbs, candClean, err := m.resolve(candidateRel)
		if err != nil {
			return "", "", err
		}
		if _, err := os.Stat(candAbs); errors.Is(err, os.ErrNotExist) {
			return candClean, candAbs, nil
		}
	}
	return "", "", errors.New("could not find available filename for restore")
}

func (m *Manager) readEntry(id string, isDir bool) (Item, string, error) {
	entryPath := filepath.Join(m.trashDir, id)

	if isDir {
		metaBytes, err := os.ReadFile(filepath.Join(entryPath, metaFileName))
		if err != nil {
			return Item{}, "", err
		}
		var meta storedMeta
		if err := json.Unmarshal(metaBytes, &meta); err != nil {
			return Item{}, "", err
		}
		payloadPath := filepath.Join(entryPath, meta.Name)
		if _, err := os.Stat(payloadPath); err != nil {
			return Item{}, "", err
		}
		meta.ID = id
		return m.buildItem(meta), payloadPath, nil
	}

	// Backward compatibility for flat files trashed before metadata folders existed
	info, err := os.Stat(entryPath)
	if err != nil {
		return Item{}, "", err
	}
	origRel := parseLegacyRel(id)
	baseName := path.Base(origRel)
	cat, ext, _ := media.Classify(baseName)
	meta := storedMeta{
		ID:           id,
		OriginalPath: origRel,
		Name:         baseName,
		Size:         info.Size(),
		Category:     cat,
		Ext:          ext,
		DeletedAt:    info.ModTime().UnixMilli(),
	}
	return m.buildItem(meta), entryPath, nil
}

func (m *Manager) buildItem(meta storedMeta) Item {
	origDir := path.Dir(meta.OriginalPath)
	if origDir == "." {
		origDir = ""
	}
	var expiresAt *int64
	if m.retentionDays > 0 {
		exp := meta.DeletedAt + int64(m.retentionDays)*int64(24*time.Hour/time.Millisecond)
		expiresAt = &exp
	}
	return Item{
		ID:           meta.ID,
		OriginalPath: meta.OriginalPath,
		OriginalDir:  origDir,
		Name:         meta.Name,
		IsDir:        meta.IsDir,
		Size:         meta.Size,
		Category:     meta.Category,
		Ext:          meta.Ext,
		HasThumb:     !meta.IsDir && media.SupportsThumb(meta.Category, meta.Ext),
		DeletedAt:    meta.DeletedAt,
		ExpiresAt:    expiresAt,
	}
}

func parseLegacyRel(name string) string {
	// Legacy format: YYYYMMDD-HHMMSS_path__to__file.ext
	if idx := strings.IndexByte(name, '_'); idx == 15 && idx+1 < len(name) {
		rest := name[idx+1:]
		return strings.ReplaceAll(rest, "__", "/")
	}
	return name
}

func validateID(id string) error {
	if id == "" || id == "." || id == ".." || strings.HasPrefix(id, ".") {
		return ErrInvalidID
	}
	if strings.ContainsAny(id, "/\\\x00") {
		return ErrInvalidID
	}
	return nil
}

func writeMeta(p string, meta storedMeta) error {
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// MovePath renames a file or directory from src to dst, falling back to recursive
// copy + remove across mount points (EXDEV).
func MovePath(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return MoveFile(src, dst)
	}
	if err := copyDirRecursive(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyDirRecursive(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, srcInfo.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		sPath := filepath.Join(src, e.Name())
		dPath := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := copyDirRecursive(sPath, dPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFileOnly(sPath, dPath); err != nil {
			return err
		}
	}
	return nil
}

func copyFileOnly(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func dirTotalSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// MoveFile renames src to dst, falling back to copy + remove across mount points (EXDEV).
func MoveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFileOnly(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}
