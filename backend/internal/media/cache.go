package media

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type CachePruner struct {
	cacheDir   string
	maxMB      int
	maxAgeDays int
}

func NewCachePruner(cacheDir string, maxMB, maxAgeDays int) *CachePruner {
	return &CachePruner{
		cacheDir:   cacheDir,
		maxMB:      maxMB,
		maxAgeDays: maxAgeDays,
	}
}

func (p *CachePruner) Start(ctx context.Context) {
	if p.maxMB <= 0 && p.maxAgeDays <= 0 {
		return
	}
	run := func() {
		removed, freed := p.PruneOnce(time.Now())
		if removed > 0 {
			log.Printf("cache pruner removed %d file(s), freed %.1f MB", removed, float64(freed)/(1024*1024))
		}
	}
	run()
	ticker := time.NewTicker(6 * time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

// PruneOnce deletes cache files older than maxAgeDays and trims total size under maxMB.
func (p *CachePruner) PruneOnce(now time.Time) (removedCount int, freedBytes int64) {
	type cacheFile struct {
		path    string
		size    int64
		modTime time.Time
	}

	var files []cacheFile
	var totalBytes int64
	cutoff := now.Add(-time.Duration(p.maxAgeDays) * 24 * time.Hour)

	_ = filepath.WalkDir(p.cacheDir, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			// Skip fallback config and active upload staging subdirs if stored inside cacheDir
			if fp != p.cacheDir && (d.Name() == "config" || d.Name() == ".uploads") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if p.maxAgeDays > 0 && info.ModTime().Before(cutoff) {
			if os.Remove(fp) == nil {
				removedCount++
				freedBytes += info.Size()
			}
			return nil
		}
		totalBytes += info.Size()
		files = append(files, cacheFile{
			path:    fp,
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		return nil
	})

	if p.maxMB > 0 {
		limitBytes := int64(p.maxMB) * 1024 * 1024
		if totalBytes > limitBytes {
			// Trim down to 85% of limit, oldest first
			targetBytes := int64(float64(limitBytes) * 0.85)
			sort.Slice(files, func(i, j int) bool {
				return files[i].modTime.Before(files[j].modTime)
			})
			for _, f := range files {
				if totalBytes <= targetBytes {
					break
				}
				if os.Remove(f.path) == nil {
					totalBytes -= f.size
					removedCount++
					freedBytes += f.size
				}
			}
		}
	}

	// Remove empty shard directories
	_ = filepath.WalkDir(p.cacheDir, func(fp string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || fp == p.cacheDir || d.Name() == "config" || d.Name() == ".uploads" {
			return nil
		}
		if entries, err := os.ReadDir(fp); err == nil && len(entries) == 0 {
			_ = os.Remove(fp)
		}
		return nil
	})

	return removedCount, freedBytes
}
