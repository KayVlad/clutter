package fsutil

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"viewer/internal/media"
)

const TrashDirName = ".trash"

var (
	ErrInvalidPath = errors.New("invalid path")
	ErrForbidden   = errors.New("forbidden path")
)

type DirNode struct {
	Name           string    `json:"name"`
	Label          string    `json:"label,omitempty"`
	Path           string    `json:"path"`
	HasChildren    bool      `json:"hasChildren"`
	IsMount        bool      `json:"isMount"`
	ReadOnly       bool      `json:"readOnly"`
	FromCache      bool      `json:"fromCache,omitempty"`
	CachedChildren []DirNode `json:"cachedChildren,omitempty"`
}

type FileEntry struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	Dir            string `json:"dir"`
	IsDir          bool   `json:"isDir"`
	Size           int64  `json:"size"`
	ModTime        int64  `json:"modTime"`
	Category       string `json:"category"`
	Ext            string `json:"ext"`
	Mime           string `json:"mime"`
	Rotatable      bool   `json:"rotatable"`
	HasThumb       bool   `json:"hasThumb"`
	NeedsPreview   bool   `json:"needsPreview"`
	NeedsTranscode bool   `json:"needsTranscode"`
	IsMount        bool   `json:"isMount,omitempty"`
	ReadOnly       bool   `json:"readOnly,omitempty"`
}

type PermFilter struct {
	CanAccessDir func(dirPath string) bool
	IsDirVisible func(dirPath string) bool
}

func (p *PermFilter) allowDir(dir string) bool {
	if p == nil || p.CanAccessDir == nil {
		return true
	}
	return p.CanAccessDir(dir)
}

func (p *PermFilter) visibleDir(dir string) bool {
	if p == nil || p.IsDirVisible == nil {
		return true
	}
	return p.IsDirVisible(dir)
}

type ListOptions struct {
	Recursive  bool
	Category   string
	Types      []string // optional multi-select buckets (e.g. ["folder", "image", "video"])
	NoneFilter bool     // when true, user deselected all types
	Query      string
	Sort       string
	Order      string
	Seed       int64
	ShowHidden bool
	Perms      *PermFilter
}

type ListResult struct {
	Path      string         `json:"path"`
	Recursive bool           `json:"recursive"`
	Files     []FileEntry    `json:"files"`
	Counts    map[string]int `json:"counts"`
	Total     int            `json:"total"`
}

// ResolveSafe validates a user-supplied relative path against root, blocking path traversal,
// symlink escapes, and access to the internal .trash directory.
func ResolveSafe(root, rel string) (string, string, error) {
	if strings.ContainsRune(rel, 0) {
		return "", "", ErrInvalidPath
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	evalRoot := absRoot
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		evalRoot = resolved
	}

	norm := strings.ReplaceAll(rel, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return "", "", ErrForbidden
		}
	}
	cleanRel := path.Clean("/" + norm)
	cleanRel = strings.TrimPrefix(cleanRel, "/")
	if cleanRel == "." {
		cleanRel = ""
	}

	if isTrashPath(cleanRel) {
		return "", "", ErrForbidden
	}

	target := absRoot
	if cleanRel != "" {
		target = filepath.Join(absRoot, filepath.FromSlash(cleanRel))
	}

	if target != absRoot && !strings.HasPrefix(target, absRoot+string(os.PathSeparator)) {
		return "", "", ErrForbidden
	}

	// Verify nearest existing ancestor does not escape root via symlink.
	if err := checkSymlinkBoundary(evalRoot, target); err != nil {
		return "", "", err
	}

	return target, cleanRel, nil
}

func checkSymlinkBoundary(evalRoot, target string) error {
	cur := target
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			if resolved != evalRoot && !strings.HasPrefix(resolved, evalRoot+string(os.PathSeparator)) {
				return ErrForbidden
			}
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil
		}
		cur = parent
	}
}

func isTrashPath(cleanRel string) bool {
	if cleanRel == TrashDirName {
		return true
	}
	if strings.HasPrefix(cleanRel, TrashDirName+"/") {
		return true
	}
	for _, seg := range strings.Split(cleanRel, "/") {
		if seg == TrashDirName {
			return true
		}
	}
	return false
}

func IsHidden(name string) bool {
	return strings.HasPrefix(name, ".")
}

func ValidateSingleName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "." || trimmed == ".." || trimmed == TrashDirName {
		return ErrInvalidPath
	}
	if strings.ContainsAny(trimmed, "/\\\x00") {
		return ErrInvalidPath
	}
	return nil
}

