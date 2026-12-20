package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestArticleTrashHTTPFlow(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	for rel, content := range map[string]string{
		"post/a.md": "---\ntitle: A\ntags: [test]\n---\nA\n",
		"post/b.md": "---\ntitle: B\ntags: [test]\n---\nB\n",
	} {
		path := filepath.Join(contentDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := newTestServerWithContent(t, contentDir)
	client := ts.Client()
	login(t, client, ts.URL)
	trashBulk := func(payload map[string]any) (int, map[string]any) {
		return doJSON(t, client, http.MethodPost, ts.URL+"/api/article/delete/bulk", payload)
	}
	trashList := func() (int, map[string]any) {
		return doJSON(t, client, http.MethodGet, ts.URL+"/api/article/trash", nil)
	}

	for _, payload := range []map[string]any{
		{}, {"file_paths": []string{}}, {"file_paths": []any{"post/b.md", 42}}, {"file_paths": []any{" "}},
	} {
		if status, body := trashBulk(payload); status != http.StatusBadRequest || body["success"] != false {
			t.Fatalf("非法请求 = %d %#v", status, body)
		}
	}
	if _, err := os.Stat(filepath.Join(contentDir, "post", "b.md")); err != nil {
		t.Fatalf("非法请求不应移动文章: %v", err)
	}

	status, body := trashBulk(map[string]any{
		"file_paths": []string{"post/a.md", "post/missing.md", "../outside.md"},
	})
	if status != http.StatusOK || body["success"] != false || body["total_count"] != float64(3) ||
		body["trashed_count"] != float64(1) || body["failed_count"] != float64(2) {
		t.Fatalf("部分成功响应 = %d %#v", status, body)
	}
	if _, err := os.Stat(filepath.Join(contentDir, "post", "a.md")); !os.IsNotExist(err) {
		t.Fatalf("文章 a 应已移出文章目录: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("越界文件应保留: %v", err)
	}
	status, body = doJSON(t, client, http.MethodGet, ts.URL+"/api/posts", nil)
	if status != http.StatusOK || len(body["posts"].([]any)) != 1 || body["total"] != float64(1) {
		t.Fatalf("移动后的文章列表 = %d %#v", status, body)
	}

	status, body = trashList()
	items, _ := body["posts"].([]any)
	if status != http.StatusOK || body["success"] != true || body["total"] != float64(1) || len(items) != 1 {
		t.Fatalf("回收站列表 = %d %#v", status, body)
	}
	item, _ := items[0].(map[string]any)
	if item["title"] != "A" || item["path"] != "post/a.md" || item["deleted_at"] == "" {
		t.Fatalf("回收站条目 = %#v", item)
	}
	id, _ := item["id"].(string)
	if id == "" {
		t.Fatal("回收站条目缺少 id")
	}
	if _, err := os.Stat(filepath.Join(contentDir, ".admin", "trash", id, "article.md")); err != nil {
		t.Fatalf("回收站中应保留文章内容: %v", err)
	}

	status, body = doJSON(t, client, http.MethodPost, ts.URL+"/api/article/trash/restore", map[string]any{"ids": []string{}})
	if status != http.StatusBadRequest {
		t.Fatalf("空恢复请求 = %d %#v", status, body)
	}
	status, body = doJSON(t, client, http.MethodPost, ts.URL+"/api/article/trash/restore", map[string]any{"ids": []string{id}})
	if status != http.StatusOK || body["success"] != true || body["restored_count"] != float64(1) {
		t.Fatalf("恢复响应 = %d %#v", status, body)
	}
	if data, err := os.ReadFile(filepath.Join(contentDir, "post", "a.md")); err != nil || string(data) != "---\ntitle: A\ntags: [test]\n---\nA\n" {
		t.Fatalf("恢复文章内容 = %q, %v", data, err)
	}
	status, body = trashList()
	if status != http.StatusOK || body["total"] != float64(0) {
		t.Fatalf("恢复后的回收站 = %d %#v", status, body)
	}

	status, body = trashBulk(map[string]any{"file_paths": []string{"post/b.md"}})
	if status != http.StatusOK || body["success"] != true || body["trashed_count"] != float64(1) {
		t.Fatalf("全部移动响应 = %d %#v", status, body)
	}
	_, body = trashList()
	item = body["posts"].([]any)[0].(map[string]any)
	id = item["id"].(string)
	status, body = doJSON(t, client, http.MethodPost, ts.URL+"/api/article/trash/delete", map[string]any{"ids": []string{id}})
	if status != http.StatusOK || body["success"] != true || body["deleted_count"] != float64(1) {
		t.Fatalf("彻底删除响应 = %d %#v", status, body)
	}
	if _, err := os.Stat(filepath.Join(contentDir, ".admin", "trash", id)); !os.IsNotExist(err) {
		t.Fatalf("彻底删除后回收站文件仍存在: %v", err)
	}
	if _, err := os.Stat(filepath.Join(contentDir, "post", "a.md")); err != nil {
		t.Fatalf("彻底删除 b 不应影响 a: %v", err)
	}

	status, body = trashBulk(map[string]any{"file_paths": []string{"post/a.md"}})
	if status != http.StatusOK || body["success"] != true {
		t.Fatalf("再次移动 = %d %#v", status, body)
	}
	status, body = doJSON(t, client, http.MethodPost, ts.URL+"/api/article/trash/empty", nil)
	if status != http.StatusOK || body["success"] != true || body["deleted_count"] != float64(1) {
		t.Fatalf("清空回收站 = %d %#v", status, body)
	}
	status, body = trashList()
	if status != http.StatusOK || body["total"] != float64(0) {
		t.Fatalf("清空后的回收站 = %d %#v", status, body)
	}
}

func TestArticleTrashLocalizedSymlinkHTTP(t *testing.T) {
	contentDir := t.TempDir()
	target := filepath.Join(contentDir, "zh-cn", "post", "demo", "index.md")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("---\ntitle: 中文文章\n---\n正文\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(contentDir, "post", "zh-cn--demo.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "zh-cn", "post", "demo", "index.md"), link); err != nil {
		t.Skipf("当前环境不支持符号链接: %v", err)
	}

	ts := newTestServerWithContent(t, contentDir)
	client := ts.Client()
	login(t, client, ts.URL)
	status, body := doJSON(t, client, http.MethodPost, ts.URL+"/api/article/delete/bulk", map[string]any{
		"file_paths": []string{"post/zh-cn--demo.md"},
	})
	if status != http.StatusOK || body["success"] != true || body["trashed_count"] != float64(1) {
		t.Fatalf("符号链接移动响应 = %d %#v", status, body)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("链接目标仍存在: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("列表入口链接仍存在: %v", err)
	}
	status, body = doJSON(t, client, http.MethodGet, ts.URL+"/api/article/trash", nil)
	if status != http.StatusOK || len(body["posts"].([]any)) != 1 {
		t.Fatalf("符号链接回收站列表 = %d %#v", status, body)
	}
}
