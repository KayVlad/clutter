package mounts

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"viewer/internal/fsutil"
)

var (
	ErrMountNotFound = errors.New("mount not found")
	ErrVirtualRoot   = errors.New("operation not allowed on virtual root")
)

type Mount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Root     string `json:"-"`
	ReadOnly bool   `json:"readOnly"`
}

type labelsFile struct {
	Labels map[string]string `json:"labels"`
}

type CachedDir struct {
	Name        string `json:"name"`
	HasChildren bool   `json:"hasChildren"`
}

type treeCacheFile struct {
	TopDirs map[string][]CachedDir `json:"topDirs"`
}

// Registry manages either a single DATA_DIR or multiple explicitly configured MOUNTS,
// plus persistent custom display labels (e.g. "SSD1", "HDD Pool", "HDD1") and cached
// top-level folder names per mount without touching mount filesystems until opened.
type Registry struct {
	multi         bool
	dataDir       string
	mounts        []Mount
	byID          map[string]int
	labelsPath    string
	treeCachePath string

	mu           sync.RWMutex
	labels       map[string]string
	topDirsCache map[string][]CachedDir
}

// NewRegistry parses MOUNTS (if set) or falls back to single DATA_DIR mode.
// MOUNTS syntax (comma-separated):
//   - "ssd1:/mnt/ssd1:SSD1,hdd-pool:/mnt/hdd-pool:HDD Pool,hdd1:/mnt/hdd1:HDD1"
//   - "ssd1:/mnt/ssd1,hdd1:/mnt/hdd1"
//   - "/mnt/ssd1,/mnt/hdd-pool"
// Append ":ro" to force read-only (Linux /proc/self/mountinfo :ro is also detected with zero disk I/O).
func NewRegistry(dataDir, mountsEnv, labelsPath string) (*Registry, error) {
	treeCachePath := ""
	if labelsPath != "" {
		treeCachePath = filepath.Join(filepath.Dir(labelsPath), "mount-tree-cache.json")
	}
	r := &Registry{
		dataDir:       dataDir,
		byID:          make(map[string]int),
		labelsPath:    labelsPath,
		treeCachePath: treeCachePath,
		labels:        make(map[string]string),
		topDirsCache:  make(map[string][]CachedDir),
	}

	if labelsPath != "" {
		if b, err := os.ReadFile(labelsPath); err == nil && len(b) > 0 {
			var lf labelsFile
			if json.Unmarshal(b, &lf) == nil && lf.Labels != nil {
				r.labels = lf.Labels
			}
		}
	}
	if treeCachePath != "" {
		if b, err := os.ReadFile(treeCachePath); err == nil && len(b) > 0 {
			var tf treeCacheFile
			if json.Unmarshal(b, &tf) == nil && tf.TopDirs != nil {
				r.topDirsCache = tf.TopDirs
			}
		}
	}

	raw := strings.TrimSpace(mountsEnv)
	if raw == "" {
		return r, nil
	}

	r.multi = true
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		m, err := parseMountSpec(entry)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(m.ID)
		if _, dup := r.byID[key]; dup {
			continue
		}
		// Check /proc/self/mountinfo only (pure kernel memory, zero disk spinup!)
		if !m.ReadOnly && fsutil.IsReadOnlyMountFromProc(m.Root) {
			m.ReadOnly = true
		}
		r.byID[key] = len(r.mounts)
		r.mounts = append(r.mounts, m)
	}

	if len(r.mounts) == 0 {
		r.multi = false
	}
	return r, nil
}

func parseMountSpec(spec string) (Mount, error) {
	parts := strings.Split(spec, ":")
	forceRO := false
	if len(parts) >= 2 && strings.EqualFold(strings.TrimSpace(parts[len(parts)-1]), "ro") {
		forceRO = true
		parts = parts[:len(parts)-1]
	}

	var id, rootPath, displayName string
	switch len(parts) {
	case 1:
		// "/mnt/ssd1"
		rootPath = strings.TrimSpace(parts[0])
		base := filepath.Base(filepath.Clean(rootPath))
		id = sanitizeMountID(base)
		displayName = base
	case 2:
		// "ssd1:/mnt/ssd1"
		id = sanitizeMountID(parts[0])
		rootPath = strings.TrimSpace(parts[1])
		displayName = strings.TrimSpace(parts[0])
	default:
		// "hdd-pool:/mnt/hdd-pool:HDD Pool"
		id = sanitizeMountID(parts[0])
		rootPath = strings.TrimSpace(parts[1])
		displayName = strings.TrimSpace(strings.Join(parts[2:], ":"))
	}

	if id == "" || rootPath == "" {
		return Mount{}, errors.New("invalid mount spec: " + spec)
	}
	if displayName == "" {
		displayName = id
	}
	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		return Mount{}, err
	}
	return Mount{
		ID:       id,
		Name:     displayName,
		Root:     filepath.Clean(absRoot),
		ReadOnly: forceRO,
	}, nil
}

func sanitizeMountID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, "\\", "-")
	if s == "" || s == "." || s == ".." || s == fsutil.TrashDirName {
		return ""
	}
	return s
}

func (r *Registry) IsMulti() bool {
	return r.multi
}

func (r *Registry) DataDir() string {
	return r.dataDir
}

