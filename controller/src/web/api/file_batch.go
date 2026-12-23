package api

import (
	"IpacPanel/controller/src/instancefs"
	"IpacPanel/controller/src/msg"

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
	dirs  map[string]struct{}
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
	matcher := fileBatchExcludeMatcher{
		dirs:  make(map[string]struct{}),
		files: make(map[string]struct{}),
	}
	for _, r := range exclude {
		rp := strings.TrimSpace(r.Path)
		if rp == "" {
			continue
		}
		rp = instancefs.NormalizePathForCompare(rp)
		if r.IsDir {
			matcher.dirs[cleanAndEnsureDirSlash(rp)] = struct{}{}
			continue
		}
		matcher.files[rp] = struct{}{}
	}
	return matcher
}

func resolveFileBatchExcludeAbsolutePath(fs *instancefs.InstanceFS, scope *instancefs.RootScope, rulePath string) (string, error) {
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
		safePath, err := fs.Resolve(rulePath)
		if err != nil {
			return "", err
		}
		rel := safePath.RelSlash()
		excludeAbs := scope.RootPath()
		if rel != "" {
			excludeAbs = filepath.Join(excludeAbs, filepath.FromSlash(rel))
		}
		if err := scope.EnsurePathComponents(excludeAbs, false); err != nil {
			return "", err
		}
		return filepath.Clean(excludeAbs), nil
	}

	excludeAbs := filepath.Clean(osPath)
	if !filepath.IsAbs(excludeAbs) {
		return "", errors.New(msg.PathOutsideInstanceRoot)
	}
	if !instancefs.IsPathWithinRoot(scope.RootPath(), excludeAbs) {
		return "", errors.New(msg.PathOutsideInstanceRoot)
	}
	if err := scope.EnsurePathComponents(excludeAbs, true); err != nil {
		return "", err
	}
	return excludeAbs, nil
}

func resolveFileBatchExcludeMatcher(fs *instancefs.InstanceFS, scope *instancefs.RootScope, exclude []instancefs.FileRule) (fileBatchExcludeMatcher, error) {
	resolved := make([]instancefs.FileRule, 0, len(exclude))
	for _, rule := range exclude {
		excludeAbs, err := resolveFileBatchExcludeAbsolutePath(fs, scope, rule.Path)
		if err != nil {
			return fileBatchExcludeMatcher{}, err
		}
		resolved = append(resolved, instancefs.FileRule{Path: excludeAbs, IsDir: rule.IsDir})
	}
	return newFileBatchExcludeMatcherFromAbsoluteRules(resolved), nil
}

// excludes 判断路径是否命中排除规则. 目录规则以结尾分隔符存储, 按路径分隔符
// 逐级查祖先目录前缀, 将 O(规则数) 线性扫描降为 O(路径深度) 查找.
func (m fileBatchExcludeMatcher) excludes(path string, isDir bool) bool {
	if path == "" {
		return false
	}
	clean := instancefs.NormalizePathForCompare(path)
	if isDir {
		clean = cleanAndEnsureDirSlash(clean)
	}
	if len(m.dirs) > 0 {
		sep := string(filepath.Separator)
		cur := clean
		for cur != "" {
			if _, ok := m.dirs[cur]; ok {
				return true
			}
			trimmed := strings.TrimSuffix(cur, sep)
			idx := strings.LastIndex(trimmed, sep)
			if idx < 0 {
				break
			}
			cur = trimmed[:idx+len(sep)]
		}
	}
	_, ok := m.files[clean]
	return ok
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

// copyDuplicateResolver 在单请求内按基础目标路径缓存已探测起始序号, 避免每次从 1 重扫.
type copyDuplicateResolver struct {
	nextIndex map[string]int
}

func newCopyDuplicateResolver() *copyDuplicateResolver {
	return &copyDuplicateResolver{nextIndex: make(map[string]int)}
}

func (r *copyDuplicateResolver) resolve(path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return path, nil
		}
		return "", err
	}
	start := r.nextIndex[path]
	if start < 1 {
		start = 1
	}
	for i := start; i <= 10000; i++ {
		candidate := copyDuplicatePath(path, i)
		if _, err := os.Stat(candidate); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				r.nextIndex[path] = i
				return candidate, nil
			}
			return "", err
		}
	}
	return "", errors.New(msg.TargetAlreadyExists)
}

