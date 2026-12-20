package httpapi

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sun-praise/hugo-admin/v3/internal/auth"
	"github.com/sun-praise/hugo-admin/v3/internal/config"
	"github.com/sun-praise/hugo-admin/v3/internal/realtime"
	"github.com/sun-praise/hugo-admin/v3/internal/settings"
)

func TestShouldTranslateOnSave(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"post/zh-cn--hello.md", true},
		{"post/en--hello.md", false},
		{"post/2026-12-20-hello/index.md", true},
		{"post/zh-cn-2026-12-20-hello/index.md", true},
		{"post/en-2026-12-20-hello/index.md", false},
		{"post/hello.md", true},
		{"post/zh-cn--hello.txt", false},
		{"content/zh-cn/post/hello.md", true},
	}
	for _, c := range cases {
		if got := shouldTranslateOnSave(c.path); got != c.want {
			t.Errorf("shouldTranslateOnSave(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestLangOfRelPath(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"post/zh-cn--hello.md", "zh-cn"},
		{"post/en--hello.md", "en"},
		{"post/2026-12-20-hello/index.md", ""},
		{"post/2026-12-20-en-hello/index.md", "en"},
		{"post/2026-12-20-zh-cn-hello/index.md", "zh-cn"},
		{"other/hello.md", ""},
	}
	for _, c := range cases {
		if got := langOfRelPath(c.path); got != c.want {
			t.Errorf("langOfRelPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// 未配置设置服务时（如既有 httpapi 测试）保存不应安排翻译。
func TestQueueSaveTranslateWithoutSettings(t *testing.T) {
	s := &Server{}
	s.saveTrans = &saveTranslateQueue{root: "/tmp"}
	s.queueSaveTranslate("post/zh-cn--hello.md")

	s.saveTrans.mu.Lock()
	pending := s.saveTrans.timer != nil
	s.saveTrans.mu.Unlock()
	if pending {
		t.Fatal("queueSaveTranslate scheduled a run without settings service")
	}
}

// 英文稿与非 Markdown 保存不安排翻译。
func TestQueueSaveTranslateSkipsNonSource(t *testing.T) {
	s := &Server{}
	s.saveTrans = &saveTranslateQueue{root: "/tmp"}
	s.queueSaveTranslate("post/en--hello.md")
	s.queueSaveTranslate("post/zh-cn--hello.txt")

	s.saveTrans.mu.Lock()
	pending := s.saveTrans.timer != nil
	s.saveTrans.mu.Unlock()
	if pending {
		t.Fatal("queueSaveTranslate scheduled a run for a non-source path")
	}
}

func TestFileSaveTriggersTranslation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test npm executable is a shell script")
	}

	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	if err := os.MkdirAll(filepath.Join(contentDir, "post"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "translate-content.mjs"), []byte("// test fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	syncMarker := filepath.Join(t.TempDir(), "sync-invocation")
	syncScript := "#!/bin/sh\nprintf '%s\\n' \"$PWD\" >> \"$SYNC_TEST_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(root, "scripts", "sync-posts.sh"), []byte(syncScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYNC_TEST_MARKER", syncMarker)

	marker := filepath.Join(t.TempDir(), "npm-invocation")
	binDir := t.TempDir()
	npm := "#!/bin/sh\nprintf '%s\\n' \"$PWD $*\" >> \"$TRANSLATE_TEST_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TRANSLATE_TEST_MARKER", marker)

	settingsSvc := settings.NewService(filepath.Join(t.TempDir(), "settings.json"), nil, "")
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
	}, store, realtime.NewBroker(), Options{Settings: settingsSvc})
	ts := httptest.NewServer(srv)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.Client().Jar = jar
	t.Cleanup(ts.Close)
	t.Cleanup(func() {
		srv.saveTrans.mu.Lock()
		if srv.saveTrans.timer != nil {
			srv.saveTrans.timer.Stop()
		}
		srv.saveTrans.mu.Unlock()
	})
	login(t, ts.Client(), ts.URL)

	status, body := doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/file/save", map[string]any{
		"path":    "post/2026-12-20-hello/index.md",
		"content": "---\ntitle: 中文标题\n---\n\n更新后的正文。\n",
	})
	if status != http.StatusOK {
		t.Fatalf("save = %d %#v", status, body)
	}
	if queued, _ := body["translate_queued"].(bool); !queued {
		t.Fatalf("save response did not report queued translation: %#v", body)
	}
	if newPath, _ := body["new_path"].(string); newPath != "post/zh-cn--hello.md" {
		t.Fatalf("save response new_path = %q, body: %#v", newPath, body)
	}

	deadline := time.Now().Add(8 * time.Second)
	for {
		data, readErr := os.ReadFile(marker)
		if readErr == nil {
			if got, want := strings.TrimSpace(string(data)), root+" run translate"; got != want {
				t.Fatalf("npm invocation = %q, want %q", got, want)
			}
			break
		}
		if !os.IsNotExist(readErr) {
			t.Fatal(readErr)
		}
		if time.Now().After(deadline) {
			t.Fatal("saving a Chinese article did not run npm run translate")
		}
		time.Sleep(25 * time.Millisecond)
	}

	syncData, err := os.ReadFile(syncMarker)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(syncData)); got != root {
		t.Fatalf("sync working directory = %q, want %q", got, root)
	}

	saved, err := os.ReadFile(filepath.Join(contentDir, "post", "2026-12-20-hello", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "更新后的正文") {
		t.Fatalf("saved content = %q", saved)
	}
}

