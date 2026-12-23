package instancefs

import (
	cfg "IpacPanel/controller/src/config"
	"IpacPanel/controller/src/msg"
	process "IpacPanel/controller/src/process"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

const (
	maxFileNameLen     = 255
	maxFilePathTextLen = 4096
)

type SafePath struct {
	absPath  string
	relSlash string
}

func (p SafePath) AbsPath() string {
	return p.absPath
}

func (p SafePath) RelSlash() string {
	return p.relSlash
}

func (fs *InstanceFS) Resolve(relativePath string) (SafePath, error) {
	if fs == nil || strings.TrimSpace(fs.rootPath) == "" {
		return SafePath{}, errors.New(msg.InstanceNotFound)
	}

	relativePath = strings.TrimSpace(relativePath)
	if textTooLong(relativePath, maxFilePathTextLen) {
		return SafePath{}, errors.New(msg.PathTooLong)
	}
	if strings.ContainsRune(relativePath, '\x00') {
		return SafePath{}, ErrPathOutsideInstanceRoot
	}
	if runtime.GOOS == "windows" && strings.Contains(relativePath, ":") {
		return SafePath{}, ErrPathOutsideInstanceRoot
	}
	if relativePath != "" {
		osPath := strings.ReplaceAll(relativePath, "\\", string(filepath.Separator))
		osPath = strings.ReplaceAll(osPath, "/", string(filepath.Separator))
		if filepath.IsAbs(osPath) || IsWindowsAbsolutePath(relativePath) || strings.HasPrefix(relativePath, "/") || strings.HasPrefix(relativePath, "\\") {
			return SafePath{}, ErrPathOutsideInstanceRoot
		}
	}

	normalizedRelative := NormalizeRelativeFilePath(relativePath)
	if HasWindowsReservedDeviceComponent(normalizedRelative) {
		return SafePath{}, ErrPathOutsideInstanceRoot
	}
	cleanRoot := cleanAbsPath(fs.rootPath)
	targetPath := cleanRoot
	if normalizedRelative != "" {
		targetPath = filepath.Join(cleanRoot, normalizedRelative)
	}
	targetPath = filepath.Clean(targetPath)

	relToRoot, err := filepath.Rel(cleanRoot, targetPath)
	if err != nil {
		return SafePath{}, err
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return SafePath{}, ErrPathOutsideInstanceRoot
	}

	relSlash := ""
	if relToRoot != "." {
		relSlash = filepath.ToSlash(relToRoot)
	}
	return SafePath{absPath: targetPath, relSlash: relSlash}, nil
}

func (fs *InstanceFS) ResolveRequired(relativePath string) (SafePath, error) {
	safePath, err := fs.Resolve(relativePath)
	if err != nil {
		return SafePath{}, &PathAccessError{Kind: PathAccessErrorResolve, Err: err}
	}
	if safePath.RelSlash() == "" {
		return SafePath{}, &PathAccessError{Kind: PathAccessErrorRequired, Err: errors.New(msg.FilePathRequired)}
	}
	return safePath, nil
}

func (fs *InstanceFS) ResolveRequiredWithinRoot(relativePath string) (SafePath, error) {
	safePath, err := fs.ResolveRequired(relativePath)
	if err != nil {
		return SafePath{}, err
	}
	if err := fs.ensureWithinRoot(safePath.AbsPath(), false); err != nil {
		return SafePath{}, &PathAccessError{Kind: PathAccessErrorWithinRoot, Err: err}
	}
	return safePath, nil
}

func (fs *InstanceFS) ResolveRequiredExisting(relativePath string) (SafePath, os.FileInfo, error) {
	safePath, err := fs.ResolveRequired(relativePath)
	if err != nil {
		return SafePath{}, nil, err
	}
	info, err := os.Stat(safePath.AbsPath())
	if err != nil {
		return SafePath{}, nil, &PathAccessError{Kind: PathAccessErrorStat, Err: err}
	}
	if err := fs.ensureWithinRoot(safePath.AbsPath(), false); err != nil {
		return SafePath{}, nil, &PathAccessError{Kind: PathAccessErrorWithinRoot, Err: err}
	}
	return safePath, info, nil
}

func (fs *InstanceFS) ResolveRequiredExistingFile(relativePath string) (SafePath, os.FileInfo, error) {
	safePath, info, err := fs.ResolveRequiredExisting(relativePath)
	if err != nil {
		return SafePath{}, nil, err
	}
	if info.IsDir() {
		return SafePath{}, nil, &PathAccessError{Kind: PathAccessErrorDirectory, Err: errors.New(msg.TargetIsDirectory)}
	}
	return safePath, info, nil
}

func (fs *InstanceFS) ResolveNewChild(parentRelativePath string, name string) (SafePath, SafePath, error) {
	name, err := EnsureFileName(name)
	if err != nil {
		return SafePath{}, SafePath{}, err
	}
	parentPath, err := fs.Resolve(parentRelativePath)
	if err != nil {
		return SafePath{}, SafePath{}, err
	}
	parentInfo, err := os.Stat(parentPath.AbsPath())
	if err != nil {
		return SafePath{}, SafePath{}, err
	}
	if !parentInfo.IsDir() {
		return SafePath{}, SafePath{}, errors.New(msg.PathNotDirectory)
	}
	if err := fs.ensureWithinRoot(parentPath.AbsPath(), false); err != nil {
		return SafePath{}, SafePath{}, err
	}
	childAbsPath := filepath.Join(parentPath.AbsPath(), name)
	if err := fs.ensureWithinRoot(childAbsPath, true); err != nil {
		return SafePath{}, SafePath{}, err
	}
	childRelPath := name
	if parentPath.RelSlash() != "" {
		childRelPath = parentPath.RelSlash() + "/" + name
	}
	return parentPath, SafePath{absPath: childAbsPath, relSlash: childRelPath}, nil
}

func (fs *InstanceFS) ensureWithinRoot(targetPath string, parentOnly bool) error {
	if fs == nil || strings.TrimSpace(fs.rootPath) == "" {
		return errors.New(msg.InstanceNotFound)
	}
	scope, err := NewRootScope(fs.rootPath)
	if err != nil {
		return err
	}
	return scope.EnsureWithinRoot(targetPath, parentOnly)
}

func stripExtendedLengthPrefix(p string) string {
	p = strings.TrimSpace(p)
	if runtime.GOOS != "windows" {
		return p
	}
	if len(p) >= 8 && strings.EqualFold(strings.ReplaceAll(p[:8], "/", `\`), `\\?\UNC\`) {
		return `\\` + p[8:]
	}
	if len(p) >= 4 && strings.ReplaceAll(p[:4], "/", `\`) == `\\?\` {
		return p[4:]
	}
	return p
}

func cleanAbsPath(p string) string {
	p = stripExtendedLengthPrefix(p)
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		if abs, err := filepath.Abs(clean); err == nil {
			clean = filepath.Clean(stripExtendedLengthPrefix(abs))
		}
	}
	return clean
}

func relativePathWithinBase(basePath string, targetPath string) (string, bool) {
	if basePath == "" || targetPath == "" {
		return "", false
	}
	rel, err := filepath.Rel(basePath, targetPath)
	if err != nil {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

func IsPathWithinRoot(rootPath string, targetPath string) bool {
	_, ok := relativePathWithinBase(cleanAbsPath(rootPath), cleanAbsPath(targetPath))
	return ok
}

func SameCleanPath(a string, b string) bool {
	cleanA := cleanAbsPath(a)
	cleanB := cleanAbsPath(b)
	if cleanA == cleanB {
		return true
	}
	if cleanA == "" || cleanB == "" {
		return false
	}
	rel, err := filepath.Rel(cleanA, cleanB)
	return err == nil && rel == "."
}

func hasNonLeadingDotDot(p string) bool {
	p = stripExtendedLengthPrefix(p)
	if p == "" {
		return false
	}
	isAbs := filepath.IsAbs(p) || IsWindowsAbsolutePath(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`)
	normalized := strings.ReplaceAll(p, `\`, "/")
	seenNormal := isAbs
	for _, part := range strings.Split(normalized, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if seenNormal {
				return true
			}
			continue
		}
		seenNormal = true
	}
	return false
}

// RootScope 缓存一次 root 解析结果, 供同一批操作内反复复用.
// 创建时完成 root 路径合法性与 EvalSymlinks 解析, 之后的方法不再重复解析 root,
// 但目标侧的 Lstat/EvalSymlinks 安全校验全部保留.
type RootScope struct {
	rootPath  string
	cleanRoot string
	rootReal  string
}

// NewRootScope 创建 RootScope, 解析一次 root 的真实路径.
func NewRootScope(rootPath string) (*RootScope, error) {
	if strings.ContainsRune(rootPath, '\x00') || hasNonLeadingDotDot(rootPath) {
		return nil, ErrPathOutsideInstanceRoot
	}
	cleanRoot := cleanAbsPath(rootPath)
	rootReal, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		return nil, fmt.Errorf(msg.InstanceRootPathInvalidFmt, err)
	}
	return &RootScope{rootPath: rootPath, cleanRoot: cleanRoot, rootReal: cleanAbsPath(rootReal)}, nil
}

// RootScope 用实例 root 构建 RootScope.
func (fs *InstanceFS) RootScope() (*RootScope, error) {
	if fs == nil {
		return nil, errors.New(msg.InstanceNotFound)
	}
	return NewRootScope(fs.rootPath)
}

// RootPath 返回构建时的原始 root 路径.
func (s *RootScope) RootPath() string {
	if s == nil {
		return ""
	}
	return s.rootPath
}

// alignRel 完成目标侧合法性检查并把目标对齐到 root (原始路径或真实路径),
// 返回相对 root 的 rel (可能为 "."). root 已由 RootScope 缓存解析.
func (s *RootScope) alignRel(targetPath string) (string, error) {
	if strings.ContainsRune(targetPath, '\x00') || hasNonLeadingDotDot(targetPath) {
		return "", ErrPathOutsideInstanceRoot
	}
	if HasWindowsReservedDeviceComponent(targetPath) {
		return "", ErrPathOutsideInstanceRoot
	}
	cleanTarget := cleanAbsPath(targetPath)
	// 网络路径的 EvalSymlinks 会发起 SMB/WebDAV 连接, 目标越出网络根时直接拒绝, 避免被当成探测通道.
	if isWindowsNetworkPath(cleanTarget) {
		if _, within := relativePathWithinBase(s.cleanRoot, cleanTarget); !within {
			return "", ErrPathOutsideInstanceRoot
		}
	}
	if SameCleanPath(cleanTarget, s.cleanRoot) || SameCleanPath(cleanTarget, s.rootReal) {
		return ".", nil
	}
	if r, ok := relativePathWithinBase(s.cleanRoot, cleanTarget); ok {
		return r, nil
	}
	if r, ok := relativePathWithinBase(s.rootReal, cleanTarget); ok {
		return r, nil
	}
	matchedAncestor := ""
	for ancestor := cleanTarget; ancestor != ""; {
		if ancestorReal, evalErr := filepath.EvalSymlinks(ancestor); evalErr == nil {
			if SameCleanPath(ancestorReal, s.rootReal) {
				matchedAncestor = ancestor
			}
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			break
		}
		ancestor = parent
	}
	if matchedAncestor != "" {
		if r, ok := relativePathWithinBase(matchedAncestor, cleanTarget); ok {
			return r, nil
		}
	}
	return "", ErrPathOutsideInstanceRoot
}

// EnsureWithinRoot 校验目标真实路径位于 root 内, 等价于原 ensureWithinRoot.
func (s *RootScope) EnsureWithinRoot(targetPath string, parentOnly bool) error {
	checkPath := cleanAbsPath(targetPath)
	if parentOnly {
		checkPath = filepath.Dir(checkPath)
	}
	targetReal, err := filepath.EvalSymlinks(checkPath)
	if err != nil {
		return fmt.Errorf(msg.PathInvalidFmt, err)
	}
	if !IsPathWithinRoot(s.rootReal, targetReal) {
		return ErrPathOutsideInstanceRoot
	}
	return nil
}

// EnsurePathComponents 逐级校验目标路径组件 (对应原 EnsurePathComponentsWithinRoot).
func (s *RootScope) EnsurePathComponents(targetPath string, includeLeaf bool) error {
	rel, err := s.alignRel(targetPath)
	if err != nil {
		return err
	}
	return ensureComponentsFromRel(s.rootReal, rel, includeLeaf)
}

// EnsureDirectoryStepwise 逐级创建目录并校验, 对应原 EnsureDirectoryStepwise.
func (s *RootScope) EnsureDirectoryStepwise(dirPath string, mode os.FileMode) error {
	rel, err := s.alignRel(dirPath)
	if err != nil {
		return err
	}
	return ensureDirectoryStepwiseFromRel(s.rootReal, rel, mode)
}

// RelativeDeleteFailurePath 返回 path 相对 root 的 slash 路径, 用于删除失败记录.
func (s *RootScope) RelativeDeleteFailurePath(path string) string {
	if rel, err := s.alignRel(path); err == nil && rel != "." && rel != "" {
		return filepath.ToSlash(rel)
	}
	rootPath := filepath.Clean(s.rootPath)
	cleanPath := filepath.Clean(path)
	rel, err := filepath.Rel(rootPath, cleanPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Base(cleanPath)
	}
	return filepath.ToSlash(rel)
}

func alignPathWithinRoot(rootPath string, targetPath string) (cleanRootReal string, rel string, err error) {
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return "", "", err
	}
	rel, err = scope.alignRel(targetPath)
	if err != nil {
		return "", "", err
	}
	return scope.rootReal, rel, nil
}

func EnsureResolvedPathWithinInstanceRoot(sp *process.InstanceProcess, targetPath string) error {
	fs, err := NewFromProcess(sp)
	if err != nil {
		return err
	}
	return fs.ensureWithinRoot(targetPath, false)
}

func EnsureNewPathWithinInstanceRoot(sp *process.InstanceProcess, targetPath string) error {
	fs, err := NewFromProcess(sp)
	if err != nil {
		return err
	}
	return fs.ensureWithinRoot(targetPath, true)
}

func EnsurePathComponentsWithinRoot(rootPath string, targetPath string, includeLeaf bool) error {
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return err
	}
	return scope.EnsurePathComponents(targetPath, includeLeaf)
}

func ensureComponentsFromRel(cleanRootReal string, rel string, includeLeaf bool) error {
	if rel == "." {
		return nil
	}
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
	if len(parts) == 0 {
		return nil
	}
	limit := len(parts)
	if !includeLeaf {
		limit--
	}
	if limit <= 0 {
		return nil
	}
	current := cleanRootReal
	for i := range limit {
		part := parts[i]
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		if verifyErr := verifyExistingComponent(cleanRootReal, current, false); verifyErr != nil {
			if errors.Is(verifyErr, os.ErrNotExist) {
				continue
			}
			return verifyErr
		}
	}
	return nil
}

// EnsureDirectoryStepwise creates directory components one level at a time,
// verifying each level stays within root and does not traverse symlinks.
//
// This is a TOCTOU mitigation (not a full fix) against os.MkdirAll following
// symlinks that may have been concurrently swapped. A complete solution would
// require fd-based openat/no-follow primitives.
func EnsureDirectoryStepwise(rootPath string, dirPath string, mode os.FileMode) error {
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return err
	}
	return scope.EnsureDirectoryStepwise(dirPath, mode)
}

func ensureDirectoryStepwiseFromRel(cleanRootReal string, rel string, mode os.FileMode) error {
	if rel == "." {
		return nil
	}
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))

	current := cleanRootReal
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)

		if verifyErr := verifyExistingComponent(cleanRootReal, current, true); verifyErr == nil {
			continue
		} else if !errors.Is(verifyErr, os.ErrNotExist) {
			return verifyErr
		}
		if err := os.Mkdir(current, mode); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if verifyErr := verifyExistingComponent(cleanRootReal, current, true); verifyErr != nil {
			return verifyErr
		}
	}
	return nil
}

// verifyExistingComponent checks that an existing path component stays within the
// resolved root and is not a symlink. When requireDir is set the component must be
// a directory. Lstat and EvalSymlinks failures are reported as invalid paths.
func verifyExistingComponent(cleanRootReal string, componentPath string, requireDir bool) error {
	info, err := os.Lstat(componentPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return err
		}
		return fmt.Errorf(msg.PathInvalidFmt, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return ErrPathOutsideInstanceRoot
	}
	if requireDir && !info.IsDir() {
		return errors.New(msg.PathNotDirectory)
	}
	realPath, err := filepath.EvalSymlinks(componentPath)
	if err != nil {
		return fmt.Errorf(msg.PathInvalidFmt, err)
	}
	if !IsPathWithinRoot(cleanRootReal, realPath) {
		return ErrPathOutsideInstanceRoot
	}
	return nil
}

func NormalizeRelativeFilePath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	p = strings.TrimPrefix(p, "/")
	p = filepath.Clean(strings.ReplaceAll(p, "/", string(filepath.Separator)))
	if p == "." {
		return ""
	}
	return p
}

// isWindowsNetworkPath 判断路径是否为 UNC 或设备路径, 例如 \\server\share 与 \\.\device.
func isWindowsNetworkPath(p string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	p = strings.ReplaceAll(strings.TrimSpace(p), "/", `\`)
	return strings.HasPrefix(p, `\\`)
}

func IsWindowsAbsolutePath(p string) bool {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	if len(p) < 3 {
		return false
	}
	drive := p[0]
	if !((drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')) {
		return false
	}
	return p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func EnsureFileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New(msg.FileNameRequired)
	}
	if textTooLong(name, maxFileNameLen) {
		return "", errors.New(msg.FileNameTooLong)
	}
	if name == "." || name == ".." || strings.HasSuffix(name, ".") {
		return "", errors.New(msg.FileNameInvalid)
	}
	if cfg.IsWindowsReservedDeviceName(name) {
		return "", errors.New(msg.FileNameInvalid)
	}
	if strings.ContainsAny(name, `\\/:*?"<>|`) {
		return "", errors.New(msg.FileNameInvalidChars)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", errors.New(msg.FileNameInvalidChars)
		}
	}
	return name, nil
}

func HasWindowsReservedDeviceComponent(p string) bool {
	for _, part := range strings.FieldsFunc(p, func(r rune) bool {
		return r == '/' || r == '\\'
	}) {
		if cfg.IsWindowsReservedDeviceName(part) {
			return true
		}
	}
	return false
}

func textTooLong(value string, maxLen int) bool {
	return utf8.RuneCountInString(value) > maxLen
}
