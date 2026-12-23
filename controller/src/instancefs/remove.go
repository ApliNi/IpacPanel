package instancefs

import (
	"IpacPanel/controller/src/msg"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// DeleteFailure records a single file or directory that failed to be deleted.
type DeleteFailure struct {
	Path   string // Instance-relative slash path of the entry that failed to delete.
	IsDir  bool
	Reason error // Underlying error.
}

// PartialDeleteError is returned when some entries could not be deleted but the
// operation completed as much as possible. It aggregates per-entry failures.
// Callers can use errors.As to inspect the failures.
type PartialDeleteError struct {
	Failures []DeleteFailure
}

func (e *PartialDeleteError) Error() string {
	if e == nil || len(e.Failures) == 0 {
		return msg.PartialDeleteFailed
	}
	return fmt.Sprintf(msg.PartialDeleteFailedCountFmt, len(e.Failures))
}

func (e *PartialDeleteError) Unwrap() error {
	if e == nil || len(e.Failures) == 0 {
		return nil
	}
	return e.Failures[0].Reason
}

func (s *RootScope) addFailure(partial *PartialDeleteError, path string, isDir bool, reason error) {
	if reason == nil {
		return
	}
	partial.Failures = append(partial.Failures, DeleteFailure{Path: s.RelativeDeleteFailurePath(path), IsDir: isDir, Reason: reason})
}

func (fs *InstanceFS) DeleteExisting(relativePath string) (SafePath, bool, error) {
	safePath, info, err := fs.ResolveRequiredExisting(relativePath)
	if err != nil {
		return SafePath{}, false, err
	}
	scope, err := fs.RootScope()
	if err != nil {
		return SafePath{}, false, err
	}
	if info.IsDir() {
		return safePath, true, scope.RemoveAllBestEffort(safePath.AbsPath())
	}
	return safePath, false, scope.RemoveFile(safePath.AbsPath())
}

// RemoveFile 在 root 内删除单个文件 (目录需用 RemoveEmptyDirectory).
func (s *RootScope) RemoveFile(targetPath string) error {
	rel, err := s.alignRel(targetPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrPathOutsideInstanceRoot
	}
	if err := ensureComponentsFromRel(s.rootReal, rel, false); err != nil {
		return err
	}
	info, err := os.Lstat(targetPath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 && info.IsDir() {
		return errors.New(msg.TargetIsDirectory)
	}
	return os.Remove(targetPath)
}

// RemoveEmptyDirectory 删除空目录 (symlink 直接移除). 非空目录返回错误.
func (s *RootScope) RemoveEmptyDirectory(targetPath string) error {
	rel, err := s.alignRel(targetPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrPathOutsideInstanceRoot
	}
	if err := ensureComponentsFromRel(s.rootReal, rel, false); err != nil {
		return err
	}
	info, err := os.Lstat(targetPath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return os.Remove(targetPath)
	}
	if !info.IsDir() {
		return errors.New(msg.DestinationNotDirectory)
	}
	return os.Remove(targetPath)
}

// RemoveAllBestEffort 递归删除目录树, 保留 symlink 跳过与部分失败聚合语义.
// 删除失败不会中止, 而是汇总为 *PartialDeleteError; 已删除的条目不会回滚.
func (s *RootScope) RemoveAllBestEffort(targetPath string) error {
	rel, err := s.alignRel(targetPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return ErrPathOutsideInstanceRoot
	}
	if err := ensureComponentsFromRel(s.rootReal, rel, false); err != nil {
		return err
	}

	type entryInfo struct {
		path    string
		isDir   bool
		walkErr error
	}
	entries := make([]entryInfo, 0)

	walkErr := filepath.WalkDir(targetPath, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			// Record the walk error but do not abort the walk; we still want to
			// attempt deletion of other entries.
			isDir := entry != nil && entry.IsDir()
			entries = append(entries, entryInfo{path: path, isDir: isDir, walkErr: err})
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if pathErr := s.EnsurePathComponents(path, false); pathErr != nil {
			entries = append(entries, entryInfo{path: path, walkErr: pathErr})
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			entries = append(entries, entryInfo{path: path, isDir: false})
			return nil
		}
		entries = append(entries, entryInfo{path: path, isDir: entry.IsDir()})
		return nil
	})
	if walkErr != nil {
		// If the initial walk itself fails completely, return early.
		return walkErr
	}

	// Phase 2: delete all entries, best-effort.
	// Walk the list in reverse so directories are processed bottom-up.
	partial := &PartialDeleteError{}

	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.walkErr != nil {
			s.addFailure(partial, e.path, e.isDir, e.walkErr)
			continue
		}
		if e.isDir {
			rmErr := s.RemoveEmptyDirectory(e.path)
			if rmErr != nil {
				if errors.Is(rmErr, os.ErrNotExist) {
					continue
				}
				s.addFailure(partial, e.path, true, rmErr)
			}
			continue
		}
		rmErr := s.RemoveFile(e.path)
		if rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			s.addFailure(partial, e.path, false, rmErr)
		}
	}

	if len(partial.Failures) > 0 {
		return partial
	}
	return nil
}
