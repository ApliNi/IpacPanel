package instancefs

import (
	"IpacPanel/controller/src/atomic/file"
	"IpacPanel/controller/src/compat"
	"IpacPanel/controller/src/msg"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// copyBufferPool 复用 1MB 复制缓冲, 避免批量复制时反复分配大块内存.
var copyBufferPool = sync.Pool{
	New: func() any {
		buf := make([]byte, 1024*1024)
		return &buf
	},
}

func acquireCopyBuffer() *[]byte {
	buf := copyBufferPool.Get().(*[]byte)
	return buf
}

func releaseCopyBuffer(buf *[]byte) {
	copyBufferPool.Put(buf)
}

func (s *RootScope) prepareAtomicTarget(targetPath string) error {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return errors.New(msg.TargetPathEmpty)
	}
	if err := s.EnsurePathComponents(targetPath, false); err != nil {
		return err
	}
	dir := filepath.Dir(targetPath)
	if dir == "" {
		dir = "."
	}
	return s.EnsureDirectoryStepwise(dir, 0755)
}

func OpenAtomicTempFileWithinRoot(rootPath string, targetPath string, mode os.FileMode) (*os.File, string, error) {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return nil, "", errors.New(msg.TargetPathEmpty)
	}
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return nil, "", err
	}
	return scope.OpenAtomicTempFile(targetPath, mode)
}

// OpenAtomicTempFile 在目标目录创建临时文件, 并校验临时文件路径位于 root 内.
func (s *RootScope) OpenAtomicTempFile(targetPath string, mode os.FileMode) (*os.File, string, error) {
	targetPath = strings.TrimSpace(targetPath)
	if err := s.prepareAtomicTarget(targetPath); err != nil {
		return nil, "", err
	}
	tmp, tmpPath, err := file.OpenTempForTarget(targetPath, mode)
	if err != nil {
		return nil, "", err
	}
	if err := s.EnsurePathComponents(tmpPath, true); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return nil, "", err
	}
	return tmp, tmpPath, nil
}

func (s *RootScope) checkAtomicTarget(tempPath string, targetPath string) (os.FileInfo, error) {
	tempPath = strings.TrimSpace(tempPath)
	targetPath = strings.TrimSpace(targetPath)
	if tempPath == "" || targetPath == "" {
		return nil, errors.New(msg.TempPathAndTargetPathRequired)
	}
	if err := s.EnsurePathComponents(tempPath, true); err != nil {
		return nil, err
	}
	if err := s.EnsurePathComponents(targetPath, false); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(targetPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, ErrPathOutsideInstanceRoot
		}
		if info.IsDir() {
			return nil, ErrUploadTargetIsDirectory
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.Lstat(tempPath)
}

// CommitAtomicTempFileWithinRoot renames a prepared temp file onto its target within root.
// committed reports whether the rename already took effect, so callers can keep state that
// reflects the on-disk result even when a later verification step fails.
func CommitAtomicTempFileWithinRoot(rootPath string, tempPath string, targetPath string, overwrite bool) (bool, error) {
	tempPath = strings.TrimSpace(tempPath)
	targetPath = strings.TrimSpace(targetPath)
	if tempPath == "" || targetPath == "" {
		return false, errors.New(msg.TempPathAndTargetPathRequired)
	}
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return false, err
	}
	return scope.CommitAtomicTempFile(tempPath, targetPath, overwrite)
}

// CommitAtomicTempFile 将临时文件原子提交到目标位置并校验.
func (s *RootScope) CommitAtomicTempFile(tempPath string, targetPath string, overwrite bool) (bool, error) {
	tempPath = strings.TrimSpace(tempPath)
	targetPath = strings.TrimSpace(targetPath)
	tempInfo, err := s.checkAtomicTarget(tempPath, targetPath)
	if err != nil {
		return false, err
	}
	if err := file.CommitTemp(tempPath, targetPath, overwrite, false); err != nil {
		return false, err
	}
	if err := s.EnsurePathComponents(targetPath, true); err != nil {
		_ = removeCommittedFileIfSame(targetPath, tempInfo)
		return false, err
	}
	if err := file.SyncDir(filepath.Dir(targetPath)); err != nil {
		return true, err
	}
	return true, nil
}

func removeCommittedFileIfSame(targetPath string, committedInfo os.FileInfo) error {
	if committedInfo == nil {
		return nil
	}
	targetInfo, err := os.Lstat(targetPath)
	if err != nil {
		return err
	}
	if targetInfo.Mode()&os.ModeSymlink != 0 || targetInfo.IsDir() {
		return nil
	}
	if !os.SameFile(committedInfo, targetInfo) {
		return nil
	}
	return os.Remove(targetPath)
}

func EnsureDirectoryWithinRoot(rootPath string, dirPath string) error {
	dirPath = strings.TrimSpace(dirPath)
	if dirPath == "" {
		return errors.New(msg.DirectoryPathEmpty)
	}
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return err
	}
	return scope.EnsureDirectory(dirPath)
}

