package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"viewer/internal/media"
)

const (
	DefaultBFSPageSize = 500
	MaxBFSPageSize     = 2000
	bfsSessionTTL      = 10 * time.Minute
	bfsMaxSessions     = 256
	bfsStepBudget      = 450 * time.Millisecond
)

var ErrCursorExpired = errors.New("pagination cursor expired; please refresh")

type BFSPageResult struct {
	Path         string         `json:"path"`
	Recursive    bool           `json:"recursive"`
	Files        []FileEntry    `json:"files"`
	Counts       map[string]int `json:"counts"`
	Total        int            `json:"total"`
	HasMore      bool           `json:"hasMore"`
	NextCursor   string         `json:"nextCursor,omitempty"`
	Paged        bool           `json:"paged"`
	ScannedDirs  int            `json:"scannedDirs"`
	CurrentDepth int            `json:"currentDepth"`
}

type BFSRequest struct {
	OwnerKey   string
	Root       string
	SubRel     string
	VirtualRel string
	MountID    string
	Cursor     string
	PageSize   int
	Opts       ListOptions
}

type bfsDir struct {
	rel   string
	depth int
}

type bfsPendingEntry struct {
	rel   string
	abs   string
	isDir bool
	entry os.DirEntry
}

type bfsSession struct {
	id           string
	ownerKey     string
	root         string
	virtualRel   string
	mountID      string
	opts         ListOptions
	typeSet      map[string]bool
	queryLower   string
	queue        []bfsDir
	curDir       *bfsDir
	curEntries   []bfsPendingEntry
	curIdx       int
	counts       map[string]int
	scannedDirs  int
	currentDepth int
	lastUsed     time.Time
}

// BFSManager holds short-lived in-memory breadth-first (layered) traversal cursors so
// recursive browsing on massive multi-TB mounts streams page-by-page without hard caps.
type BFSManager struct {
	mu       sync.Mutex
	sessions map[string]*bfsSession
}

func NewBFSManager() *BFSManager {
	return &BFSManager{
		sessions: make(map[string]*bfsSession),
	}
}

func (m *BFSManager) NextPage(req BFSRequest) (BFSPageResult, error) {
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = DefaultBFSPageSize
	}
	if pageSize > MaxBFSPageSize {
		pageSize = MaxBFSPageSize
	}

	var sess *bfsSession
	isFirstPage := strings.TrimSpace(req.Cursor) == ""

	m.mu.Lock()
	m.pruneLocked(time.Now())
	if !isFirstPage {
		s, ok := m.sessions[req.Cursor]
		if !ok || s.ownerKey != req.OwnerKey {
			m.mu.Unlock()
			return BFSPageResult{}, ErrCursorExpired
		}
		sess = s
		// Detach while stepping so concurrent requests don't race on the same session
		delete(m.sessions, req.Cursor)
	}
	m.mu.Unlock()

	if isFirstPage {
		absDir, cleanRel, err := ResolveSafe(req.Root, req.SubRel)
		if err != nil {
			return BFSPageResult{}, err
		}
		st, err := os.Stat(absDir)
		if err != nil {
			return BFSPageResult{}, err
		}
		if !st.IsDir() {
			return BFSPageResult{}, ErrInvalidPath
		}

		typeSet := make(map[string]bool)
		for _, t := range req.Opts.Types {
			lt := strings.ToLower(strings.TrimSpace(t))
			if lt != "" && lt != "all" {
				typeSet[lt] = true
			}
		}
		catFilter := strings.ToLower(strings.TrimSpace(req.Opts.Category))
		if len(typeSet) == 0 && catFilter != "" && catFilter != "all" {
			typeSet[catFilter] = true
		}

		virtRel := req.VirtualRel
		if virtRel == "" {
			virtRel = cleanRel
		}
		sess = &bfsSession{
			id:         randomCursorID(),
			ownerKey:   req.OwnerKey,
			root:       req.Root,
			virtualRel: virtRel,
			mountID:    req.MountID,
			opts:       req.Opts,
			typeSet:    typeSet,
			queryLower: strings.ToLower(strings.TrimSpace(req.Opts.Query)),
			queue:      []bfsDir{{rel: cleanRel, depth: 0}},
			counts: map[string]int{
				"all":    0,
				"folder": 0,
				"image":  0,
				"video":  0,
				"audio":  0,
				"doc":    0,
				"other":  0,
			},
			lastUsed: time.Now(),
		}
	}

	files, hasMore := sess.step(pageSize)

	// Small-folder fast path: if everything fit in Page 1, apply full requested sort (size/date/type/shuffle)
	if isFirstPage && !hasMore {
		sortFiles(files, sess.opts.Sort, sess.opts.Order, sess.opts.Seed)
	}

	countsCopy := make(map[string]int, len(sess.counts))
	for k, v := range sess.counts {
		countsCopy[k] = v
	}

	nextCursor := ""
	if hasMore {
		sess.lastUsed = time.Now()
		nextCursor = sess.id
		m.mu.Lock()
		m.sessions[sess.id] = sess
		m.mu.Unlock()
	}

	return BFSPageResult{
		Path:         sess.virtualRel,
		Recursive:    true,
		Files:        files,
		Counts:       countsCopy,
		Total:        len(files),
		HasMore:      hasMore,
		NextCursor:   nextCursor,
		Paged:        !isFirstPage || hasMore,
		ScannedDirs:  sess.scannedDirs,
		CurrentDepth: sess.currentDepth,
	}, nil
}

