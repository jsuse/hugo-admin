package posts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMoveArticleToTrashAndRestore(t *testing.T) {
	contentDir := t.TempDir()
	article := filepath.Join(contentDir, "post", "a.md")
	content := "---\ntitle: A\ntags: [test]\n---\n正文\n"
	writeFile(t, article, content)

	ok, message := MoveArticleToTrash(contentDir, "post/a.md")
	if !ok || message != "文章已移至回收站" {
		t.Fatalf("move to trash = %v %q", ok, message)
	}
	if _, err := os.Stat(article); !os.IsNotExist(err) {
		t.Fatalf("原文章仍存在: %v", err)
	}
	if got := GetPosts(contentDir, "", "", "", 1, 20).Total; got != 0 {
		t.Fatalf("回收站文章仍出现在文章列表: %d", got)
	}
	items := GetTrashItems(contentDir)
	if len(items) != 1 || items[0].Title != "A" || items[0].Path != "post/a.md" ||
		items[0].ID == "" || items[0].DeletedAt == "" || len(items[0].Tags) != 1 {
		t.Fatalf("回收站列表 = %#v", items)
	}
	payload := filepath.Join(trashRoot(contentDir), items[0].ID, trashPayloadName)
	if data, err := os.ReadFile(payload); err != nil || string(data) != content {
		t.Fatalf("回收站内容 = %q, %v", data, err)
	}

	ok, message = RestoreTrashArticle(contentDir, items[0].ID)
	if !ok || message != "文章已恢复" {
		t.Fatalf("restore = %v %q", ok, message)
	}
	if data, err := os.ReadFile(article); err != nil || string(data) != content {
		t.Fatalf("恢复后的内容 = %q, %v", data, err)
	}
	if items := GetTrashItems(contentDir); len(items) != 0 {
		t.Fatalf("恢复后回收站应为空: %#v", items)
	}
	if ok, _ := MoveArticleToTrash(contentDir, "post/a.md"); !ok {
		t.Fatal("恢复后的文章应能再次移至回收站")
	}
	if ok, message := MoveArticleToTrash(contentDir, "post/a.md"); ok || !strings.Contains(message, "文件不存在") {
		t.Fatalf("重复移动 = %v %q", ok, message)
	}
}

func TestRestoreTrashArticlePathConflict(t *testing.T) {
	contentDir := t.TempDir()
	article := filepath.Join(contentDir, "post", "a.md")
	writeFile(t, article, "---\ntitle: 旧文章\n---\n旧内容\n")
	if ok, message := MoveArticleToTrash(contentDir, "post/a.md"); !ok {
		t.Fatal(message)
	}
	id := GetTrashItems(contentDir)[0].ID
	writeFile(t, article, "---\ntitle: 新文章\n---\n新内容\n")

	if ok, message := RestoreTrashArticle(contentDir, id); ok || !strings.Contains(message, "原文章路径已存在") {
		t.Fatalf("冲突恢复 = %v %q", ok, message)
	}
	if data, _ := os.ReadFile(article); !strings.Contains(string(data), "新文章") {
		t.Fatalf("冲突时新文章被覆盖: %q", data)
	}
	if len(GetTrashItems(contentDir)) != 1 {
		t.Fatal("冲突时回收站条目应保留")
	}
	if err := os.Remove(article); err != nil {
		t.Fatal(err)
	}
	if ok, message := RestoreTrashArticle(contentDir, id); !ok {
		t.Fatalf("移除冲突后恢复失败: %s", message)
	}
	if data, _ := os.ReadFile(article); !strings.Contains(string(data), "旧文章") {
		t.Fatalf("恢复内容错误: %q", data)
	}
}

