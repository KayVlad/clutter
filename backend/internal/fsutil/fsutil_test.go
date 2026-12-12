package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNaturalLess(t *testing.T) {
	cases := [][2]string{
		{"img_2.jpg", "img_10.jpg"},
		{"ch1", "ch2"},
		{"ch2", "ch10"},
		{"a.txt", "B.txt"},
		{"01_intro.md", "2_body.md"},
	}
	for _, c := range cases {
		if !NaturalLess(c[0], c[1]) {
			t.Errorf("expected %q < %q", c[0], c[1])
		}
		if NaturalLess(c[1], c[0]) {
			t.Errorf("expected !(%q < %q)", c[1], c[0])
		}
	}
}

func TestResolveSafeBlocksTraversalAndTrash(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Safe cases
	if _, rel, err := ResolveSafe(root, ""); err != nil || rel != "" {
		t.Fatalf("expected root ok, got rel=%q err=%v", rel, err)
	}
	if _, rel, err := ResolveSafe(root, "sub/file.jpg"); err != nil || rel != "sub/file.jpg" {
		t.Fatalf("expected sub/file.jpg ok, got rel=%q err=%v", rel, err)
	}

	// Traversal must be explicitly rejected
	if _, _, err := ResolveSafe(root, "../etc/passwd"); err == nil {
		t.Fatalf("expected ../ traversal to be blocked")
	}
	if _, _, err := ResolveSafe(root, "sub/../../secret.txt"); err == nil {
		t.Fatalf("expected nested ../ traversal to be blocked")
	}
	// .trash must be forbidden
	if _, _, err := ResolveSafe(root, ".trash/file.jpg"); err == nil {
		t.Fatalf("expected .trash to be blocked")
	}
	if _, _, err := ResolveSafe(root, "sub/.trash/file.jpg"); err == nil {
		t.Fatalf("expected nested .trash to be blocked")
	}

	// Symlink escape must be blocked
	outside := t.TempDir()
	linkPath := filepath.Join(root, "escape")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, _, err := ResolveSafe(root, "escape/secret.txt"); err == nil {
			t.Fatalf("expected symlink escape to be blocked")
		}
	}
}

func TestListFilesFlatAndRecursive(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("a10.jpg")
	mustWrite("a2.jpg")
	mustWrite("sub/note.md")
	mustWrite("sub/deep/clip.mp4")
	mustWrite(".trash/deleted.jpg")

	flat, err := ListFiles(root, "", ListOptions{Recursive: false})
	if err != nil {
		t.Fatal(err)
	}
	// Folders first ("sub"), then files ("a2.jpg", "a10.jpg")
	if len(flat.Files) != 3 || flat.Files[0].Name != "sub" || !flat.Files[0].IsDir || flat.Files[1].Name != "a2.jpg" || flat.Files[2].Name != "a10.jpg" {
		t.Fatalf("unexpected flat files: %+v", flat.Files)
	}

	rec, err := ListFiles(root, "", ListOptions{Recursive: true})
	if err != nil {
		t.Fatal(err)
	}
	// 2 folders (sub, sub/deep) + 4 files
	if len(rec.Files) != 6 {
		t.Fatalf("expected 6 recursive entries (2 dirs + 4 files, excluding .trash), got %d: %+v", len(rec.Files), rec.Files)
	}
	if rec.Counts["folder"] != 2 || rec.Counts["image"] != 2 || rec.Counts["doc"] != 1 || rec.Counts["video"] != 1 {
		t.Fatalf("unexpected counts: %+v", rec.Counts)
	}
}

func TestFindDuplicatesAndStats(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("a/dup1.jpg", "same-exact-bytes-12345")
	write("b/dup2.jpg", "same-exact-bytes-12345")
	write("b/diff.jpg", "same-length-diff-bytes")
	write("big.mp4", "1234567890123456789012345678901234567890")

	dupes, err := FindDuplicates(root, "", true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dupes.TotalGroups != 1 || len(dupes.Groups[0].Files) != 2 {
		t.Fatalf("expected 1 duplicate group of 2, got %+v", dupes)
	}
	if dupes.TotalReclaimableBytes != int64(len("same-exact-bytes-12345")) {
		t.Fatalf("unexpected reclaimable bytes: %d", dupes.TotalReclaimableBytes)
	}

	stats, err := ComputeStats(root, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalFiles != 4 || stats.Largest[0].Name != "big.mp4" {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}
