package httpapi

import (
	"net/http"
	"strings"

	"github.com/sun-praise/hugo-admin/v3/internal/posts"
)

func requiredIDs(r *http.Request) ([]string, bool) {
	values, has := jsonDict(r)["ids"].([]any)
	if !has || len(values) == 0 {
		return nil, false
	}
	ids := make([]string, 0, len(values))
	for _, value := range values {
		id, ok := value.(string)
		if !ok || strings.TrimSpace(id) == "" {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

func (s *Server) handleArticleTrashList(w http.ResponseWriter, r *http.Request) {
	items := posts.GetTrashItems(s.cfg.ContentDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "posts": items, "total": len(items),
	})
}

func (s *Server) handleArticleTrashRestore(w http.ResponseWriter, r *http.Request) {
	ids, ok := requiredIDs(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "message": "ids 必须是非空字符串数组",
		})
		return
	}
	writeJSON(w, http.StatusOK, posts.BulkRestoreTrashArticles(s.cfg.ContentDir, ids))
}

func (s *Server) handleArticleTrashDelete(w http.ResponseWriter, r *http.Request) {
	ids, ok := requiredIDs(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "message": "ids 必须是非空字符串数组",
		})
		return
	}
	writeJSON(w, http.StatusOK, posts.BulkDeleteTrashArticles(s.cfg.ContentDir, ids))
}

func (s *Server) handleArticleTrashEmpty(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, posts.EmptyTrash(s.cfg.ContentDir))
}