func (r *Registry) List() []Mount {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Mount, len(r.mounts))
	for i, m := range r.mounts {
		if custom, ok := r.labels[m.ID]; ok && custom != "" {
			m.Name = custom
		}
		out[i] = m
	}
	return out
}

func (r *Registry) Get(id string) (Mount, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx, ok := r.byID[strings.ToLower(strings.TrimSpace(id))]
	if !ok {
		return Mount{}, false
	}
	m := r.mounts[idx]
	if custom, ok := r.labels[m.ID]; ok && custom != "" {
		m.Name = custom
	}
	return m, true
}

func (r *Registry) LabelFor(id, fallback string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if custom, ok := r.labels[id]; ok && custom != "" {
		return custom
	}
	if idx, ok := r.byID[strings.ToLower(id)]; ok {
		return r.mounts[idx].Name
	}
	return fallback
}

func (r *Registry) LabelsSnapshot() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.labels)+len(r.mounts))
	for _, m := range r.mounts {
		out[m.ID] = m.Name
	}
	for k, v := range r.labels {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func (r *Registry) RenameLabel(id, newLabel string) (string, error) {
	id = strings.TrimSpace(id)
	newLabel = strings.TrimSpace(newLabel)
	if id == "" || newLabel == "" || len(newLabel) > 64 {
		return "", errors.New("mount label must be 1-64 characters")
	}
	if r.multi {
		if _, ok := r.Get(id); !ok {
			return "", ErrMountNotFound
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.labels[id] = newLabel
	if err := r.saveLabelsLocked(); err != nil {
		return "", err
	}
	return newLabel, nil
}

func (r *Registry) saveLabelsLocked() error {
	if r.labelsPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.labelsPath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(labelsFile{Labels: r.labels}, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.labelsPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.labelsPath)
}

// GetCachedTopDirs returns the last-known top-level subfolders of mountID purely from memory/config.
func (r *Registry) GetCachedTopDirs(mountID string) ([]CachedDir, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list, ok := r.topDirsCache[mountID]
	if !ok {
		return nil, false
	}
	out := make([]CachedDir, len(list))
	copy(out, list)
	return out, true
}

// UpdateTopDirs persists the top-level subfolder names for a mount whenever it is actually read/modified.
func (r *Registry) UpdateTopDirs(mountID string, dirs []CachedDir) {
	if mountID == "" {
		return
	}
	cp := make([]CachedDir, len(dirs))
	copy(cp, dirs)

	r.mu.Lock()
	defer r.mu.Unlock()

	// Skip disk write if unchanged
	if existing, ok := r.topDirsCache[mountID]; ok && len(existing) == len(cp) {
		same := true
		for i := range existing {
			if existing[i] != cp[i] {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	r.topDirsCache[mountID] = cp
	_ = r.saveTreeCacheLocked()
}

func (r *Registry) saveTreeCacheLocked() error {
	if r.treeCachePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.treeCachePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(treeCacheFile{TopDirs: r.topDirsCache}, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.treeCachePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.treeCachePath)
}

// Resolve maps a virtual relative path (e.g. "hdd-pool/movies/a.mp4" in multi-mount mode,
// or "photos/a.jpg" in single-DATA_DIR mode) into (mountRoot, subRel, absPath, cleanVirtualRel, mount).
// For the virtual root "" in multi-mount mode, it returns empty strings and mount=nil with err=nil.
func (r *Registry) Resolve(virtualRel string) (mountRoot, subRel, absPath, cleanVirtualRel string, m *Mount, err error) {
	if strings.ContainsRune(virtualRel, 0) {
		return "", "", "", "", nil, fsutil.ErrInvalidPath
	}
	norm := strings.ReplaceAll(virtualRel, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", "", "", "", nil, fsutil.ErrForbidden
		}
	}
	clean := path.Clean("/" + norm)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." {
		clean = ""
	}

	if !r.multi {
		abs, cRel, err := fsutil.ResolveSafe(r.dataDir, clean)
		if err != nil {
			return "", "", "", "", nil, err
		}
		return r.dataDir, cRel, abs, cRel, nil, nil
	}

	if clean == "" {
		return "", "", "", "", nil, nil
	}

	mountID, rest, hasRest := strings.Cut(clean, "/")
	found, ok := r.Get(mountID)
	if !ok {
		return "", "", "", "", nil, os.ErrNotExist
	}
	if !hasRest {
		rest = ""
	}
	abs, cleanSub, err := fsutil.ResolveSafe(found.Root, rest)
	if err != nil {
		return "", "", "", "", nil, err
	}
	fullVirt := found.ID
	if cleanSub != "" {
		fullVirt = found.ID + "/" + cleanSub
	}
	return found.Root, cleanSub, abs, fullVirt, &found, nil
}

// IsProtectedMountRoot reports whether cleanVirtualRel refers to a mount root itself
// (either a configured MOUNTS root or a Linux mountpoint subfolder inside DATA_DIR).
func (r *Registry) IsProtectedMountRoot(cleanVirtualRel, absPath string) bool {
	if cleanVirtualRel == "" {
		return true
	}
	if r.multi && !strings.ContainsRune(cleanVirtualRel, '/') {
		return true
	}
	return fsutil.IsMountPoint(absPath)
}