func TestDeleteTrashArticlePermanently(t *testing.T) {
	contentDir := t.TempDir()
	article := filepath.Join(contentDir, "post", "a.md")
	keep := filepath.Join(contentDir, "post", "keep.md")
	writeFile(t, article, "---\ntitle: A\n---\nA\n")
	writeFile(t, keep, "---\ntitle: Keep\n---\nKeep\n")
	if ok, message := MoveArticleToTrash(contentDir, "post/a.md"); !ok {
		t.Fatal(message)
	}
	id := GetTrashItems(contentDir)[0].ID

	if ok, message := DeleteTrashArticle(contentDir, "../a"); ok || !strings.Contains(message, "无效") {
		t.Fatalf("非法 ID = %v %q", ok, message)
	}
	if ok, message := DeleteTrashArticle(contentDir, id); !ok || message != "文章已彻底删除" {
		t.Fatalf("permanent delete = %v %q", ok, message)
	}
	if _, err := os.Stat(filepath.Join(trashRoot(contentDir), id)); !os.IsNotExist(err) {
		t.Fatalf("回收站文件仍存在: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("未选中的正常文章被删除: %v", err)
	}
	if ok, _ := RestoreTrashArticle(contentDir, id); ok {
		t.Fatal("彻底删除后不应还能恢复")
	}
}

func TestTrashLocalizedSymlinkRoundTrip(t *testing.T) {
	contentDir := t.TempDir()
	target := filepath.Join(contentDir, "zh-cn", "post", "demo", "index.md")
	writeFile(t, target, "---\ntitle: 中文文章\n---\n正文\n")
	link := filepath.Join(contentDir, "post", "zh-cn--demo.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	linkTarget := filepath.Join("..", "zh-cn", "post", "demo", "index.md")
	if err := os.Symlink(linkTarget, link); err != nil {
		t.Skipf("当前环境不支持符号链接: %v", err)
	}

	if ok, message := MoveArticleToTrash(contentDir, "post/zh-cn--demo.md"); !ok {
		t.Fatal(message)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("链接目标仍存在: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("列表入口链接仍存在: %v", err)
	}
	items := GetTrashItems(contentDir)
	if len(items) != 1 || items[0].Path != "post/zh-cn--demo.md" || items[0].Title != "中文文章" {
		t.Fatalf("符号链接回收站条目 = %#v", items)
	}
	if ok, message := RestoreTrashArticle(contentDir, items[0].ID); !ok {
		t.Fatal(message)
	}
	if got, err := os.Readlink(link); err != nil || got != linkTarget {
		t.Fatalf("恢复链接 = %q, %v", got, err)
	}
	if data, err := os.ReadFile(link); err != nil || !strings.Contains(string(data), "中文文章") {
		t.Fatalf("恢复链接内容 = %q, %v", data, err)
	}
}

func TestMoveArticleToTrashRejectsUnsafeTargets(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	outside := filepath.Join(root, "outside.md")
	otherContent := filepath.Join(contentDir, "pages", "about.md")
	plainText := filepath.Join(contentDir, "post", "notes.txt")
	for _, path := range []string{outside, otherContent, plainText} {
		writeFile(t, path, "保留\n")
	}
	if err := os.MkdirAll(filepath.Join(contentDir, "post", "directory.md"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, filePath := range []string{"", "../outside.md", outside, "pages/about.md", "post/notes.txt", "post/directory.md"} {
		if ok, message := MoveArticleToTrash(contentDir, filePath); ok {
			t.Fatalf("不应移动 %q: %q", filePath, message)
		}
	}
	for _, path := range []string{outside, otherContent, plainText} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("拒绝移动后文件应保留 %s: %v", path, err)
		}
	}
	link := filepath.Join(contentDir, "post", "linked.md")
	if err := os.Symlink(outside, link); err == nil {
		if ok, _ := MoveArticleToTrash(contentDir, "post/linked.md"); ok {
			t.Fatal("不应通过符号链接移动站外文件")
		}
		if _, err := os.Stat(outside); err != nil {
			t.Fatalf("符号链接目标应保留: %v", err)
		}
	}
}

func TestBulkTrashOperationsAndEmpty(t *testing.T) {
	contentDir := t.TempDir()
	writeFile(t, filepath.Join(contentDir, "post", "a.md"), "---\ntitle: A\n---\nA\n")
	writeFile(t, filepath.Join(contentDir, "post", "b.md"), "---\ntitle: B\n---\nB\n")
	outside := filepath.Join(t.TempDir(), "outside.md")
	writeFile(t, outside, "outside")

	result := BulkTrashArticles(contentDir, []string{"post/a.md", "post/missing.md", "../outside.md"})
	if result["success"] != false || result["total_count"] != 3 || result["trashed_count"] != 1 || result["failed_count"] != 2 {
		t.Fatalf("批量移动结果 = %#v", result)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("越界文件应保留: %v", err)
	}
	items := GetTrashItems(contentDir)
	if len(items) != 1 {
		t.Fatalf("回收站条目 = %#v", items)
	}
	restored := BulkRestoreTrashArticles(contentDir, []string{items[0].ID})
	if restored["success"] != true || restored["restored_count"] != 1 {
		t.Fatalf("批量恢复 = %#v", restored)
	}
	for _, path := range []string{"post/a.md", "post/b.md"} {
		if ok, message := MoveArticleToTrash(contentDir, path); !ok {
			t.Fatal(message)
		}
	}
	empty := EmptyTrash(contentDir)
	if empty["success"] != true || empty["deleted_count"] != 2 || len(GetTrashItems(contentDir)) != 0 {
		t.Fatalf("清空回收站 = %#v", empty)
	}
}
