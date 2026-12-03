package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// handleCreateToken 生成 API Token。明文只在本次响应返回，之后无法再次读取。
func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "跨站请求被拒绝")
		return
	}
	var in struct {
		Name      string `json:"name"`
		Scope     string `json:"scope"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 || len(in.Name) > 64 {
		fail(w, http.StatusBadRequest, "令牌名称需为 2-64 个字符")
		return
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	switch scope {
	case "":
		scope = "read"
	case "read", "write", "admin":
	default:
		fail(w, http.StatusBadRequest, "权限范围只能是 read / write / admin")
		return
	}
	// 生成 32 字节随机 token，带固定前缀便于识别。
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		fail(w, http.StatusInternalServerError, "生成令牌失败")
		return
	}
	plain := "anq_" + hex.EncodeToString(buf)
	expires := strings.TrimSpace(in.ExpiresAt)
	if expires != "" {
		if _, err := time.Parse(time.RFC3339, expires); err != nil {
			fail(w, http.StatusBadRequest, "过期时间需为 RFC3339 格式")
			return
		}
	}
	user := currentUser(r)
	createdBy := ""
	if user != nil {
		createdBy = user.ID
	}
	t, err := s.st.CreateAPIToken(in.Name, plain, scope, createdBy, expires)
	if err != nil {
		fail(w, http.StatusInternalServerError, "保存令牌失败: "+err.Error())
		return
	}
	s.audit(r, "token.create", t.ID, in.Name+" ("+scope+")")
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": t.ID, "name": t.Name, "prefix": t.Prefix, "scope": t.Scope,
		"created_at": t.CreatedAt, "expires_at": t.ExpiresAt,
		"token":   plain,
		"warning": "请立即保存明文令牌，此后无法再次查看",
	})
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.st.ListAPITokens()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tokens)
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.st.RevokeAPIToken(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "token.revoke", id, "撤销 API Token")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.st.DeleteAPIToken(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "token.delete", id, "删除 API Token")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
