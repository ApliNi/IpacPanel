// Package appdir 定位 IpacPanel 的应用根目录.
// 守护进程与面板进程必须独立得出同一结果, 因此探测逻辑集中在此.
package appdir

import (
	"os"
	"path/filepath"
	"strings"
)

// Detect 返回应用根目录: 优先当前工作目录, 其次可执行文件所在目录.
func Detect() string {
	wd, err := os.Getwd()
	if err == nil {
		wd = strings.TrimSpace(wd)
		if wd != "" {
			wd = filepath.Clean(wd)
			if looksLikeBaseDir(wd) {
				return wd
			}
		}
	}

	exePath, err := os.Executable()
	if err == nil {
		if resolved, resolveErr := filepath.EvalSymlinks(exePath); resolveErr == nil {
			exePath = resolved
		}
		dir := strings.TrimSpace(filepath.Dir(exePath))
		if dir != "" {
			dir = filepath.Clean(dir)
			if looksLikeBaseDir(dir) {
				return dir
			}
			return dir
		}
	}
	if wd != "" {
		return filepath.Clean(wd)
	}
	return "."
}

// Resolve 将 path 解析为相对 root 的绝对路径; 空路径返回 root 本身.
func Resolve(root string, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return filepath.Clean(root)
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(root, path))
}

func looksLikeBaseDir(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	if pathExists(filepath.Join(dir, "data")) {
		return true
	}
	if !pathExists(filepath.Join(dir, "go.mod")) {
		return false
	}
	return pathExists(filepath.Join(dir, "controller", "src")) || pathExists(filepath.Join(dir, "src"))
}

func pathExists(path string) bool {
	_, err := os.Stat(strings.TrimSpace(path))
	return err == nil
}
