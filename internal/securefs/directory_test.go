package securefs

import (
	"os"
	"path/filepath"
	"testing"

	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
)

func assertUnsafePath(t *testing.T, err error, wantPath, wantReason string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected UNSAFE_PATH (%s at %s), got nil", wantReason, wantPath)
	}
	ce := e.Safe(err)
	if ce.Code != "UNSAFE_PATH" {
		t.Fatalf("code = %q, want UNSAFE_PATH", ce.Code)
	}
	details, ok := ce.Details.(map[string]string)
	if !ok {
		t.Fatalf("expected string-map details, got %T (%v)", ce.Details, ce.Details)
	}
	if details["path"] != wantPath || details["reason"] != wantReason {
		t.Fatalf("details = %v, want path=%q reason=%q", details, wantPath, wantReason)
	}
}

func TestAncestorChecks(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	_ = os.Chmod(dir, 0700)
	parent := filepath.Join(dir, "parent")
	child := filepath.Join(parent, "private")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Directory(child, true, false); err != nil {
		t.Fatal(err)
	}
	assertUnsafePath(t, Directory("relative/path", true, false), "relative/path", "path_not_absolute_or_clean")
	missing := filepath.Join(parent, "missing")
	assertUnsafePath(t, Directory(missing, true, false), missing, "directory_missing")

	regular := filepath.Join(parent, "regular")
	if err := os.WriteFile(regular, []byte("secret-content-must-not-leak"), 0600); err != nil {
		t.Fatal(err)
	}
	assertUnsafePath(t, Directory(regular, true, false), regular, "not_directory")

	if err := os.Chmod(child, 0750); err != nil {
		t.Fatal(err)
	}
	assertUnsafePath(t, Directory(child, true, false), child, "private_directory_permissions")
	_ = os.Chmod(child, 0700)

	if err := os.Chmod(parent, 0777); err != nil {
		t.Fatal(err)
	}
	assertUnsafePath(t, Directory(child, true, false), parent, "group_or_world_writable")

	_ = os.Chmod(parent, 0700)
	alias := filepath.Join(dir, "alias")
	_ = os.Symlink(parent, alias)
	assertUnsafePath(t, Directory(filepath.Join(alias, "private"), true, false), alias, "symlink")
}