// EnsureDirectory 确保目录存在, 逐级创建并校验.
func (s *RootScope) EnsureDirectory(dirPath string) error {
	dirPath = strings.TrimSpace(dirPath)
	if dirPath == "" {
		return errors.New(msg.DirectoryPathEmpty)
	}
	if err := s.EnsurePathComponents(dirPath, false); err != nil {
		return err
	}
	if err := s.EnsureDirectoryStepwise(dirPath, 0755); err != nil {
		return err
	}
	return s.EnsurePathComponents(dirPath, true)
}

// openSourceFileSafe opens srcPath for reading after verifying it is a regular
// file (not a symlink), the path components are within root, and the opened
// file matches the Lstat inode.
func (s *RootScope) openSourceFileSafe(srcPath string) (*os.File, error) {
	lsInfo, err := os.Lstat(srcPath)
	if err != nil {
		return nil, err
	}
	if lsInfo.Mode()&os.ModeSymlink != 0 {
		return nil, ErrPathOutsideInstanceRoot
	}
	if !lsInfo.Mode().IsRegular() {
		return nil, ErrPathOutsideInstanceRoot
	}
	if err := s.EnsurePathComponents(srcPath, true); err != nil {
		return nil, err
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !os.SameFile(lsInfo, fi) {
		f.Close()
		return nil, ErrPathOutsideInstanceRoot
	}
	return f, nil
}

func OpenExistingFileSafe(rootPath string, srcPath string) (*os.File, os.FileInfo, error) {
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return nil, nil, err
	}
	return scope.OpenExistingFileSafe(srcPath)
}

// OpenExistingFileSafe 安全打开已存在的文件并返回其信息.
func (s *RootScope) OpenExistingFileSafe(srcPath string) (*os.File, os.FileInfo, error) {
	f, err := s.openSourceFileSafe(srcPath)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// CopyFileAtomic 在 root 内原子复制文件, 复用 1MB 池化缓冲并支持 ctx 取消.
func (s *RootScope) CopyFileAtomic(ctx context.Context, srcPath string, dstPath string, mode os.FileMode, overwrite bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, tmpPath, err := s.OpenAtomicTempFile(dstPath, mode)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		_ = tmp.Close()
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()

	src, err := s.openSourceFileSafe(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	bufPtr := acquireCopyBuffer()
	defer releaseCopyBuffer(bufPtr)
	if _, err := copyWithContext(ctx, tmp, src, *bufPtr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.CommitAtomicTempFile(tmpPath, dstPath, overwrite); err != nil {
		return err
	}
	committed = true
	return nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader, buf []byte) (int64, error) {
	if len(buf) == 0 {
		buf = make([]byte, 1024*1024)
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			if err := ctx.Err(); err != nil {
				return total, err
			}
			written := 0
			for written < n {
				if err := ctx.Err(); err != nil {
					return total, err
				}
				wn, writeErr := dst.Write(buf[written:n])
				if writeErr != nil {
					return total, writeErr
				}
				if wn == 0 {
					return total, io.ErrShortWrite
				}
				written += wn
				total += int64(wn)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return total, nil
			}
			return total, readErr
		}
	}
}

// RenameFileOnly 在 root 内重命名单个文件 (跨卷则返回错误由调用方回退).
func (s *RootScope) RenameFileOnly(srcPath string, dstPath string, overwrite bool) error {
	if err := s.EnsurePathComponents(srcPath, true); err != nil {
		return err
	}
	srcInfo, err := os.Lstat(srcPath)
	if err != nil {
		return err
	}
	if srcInfo.Mode()&os.ModeSymlink != 0 {
		return ErrPathOutsideInstanceRoot
	}
	if srcInfo.IsDir() {
		return errors.New(msg.TargetIsDirectory)
	}
	if err := s.EnsurePathComponents(dstPath, false); err != nil {
		return err
	}
	info, err := os.Lstat(dstPath)
	if err == nil {
		if !overwrite {
			return os.ErrExist
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrPathOutsideInstanceRoot
		}
		if info.IsDir() {
			return ErrUploadTargetIsDirectory
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := compat.RenameReplaceOrNew(srcPath, dstPath, overwrite); err != nil {
		return err
	}
	if err := file.SyncDir(filepath.Dir(dstPath)); err != nil {
		return err
	}
	return file.SyncDir(filepath.Dir(srcPath))
}

func WriteFileAtomicWithinRoot(rootPath string, targetPath string, data []byte, overwrite bool, mode os.FileMode) error {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return errors.New(msg.TargetPathEmpty)
	}
	scope, err := NewRootScope(rootPath)
	if err != nil {
		return err
	}
	return scope.WriteFileAtomic(targetPath, data, overwrite, mode)
}

// WriteFileAtomic 在 root 内原子写入文件.
func (s *RootScope) WriteFileAtomic(targetPath string, data []byte, overwrite bool, mode os.FileMode) error {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return errors.New(msg.TargetPathEmpty)
	}
	tmp, tmpPath, err := s.OpenAtomicTempFile(targetPath, mode)
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	if len(data) > 0 {
		if _, err := tmp.Write(data); err != nil {
			return err
		}
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_, commitErr := s.CommitAtomicTempFile(tmpPath, targetPath, overwrite)
	return commitErr
}
