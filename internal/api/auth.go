package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"anqiong/internal/auth"
	"anqiong/internal/model"
)

func hashToken(token string) string { return auth.HashToken(token) }

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "跨站请求被拒绝")
		return
	}
	if s.st.CountUsers() > 0 {
		fail(w, http.StatusConflict, "系统已完成初始化")
		return
	}
	if !s.allowLogin(s.clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "尝试过于频繁，请稍后再试")
		return
	}
	var in struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !auth.ConstantEqual(strings.TrimSpace(in.Token), s.cfg.SetupToken) {
		fail(w, http.StatusForbidden, "初始化令牌不正确，请查看服务启动日志")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if len(in.Username) < 3 || len(in.Username) > 32 {
		fail(w, http.StatusBadRequest, "用户名长度需为 3-32 位")
		return
	}
	if len(in.Password) < 8 {
		fail(w, http.StatusBadRequest, "密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		fail(w, http.StatusInternalServerError, "密码处理失败")
		return
	}
	user, err := s.st.CreateUser(in.Username, hash, "admin")
	if err != nil {
		fail(w, http.StatusInternalServerError, "创建管理员失败")
		return
	}
	if err := s.issueSession(w, r, user); err != nil {
		fail(w, http.StatusInternalServerError, "会话创建失败")
		return
	}
	s.st.AddAudit(user.ID, "setup", in.Username, "初始化系统管理员", s.clientIP(r))
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "跨站请求被拒绝")
		return
	}
	ip := s.clientIP(r)
	if !s.allowLogin(ip) {
		fail(w, http.StatusTooManyRequests, "登录尝试过于频繁，请 5 分钟后再试")
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	user, err := s.st.GetUserByUsername(strings.TrimSpace(in.Username))
	if err != nil || !auth.VerifyPassword(user.PasswordHash, in.Password) {
		s.st.AddAudit("", "login_failed", in.Username, "登录失败", ip)
		fail(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if err := s.issueSession(w, r, user); err != nil {
		fail(w, http.StatusInternalServerError, "会话创建失败")
		return
	}
	s.loginMu.Lock()
	delete(s.loginHits, ip)
	s.loginMu.Unlock()
	s.st.AddAudit(user.ID, "login", user.Username, "登录成功", ip)
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil {
		fail(w, http.StatusUnauthorized, "未登录")
		return
	}
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if !auth.VerifyPassword(user.PasswordHash, in.CurrentPassword) {
		fail(w, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if len(in.NewPassword) < 8 {
		fail(w, http.StatusBadRequest, "新密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		fail(w, http.StatusInternalServerError, "密码处理失败")
		return
	}
	if err := s.st.UpdateUserPassword(user.ID, hash); err != nil {
		fail(w, http.StatusInternalServerError, "更新密码失败")
		return
	}
	keep := ""
	if c, err := r.Cookie("anqiong_session"); err == nil {
		keep = hashToken(c.Value)
	}
	_ = s.st.DeleteOtherSessions(user.ID, keep)
	s.audit(r, "account.password", user.ID, "修改登录密码")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, user *model.User) error {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	token := hex.EncodeToString(buf)
	expires := time.Now().Add(7 * 24 * time.Hour)
	if err := s.st.CreateSession(auth.HashToken(token), user.ID, expires); err != nil {
		return err
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name: "anqiong_session", Value: token, Path: "/", Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure,
	})
	return nil
}

func (s *Server) allowLogin(ip string) bool {
	now := time.Now()
	cutoff := now.Add(-5 * time.Minute)
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	list := s.loginHits[ip]
	filtered := list[:0]
	for _, t := range list {
		if t.After(cutoff) {
			filtered = append(filtered, t)
		}
	}
	if len(filtered) >= 10 {
		s.loginHits[ip] = filtered
		return false
	}
	s.loginHits[ip] = append(filtered, now)
	return true
}
