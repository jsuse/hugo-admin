package httpapi

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sun-praise/hugo-admin/v3/internal/util"
)

// 保存文章后自动更新英文稿：去抖合并连续保存，后台先同步新建文章目录，
// 再跑翻译脚本（npm run translate，按哈希只译变更文件），最后重建 Hugo 站点。
// 保存流程不执行 Git 操作；编辑器在目录同步后切换到返回的新路径。

const (
	saveTranslateDebounce = 5 * time.Second
	saveTranslateTimeout  = 15 * time.Minute
)

type saveTranslateQueue struct {
	root string
	srv  *Server

	mu      sync.Mutex
	timer   *time.Timer
	running bool
	again   bool
}

// queueSaveTranslate 在保存成功后安排一次英文稿更新。连续保存会被去抖合并成
// 一次；翻译运行期间到来的保存标记 again，当前运行结束后再补跑一次。
// 返回是否已排队，以及新建文章同步后的编辑器路径。
func (s *Server) queueSaveTranslate(filePath string) (bool, string) {
	q := s.saveTrans
	if q == nil || s.settingsSvc == nil || q.root == "" {
		return false, ""
	}
	if !s.settingsSvc.AutoTranslateOnSave() {
		return false, ""
	}
	if !shouldTranslateOnSave(filePath) {
		return false, ""
	}
	// 没有翻译脚本的 Hugo 站点静默跳过，避免每次保存都报错。
	if _, err := os.Stat(filepath.Join(q.root, "scripts", "translate-content.mjs")); err != nil {
		return false, ""
	}
	newPath := syncedPostPath(filePath)
	if newPath != "" {
		if _, err := os.Stat(filepath.Join(q.root, "scripts", "sync-posts.sh")); err != nil {
			log.Printf("save translate skipped: sync script not found: %v", err)
			return false, ""
		}
	}
	if _, err := exec.LookPath("npm"); err != nil {
		log.Printf("save translate skipped: npm not found: %v", err)
		return false, ""
	}
	q.mu.Lock()
	q.again = true
	if q.timer != nil {
		q.timer.Stop()
	}
	q.timer = time.AfterFunc(saveTranslateDebounce, q.trigger)
	q.mu.Unlock()
	return true, newPath
}

// shouldTranslateOnSave 仅对中文 Markdown 生效：英文稿自身或非 Markdown
// 文件保存后无需再翻译。
func shouldTranslateOnSave(filePath string) bool {
	if !strings.HasSuffix(filePath, ".md") {
		return false
	}
	return langOfRelPath(filePath) != "en"
}

// langOfRelPath 识别相对 ContentDir 的文章路径语言，对齐 sync-posts.sh 的
// 命名规则：post/en--slug.md、post/en-2026-01-01-slug/index.md。
// 无法识别时返回空串（按 defaultContentLanguage 处理）。
func langOfRelPath(filePath string) string {
	if !strings.HasPrefix(filePath, "post/") {
		return ""
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(filePath, "post/"), "/index.md")
	if len(rest) >= 11 && rest[4] == '-' && rest[7] == '-' && rest[10] == '-' {
		rest = rest[11:] // 去掉 YYYY-MM-DD-
	}
	switch {
	case strings.HasPrefix(rest, "zh-cn-"):
		return "zh-cn"
	case strings.HasPrefix(rest, "en-"):
		return "en"
	}
	return ""
}

// syncedPostPath 计算 sync-posts.sh 为新建文章创建的编辑器软链接路径。
func syncedPostPath(filePath string) string {
	if !strings.HasPrefix(filePath, "post/") || !strings.HasSuffix(filePath, "/index.md") {
		return ""
	}
	name := strings.TrimSuffix(strings.TrimPrefix(filePath, "post/"), "/index.md")
	if strings.Contains(name, "/") {
		return ""
	}
	rest := name
	if len(rest) >= 11 && rest[4] == '-' && rest[7] == '-' && rest[10] == '-' {
		rest = rest[11:]
	}
	lang := "zh-cn"
	switch {
	case strings.HasPrefix(rest, "zh-cn-"):
		rest = rest[len("zh-cn-"):]
	case strings.HasPrefix(rest, "en-"):
		lang = "en"
		rest = rest[len("en-"):]
	}
	if rest == "" {
		return ""
	}
	return "post/" + lang + "--" + rest + ".md"
}

