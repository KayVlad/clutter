package share

import (
	"path/filepath"
	"testing"
	"time"
)

func TestShareCreateLookupExpiryPasswordAndRevoke(t *testing.T) {
	p := filepath.Join(t.TempDir(), "shares.json")
	mgr := NewManager(p)

	s, err := mgr.Create("photos/pic.jpg", false, "admin", 24, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := mgr.GetValid(s.Token); !ok || got.Path != "photos/pic.jpg" || got.IsDir {
		t.Fatalf("expected valid file share, got ok=%v share=%+v", ok, got)
	}

	// Folder share with password protection
	fs, err := mgr.Create("photos/trip", true, "admin", 168, "secret123")
	if err != nil {
		t.Fatal(err)
	}
	if !fs.IsDir || !fs.RequiresPassword() || fs.CheckPassword("wrong") || !fs.CheckPassword("secret123") {
		t.Fatalf("folder password share check failed: %+v", fs)
	}

	// Reload from disk
	mgr2 := NewManager(p)
	if got, ok := mgr2.GetValid(fs.Token); !ok || !got.IsDir || !got.CheckPassword("secret123") {
		t.Fatalf("share did not persist across reload: ok=%v got=%+v", ok, got)
	}

	// Non-creator non-admin cannot revoke
	if err := mgr2.Revoke(s.Token, "bob", false); err != ErrForbidden {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
	if err := mgr2.Revoke(s.Token, "admin", true); err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	if _, ok := mgr2.GetValid(s.Token); ok {
		t.Fatal("revoked share should no longer be valid")
	}

	// Expired check
	past := time.Now().Add(-1 * time.Hour).UnixMilli()
	expired := Share{Token: "exp", Path: "a.txt", ExpiresAt: &past}
	if !expired.IsExpired(time.Now()) {
		t.Fatal("expected expired share to report IsExpired=true")
	}
}