func TestPublishDoesNotTriggerTranslation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test npm executable is a shell script")
	}

	contentDir := t.TempDir()
	for _, name := range []string{"draft-a.md", "draft-b.md"} {
		path := filepath.Join(contentDir, "post", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\ntitle: 草稿\ndraft: true\n---\n\n正文\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	marker := filepath.Join(t.TempDir(), "npm-invocation")
	binDir := t.TempDir()
	npm := "#!/bin/sh\nprintf '%s\\n' \"$PWD $*\" >> \"$TRANSLATE_TEST_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TRANSLATE_TEST_MARKER", marker)

	ts := newTestServerOpts(t, contentDir, Options{})
	login(t, ts.Client(), ts.URL)
	status, body := doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/article/publish", map[string]any{
		"file_path": "post/draft-a.md",
	})
	if status != http.StatusOK {
		t.Fatalf("publish = %d %#v", status, body)
	}
	if _, exists := body["new_path"]; exists {
		t.Fatalf("publish response still contains a post-sync path: %#v", body)
	}

	status, body = doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/article/publish/bulk", map[string]any{
		"file_paths": []string{"post/draft-b.md"},
	})
	if status != http.StatusOK {
		t.Fatalf("bulk publish = %d %#v", status, body)
	}

	time.Sleep(750 * time.Millisecond)
	if data, err := os.ReadFile(marker); err == nil {
		t.Fatalf("publishing triggered translation: %s", data)
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSyncedPostPath(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"post/2026-12-20-my-slug/index.md", "post/zh-cn--my-slug.md"},
		{"post/2026-12-20-zh-cn-hello/index.md", "post/zh-cn--hello.md"},
		{"post/2026-12-20-en-hello/index.md", "post/en--hello.md"},
		{"post/zh-cn--already.md", ""},
		{"post/2026-12-20-foo/bar.md", ""},
		{"other/2026-12-20-foo/index.md", ""},
		{"post/2026-12-20-/index.md", ""},
	}
	for _, c := range cases {
		if got := syncedPostPath(c.path); got != c.want {
			t.Errorf("syncedPostPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

func TestSaveSyncCollisionDoesNotTranslate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test npm executable is a shell script")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	syncScript := "#!/bin/sh\nprintf '%s\\n' 'collision, skip: demo'\n"
	if err := os.WriteFile(filepath.Join(root, "scripts", "sync-posts.sh"), []byte(syncScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "translate-content.mjs"), []byte("// fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "npm-invocation")
	binDir := t.TempDir()
	npm := "#!/bin/sh\nprintf '%s\\n' \"$PWD $*\" >> \"$TRANSLATE_TEST_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TRANSLATE_TEST_MARKER", marker)

	q := &saveTranslateQueue{root: root, srv: &Server{broker: realtime.NewBroker()}}
	q.run()
	if data, err := os.ReadFile(marker); err == nil {
		t.Fatalf("translation ran after a sync collision: %s", data)
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
