package posts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sun-praise/hugo-admin/v3/internal/util"
)

const (
	trashPayloadName  = "article.md"
	trashMetadataName = "metadata.json"
)

type trashMetadata struct {
	ID           string    `json:"id"`
	OriginalPath string    `json:"original_path"`
	TargetPath   string    `json:"target_path"`
	LinkTarget   string    `json:"link_target,omitempty"`
	DeletedAt    time.Time `json:"deleted_at"`
}

type TrashItem struct {
	PostItem
	ID        string `json:"id"`
	DeletedAt string `json:"deleted_at"`
}

func trashRoot(contentDir string) string {
	return filepath.Join(contentDir, ".admin", "trash")
}

func ensureTrashRoot(contentDir string) error {
	root := trashRoot(contentDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*\n"), 0o644)
}

func validTrashID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, r := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
		} else if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

func contentRelativePath(contentDir, path string) (string, error) {
	rel, err := filepath.Rel(contentDir, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("路径超出内容目录")
	}
	return filepath.ToSlash(rel), nil
}

func articleSource(contentDir, filePath string) (string, string, string, error) {
	if strings.TrimSpace(filePath) == "" {
		return "", "", "", fmt.Errorf("文件路径不能为空")
	}
	entryPath := joinContent(contentDir, filePath)
	postDir := filepath.Join(contentDir, "post")
	if !isSafePath(postDir, filepath.Dir(entryPath)) || strings.ToLower(filepath.Ext(entryPath)) != ".md" {
		return "", "", "", fmt.Errorf("访问被拒绝:仅支持移动 content/post 下的 Markdown 文件")
	}
	entry, err := os.Lstat(entryPath)
	if os.IsNotExist(err) {
		return "", "", "", fmt.Errorf("文件不存在: %s", entryPath)
	}
	if err != nil {
		return "", "", "", fmt.Errorf("移至回收站失败: %v", err)
	}

	targetPath := entryPath
	linkTarget := ""
	if entry.Mode()&os.ModeSymlink != 0 {
		linkTarget, err = os.Readlink(entryPath)
		if err != nil {
			return "", "", "", fmt.Errorf("读取文章链接失败: %v", err)
		}
		targetPath = resolvePath(entryPath)
		if !isSafePath(contentDir, targetPath) || strings.ToLower(filepath.Ext(targetPath)) != ".md" {
			return "", "", "", fmt.Errorf("访问被拒绝:文章链接目标超出内容目录或不是 Markdown 文件")
		}
	}
	st, err := os.Stat(targetPath)
	if os.IsNotExist(err) {
		return "", "", "", fmt.Errorf("文件不存在: %s", targetPath)
	}
	if err != nil {
		return "", "", "", fmt.Errorf("移至回收站失败: %v", err)
	}
	if !st.Mode().IsRegular() {
		return "", "", "", fmt.Errorf("移至回收站失败:目标不是普通文件")
	}
	return entryPath, targetPath, linkTarget, nil
}

func MoveArticleToTrash(contentDir, filePath string) (bool, string) {
	entryPath, targetPath, linkTarget, err := articleSource(contentDir, filePath)
	if err != nil {
		return false, err.Error()
	}
	originalPath, err := contentRelativePath(contentDir, entryPath)
	if err != nil {
		return false, err.Error()
	}
	targetRel, err := contentRelativePath(contentDir, targetPath)
	if err != nil {
		return false, err.Error()
	}

	id := util.NewOperationID()
	entryDir := filepath.Join(trashRoot(contentDir), id)
	if err := ensureTrashRoot(contentDir); err != nil {
		return false, fmt.Sprintf("移至回收站失败: %v", err)
	}
	if err := os.Mkdir(entryDir, 0o755); err != nil {
		return false, fmt.Sprintf("移至回收站失败: %v", err)
	}
	payloadPath := filepath.Join(entryDir, trashPayloadName)
	rollback := func() {
		if err := os.Rename(payloadPath, targetPath); err != nil {
			return
		}
		if linkTarget != "" {
			if _, err := os.Lstat(entryPath); os.IsNotExist(err) {
				_ = os.Symlink(linkTarget, entryPath)
			}
		}
		_ = os.Remove(filepath.Join(entryDir, trashMetadataName))
		_ = os.Remove(entryDir)
	}
	if err := os.Rename(targetPath, payloadPath); err != nil {
		_ = os.RemoveAll(entryDir)
		return false, fmt.Sprintf("移至回收站失败: %v", err)
	}
	if linkTarget != "" {
		if err := os.Remove(entryPath); err != nil {
			rollback()
			return false, fmt.Sprintf("移至回收站失败: %v", err)
		}
	}
	metadata := trashMetadata{
		ID: id, OriginalPath: originalPath, TargetPath: targetRel,
		LinkTarget: linkTarget, DeletedAt: time.Now(),
	}
	data, err := json.Marshal(metadata)
	if err == nil {
		err = os.WriteFile(filepath.Join(entryDir, trashMetadataName), data, 0o644)
	}
	if err != nil {
		rollback()
		return false, fmt.Sprintf("记录回收站信息失败: %v", err)
	}
	return true, "文章已移至回收站"
}

