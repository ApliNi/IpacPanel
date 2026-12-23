package api

import (
	atomicfile "IpacPanel/controller/src/atomic/file"
	"IpacPanel/controller/src/compat"
	cfg "IpacPanel/controller/src/config"
	"IpacPanel/controller/src/instancefs"
	"IpacPanel/controller/src/msg"
	"container/heap"
	"context"
	"errors"

	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	process "IpacPanel/controller/src/process"
)

const (
	maxFileSearchLen   = 4096
	maxFilePathTextLen = 4096
)

func textTooLong(value string, maxLen int) bool {
	return utf8.RuneCountInString(value) > maxLen
}

// batchFailureReason 将批量文件操作中的底层错误映射为用户可读的失败原因,
// 避免将底层错误字符串直接透传给前端; 默认返回通用操作失败提示.
func batchFailureReason(err error) string {
	switch {
	case err == nil:
		return ""
	case os.IsPermission(err) || strings.Contains(strings.ToLower(err.Error()), "permission"):
		return msg.PermissionDenied
	case os.IsNotExist(err):
		return msg.FileNotFound
	case errors.Is(err, instancefs.ErrPathOutsideInstanceRoot):
		return msg.PathOutsideInstanceRoot
	default:
		return msg.OperationFailed
	}
}

func writeNewFileAtomic(sp *process.InstanceProcess, targetPath string, data []byte, overwrite bool, mode os.FileMode) error {
	targetPath = strings.TrimSpace(targetPath)
	if targetPath == "" {
		return errors.New(msg.TargetPathEmpty)
	}
	rootPath, err := instancefs.GetInstanceRootPath(sp)
	if err != nil {
		return err
	}
	if err := instancefs.EnsureNewPathWithinInstanceRoot(sp, targetPath); err != nil {
		return err
	}
	return instancefs.WriteFileAtomicWithinRoot(rootPath, targetPath, data, overwrite, mode)
}

type moveFileCopiedRemoveSourceError struct {
	SrcPath string
	DstPath string
	Err     error
}

func (err *moveFileCopiedRemoveSourceError) Error() string {
	return "文件已复制, 删除源失败: " + err.Err.Error()
}

func (err *moveFileCopiedRemoveSourceError) Unwrap() error {
	return err.Err
}

