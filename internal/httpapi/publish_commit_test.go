package httpapi

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sun-praise/hugo-admin/v3/internal/auth"
	"github.com/sun-praise/hugo-admin/v3/internal/config"
	"github.com/sun-praise/hugo-admin/v3/internal/git"
	"github.com/sun-praise/hugo-admin/v3/internal/realtime"
)

func newPublishCommitTestServer(t *testing.T, articles map[string]string) (string, *httptest.Server) {
	t.Helper()
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	write(".gitignore", "*.lock\n")
	write("notes.txt", "initial\n")
	write("translation-state.json", "{\"files\":{}}\n")
	for rel, content := range articles {
		write(filepath.ToSlash(filepath.Join("content", rel)), content)
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Publish Test")
	runGit("config", "user.email", "publish@test.local")
	runGit("add", "-A")
	runGit("commit", "-m", "test: initial")
	write("notes.txt", "keep this change uncommitted\n")
	write("translation-state.json", "{\"files\":{\"post/draft.md\":{\"sourceHash\":\"new\"}}}\n")

	gitSvc, err := git.New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(t.TempDir(), "auth.json")
	store, err := auth.OpenStore(authPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(&config.Config{
		SecretKey:     devSecret,
		AuthStorePath: authPath,
		AdminUIDir:    root,
		ContentDir:    contentDir,
		HugoRoot:      root,
	}, store, realtime.NewBroker(), Options{Git: gitSvc})
	ts := httptest.NewServer(srv)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.Client().Jar = jar
	t.Cleanup(ts.Close)
	login(t, ts.Client(), ts.URL)
	return root, ts
}

func assertPublishCommit(t *testing.T, root string) {
	t.Helper()
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSuffix(string(out), "\n"); got != " M notes.txt" {
		t.Fatalf("发布后工作区状态 = %q", got)
	}
	cmd = exec.Command("git", "show", "--name-only", "--format=", "HEAD")
	cmd.Dir = root
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	files := string(out)
	if !strings.Contains(files, "content/post/draft.md") || !strings.Contains(files, "translation-state.json") {
		t.Fatalf("发布提交缺少内容或翻译状态:\n%s", files)
	}
	if strings.Contains(files, "notes.txt") {
		t.Fatalf("发布提交带入了无关改动:\n%s", files)
	}
}

func TestArticlePublishCommitsContentAndTranslationState(t *testing.T) {
	root, ts := newPublishCommitTestServer(t, map[string]string{
		"post/draft.md": "---\ntitle: 草稿\ndraft: true\n---\n\n正文\n",
	})
	status, body := doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/article/publish", map[string]any{
		"file_path": "post/draft.md",
	})
	if status != http.StatusOK || body["success"] != true {
		t.Fatalf("publish = %d %#v", status, body)
	}
	if hash, _ := body["commit_hash"].(string); len(hash) != 40 {
		t.Fatalf("commit_hash = %#v", body["commit_hash"])
	}
	if msg, _ := body["commit_error"].(string); msg != "" {
		t.Fatalf("commit_error = %q", msg)
	}
	assertPublishCommit(t, root)
}

func TestArticleBulkPublishCommitsContentAndTranslationState(t *testing.T) {
	root, ts := newPublishCommitTestServer(t, map[string]string{
		"post/draft.md": "---\ntitle: 草稿\ndraft: true\n---\n\n正文\n",
		"post/live.md":  "---\ntitle: 已发布\ndraft: false\n---\n\n正文\n",
	})
	status, body := doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/article/publish/bulk", map[string]any{
		"file_paths": []string{"post/draft.md", "post/live.md"},
	})
	if status != http.StatusMultiStatus {
		t.Fatalf("bulk publish = %d %#v", status, body)
	}
	if hash, _ := body["commit_hash"].(string); len(hash) != 40 {
		t.Fatalf("commit_hash = %#v", body["commit_hash"])
	}
	assertPublishCommit(t, root)
}