func readTrashMetadata(contentDir, id string) (trashMetadata, error) {
	var metadata trashMetadata
	if !validTrashID(id) {
		return metadata, fmt.Errorf("无效的回收站条目")
	}
	entryDir := filepath.Join(trashRoot(contentDir), id)
	st, err := os.Lstat(entryDir)
	if err != nil {
		return metadata, fmt.Errorf("回收站条目不存在")
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return metadata, fmt.Errorf("无效的回收站条目")
	}
	data, err := os.ReadFile(filepath.Join(entryDir, trashMetadataName))
	if err != nil || json.Unmarshal(data, &metadata) != nil {
		return trashMetadata{}, fmt.Errorf("回收站条目信息损坏")
	}
	if metadata.ID != id || metadata.OriginalPath == "" || metadata.TargetPath == "" {
		return trashMetadata{}, fmt.Errorf("回收站条目信息损坏")
	}
	entryPath := joinContent(contentDir, metadata.OriginalPath)
	targetPath := joinContent(contentDir, metadata.TargetPath)
	postDir := filepath.Join(contentDir, "post")
	if !isSafePath(postDir, filepath.Dir(entryPath)) || strings.ToLower(filepath.Ext(entryPath)) != ".md" ||
		!isSafePath(contentDir, targetPath) || strings.ToLower(filepath.Ext(targetPath)) != ".md" {
		return trashMetadata{}, fmt.Errorf("回收站条目路径无效")
	}
	if metadata.LinkTarget == "" && metadata.OriginalPath != metadata.TargetPath {
		return trashMetadata{}, fmt.Errorf("回收站条目信息损坏")
	}
	return metadata, nil
}

