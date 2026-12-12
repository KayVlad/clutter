package trash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrashMoveRestoreCollisionAndPurge(t *testing.T) {
	dataDir := t.TempDir()
	// Separate mount-like directory for trash
	trashDir := t.TempDir()

	srcPath := filepath.Join(dataDir, "photos", "trip", "sunset.jpg")
	if err := os.MkdirAll(filepath.Dir(srcPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcPath, []byte("original-image"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dataDir, trashDir, 30)

	// 1. Move to trash
	item, err := mgr.MoveToTrash(srcPath, "photos/trip/sunset.jpg")
	if err != nil {
		t.Fatalf("MoveToTrash failed: %v", err)
	}
	if _, err := os.Stat(srcPath); !os.IsNotExist(err) {
		t.Fatalf("source file should be removed after MoveToTrash")
	}
	if item.ExpiresAt == nil {
		t.Fatalf("expected ExpiresAt to be set for 30-day retention")
	}

	// 2. List
	items, totalSize, err := mgr.List()
	if err != nil || len(items) != 1 || totalSize != int64(len("original-image")) {
		t.Fatalf("unexpected List result: len=%d size=%d err=%v", len(items), totalSize, err)
	}

	// 3. Create colliding file at original location and test collision-safe restore
	if err := os.WriteFile(srcPath, []byte("newer-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	restored, errs := mgr.Restore([]string{item.ID})
	if len(errs) != 0 || len(restored) != 1 {
		t.Fatalf("Restore failed: restored=%+v errs=%+v", restored, errs)
	}
	if restored[0].RestoredPath != "photos/trip/sunset (restored).jpg" {
		t.Fatalf("expected collision-safe name, got %q", restored[0].RestoredPath)
	}
	got, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(restored[0].RestoredPath)))
	if err != nil || string(got) != "original-image" {
		t.Fatalf("unexpected restored contents: %q err=%v", string(got), err)
	}

	// 4. Trash again and verify 30-day expiry auto-purge
	item2, err := mgr.MoveToTrash(srcPath, "photos/trip/sunset.jpg")
	if err != nil {
		t.Fatal(err)
	}
	// Backdate deletedAt by 31 days in meta.json
	metaPath := filepath.Join(trashDir, item2.ID, metaFileName)
	b, _ := os.ReadFile(metaPath)
	var meta storedMeta
	_ = json.Unmarshal(b, &meta)
	meta.DeletedAt = time.Now().Add(-31 * 24 * time.Hour).UnixMilli()
	_ = writeMeta(metaPath, meta)

	purgedCount, err := mgr.PurgeExpired(time.Now())
	if err != nil || purgedCount != 1 {
		t.Fatalf("expected 1 expired item purged, got count=%d err=%v", purgedCount, err)
	}
	itemsAfter, _, err := mgr.List()
	if err != nil || len(itemsAfter) != 0 {
		t.Fatalf("expected empty trash after expiry purge, got %d items", len(itemsAfter))
	}
}

func TestTrashFolderMoveAndRestore(t *testing.T) {
	dataDir := t.TempDir()
	trashDir := t.TempDir()

	folderAbs := filepath.Join(dataDir, "albums", "summer")
	nestedFile := filepath.Join(folderAbs, "day1", "pic.txt")
	if err := os.MkdirAll(filepath.Dir(nestedFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nestedFile, []byte("nested-contents"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dataDir, trashDir, 30)
	item, err := mgr.MoveToTrash(folderAbs, "albums/summer")
	if err != nil {
		t.Fatalf("MoveToTrash folder failed: %v", err)
	}
	if !item.IsDir || item.Category != "folder" || item.Size != int64(len("nested-contents")) {
		t.Fatalf("unexpected folder trash item: %+v", item)
	}
	if _, err := os.Stat(folderAbs); !os.IsNotExist(err) {
		t.Fatalf("folder should be removed from dataDir")
	}

	restored, errs := mgr.Restore([]string{item.ID})
	if len(errs) != 0 || len(restored) != 1 || !restored[0].IsDir || restored[0].RestoredPath != "albums/summer" {
		t.Fatalf("folder restore failed: restored=%+v errs=%+v", restored, errs)
	}
	got, err := os.ReadFile(nestedFile)
	if err != nil || string(got) != "nested-contents" {
		t.Fatalf("restored nested file mismatch: %q err=%v", string(got), err)
	}
}
