package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 机器客户端 Bearer 鉴权通道已移除：携带 Authorization: Bearer 头
// 不再等价于登录，未登录一律 401。
func TestBearerTokenChannelRemoved(t *testing.T) {
	ts := newTestServerOpts(t, "", Options{})
	for _, token := range []string{"anything", "agent-secret", ""} {
		req, err := http.NewRequest("GET", ts.URL+"/api/posts", nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatalf("Bearer %q = %d, 应拒绝", token, resp.StatusCode)
		}
	}
	// token 管理端点已下线：登录后访问得到路由层的 404
	client := ts.Client()
	login(t, client, ts.URL)
	status, body := doJSON(t, client, "GET", ts.URL+"/api/settings/api-token", nil)
	if status != http.StatusNotFound || !strings.Contains(body["message"].(string), "接口不存在") {
		t.Fatalf("GET /api/settings/api-token = %d %#v, 应 404", status, body)
	}
}

// JSON 模式导入：默认草稿、AI 开关默认关（无 OPENROUTER 警告），
// 已有 frontmatter 的 title 保留。
func TestArticleImportJSON(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	contentDir := t.TempDir()
	ts := newTestServerOpts(t, contentDir, Options{})
	client := ts.Client()
	login(t, client, ts.URL)

	status, body := doJSON(t, client, "POST", ts.URL+"/api/article/import", map[string]any{
		"filename": "agent-note.md",
		"content":  "---\ntitle: Agent 投递\n---\n\n正文内容。",
	})
	if status != 200 || body["success"] != true {
		t.Fatalf("import = %d %#v", status, body)
	}
	path, _ := body["path"].(string)
	if !strings.HasPrefix(path, "post/") || !strings.HasSuffix(path, "/index.md") {
		t.Fatalf("path = %q", path)
	}
	if w := body["warnings"].([]any); len(w) != 0 {
		t.Fatalf("warnings = %#v, 默认不应触发 AI 开关", w)
	}
	raw, err := os.ReadFile(filepath.Join(contentDir, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"title: Agent 投递", "draft: true", "正文内容。"} {
		if !strings.Contains(text, want) {
			t.Fatalf("file 缺少 %q:\n%s", want, text)
		}
	}
}

// draft:false 可显式放行；无 frontmatter 时标题从首个 H1 派生。
func TestArticleImportJSONDraftFalse(t *testing.T) {
	contentDir := t.TempDir()
	ts := newTestServerOpts(t, contentDir, Options{})
	client := ts.Client()
	login(t, client, ts.URL)

	status, body := doJSON(t, client, "POST", ts.URL+"/api/article/import", map[string]any{
		"content": "# 无 frontmatter 标题\n\n内容",
		"draft":   false,
	})
	if status != 200 || body["success"] != true {
		t.Fatalf("import = %d %#v", status, body)
	}
	raw, err := os.ReadFile(filepath.Join(contentDir, filepath.FromSlash(body["path"].(string))))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"draft: false", "title: 无 frontmatter 标题"} {
		if !strings.Contains(text, want) {
			t.Fatalf("file 缺少 %q:\n%s", want, text)
		}
	}
}

// 参数校验：空 content、非法扩展名。
func TestArticleImportJSONValidation(t *testing.T) {
	ts := newTestServerOpts(t, "", Options{})
	client := ts.Client()
	login(t, client, ts.URL)

	status, body := doJSON(t, client, "POST", ts.URL+"/api/article/import", map[string]any{"content": "  "})
	if status != 400 || !strings.Contains(body["message"].(string), "content") {
		t.Fatalf("empty content = %d %#v", status, body)
	}
	status, body = doJSON(t, client, "POST", ts.URL+"/api/article/import", map[string]any{
		"content": "x", "filename": "post.txt"})
	if status != 400 || !strings.Contains(body["message"].(string), "txt") {
		t.Fatalf("bad ext = %d %#v", status, body)
	}
}
