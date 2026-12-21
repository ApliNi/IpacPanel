package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectRootPriority(t *testing.T) {
	exeData := t.TempDir()
	writeFile(t, filepath.Join(exeData, "data", "config.yml"), "")
	exePlain := t.TempDir()
	source := t.TempDir()
	writeFile(t, filepath.Join(source, "go.mod"), "module probe\n")
	if err := os.MkdirAll(filepath.Join(source, "controller", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	wdData := t.TempDir()
	writeFile(t, filepath.Join(wdData, "data", "config.yml"), "")

	cases := []struct {
		name string
		exe  string
		wd   string
		want string
	}{
		{"executable data wins", exeData, source, exeData},
		{"executable data wins over working dir data", exeData, wdData, exeData},
		{"source working dir fallback", exePlain, source, source},
		{"working dir data is ignored", exePlain, wdData, exePlain},
		{"empty executable falls back to working dir", "", wdData, wdData},
		{"both empty", "", "", "."},
	}
	for _, tc := range cases {
		if got := detectRoot(tc.exe, tc.wd); got != tc.want {
			t.Errorf("%s: detectRoot(%q, %q) = %q, want %q", tc.name, tc.exe, tc.wd, got, tc.want)
		}
	}
}

func TestSameDirResolvesSymlink(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if !sameDir(target, link) {
		t.Fatal("symlink must resolve to the same directory")
	}
	if sameDir(target, t.TempDir()) {
		t.Fatal("different directories must not be considered equal")
	}
	if !sameDir("", "") {
		t.Fatal("empty paths must be equal")
	}
}

func TestLooksLikeBaseDirRequiresConfigOrSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if looksLikeBaseDir(dir) {
		t.Fatal("empty data dir without config must not be treated as base dir")
	}

	if err := os.WriteFile(filepath.Join(dir, "data", "config.yml"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if !looksLikeBaseDir(dir) {
		t.Fatal("data/config.yml must mark the base dir")
	}
}

func TestLooksLikeSourceTree(t *testing.T) {
	dir := t.TempDir()
	if looksLikeSourceTree(dir) {
		t.Fatal("empty dir must not look like source tree")
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module probe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "controller", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !looksLikeSourceTree(dir) {
		t.Fatal("go.mod with controller/src must look like source tree")
	}
}
