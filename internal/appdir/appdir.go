// Package appdir 定位 IpacPanel 的应用根目录.
// 守护进程与面板进程必须独立得出同一结果, 因此探测逻辑集中在此.
package appdir

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Detect 返回应用根目录: 优先可执行文件所在目录, 源码结构下回退到当前工作目录.
// 不信任任意工作目录中的 data 目录, 避免从可写目录启动时被预置的配置接管.
func Detect() string {
	exeDir := executableDir()
	wd := workingDir()
	root := detectRoot(exeDir, wd)
	if !sameDir(root, wd) && hasDataConfig(wd) {
		log.Printf("工作目录 %q 下存在面板数据, 当前应用根目录为 %q, 请确认数据位置", wd, root)
	}
	return root
}

func sameDir(a string, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false
	}
	return a == filepath.Clean(resolved)
}

func detectRoot(exeDir string, wd string) string {
	if exeDir != "" && looksLikeBaseDir(exeDir) {
		return exeDir
	}
	if looksLikeSourceTree(wd) {
		return wd
	}
	if exeDir != "" {
		return exeDir
	}
	if wd != "" {
		return wd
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

func workingDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return cleanDir(wd)
}

func executableDir() string {
	exePath, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, resolveErr := filepath.EvalSymlinks(exePath); resolveErr == nil {
		exePath = resolved
	}
	return cleanDir(filepath.Dir(exePath))
}

func cleanDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

func looksLikeBaseDir(dir string) bool {
	return looksLikeSourceTree(dir) || hasDataConfig(dir)
}

func hasDataConfig(dir string) bool {
	if dir == "" {
		return false
	}
	for _, name := range []string{"config.yml", "auth.yml", "instances.yml"} {
		if pathExists(filepath.Join(dir, "data", name)) {
			return true
		}
	}
	return false
}

func looksLikeSourceTree(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" || !pathExists(filepath.Join(dir, "go.mod")) {
		return false
	}
	return pathExists(filepath.Join(dir, "controller", "src")) || pathExists(filepath.Join(dir, "src"))
}

func pathExists(path string) bool {
	_, err := os.Stat(strings.TrimSpace(path))
	return err == nil
}
