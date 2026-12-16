package api

import (
	"IpacPanel/controller/src/instancefs"
	"IpacPanel/controller/src/msg"
	process "IpacPanel/controller/src/process"

	web "IpacPanel/controller/src/web"

	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const maxFileBatchRules = 40000

type fileBatchExcludeMatcher struct {
	dirs  []string
	files map[string]struct{}
}

func (m fileBatchExcludeMatcher) empty() bool {
	return len(m.dirs) == 0 && len(m.files) == 0
}

func cleanAndEnsureDirSlash(p string) string {
	pp := strings.TrimSpace(p)
	if pp == "" {
		return ""
	}
	pp = instancefs.NormalizePathForCompare(pp)
	sep := string(filepath.Separator)
	if !strings.HasSuffix(pp, sep) {
		pp += sep
	}
	return pp
}

func newFileBatchExcludeMatcherFromAbsoluteRules(exclude []instancefs.FileRule) fileBatchExcludeMatcher {
	matcher := fileBatchExcludeMatcher{files: make(map[string]struct{})}
	for _, r := range exclude {
		rp := strings.TrimSpace(r.Path)
		if rp == "" {
			continue
		}
		rp = instancefs.NormalizePathForCompare(rp)
		if r.IsDir {
			matcher.dirs = append(matcher.dirs, cleanAndEnsureDirSlash(rp))
			continue
		}
		matcher.files[instancefs.NormalizePathForCompare(rp)] = struct{}{}
	}
	return matcher
}

func resolveFileBatchExcludeAbsolutePath(sp *process.InstanceProcess, rootPath string, rulePath string) (string, error) {
	rulePath = strings.TrimSpace(rulePath)
	if rulePath == "" {
		return "", errors.New(msg.FilePathRequired)
	}
	if textTooLong(rulePath, maxFilePathTextLen) {
		return "", errors.New(msg.PathTooLong)
	}

	osPath := strings.ReplaceAll(rulePath, "\\", string(filepath.Separator))
	osPath = strings.ReplaceAll(osPath, "/", string(filepath.Separator))
	if !filepath.IsAbs(osPath) {
		_, rel, err := instancefs.ResolveInstanceFilePath(sp, rulePath)
		if err != nil {
			return "", err
		}
		excludeAbs := rootPath
		if rel != "" {
			excludeAbs = filepath.Join(rootPath, filepath.FromSlash(rel))
		}
		if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, excludeAbs, false); err != nil {
			return "", err
		}
		return filepath.Clean(excludeAbs), nil
	}

	excludeAbs := filepath.Clean(osPath)
	if !filepath.IsAbs(excludeAbs) {
		return "", errors.New(msg.PathOutsideInstanceRoot)
	}
	if !instancefs.IsPathWithinRoot(rootPath, excludeAbs) {
		return "", errors.New(msg.PathOutsideInstanceRoot)
	}
	if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, excludeAbs, true); err != nil {
		return "", err
	}
	return excludeAbs, nil
}

func resolveFileBatchExcludeMatcher(sp *process.InstanceProcess, rootPath string, exclude []instancefs.FileRule) (fileBatchExcludeMatcher, error) {
	resolved := make([]instancefs.FileRule, 0, len(exclude))
	for _, rule := range exclude {
		excludeAbs, err := resolveFileBatchExcludeAbsolutePath(sp, rootPath, rule.Path)
		if err != nil {
			return fileBatchExcludeMatcher{}, err
		}
		resolved = append(resolved, instancefs.FileRule{Path: excludeAbs, IsDir: rule.IsDir})
	}
	return newFileBatchExcludeMatcherFromAbsoluteRules(resolved), nil
}

func (m fileBatchExcludeMatcher) excludes(path string, isDir bool) bool {
	if path == "" {
		return false
	}
	clean := instancefs.NormalizePathForCompare(path)
	if isDir {
		clean = cleanAndEnsureDirSlash(clean)
	}
	for _, rp := range m.dirs {
		if strings.HasPrefix(clean, rp) {
			return true
		}
	}
	_, ok := m.files[clean]
	if ok {
		return true
	}
	return false
}

func copyDuplicatePath(path string, index int) string {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if name == "" {
		name = base
		ext = ""
	}
	return filepath.Join(dir, name+"_"+strconv.Itoa(index)+ext)
}

func resolveCopyDestination(path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return path, nil
		}
		return "", err
	}
	for i := 1; i <= 10000; i++ {
		candidate := copyDuplicatePath(path, i)
		if _, err := os.Stat(candidate); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return candidate, nil
			}
			return "", err
		}
	}
	return "", errors.New(msg.TargetAlreadyExists)
}

