package api

import (
	"os"
	"path/filepath"
	"testing"

	"IpacPanel/controller/src/instancefs"
)

func TestFileBatchExcludeMatcherSemantics(t *testing.T) {
	root := filepath.Clean(string(filepath.Separator) + filepath.Join("tmp", "ipac-batch-test"))
	dirRule := filepath.Join(root, "dir")
	exactFile := filepath.Join(root, "exact.txt")
	similarDir := filepath.Join(root, "dir-other")

	matcher := newFileBatchExcludeMatcherFromAbsoluteRules([]instancefs.FileRule{
		{Path: dirRule, IsDir: true},
		{Path: exactFile, IsDir: false},
	})

	if matcher.empty() {
		t.Fatalf("matcher should not be empty")
	}

	cases := []struct {
		name  string
		path  string
		isDir bool
		want  bool
	}{
		{"exact dir itself", dirRule, true, true},
		{"direct child file", filepath.Join(dirRule, "a.txt"), false, true},
		{"nested child dir", filepath.Join(dirRule, "sub"), true, true},
		{"nested child file", filepath.Join(dirRule, "sub", "b.txt"), false, true},
		{"prefix-similar sibling dir", filepath.Join(similarDir, "c.txt"), false, false},
		{"prefix-similar sibling dir itself", similarDir, true, false},
		{"exact file", exactFile, false, true},
		{"exact file as dir flag mismatch", exactFile, true, false},
		{"unrelated path", filepath.Join(root, "other.txt"), false, false},
		{"root path", root, true, false},
	}
	for _, tc := range cases {
		if got := matcher.excludes(tc.path, tc.isDir); got != tc.want {
			t.Errorf("%s: excludes(%q, %v) = %v, want %v", tc.name, tc.path, tc.isDir, got, tc.want)
		}
	}
}

func TestFileBatchExcludeMatcherEmpty(t *testing.T) {
	matcher := newFileBatchExcludeMatcherFromAbsoluteRules(nil)
	if !matcher.empty() {
		t.Fatalf("matcher from no rules should be empty")
	}
	if matcher.excludes("/anything/x", false) {
		t.Fatalf("empty matcher should not exclude anything")
	}
}

func TestCopyDuplicateResolverIncrements(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(base, []byte("x"), 0644); err != nil {
		t.Fatalf("create base: %v", err)
	}
	resolver := newCopyDuplicateResolver()
	first, err := resolver.resolve(base)
	if err != nil {
		t.Fatalf("resolve first: %v", err)
	}
	if first != filepath.Join(dir, "file_1.txt") {
		t.Fatalf("first duplicate = %q, want file_1.txt", first)
	}
	// 模拟已占用 file_1, 下一次应记录并命中 file_2.
	if err := os.WriteFile(first, []byte("x"), 0644); err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := resolver.resolve(base)
	if err != nil {
		t.Fatalf("resolve second: %v", err)
	}
	if second != filepath.Join(dir, "file_2.txt") {
		t.Fatalf("second duplicate = %q, want file_2.txt", second)
	}
}

func TestMoveDirectoryWithinRootFast(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "file.txt"), []byte("payload"), 0644); err != nil {
		t.Fatalf("write src file: %v", err)
	}
	dst := filepath.Join(root, "dst")

	scope, err := instancefs.NewRootScope(root)
	if err != nil {
		t.Fatalf("NewRootScope: %v", err)
	}
	renamed, err := moveDirectoryWithinRootFast(scope, src, dst)
	if err != nil || !renamed {
		t.Fatalf("moveDirectoryWithinRootFast = (%v, %v), want (true, nil)", renamed, err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("source should be gone: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "sub", "file.txt"))
	if err != nil || string(got) != "payload" {
		t.Fatalf("moved content = (%q, %v), want payload", got, err)
	}
}
