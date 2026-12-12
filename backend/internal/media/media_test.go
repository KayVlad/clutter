package media

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRotateImageFileDimensions(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "rect.png")

	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	src.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, src); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	if err := RotateImageFile(imgPath, "png", true); err != nil {
		t.Fatalf("rotate cw failed: %v", err)
	}

	f2, err := os.Open(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	rot, err := png.Decode(f2)
	if err != nil {
		t.Fatal(err)
	}
	if rot.Bounds().Dx() != 20 || rot.Bounds().Dy() != 40 {
		t.Fatalf("expected 20x40 after 90° CW rotation, got %dx%d", rot.Bounds().Dx(), rot.Bounds().Dy())
	}
}

func TestCachePrunerEvictsExpiredAndOversized(t *testing.T) {
	dir := t.TempDir()
	oldFile := filepath.Join(dir, "aa", "old.jpg")
	newFile := filepath.Join(dir, "bb", "new.jpg")
	_ = os.MkdirAll(filepath.Dir(oldFile), 0o755)
	_ = os.MkdirAll(filepath.Dir(newFile), 0o755)

	_ = os.WriteFile(oldFile, make([]byte, 1024), 0o644)
	_ = os.WriteFile(newFile, make([]byte, 1024), 0o644)

	oldTime := time.Now().Add(-70 * 24 * time.Hour)
	_ = os.Chtimes(oldFile, oldTime, oldTime)

	pruner := NewCachePruner(dir, 512, 60)
	removed, _ := pruner.PruneOnce(time.Now())
	if removed != 1 {
		t.Fatalf("expected 1 expired cache file removed, got %d", removed)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatal("expected oldFile to be pruned")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatal("expected newFile to remain")
	}
}

func TestThumbnailerLRUTouchAndInvalidate(t *testing.T) {
	srcDir := t.TempDir()
	cacheDir := t.TempDir()
	imgPath := filepath.Join(srcDir, "pic.png")

	src := image.NewRGBA(image.Rect(0, 0, 32, 32))
	src.Set(0, 0, color.RGBA{R: 50, G: 120, B: 220, A: 255})
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, src); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	info, err := os.Stat(imgPath)
	if err != nil {
		t.Fatal(err)
	}

	th := NewThumbnailer(cacheDir)
	thumbPath, isSVG, err := th.GetOrCreate(context.Background(), imgPath, info, "image", "png")
	if err != nil || isSVG || thumbPath == "" {
		t.Fatalf("expected thumb generation, got path=%q isSVG=%v err=%v", thumbPath, isSVG, err)
	}

	// Backdate thumb mtime by 48h and hit cache again -> should bump mtime for LRU
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(thumbPath, old, old); err != nil {
		t.Fatal(err)
	}
	thumbPath2, _, err := th.GetOrCreate(context.Background(), imgPath, info, "image", "png")
	if err != nil || thumbPath2 != thumbPath {
		t.Fatalf("cache hit failed: %v", err)
	}
	st, err := os.Stat(thumbPath)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(st.ModTime()) > time.Minute {
		t.Fatalf("expected LRU touch to refresh thumb mtime, got %v", st.ModTime())
	}

	// Invalidate should remove cached thumb immediately
	th.Invalidate(imgPath, info)
	if _, err := os.Stat(thumbPath); !os.IsNotExist(err) {
		t.Fatal("expected cached thumbnail to be removed by Invalidate")
	}
}
