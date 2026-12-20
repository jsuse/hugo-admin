package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func headOrEmpty(t *testing.T, dir string) string {
	t.Helper()
	out := runGitAllowFail(t, dir, "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(out)
}

func runGitAllowFail(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func TestPublishSystemRunsPrePublishHook(t *testing.T) {
	repoDir, bareDir := setupRepo(t)
	svc, _ := New(repoDir, nil)
	t.Setenv("HUGO_PRE_PUBLISH_CMD", "echo hook-generated>hook-made.txt")
	bareBefore := headOrEmpty(t, bareDir)

	result := svc.PublishSystem("release: 含钩子产物")
	if result["success"] != true {
		t.Fatalf("result = %#v", result)
	}
	steps, _ := result["steps"].(map[string]any)
	hookStep, ok := steps["hook"].(map[string]any)
	if !ok || hookStep["success"] != true || hookStep["message"] != "钩子执行成功" {
		t.Fatalf("steps = %#v", steps)
	}
	// 钩子生成的文件应被纳入本次提交
	files := runGitT(t, repoDir, "show", "--name-only", "--pretty=format:", "HEAD")
	if !strings.Contains(files, "hook-made.txt") {
		t.Fatalf("commit files = %q", files)
	}
	bareAfter := headOrEmpty(t, bareDir)
	if bareAfter == "" || bareAfter == bareBefore {
		t.Fatalf("bare HEAD 应前进: %q -> %q", bareBefore, bareAfter)
	}
}

func TestPublishSystemHookFailureAborts(t *testing.T) {
	repoDir, bareDir := setupRepo(t)
	svc, _ := New(repoDir, nil)
	repoBefore := headOrEmpty(t, repoDir)
	bareBefore := headOrEmpty(t, bareDir)

	t.Setenv("HUGO_PRE_PUBLISH_CMD", "exit 7")
	result := svc.PublishSystem("release: 不应提交")
	if result["success"] != false {
		t.Fatalf("result = %#v", result)
	}
	msg, _ := result["message"].(string)
	if !strings.Contains(msg, "发布前钩子失败") || !strings.Contains(msg, "退出码 7") {
		t.Fatalf("message = %q", msg)
	}
	steps, _ := result["steps"].(map[string]any)
	hookStep, ok := steps["hook"].(map[string]any)
	if !ok || hookStep["success"] != false {
		t.Fatalf("steps = %#v", steps)
	}
	if _, hasStatus := steps["check_status"]; hasStatus {
		t.Fatalf("钩子失败后不应继续 check_status: %#v", steps)
	}
	if got := headOrEmpty(t, repoDir); got != repoBefore {
		t.Fatalf("repo HEAD 不应变化: %q -> %q", repoBefore, got)
	}
	if got := headOrEmpty(t, bareDir); got != bareBefore {
		t.Fatalf("bare HEAD 不应变化: %q -> %q", bareBefore, got)
	}
}

func TestPublishSystemNoHookKeyWhenUnset(t *testing.T) {
	repoDir, _ := setupRepo(t)
	svc, _ := New(repoDir, nil)
	t.Setenv("HUGO_PRE_PUBLISH_CMD", "")
	result := svc.PublishSystem("release: 无钩子")
	if result["success"] != true {
		t.Fatalf("result = %#v", result)
	}
	steps, _ := result["steps"].(map[string]any)
	if _, exists := steps["hook"]; exists {
		t.Fatalf("未配置钩子时 steps 不应含 hook: %#v", steps)
	}
}

func TestPushRunsPrePublishHook(t *testing.T) {
	repoDir, _ := setupRepo(t)
	svc, _ := New(repoDir, nil)
	t.Setenv("HUGO_PRE_PUBLISH_CMD", "echo pushed>push-hook.txt")

	ok, msg := svc.Push("origin", "", false)
	if !ok {
		t.Fatalf("push = %v %q", ok, msg)
	}
	if !strings.HasPrefix(msg, "推送成功到 origin/main") {
		t.Fatalf("message = %q", msg)
	}
	if strings.Contains(msg, "未提交改动") {
		t.Fatalf("钩子产物已提交时不应再提示未提交改动: %q", msg)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "push-hook.txt")); err != nil {
		t.Fatalf("钩子未在仓库根执行: %v", err)
	}
	files := runGitT(t, repoDir, "show", "--name-only", "--pretty=format:", "HEAD")
	if !strings.Contains(files, "push-hook.txt") {
		t.Fatalf("钩子产物未进入提交: %q", files)
	}
}

func TestPushHookFailureAborts(t *testing.T) {
	repoDir, bareDir := setupRepo(t)
	svc, _ := New(repoDir, nil)
	bareBefore := headOrEmpty(t, bareDir)

	t.Setenv("HUGO_PRE_PUBLISH_CMD", "exit 7")
	ok, msg := svc.Push("origin", "", false)
	if ok || !strings.Contains(msg, "发布前钩子失败") || !strings.Contains(msg, "退出码 7") {
		t.Fatalf("push = %v %q", ok, msg)
	}
	if got := headOrEmpty(t, bareDir); got != bareBefore {
		t.Fatalf("bare HEAD 不应变化: %q -> %q", bareBefore, got)
	}
	t.Setenv("HUGO_PRE_PUBLISH_CMD", "")
	if ok, _ := svc.Push("origin", "", false); !ok {
		t.Fatal("清空钩子后推送应成功")
	}
}
func TestPushBuildsCommitsAndPushesSite(t *testing.T) {
	repoDir, bareDir := setupRepo(t)
	svc, _ := New(repoDir, nil)
	t.Setenv("HUGO_PRE_PUBLISH_CMD", "")
	t.Setenv("HUGO_SITE_BUILD_CMD", "mkdir -p public && printf updated > public/site.txt")

	ok, msg := svc.Push("origin", "", false)
	if !ok {
		t.Fatalf("push = %v %q", ok, msg)
	}
	if subject := strings.TrimSpace(runGitT(t, repoDir, "log", "-1", "--pretty=%s")); subject != "update: 更新站点" {
		t.Fatalf("提交信息 = %q", subject)
	}
	if content := runGitT(t, repoDir, "show", "HEAD:public/site.txt"); content != "updated" {
		t.Fatalf("本地站点产物 = %q", content)
	}
	if content := runGitT(t, bareDir, "show", "HEAD:public/site.txt"); content != "updated" {
		t.Fatalf("远程站点产物 = %q", content)
	}
}

func TestPushSiteBuildFailureAborts(t *testing.T) {
	repoDir, bareDir := setupRepo(t)
	svc, _ := New(repoDir, nil)
	repoBefore := headOrEmpty(t, repoDir)
	bareBefore := headOrEmpty(t, bareDir)
	t.Setenv("HUGO_PRE_PUBLISH_CMD", "")
	t.Setenv("HUGO_SITE_BUILD_CMD", "exit 9")

	ok, msg := svc.Push("origin", "", false)
	if ok || !strings.Contains(msg, "站点构建失败") || !strings.Contains(msg, "退出码 9") {
		t.Fatalf("push = %v %q", ok, msg)
	}
	if got := headOrEmpty(t, repoDir); got != repoBefore {
		t.Fatalf("repo HEAD 不应变化: %q -> %q", repoBefore, got)
	}
	if got := headOrEmpty(t, bareDir); got != bareBefore {
		t.Fatalf("bare HEAD 不应变化: %q -> %q", bareBefore, got)
	}
}