func (q *saveTranslateQueue) trigger() {
	q.mu.Lock()
	if q.running {
		q.mu.Unlock()
		return
	}
	q.running = true
	q.again = false
	q.mu.Unlock()
	go q.loop()
}

func (q *saveTranslateQueue) loop() {
	for {
		q.run()
		q.mu.Lock()
		again := q.again
		if again {
			q.again = false
		} else {
			q.running = false
		}
		q.mu.Unlock()
		if !again {
			return
		}
	}
}

// run 执行一次翻译，全程通过 SSE 推送 translate.progress / translate.done /
// translate.failed，供编辑器显示保存后的翻译进度与结果。
func (q *saveTranslateQueue) run() {
	s := q.srv
	scope := util.NewOperationID()
	emit := func(event string, payload map[string]any) {
		full := map[string]any{"scope": scope}
		for k, v := range payload {
			full[k] = v
		}
		s.broker.Broadcast(event, full)
	}
	defer func() {
		if err := recover(); err != nil {
			log.Printf("save translate panic: %v", err)
			emit("translate.failed", map[string]any{"message": "翻译服务异常，请查看服务端日志"})
		}
	}()

	// 硬超时确保一定发出终止事件，前端常驻的“翻译中”Toast 不会永远挂着。
	ctx, cancel := context.WithTimeout(context.Background(), saveTranslateTimeout)
	defer cancel()

	emit("translate.progress", map[string]any{"stage": "sync", "percent": 5, "message": "正在同步文章目录..."})
	syncScript := filepath.Join(q.root, "scripts", "sync-posts.sh")
	if _, statErr := os.Stat(syncScript); statErr == nil {
		syncCmd := exec.CommandContext(ctx, "bash", syncScript)
		syncCmd.Dir = q.root
		syncOut, syncErr := syncCmd.CombinedOutput()
		if syncErr != nil {
			log.Printf("save sync failed (dir=%s): %v: %s", q.root, syncErr, syncOut)
			emit("translate.failed", map[string]any{"message": "文章目录同步失败，请查看服务端日志"})
			return
		}
		if strings.Contains(string(syncOut), "collision, skip:") {
			log.Printf("save sync collision (dir=%s): %s", q.root, syncOut)
			emit("translate.failed", map[string]any{"message": "文章目录名称冲突，请重新创建文章"})
			return
		}
		if len(syncOut) > 0 {
			log.Printf("save sync done (dir=%s): %s", q.root, syncOut)
		}
	} else if !os.IsNotExist(statErr) {
		log.Printf("save sync skipped (dir=%s): %v", q.root, statErr)
	}

	emit("translate.progress", map[string]any{"stage": "translating", "percent": 30, "message": "正在更新英文稿..."})
	cmd := exec.CommandContext(ctx, "npm", "run", "translate")
	cmd.Dir = q.root
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := extractTranslateError(string(out))
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = "翻译超时（超过 15 分钟未完成），请稍后重试或检查翻译服务"
		}
		log.Printf("save translate failed (dir=%s): %v: %s", q.root, err, out)
		emit("translate.failed", map[string]any{"message": msg})
		return
	}
	if len(out) > 0 {
		log.Printf("save translate done (dir=%s): %s", q.root, out)
	}

	emit("translate.progress", map[string]any{"stage": "building", "percent": 85, "message": "正在更新站点..."})
	build := exec.CommandContext(ctx, "hugo", "--gc", "--cleanDestinationDir")
	build.Dir = q.root
	buildOut, buildErr := build.CombinedOutput()
	if buildErr != nil {
		msg := "站点更新失败，请查看服务端日志"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = "站点更新超时（超过 15 分钟未完成），请稍后重试"
		}
		log.Printf("save site build failed (dir=%s): %v: %s", q.root, buildErr, buildOut)
		emit("translate.failed", map[string]any{"stage": "building", "message": msg})
		return
	}
	if len(buildOut) > 0 {
		log.Printf("save site build done (dir=%s): %s", q.root, buildOut)
	}
	emit("translate.done", map[string]any{"percent": 100, "message": "英文稿已更新，站点已重建"})
}
