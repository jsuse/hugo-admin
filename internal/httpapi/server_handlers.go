package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sun-praise/hugo-admin/v3/internal/git"
	"github.com/sun-praise/hugo-admin/v3/internal/posts"
	"github.com/sun-praise/hugo-admin/v3/internal/util"
)

// 对齐 publish_routes.py 的 article 端点与 server_routes.py 的
// Hugo 服务器管理端点。

// runTranslateHook 发布成功后后台执行：先同步新建文章目录到语言目录
// （原 sync-new-posts.sh 的逻辑），再跑博客翻译脚本（npm run translate），
// 最后重建 Hugo 站点。全程通过 SSE 推送 translate.progress / translate.done /
// translate.failed 事件，供前端显示“翻译中”与进度、失败报错。
// 失败仅记录日志并推送事件，不影响发布结果。
func (s *Server) runTranslateHook() {
	root := s.cfg.HugoRoot
	scope := util.NewOperationID()
	emit := func(event string, payload map[string]any) {
		full := map[string]any{"scope": scope}
		for k, v := range payload {
			full[k] = v
		}
		s.broker.Broadcast(event, full)
	}
	go func() {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("translate hook panic: %v", err)
				emit("translate.failed", map[string]any{"message": "翻译服务异常，请查看服务端日志"})
			}
		}()
		// 整个 hook 有硬超时：外部命令（sync/translate/hugo）任一卡住时，
		// 超时后命令返回错误走失败分支，确保一定发出 translate.done/failed
		// 终止事件，前端常驻的“翻译中”Toast 才不会永远挂着。
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		emit("translate.progress", map[string]any{"stage": "sync", "percent": 5, "message": "正在同步文章..."})
		if out, err := exec.CommandContext(ctx, "bash", filepath.Join(root, "scripts", "sync-posts.sh")).CombinedOutput(); err != nil {
			log.Printf("sync hook failed (dir=%s): %v: %s", root, err, out)
		} else if len(out) > 0 {
			log.Printf("sync hook done (dir=%s): %s", root, out)
		}
		emit("translate.progress", map[string]any{"stage": "translating", "percent": 30, "message": "翻译中，请稍候（可能需要 1-2 分钟）..."})
		cmd := exec.CommandContext(ctx, "npm", "run", "translate")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := extractTranslateError(string(out))
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				msg = "翻译超时（超过 15 分钟未完成），请稍后重试或检查翻译服务"
			}
			log.Printf("translate hook failed (dir=%s): %v: %s", root, err, out)
			emit("translate.failed", map[string]any{"message": msg})
			return
		}
		log.Printf("translate hook done (dir=%s): %s", root, out)
		emit("translate.progress", map[string]any{"stage": "building", "percent": 85, "message": "正在重建站点..."})
		// 重新构建站点，让新发布/新生成的英文版立即可见。
		build := exec.CommandContext(ctx, "hugo", "--gc", "--cleanDestinationDir")
		build.Dir = root
		buildOut, buildErr := build.CombinedOutput()
		if buildErr != nil {
			log.Printf("hugo build failed (dir=%s): %v: %s", root, buildErr, buildOut)
			emit("translate.failed", map[string]any{"message": "站点构建失败: " + buildErr.Error()})
			return
		}
		log.Printf("hugo build done (dir=%s): %s", root, buildOut)

		// 自动提交本次发布产生的改动，让 Git 页“推送”有内容可推。
		// 无可提交改动时静默跳过；失败仅记录日志，不影响发布结果。
		if s.gitSvc != nil {
			emit("translate.progress", map[string]any{"stage": "commit", "percent": 95, "message": "正在提交改动..."})
			if _, err := s.gitSvc.CommitChanges("publish: 发布文章并生成英文版", nil); err != nil {
				if errors.Is(err, git.ErrNothingToCommit) {
					log.Printf("commit hook: nothing to commit (dir=%s)", root)
				} else {
					log.Printf("commit hook failed (dir=%s): %v", root, err)
				}
			} else {
				log.Printf("commit hook done (dir=%s)", root)
			}
		}

		emit("translate.done", map[string]any{"percent": 100, "message": "翻译完成，英文版已生成"})
	}()
}

// syncedPostPath 计算发布后 sync-posts.sh 会把新建文章目录同步到的软链接
// 相对路径（对齐 scripts/sync-posts.sh 的命名规则）。仅对
// post/<date>-<slug>/index.md 形式的新建文章生效；其他形式返回空串，
// 前端据此保持原路径。发布钩子异步移动目录后，前端改用此路径加载，
// 避免用已被移走的旧目录路径读取而报“加载文件失败”。
func syncedPostPath(filePath string) string {
	if !strings.HasPrefix(filePath, "post/") || !strings.HasSuffix(filePath, "/index.md") {
		return ""
	}
	name := strings.TrimSuffix(strings.TrimPrefix(filePath, "post/"), "/index.md")
	if strings.Contains(name, "/") {
		return "" // 仅处理 post/ 直属目录
	}
	rest := name
	if len(rest) >= 11 && rest[4] == '-' && rest[7] == '-' && rest[10] == '-' {
		rest = rest[11:] // 去掉 YYYY-MM-DD-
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

// extractTranslateError 从翻译脚本输出中提取简洁的报错信息。
func extractTranslateError(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Error:") || strings.Contains(line, "QianfanError") {
			return line
		}
	}
	return "翻译失败，请查看服务端日志"
}

