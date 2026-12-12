package upload

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestResumableChunkedUploadAndResume(t *testing.T) {
	staging := t.TempDir()
	dataDir := t.TempDir()
	mgr := NewManager(staging)

	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	part1 := payload[:16]
	part2 := payload[16:]

	// 1. Init session
	sess, resumed, err := mgr.Init("admin", "docs", "big.txt", int64(len(payload)), 123456)
	if err != nil || resumed || sess.Offset != 0 {
		t.Fatalf("unexpected init: sess=%+v resumed=%v err=%v", sess, resumed, err)
	}

	// 2. Upload first chunk
	sess, err = mgr.AppendChunk(sess.ID, "admin", 0, bytes.NewReader(part1))
	if err != nil || sess.Offset != int64(len(part1)) {
		t.Fatalf("chunk 1 failed: sess=%+v err=%v", sess, err)
	}

	// 3. Simulate client reconnect / re-init same file -> automatically resumes from offset 16!
	sess2, resumed2, err := mgr.Init("admin", "docs", "big.txt", int64(len(payload)), 123456)
	if err != nil || !resumed2 || sess2.ID != sess.ID || sess2.Offset != int64(len(part1)) {
		t.Fatalf("expected resume at offset %d, got sess=%+v resumed=%v err=%v", len(part1), sess2, resumed2, err)
	}

	// 4. Reject out-of-sync offset
	if _, err := mgr.AppendChunk(sess2.ID, "admin", 0, bytes.NewReader(part2)); err != ErrOffsetMismatch {
		t.Fatalf("expected ErrOffsetMismatch, got %v", err)
	}

	// 5. Upload remaining chunk & complete
	if _, err := mgr.AppendChunk(sess2.ID, "admin", sess2.Offset, bytes.NewReader(part2)); err != nil {
		t.Fatalf("chunk 2 failed: %v", err)
	}
	entry, err := mgr.Complete(sess2.ID, "admin", dataDir)
	if err != nil || entry.Path != "docs/big.txt" {
		t.Fatalf("complete failed: entry=%+v err=%v", entry, err)
	}
	got, err := os.ReadFile(filepath.Join(dataDir, "docs", "big.txt"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("final file content mismatch: got=%q err=%v", string(got), err)
	}
}