func BuildFileEntry(cleanRel string, info os.FileInfo) FileEntry {
	name := path.Base(cleanRel)
	dir := path.Dir(cleanRel)
	if dir == "." {
		dir = ""
	}
	if info.IsDir() {
		return FileEntry{
			Name:     name,
			Path:     cleanRel,
			Dir:      dir,
			IsDir:    true,
			Size:     0,
			ModTime:  info.ModTime().UnixMilli(),
			Category: "folder",
			Ext:      "",
			Mime:     "inode/directory",
		}
	}
	cat, ext, mimeType := media.Classify(name)
	return FileEntry{
		Name:           name,
		Path:           cleanRel,
		Dir:            dir,
		IsDir:          false,
		Size:           info.Size(),
		ModTime:        info.ModTime().UnixMilli(),
		Category:       cat,
		Ext:            ext,
		Mime:           mimeType,
		Rotatable:      media.IsRotatable(ext),
		HasThumb:       media.SupportsThumb(cat, ext),
		NeedsPreview:   media.NeedsImagePreview(cat, ext),
		NeedsTranscode: media.NeedsVideoTranscode(cat, ext),
	}
}

func ListSubdirs(root, rel string, showHidden bool, perms *PermFilter) ([]DirNode, error) {
	visible, _, err := ListSubdirsDetailed(root, rel, showHidden, perms)
	return visible, err
}

// ListSubdirsDetailed returns both the permission-filtered visible subdirectories and the
// full unfiltered immediate subdirectory list (for spindown-safe top-level caching) in a single ReadDir pass.
func ListSubdirsDetailed(root, rel string, showHidden bool, perms *PermFilter) ([]DirNode, []DirNode, error) {
	absDir, cleanRel, err := ResolveSafe(root, rel)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, nil, err
	}

	visible := make([]DirNode, 0)
	allDirs := make([]DirNode, 0)
	for _, e := range entries {
		name := e.Name()
		if name == TrashDirName {
			continue
		}
		if !showHidden && IsHidden(name) {
			continue
		}
		if !isDirEntry(absDir, e) {
			continue
		}
		childRel := name
		if cleanRel != "" {
			childRel = cleanRel + "/" + name
		}
		childAbs := filepath.Join(absDir, name)
		isMnt := IsMountPoint(childAbs)
		isRO := IsReadOnlyMountFromProc(childAbs)

		allNode := DirNode{
			Name:        name,
			Path:        childRel,
			HasChildren: true,
			IsMount:     isMnt,
			ReadOnly:    isRO,
		}
		if !perms.visibleDir(childRel) {
			allDirs = append(allDirs, allNode)
			continue
		}
		hasChildren := true
		if !isMnt {
			hasChildren = dirHasVisibleSubdirs(childAbs, childRel, showHidden, perms)
		}
		node := DirNode{
			Name:        name,
			Path:        childRel,
			HasChildren: hasChildren,
			IsMount:     isMnt,
			ReadOnly:    isRO,
		}
		allNode.HasChildren = hasChildren
		allDirs = append(allDirs, allNode)
		visible = append(visible, node)
	}

	sort.Slice(visible, func(i, j int) bool {
		return NaturalLess(visible[i].Name, visible[j].Name)
	})
	sort.Slice(allDirs, func(i, j int) bool {
		return NaturalLess(allDirs[i].Name, allDirs[j].Name)
	})
	return visible, allDirs, nil
}