func GetTrashItems(contentDir string) []TrashItem {
	entries, err := os.ReadDir(trashRoot(contentDir))
	if err != nil {
		return []TrashItem{}
	}
	type datedItem struct {
		item TrashItem
		at   time.Time
	}
	items := make([]datedItem, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		metadata, err := readTrashMetadata(contentDir, entry.Name())
		if err != nil {
			continue
		}
		payloadPath := filepath.Join(trashRoot(contentDir), entry.Name(), trashPayloadName)
		if st, err := os.Lstat(payloadPath); err != nil || !st.Mode().IsRegular() {
			continue
		}
		post := parsePost(payloadPath, contentDir)
		if post == nil {
			continue
		}
		date := ""
		if post.Date != nil {
			date = post.Date.Local().Format("2006-01-02")
		}
		items = append(items, datedItem{
			at: metadata.DeletedAt,
			item: TrashItem{
				ID:        metadata.ID,
				DeletedAt: metadata.DeletedAt.Local().Format("2006-01-02 15:04:05"),
				PostItem: PostItem{
					Title: post.Title, Path: metadata.OriginalPath,
					FullPath: joinContent(contentDir, metadata.TargetPath), Date: date,
					Description: post.Description, Excerpt: post.Excerpt,
					Tags: nonNilStrings(post.Tags), Categories: nonNilStrings(post.Categories),
					Cover: post.Cover, CoverURL: ResolveCoverURL(metadata.OriginalPath, post.Cover),
					ModTime: time.Unix(post.ModTime, 0).Format("2006-01-02 15:04"),
				},
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].at.After(items[j].at) })
	result := make([]TrashItem, 0, len(items))
	for _, item := range items {
		result = append(result, item.item)
	}
	return result
}

func RestoreTrashArticle(contentDir, id string) (bool, string) {
	metadata, err := readTrashMetadata(contentDir, id)
	if err != nil {
		return false, err.Error()
	}
	entryDir := filepath.Join(trashRoot(contentDir), id)
	payloadPath := filepath.Join(entryDir, trashPayloadName)
	if st, err := os.Lstat(payloadPath); err != nil || !st.Mode().IsRegular() {
		return false, "回收站中的文章文件不存在"
	}
	entryPath := joinContent(contentDir, metadata.OriginalPath)
	targetPath := joinContent(contentDir, metadata.TargetPath)
	if _, err := os.Lstat(targetPath); err == nil {
		return false, "恢复失败:原文章路径已存在"
	} else if !os.IsNotExist(err) {
		return false, fmt.Sprintf("恢复失败: %v", err)
	}
	if metadata.LinkTarget != "" {
		if _, err := os.Lstat(entryPath); err == nil {
			return false, "恢复失败:原文章链接已存在"
		} else if !os.IsNotExist(err) {
			return false, fmt.Sprintf("恢复失败: %v", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return false, fmt.Sprintf("恢复失败: %v", err)
	}
	if err := os.Rename(payloadPath, targetPath); err != nil {
		return false, fmt.Sprintf("恢复失败: %v", err)
	}
	rollback := func() {
		_ = os.Rename(targetPath, payloadPath)
	}
	if metadata.LinkTarget != "" {
		if err := os.MkdirAll(filepath.Dir(entryPath), 0o755); err != nil {
			rollback()
			return false, fmt.Sprintf("恢复失败: %v", err)
		}
		if err := os.Symlink(metadata.LinkTarget, entryPath); err != nil {
			rollback()
			return false, fmt.Sprintf("恢复文章链接失败: %v", err)
		}
		if resolvePath(entryPath) != resolvePath(targetPath) {
			_ = os.Remove(entryPath)
			rollback()
			return false, "恢复失败:文章链接目标无效"
		}
	}
	_ = os.RemoveAll(entryDir)
	return true, "文章已恢复"
}

func DeleteTrashArticle(contentDir, id string) (bool, string) {
	if !validTrashID(id) {
		return false, "无效的回收站条目"
	}
	entryDir := filepath.Join(trashRoot(contentDir), id)
	if _, err := os.Lstat(entryDir); os.IsNotExist(err) {
		return false, "回收站条目不存在"
	} else if err != nil {
		return false, fmt.Sprintf("彻底删除失败: %v", err)
	}
	if err := os.RemoveAll(entryDir); err != nil {
		return false, fmt.Sprintf("彻底删除失败: %v", err)
	}
	return true, "文章已彻底删除"
}

func BulkTrashArticles(contentDir string, filePaths []string) map[string]any {
	results := make([]map[string]any, 0, len(filePaths))
	moved, failed := 0, 0
	for _, filePath := range filePaths {
		ok, message := MoveArticleToTrash(contentDir, filePath)
		entry := map[string]any{"file_path": filePath, "success": ok, "message": nil}
		if ok {
			moved++
		} else {
			failed++
			entry["message"] = message
		}
		results = append(results, entry)
	}
	return map[string]any{
		"success": failed == 0, "total_count": len(filePaths),
		"trashed_count": moved, "failed_count": failed, "results": results,
	}
}

func BulkRestoreTrashArticles(contentDir string, ids []string) map[string]any {
	return bulkTrashOperation(ids, func(id string) (bool, string) {
		return RestoreTrashArticle(contentDir, id)
	}, "restored_count")
}

func BulkDeleteTrashArticles(contentDir string, ids []string) map[string]any {
	return bulkTrashOperation(ids, func(id string) (bool, string) {
		return DeleteTrashArticle(contentDir, id)
	}, "deleted_count")
}

func bulkTrashOperation(ids []string, operation func(string) (bool, string), countKey string) map[string]any {
	results := make([]map[string]any, 0, len(ids))
	succeeded, failed := 0, 0
	for _, id := range ids {
		ok, message := operation(id)
		entry := map[string]any{"id": id, "success": ok, "message": nil}
		if ok {
			succeeded++
		} else {
			failed++
			entry["message"] = message
		}
		results = append(results, entry)
	}
	return map[string]any{
		"success": failed == 0, "total_count": len(ids),
		countKey: succeeded, "failed_count": failed, "results": results,
	}
}

func EmptyTrash(contentDir string) map[string]any {
	entries, err := os.ReadDir(trashRoot(contentDir))
	if os.IsNotExist(err) {
		return map[string]any{"success": true, "total_count": 0, "deleted_count": 0, "failed_count": 0}
	}
	if err != nil {
		return map[string]any{"success": false, "total_count": 0, "deleted_count": 0, "failed_count": 0, "message": err.Error()}
	}
	deleted, failed, total := 0, 0, 0
	for _, entry := range entries {
		if entry.Name() == ".gitignore" {
			continue
		}
		total++
		if err := os.RemoveAll(filepath.Join(trashRoot(contentDir), entry.Name())); err != nil {
			failed++
		} else {
			deleted++
		}
	}
	return map[string]any{
		"success": failed == 0, "total_count": total,
		"deleted_count": deleted, "failed_count": failed,
	}
}
