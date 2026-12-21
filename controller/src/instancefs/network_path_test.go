package instancefs

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	cfg "IpacPanel/controller/src/config"
	process "IpacPanel/controller/src/process"
)

func TestResolveFileListJumpPathAcceptsAbsolutePathWithinRoot(t *testing.T) {
	root := t.TempDir()
	sp := &process.InstanceProcess{Ins: cfg.Instance{Name: "jump-probe", Path: root}}

	gotRoot, rel, err := ResolveFileListJumpPath(sp, filepath.Clean(root))
	if err != nil || rel != "" || gotRoot != filepath.Clean(root) {
		t.Fatalf("root jump = (%q, %q, %v), want (%q, \"\", nil)", gotRoot, rel, err, filepath.Clean(root))
	}

	gotRoot, rel, err = ResolveFileListJumpPath(sp, filepath.Join(root, "sub"))
	if err != nil || rel != "sub" || gotRoot != filepath.Clean(root) {
		t.Fatalf("sub jump = (%q, %q, %v), want (%q, \"sub\", nil)", gotRoot, rel, err, filepath.Clean(root))
	}
}

func TestResolveFileListJumpPathRejectsUNCWithoutNetworkIO(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("UNC 路径仅在 Windows 上会触发网络访问")
	}
	root := t.TempDir()
	sp := &process.InstanceProcess{Ins: cfg.Instance{Name: "jump-probe", Path: root}}

	targets := []string{
		`\\192.0.2.1\share\file.txt`,
		`//192.0.2.1/share/file.txt`,
		`\\?\UNC\192.0.2.1\share\file.txt`,
	}
	for _, target := range targets {
		start := time.Now()
		_, _, err := ResolveFileListJumpPath(sp, target)
		elapsed := time.Since(start)
		if !errors.Is(err, ErrPathOutsideInstanceRoot) {
			t.Fatalf("jump path %q error = %v, want %v", target, err, ErrPathOutsideInstanceRoot)
		}
		if elapsed > 5*time.Second {
			t.Fatalf("jump path %q blocked for %v, network path was resolved before rejection", target, elapsed)
		}
	}
}