func ListAllDirs(root string, showHidden bool, perms *PermFilter) ([]string, error) {
	absRoot, _, err := ResolveSafe(root, "")
	if err != nil {
		return nil, err
	}

	dirs := make([]string, 0)
	if perms.allowDir("") {
		dirs = append(dirs, "")
	}
	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == absRoot {
			return nil
		}
		name := d.Name()
		if name == TrashDirName || (!showHidden && IsHidden(name)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			rel, err := filepath.Rel(absRoot, p)
			if err == nil {
				slashRel := filepath.ToSlash(rel)
				if !perms.visibleDir(slashRel) {
					return filepath.SkipDir
				}
				if perms.allowDir(slashRel) {
					dirs = append(dirs, slashRel)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if len(dirs) > 1 {
		start := 0
		if dirs[0] == "" {
			start = 1
		}
		sort.Slice(dirs[start:], func(i, j int) bool {
			return NaturalLess(dirs[start+i], dirs[start+j])
		})
	}
	return dirs, nil
}

func ListFiles(root, rel string, opts ListOptions) (ListResult, error) {
	absDir, cleanRel, err := ResolveSafe(root, rel)
	if err != nil {
		return ListResult{}, err
	}

	var all []FileEntry
	queryLower := strings.ToLower(strings.TrimSpace(opts.Query))

	collect := func(entryRel string, info os.FileInfo) {
		fe := BuildFileEntry(entryRel, info)
		if queryLower != "" {
			if !strings.Contains(strings.ToLower(fe.Path), queryLower) {
				return
			}
		}
		all = append(all, fe)
	}

	if !opts.Recursive {
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return ListResult{}, err
		}
		canReadDirectFiles := opts.Perms.allowDir(cleanRel)
		for _, e := range entries {
			name := e.Name()
			if name == TrashDirName || (!opts.ShowHidden && IsHidden(name)) {
				continue
			}
			entryRel := name
			if cleanRel != "" {
				entryRel = cleanRel + "/" + name
			}
			info, err := os.Stat(filepath.Join(absDir, name))
			if err != nil {
				continue
			}
			if info.IsDir() {
				if opts.Perms.visibleDir(entryRel) {
					collect(entryRel, info)
				}
				continue
			}
			if !canReadDirectFiles {
				continue
			}
			collect(entryRel, info)
		}
	} else {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return ListResult{}, err
		}
		err = filepath.WalkDir(absDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if p == absDir {
				return nil
			}
			name := d.Name()
			if name == TrashDirName || (!opts.ShowHidden && IsHidden(name)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			relFromRoot, err := filepath.Rel(absRoot, p)
			if err != nil {
				return nil
			}
			slashRel := filepath.ToSlash(relFromRoot)
			if d.IsDir() {
				if !opts.Perms.visibleDir(slashRel) {
					return filepath.SkipDir
				}
				if info, err := d.Info(); err == nil {
					collect(slashRel, info)
				}
				return nil
			}
			parentDir := path.Dir(slashRel)
			if parentDir == "." {
				parentDir = ""
			}
			if !opts.Perms.allowDir(parentDir) {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.IsDir() {
				return nil
			}
			collect(slashRel, info)
			return nil
		})
		if err != nil {
			return ListResult{}, err
		}
	}

	counts := map[string]int{
		"all":    len(all),
		"folder": 0,
		"image":  0,
		"video":  0,
		"audio":  0,
		"doc":    0,
		"other":  0,
	}

	typeSet := make(map[string]bool)
	for _, t := range opts.Types {
		lt := strings.ToLower(strings.TrimSpace(t))
		if lt != "" && lt != "all" {
			typeSet[lt] = true
		}
	}
	catFilter := strings.ToLower(strings.TrimSpace(opts.Category))
	if len(typeSet) == 0 && catFilter != "" && catFilter != "all" {
		typeSet[catFilter] = true
	}

	filtered := make([]FileEntry, 0, len(all))
	for _, f := range all {
		bucket := "folder"
		if !f.IsDir {
			bucket = media.FilterBucket(f.Category)
		}
		counts[bucket]++

		if opts.NoneFilter {
			continue
		}
		if len(typeSet) == 0 || typeSet[bucket] || typeSet[f.Category] {
			filtered = append(filtered, f)
		}
	}

	sortFiles(filtered, opts.Sort, opts.Order, opts.Seed)

	return ListResult{
		Path:      cleanRel,
		Recursive: opts.Recursive,
		Files:     filtered,
		Counts:    counts,
		Total:     len(filtered),
	}, nil
}

func sortFiles(files []FileEntry, sortBy, order string, seed int64) {
	desc := strings.EqualFold(order, "desc")
	switch strings.ToLower(sortBy) {
	case "date", "mtime":
		sort.SliceStable(files, func(i, j int) bool {
			if files[i].ModTime == files[j].ModTime {
				return NaturalLess(files[i].Path, files[j].Path)
			}
			if desc {
				return files[i].ModTime > files[j].ModTime
			}
			return files[i].ModTime < files[j].ModTime
		})
	case "size":
		sort.SliceStable(files, func(i, j int) bool {
			if files[i].Size == files[j].Size {
				return NaturalLess(files[i].Path, files[j].Path)
			}
			if desc {
				return files[i].Size > files[j].Size
			}
			return files[i].Size < files[j].Size
		})
	case "type":
		sort.SliceStable(files, func(i, j int) bool {
			if files[i].Category == files[j].Category {
				if files[i].Ext == files[j].Ext {
					return NaturalLess(files[i].Path, files[j].Path)
				}
				if desc {
					return files[i].Ext > files[j].Ext
				}
				return files[i].Ext < files[j].Ext
			}
			if desc {
				return files[i].Category > files[j].Category
			}
			return files[i].Category < files[j].Category
		})
	case "random", "shuffle":
		if seed == 0 {
			seed = 1
		}
		rng := rand.New(rand.NewSource(seed))
		rng.Shuffle(len(files), func(i, j int) {
			files[i], files[j] = files[j], files[i]
		})
	default: // natural name sort (folders first, then files)
		sort.SliceStable(files, func(i, j int) bool {
			if files[i].IsDir != files[j].IsDir {
				return files[i].IsDir
			}
			if desc {
				return NaturalLess(files[j].Path, files[i].Path)
			}
			return NaturalLess(files[i].Path, files[j].Path)
		})
	}
}

func isDirEntry(parentAbs string, e os.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	if e.Type()&os.ModeSymlink != 0 {
		if info, err := os.Stat(filepath.Join(parentAbs, e.Name())); err == nil {
			return info.IsDir()
		}
	}
	return false
}

func dirHasVisibleSubdirs(absDir, relDir string, showHidden bool, perms *PermFilter) bool {
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		name := e.Name()
		if name == TrashDirName || (!showHidden && IsHidden(name)) {
			continue
		}
		if isDirEntry(absDir, e) {
			childRel := name
			if relDir != "" {
				childRel = relDir + "/" + name
			}
			if perms.visibleDir(childRel) {
				return true
			}
		}
	}
	return false
}

type DuplicateGroup struct {
	Hash             string      `json:"hash"`
	Size             int64       `json:"size"`
	ReclaimableBytes int64       `json:"reclaimableBytes"`
	Files            []FileEntry `json:"files"`
}

type DuplicateResult struct {
	Path                  string           `json:"path"`
	Recursive             bool             `json:"recursive"`
	ScannedFiles          int              `json:"scannedFiles"`
	TotalGroups           int              `json:"totalGroups"`
	TotalReclaimableBytes int64            `json:"totalReclaimableBytes"`
	Groups                []DuplicateGroup `json:"groups"`
}

func FindDuplicates(root, rel string, recursive, showHidden bool, perms *PermFilter) (DuplicateResult, error) {
	listRes, err := ListFiles(root, rel, ListOptions{
		Recursive:  recursive,
		ShowHidden: showHidden,
		Sort:       "name",
		Perms:      perms,
	})
	if err != nil {
		return DuplicateResult{}, err
	}

	bySize := make(map[int64][]FileEntry)
	scannedFiles := 0
	for _, f := range listRes.Files {
		if f.IsDir {
			continue
		}
		scannedFiles++
		if f.Size <= 0 {
			continue
		}
		bySize[f.Size] = append(bySize[f.Size], f)
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return DuplicateResult{}, err
	}

	byHash := make(map[string][]FileEntry)
	for _, bucket := range bySize {
		if len(bucket) < 2 {
			continue
		}
		for _, f := range bucket {
			h, err := hashFileSHA256(filepath.Join(absRoot, filepath.FromSlash(f.Path)))
			if err != nil {
				continue
			}
			key := fmt.Sprintf("%d:%s", f.Size, h)
			byHash[key] = append(byHash[key], f)
		}
	}

	groups := make([]DuplicateGroup, 0)
	var totalReclaimable int64
	for key, dupes := range byHash {
		if len(dupes) < 2 {
			continue
		}
		sort.Slice(dupes, func(i, j int) bool {
			if dupes[i].ModTime == dupes[j].ModTime {
				return len(dupes[i].Path) < len(dupes[j].Path)
			}
			return dupes[i].ModTime < dupes[j].ModTime
		})
		_, hashHex, _ := strings.Cut(key, ":")
		reclaimable := int64(len(dupes)-1) * dupes[0].Size
		totalReclaimable += reclaimable
		groups = append(groups, DuplicateGroup{
			Hash:             hashHex,
			Size:             dupes[0].Size,
			ReclaimableBytes: reclaimable,
			Files:            dupes,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].ReclaimableBytes == groups[j].ReclaimableBytes {
			return groups[i].Size > groups[j].Size
		}
		return groups[i].ReclaimableBytes > groups[j].ReclaimableBytes
	})

	return DuplicateResult{
		Path:                  listRes.Path,
		Recursive:             recursive,
		ScannedFiles:          scannedFiles,
		TotalGroups:           len(groups),
		TotalReclaimableBytes: totalReclaimable,
		Groups:                groups,
	}, nil
}

func hashFileSHA256(absPath string) (string, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type CategoryStat struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

type FolderStat struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Count     int    `json:"count"`
	Bytes     int64  `json:"bytes"`
	IsMount   bool   `json:"isMount"`
	ReadOnly  bool   `json:"readOnly"`
	DiskTotal uint64 `json:"diskTotal,omitempty"`
	DiskFree  uint64 `json:"diskFree,omitempty"`
}

type StatsResult struct {
	Path       string                  `json:"path"`
	TotalFiles int                     `json:"totalFiles"`
	TotalBytes int64                   `json:"totalBytes"`
	DiskTotal  uint64                  `json:"diskTotal,omitempty"`
	DiskFree   uint64                  `json:"diskFree,omitempty"`
	ByCategory map[string]CategoryStat `json:"byCategory"`
	Folders    []FolderStat            `json:"folders"`
	Largest    []FileEntry             `json:"largest"`
}

func ComputeStats(root, rel string, showHidden bool, perms *PermFilter) (StatsResult, error) {
	listRes, err := ListFiles(root, rel, ListOptions{
		Recursive:  true,
		ShowHidden: showHidden,
		Sort:       "size",
		Order:      "desc",
		Perms:      perms,
	})
	if err != nil {
		return StatsResult{}, err
	}

	byCat := map[string]CategoryStat{
		"image": {},
		"video": {},
		"audio": {},
		"doc":   {},
		"other": {},
	}
	folderMap := make(map[string]*FolderStat)
	var totalBytes int64
	onlyFiles := make([]FileEntry, 0, len(listRes.Files))

	prefix := listRes.Path
	for _, f := range listRes.Files {
		if f.IsDir {
			continue
		}
		onlyFiles = append(onlyFiles, f)
		totalBytes += f.Size
		bucket := media.FilterBucket(f.Category)
		cs := byCat[bucket]
		cs.Count++
		cs.Bytes += f.Size
		byCat[bucket] = cs

		// Attribute to immediate child folder under listRes.Path (or "(direct files)")
		subRel := f.Dir
		if prefix != "" {
			if subRel == prefix {
				subRel = ""
			} else if strings.HasPrefix(subRel, prefix+"/") {
				subRel = subRel[len(prefix)+1:]
			}
		}
		var childKey, childName, childPath string
		if subRel == "" {
			childKey = "__direct__"
			childName = "(direct files)"
			childPath = prefix
		} else {
			first, _, _ := strings.Cut(subRel, "/")
			childKey = first
			childName = first
			if prefix == "" {
				childPath = first
			} else {
				childPath = prefix + "/" + first
			}
		}
		fsEntry, ok := folderMap[childKey]
		if !ok {
			fsEntry = &FolderStat{Name: childName, Path: childPath}
			folderMap[childKey] = fsEntry
		}
		fsEntry.Count++
		fsEntry.Bytes += f.Size
	}

	absTarget, _, _ := ResolveSafe(root, listRes.Path)
	rootDiskTotal, rootDiskFree, _ := DiskSpace(absTarget)

	folders := make([]FolderStat, 0, len(folderMap))
	for _, v := range folderMap {
		fsVal := *v
		if fsVal.Name != "(direct files)" {
			if childAbs, _, err := ResolveSafe(root, fsVal.Path); err == nil {
				fsVal.IsMount = IsMountPoint(childAbs)
				fsVal.ReadOnly = IsReadOnlyMount(childAbs)
				if fsVal.IsMount {
					if dt, df, ok := DiskSpace(childAbs); ok {
						fsVal.DiskTotal = dt
						fsVal.DiskFree = df
					}
				}
			}
		}
		folders = append(folders, fsVal)
	}
	sort.Slice(folders, func(i, j int) bool {
		if folders[i].Bytes == folders[j].Bytes {
			return NaturalLess(folders[i].Name, folders[j].Name)
		}
		return folders[i].Bytes > folders[j].Bytes
	})

	largestLimit := 30
	if len(onlyFiles) < largestLimit {
		largestLimit = len(onlyFiles)
	}
	largest := make([]FileEntry, largestLimit)
	copy(largest, onlyFiles[:largestLimit])

	return StatsResult{
		Path:       listRes.Path,
		TotalFiles: len(onlyFiles),
		TotalBytes: totalBytes,
		DiskTotal:  rootDiskTotal,
		DiskFree:   rootDiskFree,
		ByCategory: byCat,
		Folders:    folders,
		Largest:    largest,
	}, nil
}