func moveFileWithinRoot(ctx context.Context, scope *instancefs.RootScope, srcPath string, dstPath string, mode os.FileMode, overwrite bool) error {
	if err := scope.RenameFileOnly(srcPath, dstPath, overwrite); err != nil {
		if !compat.IsCrossDeviceRenameError(err) {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := scope.CopyFileAtomic(ctx, srcPath, dstPath, mode, overwrite); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := scope.RemoveFile(srcPath); err != nil {
			return &moveFileCopiedRemoveSourceError{SrcPath: srcPath, DstPath: dstPath, Err: err}
		}
	}
	return nil
}

// moveDirectoryWithinRootFast 尝试用单次 os.Rename 移动整个目录 (同卷快速路径).
// renamed 报告源目录是否已被移动, 供调用方在 SyncDir 等后续失败时避免回退重复操作.
func moveDirectoryWithinRootFast(scope *instancefs.RootScope, srcPath string, dstPath string) (renamed bool, err error) {
	if err := scope.EnsurePathComponents(srcPath, false); err != nil {
		return false, err
	}
	if err := scope.EnsurePathComponents(dstPath, false); err != nil {
		return false, err
	}
	if err := os.Rename(srcPath, dstPath); err != nil {
		if compat.IsCrossDeviceRenameError(err) {
			return false, err
		}
		return false, err
	}
	if err := atomicfile.SyncDir(filepath.Dir(dstPath)); err != nil {
		return true, err
	}
	return true, atomicfile.SyncDir(filepath.Dir(srcPath))
}

type fileEntry struct {
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

type fileEntryLite struct {
	Name      string
	LowerName string
	IsDir     bool
	Size      int64
	ModTime   string
}

type fileListResponse struct {
	Path          string      `json:"path"`
	Entries       []fileEntry `json:"entries"`
	Page          int         `json:"page"`
	PageSize      int         `json:"page_size"`
	TotalCount    int         `json:"total_count"`
	TotalPages    int         `json:"total_pages"`
	HasPrev       bool        `json:"has_prev"`
	HasNext       bool        `json:"has_next"`
	RequestedPath string      `json:"requested_path,omitempty"`
	Fallback      bool        `json:"fallback,omitempty"`
	Missing       bool        `json:"missing,omitempty"`
}

const (
	fileListPageSize      = 200
	fileListScanBatchSize = 256
	maxFileListHeapItems  = 10000
)

type fileCreateFileRequest struct {
	Instance  string `json:"instance"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Content   string `json:"content"`
	Overwrite bool   `json:"overwrite"`
}

type fileCreateDirRequest struct {
	Instance string `json:"instance"`
	Path     string `json:"path"`
	Name     string `json:"name"`
}

type fileRenameRequest struct {
	Instance string `json:"instance"`
	Path     string `json:"path"`
	NewName  string `json:"new_name"`
}

type fileDeleteRequest struct {
	Instance string `json:"instance"`
	Path     string `json:"path"`
}

type fileContentResponse struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

type fileSaveRequest struct {
	Instance string `json:"instance"`
	Path     string `json:"path"`
	Content  string `json:"content"`
}

type fileBatchActionRequest struct {
	Instance      string                `json:"instance"`
	Action        string                `json:"action"`
	DestDir       string                `json:"dest_dir"`
	Overwrite     bool                  `json:"overwrite"`
	CopyDuplicate bool                  `json:"copy_duplicate"`
	Include       []instancefs.FileRule `json:"include"`
	Exclude       []instancefs.FileRule `json:"exclude"`
}

type fileExtractRequest struct {
	Instance    string `json:"instance"`
	Path        string `json:"path"`
	TargetPath  string `json:"target_path"`
	ExtractHere bool   `json:"extract_here"`
	Overwrite   bool   `json:"overwrite"`
}

func ensureTrailingSlash(p string) string {
	if p == "" {
		return ""
	}
	if strings.HasSuffix(p, "/") {
		return p
	}
	return p + "/"
}

func buildPagedFileEntries(items []fileEntryLite) []fileEntry {
	entries := make([]fileEntry, 0, len(items))
	for _, item := range items {
		entry := fileEntry{
			Name:    item.Name,
			IsDir:   item.IsDir,
			Size:    item.Size,
			ModTime: item.ModTime,
		}
		entries = append(entries, entry)
	}
	return entries
}

func compareFileListItems(a fileEntryLite, b fileEntryLite) int {
	if a.IsDir != b.IsDir {
		if a.IsDir {
			return -1
		}
		return 1
	}
	if c := compareFileListNames(a.Name, b.Name); c != 0 {
		return c
	}
	// 自然序下完全等价时用原始名称做确定性稳定排序 (如 "1" 与 "01")
	return strings.Compare(a.Name, b.Name)
}

// compareFileListNames 对文件名进行自然排序 (大小写不敏感, 连续数字按数值比较).
// 目录已由调用方在 compareFileListItems 中优先排序, 此处仅处理名称.
func compareFileListNames(a string, b string) int {
	ai, bi := 0, 0
	for ai < len(a) && bi < len(b) {
		ar, br := a[ai], b[bi]
		aDigit := ar >= '0' && ar <= '9'
		bDigit := br >= '0' && br <= '9'
		if aDigit && bDigit {
			astart, bstart := ai, bi
			for ai < len(a) && a[ai] >= '0' && a[ai] <= '9' {
				ai++
			}
			for bi < len(b) && b[bi] >= '0' && b[bi] <= '9' {
				bi++
			}
			if c := compareFileDigitRuns(a[astart:ai], b[bstart:bi]); c != 0 {
				return c
			}
			continue
		}
		if aDigit != bDigit {
			// 数字段排在文字段之前 (保持与原 ASCII 顺序一致: 0-9 在 A-Z/a-z 之前)
			if aDigit {
				return -1
			}
			return 1
		}
		// 不区分大小写比较文字
		arLow, brLow := foldASCIIUpper(ar), foldASCIIUpper(br)
		if arLow != brLow {
			if arLow < brLow {
				return -1
			}
			return 1
		}
		ai++
		bi++
	}
	switch {
	case ai == len(a) && bi == len(b):
		return 0
	case ai == len(a):
		return -1
	default:
		return 1
	}
}

// compareFileDigitRuns 比较两段连续数字的数值大小 (忽略前导零).
func compareFileDigitRuns(a string, b string) int {
	ai, bi := 0, 0
	for ai < len(a)-1 && a[ai] == '0' {
		ai++
	}
	for bi < len(b)-1 && b[bi] == '0' {
		bi++
	}
	aLen, bLen := len(a)-ai, len(b)-bi
	if aLen != bLen {
		if aLen < bLen {
			return -1
		}
		return 1
	}
	for i := range aLen {
		ac, bc := a[ai+i], b[bi+i]
		if ac != bc {
			if ac < bc {
				return -1
			}
			return 1
		}
	}
	return 0
}

// foldASCIIUpper 将 ASCII 小写字母转为大写, 实现大小写不敏感的名称比较.
func foldASCIIUpper(ch byte) byte {
	if ch >= 'a' && ch <= 'z' {
		return ch - ('a' - 'A')
	}
	return ch
}

type fileListMaxHeap []fileEntryLite

func (h fileListMaxHeap) Len() int { return len(h) }

func (h fileListMaxHeap) Less(i int, j int) bool {
	return compareFileListItems(h[i], h[j]) > 0
}

func (h fileListMaxHeap) Swap(i int, j int) { h[i], h[j] = h[j], h[i] }

func (h *fileListMaxHeap) Push(x any) {
	*h = append(*h, x.(fileEntryLite))
}

func (h *fileListMaxHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func scanFileListPage(targetPath string, page int, query string, pageSize int) ([]fileEntryLite, int, int, int, error) {
	if page < 0 {
		return nil, 0, 0, 0, errors.New(msg.InvalidPage)
	}
	if page == 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = fileListPageSize
	}
	if textTooLong(query, maxFileSearchLen) {
		return nil, 0, 0, 0, errors.New(msg.FileQueryTooLong)
	}
	query = strings.ToLower(strings.TrimSpace(query))

	topK := maxFileListHeapItems
	if page <= maxFileListHeapItems/pageSize {
		topK = page * pageSize
	}

	dir, err := os.Open(targetPath)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	defer dir.Close()

	items := &fileListMaxHeap{}
	heap.Init(items)
	totalCount := 0

	for {
		entries, readErr := dir.ReadDir(fileListScanBatchSize)
		for _, entry := range entries {
			name := entry.Name()
			lowerName := strings.ToLower(name)
			if query != "" && !strings.Contains(lowerName, query) {
				continue
			}
			totalCount++
			if topK <= 0 {
				continue
			}
			item := fileEntryLite{
				Name:      name,
				LowerName: lowerName,
				IsDir:     entry.IsDir(),
			}
			if items.Len() < topK {
				heap.Push(items, item)
				continue
			}
			if compareFileListItems(item, (*items)[0]) < 0 {
				(*items)[0] = item
				heap.Fix(items, 0)
			}
		}
		if readErr == nil {
			continue
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		return nil, 0, 0, 0, readErr
	}

	totalPages := (totalCount + pageSize - 1) / pageSize
	if totalPages == 0 {
		return []fileEntryLite{}, totalCount, totalPages, 1, nil
	}

	clampedPage := page
	if clampedPage > totalPages {
		clampedPage = totalPages
	}
	if clampedPage > maxFileListHeapItems/pageSize {
		return nil, 0, 0, 0, errors.New(msg.FileListPageTooDeep)
	}

	selected := make([]fileEntryLite, items.Len())
	copy(selected, *items)
	sort.Slice(selected, func(i int, j int) bool {
		return compareFileListItems(selected[i], selected[j]) < 0
	})

	start := (clampedPage - 1) * pageSize
	if start >= len(selected) {
		return []fileEntryLite{}, totalCount, totalPages, clampedPage, nil
	}
	end := start + pageSize
	if end > len(selected) {
		end = len(selected)
	}
	pageItems := selected[start:end]
	filteredItems := make([]fileEntryLite, 0, len(pageItems))
	for _, item := range pageItems {
		info, infoErr := os.Lstat(filepath.Join(targetPath, item.Name))
		if infoErr != nil {
			if errors.Is(infoErr, os.ErrNotExist) {
				continue
			}
			return nil, 0, 0, 0, infoErr
		}
		item.Size = info.Size()
		item.ModTime = info.ModTime().Format(cfg.FileTimeLayout)
		filteredItems = append(filteredItems, item)
	}

	return filteredItems, totalCount, totalPages, clampedPage, nil
}

func buildFileListJumpResponse(sp *process.InstanceProcess, requestedPath string, page int, query string) (*fileListResponse, error) {
	rootPath, normalizedPath, err := instancefs.ResolveFileListJumpPath(sp, requestedPath)
	if err != nil {
		return nil, err
	}
	return buildResolvedFileListResponse(sp, rootPath, normalizedPath, page, query)
}

func buildFileListResponse(sp *process.InstanceProcess, relativePath string, page int, query string) (*fileListResponse, error) {
	rootPath, normalizedPath, err := instancefs.ResolveInstanceFilePath(sp, relativePath)
	if err != nil {
		return nil, err
	}
	return buildResolvedFileListResponse(sp, rootPath, normalizedPath, page, query)
}

func buildResolvedFileListResponse(sp *process.InstanceProcess, rootPath string, normalizedPath string, page int, query string) (*fileListResponse, error) {
	rootPath = filepath.Clean(rootPath)
	normalizedPath = instancefs.NormalizeRelativeFilePath(normalizedPath)
	targetPath := rootPath
	if normalizedPath != "" {
		targetPath = filepath.Join(rootPath, filepath.FromSlash(normalizedPath))
	}

	if err := instancefs.EnsureResolvedPathWithinInstanceRoot(sp, targetPath); err != nil {
		return nil, err
	}
	info, err := os.Stat(targetPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New(msg.PathNotDirectory)
	}

	items, totalCount, totalPages, page, err := scanFileListPage(targetPath, page, query, fileListPageSize)
	if err != nil {
		return nil, err
	}
	pagedItems := buildPagedFileEntries(items)

	return &fileListResponse{
		Path:       ensureTrailingSlash(normalizedPath),
		Entries:    pagedItems,
		Page:       page,
		PageSize:   fileListPageSize,
		TotalCount: totalCount,
		TotalPages: totalPages,
		HasPrev:    page > 1,
		HasNext:    totalPages > 0 && page < totalPages,
	}, nil
}
