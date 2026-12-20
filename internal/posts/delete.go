package posts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DeleteArticle 删除 content/post 中的 Markdown 文件。符号链接的目标
// 必须位于 contentDir 内，删除时同时移除目标文件和列表入口链接。
func DeleteArticle(contentDir, filePath string) (bool, string) {
	if strings.TrimSpace(filePath) == "" {
		return false, "文件路径不能为空"
	}

	abs := joinContent(contentDir, filePath)
	postDir := filepath.Join(contentDir, "post")
	if !isSafePath(postDir, filepath.Dir(abs)) || strings.ToLower(filepath.Ext(abs)) != ".md" {
		return false, "访问被拒绝:仅支持删除 content/post 下的 Markdown 文件"
	}

	entry, err := os.Lstat(abs)
	if os.IsNotExist(err) {
		return false, fmt.Sprintf("文件不存在: %s", abs)
	}
	if err != nil {
		return false, fmt.Sprintf("删除操作失败: %v", err)
	}

	target := abs
	linked := entry.Mode()&os.ModeSymlink != 0
	if linked {
		target = resolvePath(abs)
		if !isSafePath(contentDir, target) || strings.ToLower(filepath.Ext(target)) != ".md" {
			return false, "访问被拒绝:文章链接目标超出内容目录或不是 Markdown 文件"
		}
	}

	st, err := os.Stat(target)
	if os.IsNotExist(err) {
		return false, fmt.Sprintf("文件不存在: %s", target)
	}
	if err != nil {
		return false, fmt.Sprintf("删除操作失败: %v", err)
	}
	if !st.Mode().IsRegular() {
		return false, "删除操作失败:目标不是普通文件"
	}
	if err := os.Remove(target); err != nil {
		return false, fmt.Sprintf("删除操作失败: %v", err)
	}
	if linked {
		if err := os.Remove(abs); err != nil {
			return false, fmt.Sprintf("目标文件已删除，但删除文章链接失败: %v", err)
		}
	}
	return true, "文章删除成功"
}

// BulkDeleteArticles 逐条删除文章，单篇失败不影响其余文章。
func BulkDeleteArticles(contentDir string, filePaths []string) map[string]any {
	results := make([]map[string]any, 0, len(filePaths))
	deleted, failed := 0, 0
	for _, filePath := range filePaths {
		ok, message := DeleteArticle(contentDir, filePath)
		entry := map[string]any{
			"file_path": filePath,
			"success":   ok,
			"message":   nil,
		}
		if ok {
			deleted++
		} else {
			failed++
			entry["message"] = message
		}
		results = append(results, entry)
	}
	return map[string]any{
		"success":       failed == 0,
		"total_count":   len(filePaths),
		"deleted_count": deleted,
		"failed_count":  failed,
		"results":       results,
	}
}
