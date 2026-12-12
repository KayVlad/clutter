package auth

import (
	"path/filepath"
	"testing"
)

func TestFolderPermissionInheritanceAndAdminSelfHide(t *testing.T) {
	// Regular user with access to "photos" and "docs/shared", but denied "photos/private"
	alice := &User{
		Username:       "alice",
		Role:           RoleUser,
		CanEdit:        false,
		AllAccess:      false,
		AllowedFolders: []string{"photos", "docs/shared"},
		DeniedFolders:  []string{"photos/private"},
	}

	if alice.HasDirAccess("") {
		t.Fatal("alice should not have root access")
	}
	if !alice.HasDirAccess("photos") || !alice.HasDirAccess("photos/trip/2026") {
		t.Fatal("permission on photos must grant photos and its children")
	}
	if alice.HasDirAccess("photos/private") || alice.HasDirAccess("photos/private/deep") {
		t.Fatal("denied subfolder and its children must be blocked")
	}
	if !alice.IsDirVisible("docs") {
		t.Fatal("ancestor dir docs should be visible to reach docs/shared")
	}
	if alice.HasDirAccess("docs") {
		t.Fatal("alice must not have direct file access in docs itself")
	}
	if alice.IsDirVisible("clips") {
		t.Fatal("unpermitted folder clips must not be visible at all")
	}

	// Admin who hides "secret" from himself while keeping allAccess=true
	admin := &User{
		Username:       "admin",
		Role:           RoleAdmin,
		CanEdit:        true,
		AllAccess:      true,
		AllowedFolders: []string{},
		DeniedFolders:  []string{"secret"},
	}
	if !admin.HasDirAccess("photos") {
		t.Fatal("admin should see non-denied folders")
	}
	if admin.HasDirAccess("secret") || admin.HasDirAccess("secret/sub") || admin.IsDirVisible("secret") {
		t.Fatal("admin hiding secret from himself must hide secret and its children")
	}
}

func TestUserStoreCRUDAndPersistence(t *testing.T) {
	usersFile := filepath.Join(t.TempDir(), "users.json")
	store, err := NewUserStore(usersFile, "admin", "adminpass")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Authenticate("admin", "adminpass"); !ok {
		t.Fatal("seeded admin auth failed")
	}
	if _, err := store.Create("bob", "bobpass", RoleUser, false, false, []string{"photos"}, nil); err != nil {
		t.Fatalf("create bob failed: %v", err)
	}
	if err := store.Delete("admin"); err != ErrLastAdmin {
		t.Fatalf("expected ErrLastAdmin deleting sole admin, got %v", err)
	}

	// Reload from disk and verify persistence
	store2, err := NewUserStore(usersFile, "admin", "different")
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := store2.Authenticate("bob", "bobpass"); !ok || !u.HasDirAccess("photos/trip") {
		t.Fatalf("reloaded bob auth/perms failed: ok=%v u=%+v", ok, u)
	}
}
