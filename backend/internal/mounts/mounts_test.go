package mounts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMultiMountRegistryResolveAndLabels(t *testing.T) {
	ssd := t.TempDir()
	hdd := t.TempDir()
	labelsFile := filepath.Join(t.TempDir(), "mounts.json")

	spec := "ssd1:" + ssd + ":SSD1,hdd-pool:" + hdd + ":HDD Pool:ro"
	reg, err := NewRegistry("", spec, labelsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !reg.IsMulti() {
		t.Fatal("expected multi-mount mode")
	}

	list := reg.List()
	if len(list) != 2 || list[0].Name != "SSD1" || list[1].Name != "HDD Pool" || !list[1].ReadOnly {
		t.Fatalf("unexpected mounts list: %+v", list)
	}

	// Resolve inside ssd1
	mRoot, sub, abs, virt, m, err := reg.Resolve("ssd1/photos/a.jpg")
	if err != nil || mRoot != ssd || sub != "photos/a.jpg" || virt != "ssd1/photos/a.jpg" || m == nil || m.ID != "ssd1" {
		t.Fatalf("unexpected resolve: root=%q sub=%q abs=%q virt=%q m=%+v err=%v", mRoot, sub, abs, virt, m, err)
	}
	if abs != filepath.Join(ssd, "photos", "a.jpg") {
		t.Fatalf("unexpected abs: %q", abs)
	}

	// Block traversal escaping mount
	if _, _, _, _, _, err := reg.Resolve("ssd1/../../etc/passwd"); err == nil {
		t.Fatal("expected traversal error")
	}

	// Rename mount label & verify persistence
	if _, err := reg.RenameLabel("hdd-pool", "Archive Pool"); err != nil {
		t.Fatal(err)
	}
	reg2, err := NewRegistry("", spec, labelsFile)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reg2.Get("hdd-pool")
	if !ok || got.Name != "Archive Pool" {
		t.Fatalf("expected persisted renamed label 'Archive Pool', got %+v", got)
	}
	if !reg2.IsProtectedMountRoot("hdd-pool", hdd) {
		t.Fatal("expected top-level mount root to be protected")
	}
	if _, err := os.Stat(labelsFile); err != nil {
		t.Fatalf("labels file missing: %v", err)
	}

	// Verify spindown-safe top-level dir cache persists across restarts
	reg2.UpdateTopDirs("hdd-pool", []CachedDir{
		{Name: "movies", HasChildren: true},
		{Name: "notes", HasChildren: false},
	})
	reg3, err := NewRegistry("", spec, labelsFile)
	if err != nil {
		t.Fatal(err)
	}
	cached, ok := reg3.GetCachedTopDirs("hdd-pool")
	if !ok || len(cached) != 2 || cached[0].Name != "movies" || !cached[0].HasChildren || cached[1].Name != "notes" {
		t.Fatalf("expected persisted topDirs cache, got ok=%v cached=%+v", ok, cached)
	}
}
