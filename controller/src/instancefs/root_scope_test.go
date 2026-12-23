package instancefs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func mustWriteTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestRootScopeRejectsEscape(t *testing.T) {
	root := t.TempDir()
	scope, err := NewRootScope(root)
	if err != nil {
		t.Fatalf("NewRootScope: %v", err)
	}
	inside := filepath.Join(root, "a.txt")
	mustWriteTestFile(t, inside, []byte("ok"))
	if err := scope.EnsurePathComponents(inside, true); err != nil {
		t.Fatalf("inside path should pass: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "a.txt")
	mustWriteTestFile(t, outside, []byte("nope"))
	if err := scope.EnsurePathComponents(outside, true); !errors.Is(err, ErrPathOutsideInstanceRoot) {
		t.Fatalf("outside path error = %v, want ErrPathOutsideInstanceRoot", err)
	}
	if err := scope.EnsureWithinRoot(outside, false); !errors.Is(err, ErrPathOutsideInstanceRoot) {
		t.Fatalf("EnsureWithinRoot outside = %v, want ErrPathOutsideInstanceRoot", err)
	}
}

func TestRootScopeRejectsSymlinkComponent(t *testing.T) {
	root := t.TempDir()
	outsideDir := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(outsideDir, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	mustWriteTestFile(t, filepath.Join(outsideDir, "secret.txt"), []byte("secret"))

	scope, err := NewRootScope(root)
	if err != nil {
		t.Fatalf("NewRootScope: %v", err)
	}
	target := filepath.Join(link, "secret.txt")
	if err := scope.EnsurePathComponents(target, true); !errors.Is(err, ErrPathOutsideInstanceRoot) {
		t.Fatalf("symlink component error = %v, want ErrPathOutsideInstanceRoot", err)
	}
}

func TestRootScopeCopyCanceledContext(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src.txt")
	mustWriteTestFile(t, src, []byte("hello"))
	dst := filepath.Join(root, "dst.txt")

	scope, err := NewRootScope(root)
	if err != nil {
		t.Fatalf("NewRootScope: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := scope.CopyFileAtomic(ctx, src, dst, 0644, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("copy canceled error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dst should not exist after canceled copy, stat err = %v", err)
	}
}

func TestRootScopeCopyRenameRemove(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src.txt")
	mustWriteTestFile(t, src, []byte("payload"))
	dst := filepath.Join(root, "sub", "dst.txt")

	scope, err := NewRootScope(root)
	if err != nil {
		t.Fatalf("NewRootScope: %v", err)
	}
	if err := scope.CopyFileAtomic(context.Background(), src, dst, 0644, false); err != nil {
		t.Fatalf("CopyFileAtomic: %v", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "payload" {
		t.Fatalf("copied content = (%q, %v), want payload", got, err)
	}

	renamed := filepath.Join(root, "sub", "renamed.txt")
	if err := scope.RenameFileOnly(dst, renamed, false); err != nil {
		t.Fatalf("RenameFileOnly: %v", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old dst should be gone: %v", err)
	}
	if got, err := os.ReadFile(renamed); err != nil || string(got) != "payload" {
		t.Fatalf("renamed content = (%q, %v), want payload", got, err)
	}

	if err := scope.RemoveFile(renamed); err != nil {
		t.Fatalf("RemoveFile: %v", err)
	}
	if _, err := os.Stat(renamed); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed file should be gone: %v", err)
	}
}

func TestRootScopeRemoveDirectories(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "tree", "child")
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	mustWriteTestFile(t, filepath.Join(nested, "f.txt"), []byte("x"))

	scope, err := NewRootScope(root)
	if err != nil {
		t.Fatalf("NewRootScope: %v", err)
	}
	if err := scope.RemoveEmptyDirectory(nested); err == nil {
		t.Fatalf("RemoveEmptyDirectory should fail on non-empty dir")
	}
	if err := scope.RemoveAllBestEffort(filepath.Join(root, "tree")); err != nil {
		t.Fatalf("RemoveAllBestEffort: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tree")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tree should be removed: %v", err)
	}
}

func TestNewRootScopeInvalidRoot(t *testing.T) {
	if _, err := NewRootScope(filepath.Join(t.TempDir(), "missing-root")); err == nil {
		t.Fatalf("NewRootScope should fail for missing root")
	}
}
