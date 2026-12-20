package httpapi

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sun-praise/hugo-admin/v3/internal/auth"
	"github.com/sun-praise/hugo-admin/v3/internal/config"
	"github.com/sun-praise/hugo-admin/v3/internal/git"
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
	buildMarker := filepath.Join(t.TempDir(), "hugo-build-invocation")
	binDir := t.TempDir()
	npm := "#!/bin/sh\nprintf '%s\\n' \"$PWD $*\" >> \"$TRANSLATE_TEST_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	hugo := "#!/bin/sh\nprintf '%s\\n' \"$PWD $*\" >> \"$HUGO_BUILD_TEST_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "hugo"), []byte(hugo), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TRANSLATE_TEST_MARKER", marker)
	t.Setenv("HUGO_BUILD_TEST_MARKER", buildMarker)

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

	for {
		data, readErr := os.ReadFile(buildMarker)
		if readErr == nil {
			if got, want := strings.TrimSpace(string(data)), root+" --gc --cleanDestinationDir"; got != want {
				t.Fatalf("hugo invocation = %q, want %q", got, want)
			}
			break
		}
		if !os.IsNotExist(readErr) {
			t.Fatal(readErr)
		}
		if time.Now().After(deadline) {
			t.Fatal("saving a Chinese article did not rebuild the site after translation")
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

func TestSaveTranslateSiteBuildFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test executables are shell scripts")
	}
	root := t.TempDir()
	binDir := t.TempDir()
	npm := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	hugo := "#!/bin/sh\nprintf '%s\\n' 'build failed'\nexit 7\n"
	if err := os.WriteFile(filepath.Join(binDir, "hugo"), []byte(hugo), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	broker := realtime.NewBroker()
	events := broker.Subscribe()
	defer broker.Unsubscribe(events)
	q := &saveTranslateQueue{root: root, srv: &Server{broker: broker}}
	q.run()

	var failure string
	for {
		select {
		case event := <-events:
			if event.Name == "translate.done" {
				t.Fatalf("站点构建失败后仍收到完成事件: %#v", event)
			}
			if event.Name == "translate.failed" {
				failure = event.Data
			}
		default:
			if failure == "" {
				t.Fatal("站点构建失败后未收到失败事件")
			}
			if !strings.Contains(failure, `"stage":"building"`) || !strings.Contains(failure, "站点更新失败") {
				t.Fatalf("失败事件 = %s", failure)
			}
			return
		}
	}
}

func TestFileSaveDoesNotStageOrCommitSiteUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test executables are shell scripts")
	}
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
		return string(out)
	}
	write(".gitignore", "*.lock\n")
	write("content/post/a.md", "---\ntitle: 中文\ndraft: false\n---\n\n正文\n")
	write("translation-state.json", "{\"files\":{}}\n")
	write("public/index.html", "old\n")
	write("notes.txt", "initial\n")
	write("scripts/translate-content.mjs", "// test fixture\n")
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Save Translate Test")
	runGit("config", "user.email", "save-translate@test.local")
	runGit("add", "-A")
	runGit("commit", "-m", "test: initial")
	write("translation-state.json", "{\"files\":{\"post/a.md\":{\"sourceHash\":\"new\"}}}\n")
	write("notes.txt", "keep this change uncommitted\n")

	binDir := t.TempDir()
	npm := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(npm), 0o755); err != nil {
		t.Fatal(err)
	}
	hugo := "#!/bin/sh\nprintf '%s\\n' 'updated' > \"$PWD/public/index.html\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "hugo"), []byte(hugo), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	headBefore := strings.TrimSpace(runGit("rev-parse", "HEAD"))
	gitSvc, err := git.New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	settingsSvc := settings.NewService(filepath.Join(t.TempDir(), "settings.json"), nil, "")
	authPath := filepath.Join(t.TempDir(), "auth.json")
	store, err := auth.OpenStore(authPath)
	if err != nil {
		t.Fatal(err)
	}
	broker := realtime.NewBroker()
	events := broker.Subscribe()
	defer broker.Unsubscribe(events)
	srv := New(&config.Config{
		SecretKey:     devSecret,
		AuthStorePath: authPath,
		AdminUIDir:    root,
		ContentDir:    contentDir,
		HugoRoot:      root,
	}, store, broker, Options{Git: gitSvc, Settings: settingsSvc})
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

	statusCode, body := doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/file/save", map[string]any{
		"path":    "post/a.md",
		"content": "---\ntitle: 中文\ndraft: false\n---\n\n正文更新\n",
	})
	if statusCode != http.StatusOK || body["success"] != true || body["translate_queued"] != true {
		t.Fatalf("save = %d %#v", statusCode, body)
	}

	var done string
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for done == "" {
		select {
		case event := <-events:
			if event.Name == "translate.failed" {
				t.Fatalf("保存后站点更新失败: %s", event.Data)
			}
			if event.Name == "translate.done" {
				done = event.Data
			}
		case <-deadline.C:
			t.Fatal("保存文章后未收到站点更新完成事件")
		}
	}
	if !strings.Contains(done, "英文稿已更新，站点已重建") || strings.Contains(done, "改动已提交") {
		t.Fatalf("完成事件 = %q", done)
	}
	if got := strings.TrimSpace(runGit("rev-parse", "HEAD")); got != headBefore {
		t.Fatalf("保存文章不应创建提交: %q -> %q", headBefore, got)
	}
	status := runGit("status", "--porcelain")
	wantStatus := " M content/post/a.md\n M notes.txt\n M public/index.html\n M translation-state.json\n"
	if status != wantStatus {
		t.Fatalf("保存后的改动应全部保持未暂存:\n%s\nwant:\n%s", status, wantStatus)
	}
}