func resolveFileBatchActionDestination(rootPath string, destAbs string, srcAbs string, isDir bool, action string, copyDuplicate bool) (string, error) {
	dstAbs := destAbs
	if action != "copy" && action != "move" {
		return dstAbs, nil
	}

	dstAbs = filepath.Join(destAbs, filepath.Base(srcAbs))
	if action == "copy" && copyDuplicate {
		var err error
		dstAbs, err = resolveCopyDestination(dstAbs)
		if err != nil {
			return "", err
		}
	}

	if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, dstAbs, false); err != nil {
		return "", err
	}

	// Prevent copying/moving onto itself after copy_duplicate has had a chance to pick name_1/name_2.
	if filepath.Clean(srcAbs) == filepath.Clean(dstAbs) {
		return "", errors.New(msg.TargetSameAsSource)
	}

	// Apply directory subdir protection after duplicate destination is resolved.
	// In-place duplicate directory copy must target a sibling copy (name_1), not a child of source.
	if isDir && instancefs.IsPathWithinRoot(srcAbs, dstAbs) {
		return "", errors.New(msg.TargetDirectoryInsideSource)
	}

	return dstAbs, nil
}

func fileBatchMoveFailReason(err error) string {
	var partialErr *moveFileCopiedRemoveSourceError
	if errors.As(err, &partialErr) {
		return "文件已复制, 删除源失败: " + deleteFailureReason(partialErr.Err)
	}
	return batchFailureReason(err)
}

func removeEmptyDirectoryTreeWithinRoot(ctx context.Context, rootPath string, targetPath string) error {
	dirs := make([]string, 0)
	if err := filepath.WalkDir(targetPath, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, path, true); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New(msg.PathOutsideInstanceRoot)
		}
		if entry.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	}); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := os.ReadDir(dirs[i])
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		if len(entries) > 0 {
			continue
		}
		if err := instancefs.RemoveEmptyDirectoryWithinRoot(rootPath, dirs[i]); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
	}
	return nil
}

func removeMovedDirectorySourceWithinRoot(ctx context.Context, rootPath string, targetPath string, hasExcludeRules bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if hasExcludeRules {
		return removeEmptyDirectoryTreeWithinRoot(ctx, rootPath, targetPath)
	}
	return removeDirectoryWithinRootRespectingExcludes(ctx, rootPath, targetPath, fileBatchExcludeMatcher{})
}

func removeDirectoryWithinRootRespectingExcludes(ctx context.Context, rootPath string, targetPath string, excludes fileBatchExcludeMatcher) error {
	if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, targetPath, false); err != nil {
		return err
	}

	type deleteEntry struct {
		path  string
		isDir bool
	}
	entries := make([]deleteEntry, 0)
	partial := &instancefs.PartialDeleteError{}

	if err := filepath.WalkDir(targetPath, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			isDir := entry != nil && entry.IsDir()
			partial.Failures = append(partial.Failures, instancefs.DeleteFailure{Path: instancefs.RelativeDeleteFailurePath(rootPath, path), IsDir: isDir, Reason: walkErr})
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, path, false); err != nil {
			partial.Failures = append(partial.Failures, instancefs.DeleteFailure{Path: instancefs.RelativeDeleteFailurePath(rootPath, path), IsDir: entry.IsDir(), Reason: err})
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		isDir := entry.IsDir()
		if path != targetPath && excludes.excludes(path, isDir) {
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			entries = append(entries, deleteEntry{path: path, isDir: false})
			return nil
		}

		entries = append(entries, deleteEntry{path: path, isDir: isDir})
		return nil
	}); err != nil {
		return err
	}

	for i := len(entries) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := entries[i]
		if entry.isDir {
			dirEntries, err := os.ReadDir(entry.path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				partial.Failures = append(partial.Failures, instancefs.DeleteFailure{Path: instancefs.RelativeDeleteFailurePath(rootPath, entry.path), IsDir: true, Reason: err})
				continue
			}
			if len(dirEntries) > 0 && excludes.empty() {
				partial.Failures = append(partial.Failures, instancefs.DeleteFailure{Path: instancefs.RelativeDeleteFailurePath(rootPath, entry.path), IsDir: true, Reason: errors.New(msg.PartialDeleteFailed)})
				continue
			}
			if len(dirEntries) > 0 {
				continue
			}
			if err := instancefs.RemoveEmptyDirectoryWithinRoot(rootPath, entry.path); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				partial.Failures = append(partial.Failures, instancefs.DeleteFailure{Path: instancefs.RelativeDeleteFailurePath(rootPath, entry.path), IsDir: true, Reason: err})
			}
			continue
		}
		if err := instancefs.RemoveFileWithinRoot(rootPath, entry.path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			partial.Failures = append(partial.Failures, instancefs.DeleteFailure{Path: instancefs.RelativeDeleteFailurePath(rootPath, entry.path), Reason: err})
		}
	}
	if len(partial.Failures) > 0 {
		return partial
	}
	return nil
}