// GET /api/article/status?file_path=
func (s *Server) handleArticleStatus(w http.ResponseWriter, r *http.Request) {
	filePath := r.URL.Query().Get("file_path")
	if filePath == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "error": "缺少 file_path 参数", "error_code": "MISSING_PARAMETER",
		})
		return
	}
	status := posts.GetPublishStatus(s.cfg.ContentDir, filePath)
	if errMsg, hasErr := status["error"]; hasErr {
		code := http.StatusBadRequest
		if msg, _ := errMsg.(string); strings.Contains(msg, "不存在") {
			code = http.StatusNotFound
		}
		writeJSON(w, code, map[string]any{
			"success": false, "error": errMsg, "error_code": "STATUS_CHECK_FAILED",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "status": status})
}

// POST /api/article/status/bulk {file_paths}
func (s *Server) handleArticleStatusBulk(w http.ResponseWriter, r *http.Request) {
	data := jsonDict(r)
	paths, _ := data["file_paths"].([]any)
	if _, has := data["file_paths"]; !has {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "error": "缺少 file_paths 参数", "error_code": "MISSING_PARAMETER",
		})
		return
	}
	results := make([]map[string]any, 0, len(paths))
	for _, p := range paths {
		filePath, _ := p.(string)
		results = append(results, map[string]any{
			"file_path": filePath,
			"status":    posts.GetPublishStatus(s.cfg.ContentDir, filePath),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "results": results, "count": len(results),
	})
}

// POST /api/article/publish {file_path}
func (s *Server) handleArticlePublish(w http.ResponseWriter, r *http.Request) {
	data := jsonDict(r)
	filePath, has := data["file_path"].(string)
	if !has {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "error": "缺少 file_path 参数", "error_code": "MISSING_PARAMETER",
		})
		return
	}
	ok, message, operationID := posts.PublishArticle(s.cfg.ContentDir, filePath)
	if ok {
		s.runTranslateHook()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":              true,
			"message":              message,
			"operation_id":         operationID,
			"article_path":         filePath,
			"new_path":             syncedPostPath(filePath),
			"draft_status_changed": true,
			"published_at":         time.Now().Format("2006-01-02T15:04:05.999999") + "Z",
		})
		return
	}
	code := http.StatusBadRequest
	switch {
	case strings.Contains(message, "不存在"):
		code = http.StatusNotFound
	case strings.Contains(message, "已经发布") || strings.Contains(message, "访问被拒绝"):
		code = http.StatusConflict
	}
	writeJSON(w, code, map[string]any{
		"success": false, "error": message, "error_code": "PUBLISH_FAILED",
	})
}

// POST /api/article/publish/bulk {file_paths}
func (s *Server) handleArticlePublishBulk(w http.ResponseWriter, r *http.Request) {
	data := jsonDict(r)
	pathsAny, has := data["file_paths"].([]any)
	if !has {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "error": "缺少 file_paths 参数", "error_code": "MISSING_PARAMETER",
		})
		return
	}
	paths := make([]string, 0, len(pathsAny))
	for _, p := range pathsAny {
		if str, ok := p.(string); ok {
			paths = append(paths, str)
		}
	}
	result := posts.BulkPublishArticles(s.cfg.ContentDir, paths)
	if published, _ := result["published_count"].(int); published > 0 {
		s.runTranslateHook()
	}

	failed := result["failed_count"].(int)
	published := result["published_count"].(int)
	status := http.StatusOK
	switch {
	case result["success"] == true || failed == 0:
	case failed > 0 && published > 0:
		status = http.StatusMultiStatus
	default:
		status = http.StatusBadRequest
	}
	writeJSON(w, status, result)
}

// POST /api/article/delete/bulk {file_paths}
func (s *Server) handleArticleDeleteBulk(w http.ResponseWriter, r *http.Request) {
	data := jsonDict(r)
	pathsAny, has := data["file_paths"].([]any)
	if !has || len(pathsAny) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "message": "file_paths 必须是非空数组",
		})
		return
	}
	paths := make([]string, 0, len(pathsAny))
	for _, p := range pathsAny {
		filePath, ok := p.(string)
		if !ok || strings.TrimSpace(filePath) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"success": false, "message": "file_paths 中的文章路径必须是非空字符串",
			})
			return
		}
		paths = append(paths, filePath)
	}
	writeJSON(w, http.StatusOK, posts.BulkDeleteArticles(s.cfg.ContentDir, paths))
}

// GET /api/server/status
func (s *Server) handleServerStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.hugo.Status())
}

// POST /api/server/start {debug?}
func (s *Server) handleServerStart(w http.ResponseWriter, r *http.Request) {
	data := jsonDict(r)
	debug, _ := data["debug"].(bool)
	ok, message := s.hugo.Start(debug, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"success": ok, "message": message, "status": s.hugo.Status(),
	})
}

// POST /api/server/stop
func (s *Server) handleServerStop(w http.ResponseWriter, r *http.Request) {
	ok, message := s.hugo.Stop()
	writeJSON(w, http.StatusOK, map[string]any{
		"success": ok, "message": message, "status": s.hugo.Status(),
	})
}

// GET /api/server/logs?count=
// Python 侧经 socket request_logs 拉历史日志；Go 侧提供等价 REST，
// 前端 SSE 改造批次统一切换。
func (s *Server) handleServerLogs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"logs": s.hugo.RecentLogs(intParam(r, "count", 100))})
}