func (s *bfsSession) step(pageSize int) ([]FileEntry, bool) {
	page := make([]FileEntry, 0, min(pageSize, 128))
	start := time.Now()
	dirsThisStep := 0

	for len(page) < pageSize {
		// Load next directory from BFS queue if needed
		if s.curIdx >= len(s.curEntries) {
			if len(s.queue) == 0 {
				return page, false
			}
			// Respect time budget so sparse searches over huge mounts never hang HTTP requests
			if dirsThisStep >= 24 && time.Since(start) >= bfsStepBudget {
				return page, true
			}

			nextDir := s.queue[0]
			s.queue = s.queue[1:]
			s.curDir = &nextDir
			s.currentDepth = nextDir.depth
			s.curEntries = nil
			s.curIdx = 0
			s.scannedDirs++
			dirsThisStep++

			absDir, _, err := ResolveSafe(s.root, nextDir.rel)
			if err != nil {
				continue
			}
			rawEntries, err := os.ReadDir(absDir)
			if err != nil {
				continue
			}

			canReadDirectFiles := s.opts.Perms.allowDir(nextDir.rel)
			var dirItems []bfsPendingEntry
			var fileItems []bfsPendingEntry

			for _, e := range rawEntries {
				name := e.Name()
				if name == TrashDirName || (!s.opts.ShowHidden && IsHidden(name)) {
					continue
				}
				childRel := name
				if nextDir.rel != "" {
					childRel = nextDir.rel + "/" + name
				}
				childAbs := filepath.Join(absDir, name)
				isDir := isDirEntry(absDir, e)
				if isDir {
					if !s.opts.Perms.visibleDir(childRel) {
						continue
					}
					dirItems = append(dirItems, bfsPendingEntry{
						rel:   childRel,
						abs:   childAbs,
						isDir: true,
						entry: e,
					})
				} else if canReadDirectFiles {
					fileItems = append(fileItems, bfsPendingEntry{
						rel:   childRel,
						abs:   childAbs,
						isDir: false,
						entry: e,
					})
				}
			}

			descName := strings.EqualFold(s.opts.Sort, "name") && strings.EqualFold(s.opts.Order, "desc")
			sort.Slice(dirItems, func(i, j int) bool {
				if descName {
					return NaturalLess(dirItems[j].entry.Name(), dirItems[i].entry.Name())
				}
				return NaturalLess(dirItems[i].entry.Name(), dirItems[j].entry.Name())
			})
			sort.Slice(fileItems, func(i, j int) bool {
				if descName {
					return NaturalLess(fileItems[j].entry.Name(), fileItems[i].entry.Name())
				}
				return NaturalLess(fileItems[i].entry.Name(), fileItems[j].entry.Name())
			})

			// Enqueue child dirs for the next depth layer in deterministic natural order
			for _, d := range dirItems {
				s.queue = append(s.queue, bfsDir{rel: d.rel, depth: nextDir.depth + 1})
			}

			// Emit this folder's direct entries (folders then files) in natural order
			s.curEntries = make([]bfsPendingEntry, 0, len(dirItems)+len(fileItems))
			s.curEntries = append(s.curEntries, dirItems...)
			s.curEntries = append(s.curEntries, fileItems...)
		}

		for s.curIdx < len(s.curEntries) && len(page) < pageSize {
			item := s.curEntries[s.curIdx]
			s.curIdx++

			var info os.FileInfo
			var err error
			if item.entry.Type()&os.ModeSymlink != 0 {
				info, err = os.Stat(item.abs)
			} else {
				info, err = item.entry.Info()
			}
			if err != nil {
				continue
			}

			fullRel := item.rel
			if s.mountID != "" {
				if fullRel == "" {
					fullRel = s.mountID
				} else {
					fullRel = s.mountID + "/" + fullRel
				}
			}
			fe := BuildFileEntry(fullRel, info)

			if s.queryLower != "" {
				if !strings.Contains(strings.ToLower(fe.Name), s.queryLower) &&
					!strings.Contains(strings.ToLower(fe.Path), s.queryLower) {
					continue
				}
			}

			bucket := "folder"
			if !fe.IsDir {
				bucket = media.FilterBucket(fe.Category)
			}
			s.counts["all"]++
			s.counts[bucket]++

			if s.opts.NoneFilter {
				continue
			}
			if len(s.typeSet) == 0 || s.typeSet[bucket] || s.typeSet[fe.Category] {
				page = append(page, fe)
			}
		}
	}

	hasMore := s.curIdx < len(s.curEntries) || len(s.queue) > 0
	return page, hasMore
}

func (m *BFSManager) pruneLocked(now time.Time) {
	for id, s := range m.sessions {
		if now.Sub(s.lastUsed) > bfsSessionTTL {
			delete(m.sessions, id)
		}
	}
	for len(m.sessions) >= bfsMaxSessions {
		var oldestID string
		var oldestTime time.Time
		for id, s := range m.sessions {
			if oldestID == "" || s.lastUsed.Before(oldestTime) {
				oldestID = id
				oldestTime = s.lastUsed
			}
		}
		if oldestID != "" {
			delete(m.sessions, oldestID)
		} else {
			break
		}
	}
}

func randomCursorID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