func failPartialDelete(fail func(string, string, bool), fallbackPath string, fallbackIsDir bool, err error) {
	var partialErr *instancefs.PartialDeleteError
	if !errors.As(err, &partialErr) || partialErr == nil || len(partialErr.Failures) == 0 {
		fail(fallbackPath, deleteFailureReason(err), fallbackIsDir)
		return
	}
	for _, failure := range partialErr.Failures {
		failurePath := failure.Path
		if strings.TrimSpace(failurePath) == "" {
			failurePath = fallbackPath
		}
		fail(failurePath, deleteFailureReason(failure.Reason), failure.IsDir)
	}
}

func HandleApiFileBatch(w http.ResponseWriter, r *http.Request) {
	var req fileBatchActionRequest
	if !web.DecodeJSONBody(w, r, &req, 0) {
		return
	}
	authedUser := web.MustUser(r)
	sp, ok := web.RequireInstanceProcessByName(w, authedUser, req.Instance)
	if !ok {
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "copy" && action != "move" && action != "delete" {
		web.WriteAPIError(w, http.StatusBadRequest, msg.InvalidOperation, nil)
		return
	}
	web.MarkRequestAction(w, action)
	if len(req.Include) > maxFileBatchRules || len(req.Exclude) > maxFileBatchRules {
		web.WriteAPIError(w, http.StatusBadRequest, msg.FileBatchRulesTooMany, nil)
		return
	}

	// Resolve destination directory (copy/move use current file list directory).
	destRoot, destRel, err := instancefs.ResolveInstanceFilePath(sp, req.DestDir)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}
	destAbs := destRoot
	rootPath := destRoot
	if destRel != "" {
		destAbs = filepath.Join(destRoot, filepath.FromSlash(destRel))
	}
	if destAbs == "" {
		web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, errors.New(msg.TargetPathEmpty))
		return
	}
	if action != "delete" {
		info, err := os.Stat(destAbs)
		if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
			return
		}
		if !info.IsDir() {
			web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, errors.New(msg.DestinationNotDirectory))
			return
		}
		if err := instancefs.EnsureResolvedPathWithinInstanceRoot(sp, destAbs); err != nil {
			web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, err)
			return
		}
		if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, destAbs, true); err != nil {
			web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, err)
			return
		}
	}
	excludes, err := resolveFileBatchExcludeMatcher(sp, rootPath, req.Exclude)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}

	// SSE-like response.
	sse, release, ok := web.BeginSSELimited(w, r)
	if !ok {
		return
	}
	defer release()

	var sseFailed atomic.Bool
	var sseErr atomic.Value // stores error
	reportSseErr := func(err error) {
		if err == nil {
			return
		}
		if sseFailed.CompareAndSwap(false, true) {
			sseErr.Store(err)
		}
	}
	getSseErr := func() error {
		if !sseFailed.Load() {
			return nil
		}
		v := sseErr.Load()
		if v == nil {
			return errors.New(msg.SSEWriteFailed)
		}
		if e, ok := v.(error); ok {
			return e
		}
		return errors.New(msg.SSEWriteFailed)
	}
	const sseCheckInterval = 64
	checkSseOrCanceled := func(iter int) bool {
		// Keep this cheap: only check on a schedule.
		if iter%sseCheckInterval != 0 {
			return true
		}
		select {
		case <-r.Context().Done():
			return false
		default:
		}
		return !sseFailed.Load()
	}
	logSseFailureOnce := func() {
		err := getSseErr()
		if err != nil {
			web.MarkAPIError(w, http.StatusInternalServerError, msg.SSEWriteFailed, err)
		}
	}

	defer startSSEKeepalive(sse, r.Context(), reportSseErr)()

	okCount := 0
	failCount := 0
	lastProgressAt := time.Time{}
	minProgressInterval := sseProgressThrottleInterval
	username := authedUser.User

	sendProgress := func(force bool) {
		if sseFailed.Load() {
			return
		}
		// 进度上报前重验用户: 已禁用或被删除则中止任务.
		if !userStreamActive(username) {
			reportSseErr(errUserStreamInactive)
			return
		}
		now := time.Now()
		if !force {
			if !lastProgressAt.IsZero() && now.Sub(lastProgressAt) < minProgressInterval {
				return
			}
		}
		lastProgressAt = now
		reportSseErr(sse.SendEvent("progress", map[string]int{"ok": okCount, "fail": failCount}))
	}

	fail := func(path string, reason string, isDir bool) {
		if sseFailed.Load() {
			return
		}
		failCount += 1
		reportSseErr(sse.SendEvent("fail", map[string]interface{}{"path": path, "reason": reason, "is_dir": isDir}))
		sendProgress(false)
	}
	success := func() {
		if sseFailed.Load() {
			return
		}
		okCount += 1
		sendProgress(false)
	}

	iter := 0
	for _, rule := range req.Include {
		iter++
		select {
		case <-r.Context().Done():
			return
		default:
		}
		if sseFailed.Load() {
			logSseFailureOnce()
			return
		}

		srcRoot, srcRel, err := instancefs.ResolveInstanceFilePath(sp, rule.Path)
		if err != nil {
			fail(rule.Path, msg.FilePathInvalid, rule.IsDir)
			continue
		}
		if srcRel == "" {
			fail(rule.Path, msg.FilePathRequired, rule.IsDir)
			continue
		}
		srcAbs := filepath.Join(srcRoot, filepath.FromSlash(srcRel))
		if err := instancefs.EnsureResolvedPathWithinInstanceRoot(sp, srcAbs); err != nil {
			fail(rule.Path, msg.FilePathInvalid, rule.IsDir)
			continue
		}
		info, err := os.Lstat(srcAbs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				fail(rule.Path, msg.TargetNotFound, rule.IsDir)
			} else {
				fail(rule.Path, deleteFailureReason(err), rule.IsDir)
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if action != "delete" {
				fail(rule.Path, msg.PathOutsideInstanceRoot, rule.IsDir)
				continue
			}
		}

		isDir := info.Mode()&os.ModeSymlink == 0 && info.IsDir()
		dstAbs := destAbs
		if action == "copy" || action == "move" {
			dstAbs, err = resolveFileBatchActionDestination(rootPath, destAbs, srcAbs, isDir, action, req.CopyDuplicate)
			if err != nil {
				fail(rule.Path, batchFailureReason(err), isDir)
				continue
			}
		}

		if action == "delete" {
			if excludes.excludes(srcAbs, isDir) {
				continue
			}
			if isDir {
				if err := removeDirectoryWithinRootRespectingExcludes(r.Context(), rootPath, srcAbs, excludes); err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return
					}
					failPartialDelete(fail, rule.Path, true, err)
					continue
				}
				success()
				continue
			}
			if err := instancefs.RemoveFileWithinRoot(rootPath, srcAbs); err != nil {
				fail(rule.Path, deleteFailureReason(err), false)
				continue
			}
			success()
			continue
		}

		if isDir {
			// Always ensure destination directory exists, even if it ends up empty
			// (e.g. everything inside is excluded).
			if err := instancefs.EnsureDirectoryWithinRoot(rootPath, dstAbs); err != nil {
				fail(rule.Path, batchFailureReason(err), true)
				continue
			}

			// Merge directories.
			dirFailCountBeforeMove := failCount
			err = filepath.WalkDir(srcAbs, func(p string, d os.DirEntry, walkErr error) error {
				iter++
				if !checkSseOrCanceled(iter) {
					if sseFailed.Load() {
						return getSseErr()
					}
					return r.Context().Err()
				}
				if sseFailed.Load() {
					return getSseErr()
				}
				if walkErr != nil {
					// d may be nil when error happens early
					dirFlag := false
					if d != nil {
						dirFlag = d.IsDir()
					}
					fail(filepath.ToSlash(p), batchFailureReason(walkErr), dirFlag)
					if sseFailed.Load() {
						return getSseErr()
					}
					if dirFlag {
						return filepath.SkipDir
					}
					return nil
				}
				rel, err := filepath.Rel(srcAbs, p)
				if err != nil {
					return err
				}
				if rel == "." {
					if action == "move" {
						// Root directory handled after walk.
					}
					return nil
				}
				srcPath := p
				srcIsDir := d.IsDir()
				if d.Type()&os.ModeSymlink != 0 {
					fail(filepath.ToSlash(srcPath), msg.PathOutsideInstanceRoot, false)
					if sseFailed.Load() {
						return getSseErr()
					}
					return nil
				}
				if excludes.excludes(srcPath, srcIsDir) {
					if srcIsDir {
						return filepath.SkipDir
					}
					return nil
				}
				dstPath := filepath.Join(dstAbs, rel)
				if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, dstPath, false); err != nil {
					fail(filepath.ToSlash(srcPath), batchFailureReason(err), srcIsDir)
					if sseFailed.Load() {
						return getSseErr()
					}
					if srcIsDir {
						return filepath.SkipDir
					}
					return nil
				}
				if srcIsDir {
					if err := instancefs.EnsureDirectoryWithinRoot(rootPath, dstPath); err != nil {
						fail(filepath.ToSlash(srcPath), batchFailureReason(err), true)
						if sseFailed.Load() {
							return getSseErr()
						}
						return nil
					}
					return nil
				}
				st, err := d.Info()
				if err != nil {
					fail(filepath.ToSlash(srcPath), fileBatchMoveFailReason(err), false)
					if sseFailed.Load() {
						return getSseErr()
					}
					return nil
				}
				if action == "copy" && req.CopyDuplicate {
					dstPath, err = resolveCopyDestination(dstPath)
					if err != nil {
						fail(filepath.ToSlash(srcPath), batchFailureReason(err), false)
						if sseFailed.Load() {
							return getSseErr()
						}
						return nil
					}
					if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, dstPath, false); err != nil {
						fail(filepath.ToSlash(srcPath), batchFailureReason(err), false)
						if sseFailed.Load() {
							return getSseErr()
						}
						return nil
					}
				}
				if action == "copy" {
					err = instancefs.CopyFileAtomicWithinRoot(rootPath, srcPath, dstPath, st.Mode(), req.Overwrite && !req.CopyDuplicate)
				} else {
					err = moveFileWithinRoot(r.Context(), rootPath, srcPath, dstPath, st.Mode(), req.Overwrite)
				}
				if err != nil {
					if errors.Is(err, os.ErrExist) {
						fail(filepath.ToSlash(srcPath), msg.TargetAlreadyExists, false)
						if sseFailed.Load() {
							return getSseErr()
						}
						return nil
					}
					fail(filepath.ToSlash(srcPath), fileBatchMoveFailReason(err), false)
					if sseFailed.Load() {
						return getSseErr()
					}
					return nil
				}
				success()
				if sseFailed.Load() {
					return getSseErr()
				}
				return nil
			})
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return
				}
				if sseFailed.Load() {
					logSseFailureOnce()
					return
				}
				fail(rule.Path, batchFailureReason(err), true)
				continue
			}
			if action == "move" {
				if failCount != dirFailCountBeforeMove {
					continue
				}
				if err := removeMovedDirectorySourceWithinRoot(r.Context(), rootPath, srcAbs, len(req.Exclude) > 0); err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return
					}
					fail(rule.Path, deleteFailureReason(err), true)
					continue
				}
			}
			continue
		}

		// File
		if excludes.excludes(srcAbs, false) {
			continue
		}
		if action == "copy" {
			if err := instancefs.CopyFileAtomicWithinRoot(rootPath, srcAbs, dstAbs, info.Mode(), req.Overwrite && !req.CopyDuplicate); err != nil {
				if errors.Is(err, os.ErrExist) {
					fail(rule.Path, msg.TargetAlreadyExists, false)
					continue
				}
				fail(rule.Path, fileBatchMoveFailReason(err), false)
				continue
			}
			success()
			continue
		}
		if action == "move" {
			// Extra guard: when overwrite is disabled, ensure destination does not exist.
			if !req.Overwrite {
				if _, err := os.Stat(dstAbs); err == nil {
					fail(rule.Path, msg.TargetAlreadyExists, false)
					continue
				} else if !errors.Is(err, os.ErrNotExist) {
					fail(rule.Path, batchFailureReason(err), false)
					continue
				}
			}
			if err := instancefs.EnsurePathComponentsWithinRoot(rootPath, dstAbs, false); err != nil {
				fail(rule.Path, batchFailureReason(err), false)
				continue
			}
			if err := moveFileWithinRoot(r.Context(), rootPath, srcAbs, dstAbs, info.Mode(), req.Overwrite); err != nil {
				if errors.Is(err, os.ErrExist) {
					fail(rule.Path, msg.TargetAlreadyExists, false)
					continue
				}
				fail(rule.Path, batchFailureReason(err), false)
				continue
			}
			success()
			continue
		}
	}

	if sseFailed.Load() {
		logSseFailureOnce()
		return
	}
	sendProgress(true)
	reportSseErr(sse.SendEvent("end", map[string]int{"ok": okCount, "fail": failCount}))
	if sseFailed.Load() {
		logSseFailureOnce()
		return
	}
}
