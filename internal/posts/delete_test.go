package posts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteArticle(t *testing.T) {
	contentDir := t.TempDir()
	article := filepath.Join(contentDir, "post", "a.md")
	writeFile(t, article, "---\ntitle: A\n---\n正文\n")

	ok, message := DeleteArticle(contentDir, "post/a.md")
	if !ok || message != "文章删除成功" {
		t.Fatalf("delete = %v %q", ok, message)
	}
	if _, err := os.Stat(article); !os.IsNotExist(err) {
		t.Fatalf("文章仍存在: %v", err)
	}

	ok, message = DeleteArticle(contentDir, "post/a.md")
	if ok || !strings.Contains(message, "文件不存在") {
		t.Fatalf("重复删除 = %v %q", ok, message)
	}
}

func TestDeleteArticleLocalizedSymlink(t *testing.T) {
	contentDir := t.TempDir()
	target := filepath.Join(contentDir, "zh-cn", "post", "demo", "index.md")
	writeFile(t, target, "---\ntitle: 中文文章\n---\n正文\n")
	link := filepath.Join(contentDir, "post", "zh-cn--demo.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "zh-cn", "post", "demo", "index.md"), link); err != nil {
		t.Skipf("当前环境不支持符号链接: %v", err)
	}

	ok, message := DeleteArticle(contentDir, "post/zh-cn--demo.md")
	if !ok || message != "文章删除成功" {
		t.Fatalf("delete symlink = %v %q", ok, message)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("链接目标仍存在: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("列表入口链接仍存在: %v", err)
	}
}

func TestDeleteArticleRejectsUnsafeTargets(t *testing.T) {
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

	for _, filePath := range []string{
		"",
		"../outside.md",
		outside,
		"pages/about.md",
		"post/notes.txt",
		"post/directory.md",
	} {
		if ok, message := DeleteArticle(contentDir, filePath); ok {
			t.Fatalf("不应删除 %q: %q", filePath, message)
		}
	}
	for _, path := range []string{outside, otherContent, plainText} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("拒绝删除后文件应保留 %s: %v", path, err)
		}
	}

	link := filepath.Join(contentDir, "post", "linked.md")
	if err := os.Symlink(outside, link); err == nil {
		if ok, _ := DeleteArticle(contentDir, "post/linked.md"); ok {
			t.Fatal("不应通过符号链接删除站外文件")
		}
		if _, err := os.Stat(outside); err != nil {
			t.Fatalf("符号链接目标应保留: %v", err)
		}
	}
}

func TestBulkDeleteArticles(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	writeFile(t, filepath.Join(contentDir, "post", "a.md"), "A")
	writeFile(t, filepath.Join(contentDir, "post", "b.md"), "B")
	writeFile(t, filepath.Join(root, "outside.md"), "outside")

	result := BulkDeleteArticles(contentDir, []string{"post/a.md", "post/missing.md", "../outside.md"})
	if result["success"] != false || result["total_count"] != 3 ||
		result["deleted_count"] != 1 || result["failed_count"] != 2 {
		t.Fatalf("批量结果 = %#v", result)
	}
	results := result["results"].([]map[string]any)
	if results[0]["success"] != true || results[0]["message"] != nil {
		t.Fatalf("results[0] = %#v", results[0])
	}
	for i := 1; i < len(results); i++ {
		if results[i]["success"] != false || results[i]["message"] == nil {
			t.Fatalf("results[%d] = %#v", i, results[i])
		}
	}
	if _, err := os.Stat(filepath.Join(contentDir, "post", "b.md")); err != nil {
		t.Fatalf("未选中的文章应保留: %v", err)
	}
}
