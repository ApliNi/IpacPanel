package instancefs

import (
	"path/filepath"
	"runtime"
	"strings"
)

// NormalizePathForCompare 返回可在当前平台做同一性比较的规范化路径.
func NormalizePathForCompare(path string) string {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// SamePath 判断两个路径是否指向同一位置.
func SamePath(left string, right string) bool {
	return NormalizePathForCompare(left) == NormalizePathForCompare(right)
}
