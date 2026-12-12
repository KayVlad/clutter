package archive

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestZipListAndOpenEntry(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "bundle.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("docs/hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("inside zip!"))
	_ = zw.Close()
	_ = f.Close()

	entries, truncated, err := List(zipPath, "zip")
	if err != nil || truncated || len(entries) != 1 || entries[0].Name != "docs/hello.txt" {
		t.Fatalf("unexpected List: entries=%+v truncated=%v err=%v", entries, truncated, err)
	}

	rc, entry, err := OpenEntry(zipPath, "zip", "docs/hello.txt")
	if err != nil {
		t.Fatalf("OpenEntry failed: %v", err)
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	if string(data) != "inside zip!" || entry.Category != "text" {
		t.Fatalf("unexpected entry data=%q entry=%+v", string(data), entry)
	}
}