func resolveFileBatchActionDestination(scope *instancefs.RootScope, dups *copyDuplicateResolver, destAbs string, srcAbs string, isDir bool, action string, copyDuplicate bool) (string, error) {
	dstAbs := destAbs
	if action != "copy" && action != "move" {
		return dstAbs, nil
	}

	dstAbs = filepath.Join(destAbs, filepath.Base(srcAbs))
	if action == "copy" && copyDuplicate {
		var err error
		dstAbs, err = dups.resolve(dstAbs)
		if err != nil {
			return "", err
		}
	}

	if err := scope.EnsurePathComponents(dstAbs, false); err != nil {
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

func removeEmptyDirectoryTreeWithinRoot(ctx context.Context, scope *instancefs.RootScope, targetPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := scope.EnsurePathComponents(targetPath, true); err != nil {
		return err
	}
	dirs := make([]string, 0)
	if err := filepath.WalkDir(targetPath, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// 删除阶段 RemoveEmptyDirectory 仍做路径校验, walk 阶段仅判定类型与 symlink.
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
		if err := scope.RemoveEmptyDirectory(dirs[i]); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
	}
	return nil
}

func removeMovedDirectorySourceWithinRoot(ctx context.Context, scope *instancefs.RootScope, targetPath string, hasExcludeRules bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if hasExcludeRules {
		return removeEmptyDirectoryTreeWithinRoot(ctx, scope, targetPath)
	}
	return removeDirectoryWithinRootRespectingExcludes(ctx, scope, targetPath, fileBatchExcludeMatcher{})
}

func removeDirectoryWithinRootRespectingExcludes(ctx context.Context, scope *instancefs.RootScope, targetPath string, excludes fileBatchExcludeMatcher) error {
	if err := scope.EnsurePathComponents(targetPath, false); err != nil {
		return err
	}

	type deleteEntry struct {
		path  string
		isDir bool
	}
	entries := make([]deleteEntry, 0)
	partial := &instancefs.PartialDeleteError{}
	addFailure := func(path string, isDir bool, reason error) {
		partial.Failures = append(partial.Failures, instancefs.DeleteFailure{
			Path:   scope.RelativeDeleteFailurePath(path),
			IsDir:  isDir,
			Reason: reason,
		})
	}

	if err := filepath.WalkDir(targetPath, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			isDir := entry != nil && entry.IsDir()
			addFailure(path, isDir, walkErr)
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// 路径完整性在删除阶段逐项校验, walk 阶段仅判定类型与排除规则.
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
				addFailure(entry.path, true, err)
				continue
			}
			if len(dirEntries) > 0 && excludes.empty() {
				addFailure(entry.path, true, errors.New(msg.PartialDeleteFailed))
				continue
			}
			if len(dirEntries) > 0 {
				continue
			}
			if err := scope.RemoveEmptyDirectory(entry.path); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				addFailure(entry.path, true, err)
			}
			continue
		}
		if err := scope.RemoveFile(entry.path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			addFailure(entry.path, false, err)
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

	// 解析一次 InstanceFS 与 RootScope, 整个批次复用 root 解析结果, 避免逐规则重复 EvalSymlinks.
	fs, err := instancefs.NewFromProcess(sp)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}
	destSafe, err := fs.Resolve(req.DestDir)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}
	destAbs := destSafe.AbsPath()
	if destAbs == "" {
		web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, errors.New(msg.TargetPathEmpty))
		return
	}
	scope, err := fs.RootScope()
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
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
		if err := scope.EnsureWithinRoot(destAbs, false); err != nil {
			web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, err)
			return
		}
		if err := scope.EnsurePathComponents(destAbs, true); err != nil {
			web.WriteAPIError(w, http.StatusBadRequest, msg.FilePathInvalid, err)
			return
		}
	}
	excludes, err := resolveFileBatchExcludeMatcher(fs, scope, req.Exclude)
	if writeError(w, http.StatusBadRequest, msg.FilePathInvalid, err) {
		return
	}
	dups := newCopyDuplicateResolver()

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

		srcSafe, err := fs.Resolve(rule.Path)
		if err != nil {
			fail(rule.Path, msg.FilePathInvalid, rule.IsDir)
			continue
		}
		if srcSafe.RelSlash() == "" {
			fail(rule.Path, msg.FilePathRequired, rule.IsDir)
			continue
		}
		srcAbs := srcSafe.AbsPath()
		if err := scope.EnsureWithinRoot(srcAbs, false); err != nil {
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
			dstAbs, err = resolveFileBatchActionDestination(scope, dups, destAbs, srcAbs, isDir, action, req.CopyDuplicate)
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
				if err := removeDirectoryWithinRootRespectingExcludes(r.Context(), scope, srcAbs, excludes); err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return
					}
					failPartialDelete(fail, rule.Path, true, err)
					continue
				}
				success()
				continue
			}
			if err := scope.RemoveFile(srcAbs); err != nil {
				fail(rule.Path, deleteFailureReason(err), false)
				continue
			}
			success()
			continue
		}

		if isDir {
			// 目录 move 快速路径: 无 exclude 且目标不存在时, 尝试单次 os.Rename 移动整个目录.
			// 任一步失败 (含跨卷) 均回退到下面的逐文件合并路径, 目标已存在时也走合并路径.
			if action == "move" && len(req.Exclude) == 0 {
				if _, statErr := os.Lstat(dstAbs); errors.Is(statErr, os.ErrNotExist) {
					renamed, mvErr := moveDirectoryWithinRootFast(scope, srcAbs, dstAbs)
					if mvErr == nil {
						success()
						continue
					}
					if renamed {
						// 目录已移动, 仅 SyncDir 等后续步骤失败: 不再回退, 避免重复操作.
						if errors.Is(mvErr, context.Canceled) || errors.Is(mvErr, context.DeadlineExceeded) {
							return
						}
						fail(rule.Path, batchFailureReason(mvErr), true)
						continue
					}
					if errors.Is(mvErr, context.Canceled) || errors.Is(mvErr, context.DeadlineExceeded) {
						return
					}
				}
			}

			// Always ensure destination directory exists, even if it ends up empty
			// (e.g. everything inside is excluded).
			if err := scope.EnsureDirectory(dstAbs); err != nil {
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
				if err := scope.EnsurePathComponents(dstPath, false); err != nil {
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
					if err := scope.EnsureDirectory(dstPath); err != nil {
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
					dstPath, err = dups.resolve(dstPath)
					if err != nil {
						fail(filepath.ToSlash(srcPath), batchFailureReason(err), false)
						if sseFailed.Load() {
							return getSseErr()
						}
						return nil
					}
					if err := scope.EnsurePathComponents(dstPath, false); err != nil {
						fail(filepath.ToSlash(srcPath), batchFailureReason(err), false)
						if sseFailed.Load() {
							return getSseErr()
						}
						return nil
					}
				}
				if action == "copy" {
					err = scope.CopyFileAtomic(r.Context(), srcPath, dstPath, st.Mode(), req.Overwrite && !req.CopyDuplicate)
				} else {
					err = moveFileWithinRoot(r.Context(), scope, srcPath, dstPath, st.Mode(), req.Overwrite)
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
				if err := removeMovedDirectorySourceWithinRoot(r.Context(), scope, srcAbs, len(req.Exclude) > 0); err != nil {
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
			if err := scope.CopyFileAtomic(r.Context(), srcAbs, dstAbs, info.Mode(), req.Overwrite && !req.CopyDuplicate); err != nil {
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
			if err := scope.EnsurePathComponents(dstAbs, false); err != nil {
				fail(rule.Path, batchFailureReason(err), false)
				continue
			}
			if err := moveFileWithinRoot(r.Context(), scope, srcAbs, dstAbs, info.Mode(), req.Overwrite); err != nil {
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
