package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBFSLayeredOrderAndPagination(t *testing.T) {
	root := t.TempDir()
	// Layer 0 (root): root_a.txt, child1/, child2/
	// Layer 1 (child1): c1_a.txt, deep1/ ; (child2): c2_a.txt
	// Layer 2 (child1/deep1): deep_leaf.txt
	mustWrite := func(rel string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("root_a.txt")
	mustWrite("child1/c1_a.txt")
	mustWrite("child1/deep1/deep_leaf.txt")
	mustWrite("child2/c2_a.txt")

	mgr := NewBFSManager()

	// Paginate with tiny pageSize=2 to verify pause/resume + strict horizontal BFS order!
	var collected []string
	cursor := ""
	pages := 0
	for {
		pages++
		res, err := mgr.NextPage(BFSRequest{
			OwnerKey:   "admin",
			Root:       root,
			SubRel:     "",
			VirtualRel: "ssd1",
			MountID:    "ssd1",
			Cursor:     cursor,
			PageSize:   2,
			Opts: ListOptions{
				Recursive: true,
				Sort:      "name",
				Order:     "asc",
			},
		})
		if err != nil {
			t.Fatalf("page %d failed: %v", pages, err)
		}
		for _, f := range res.Files {
			collected = append(collected, f.Path)
		}
		if !res.HasMore {
			break
		}
		if res.NextCursor == "" {
			t.Fatal("expected non-empty NextCursor when HasMore is true")
		}
		cursor = res.NextCursor
		if pages > 10 {
			t.Fatal("infinite pagination loop")
		}
	}

	// Expected BFS layer order:
	// Depth 0: child1, child2, root_a.txt
	// Depth 1 (child1): child1/deep1, child1/c1_a.txt
	// Depth 1 (child2): child2/c2_a.txt
	// Depth 2 (child1/deep1): child1/deep1/deep_leaf.txt
	want := []string{
		"ssd1/child1",
		"ssd1/child2",
		"ssd1/root_a.txt",
		"ssd1/child1/deep1",
		"ssd1/child1/c1_a.txt",
		"ssd1/child2/c2_a.txt",
		"ssd1/child1/deep1/deep_leaf.txt",
	}
	if len(collected) != len(want) {
		t.Fatalf("got %d items %v, want %d %v", len(collected), collected, len(want), want)
	}
	for i := range want {
		if collected[i] != want[i] {
			t.Fatalf("at index %d: got %q, want %q (all=%v)", i, collected[i], want[i], collected)
		}
	}
	if pages < 3 {
		t.Fatalf("expected multi-page traversal with pageSize=2, got %d page(s)", pages)
	}
}
