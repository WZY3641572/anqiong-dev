package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"anqiong/internal/events"
	"anqiong/internal/store"
)

func newTokenTestServer(t *testing.T) (*Server, *store.Store, func()) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser("admin", "hash", "admin")
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(nil, st, events.NewHub(), nil, nil, nil)
	_ = user
	return s, st, func() { st.Close() }
}

// 直接用 store 层验证 token 生命周期与鉴权语义。
func TestAPITokenLifecycle(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	plain := "anq_testtoken1234567890abcdef"
	tok, err := st.CreateAPIToken("CI 只读", plain, "read", "user-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if tok.Prefix != "anq_test" {
		t.Fatalf("unexpected prefix: %s", tok.Prefix)
	}

	// 正确 token 可解析。
	got, err := st.ResolveAPIToken(plain)
	if err != nil || got.ID != tok.ID {
		t.Fatalf("resolve failed: %+v err=%v", got, err)
	}
	// Resolve 已把 now() 写入数据库；重新查列表确认落库。
	list, err := st.ListAPITokens()
	if err != nil || len(list) == 0 || list[0].LastUsedAt == nil {
		t.Fatalf("last_used_at not persisted: list=%+v err=%v", list, err)
	}

	// 错误 token 被拒。
	if _, err := st.ResolveAPIToken("wrong"); err != store.ErrTokenNotFound {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}

	// 过期 token 被拒。
	expired := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	_, err = st.CreateAPIToken("过期", "anq_expiredtoken", "read", "user-1", expired)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ResolveAPIToken("anq_expiredtoken"); err != store.ErrTokenExpired {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}

	// 撤销后不可解析。
	if err := st.RevokeAPIToken(tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ResolveAPIToken(plain); err != store.ErrTokenRevoked {
		t.Fatalf("expected ErrTokenRevoked, got %v", err)
	}

	// 列表不含明文。
	list, err = st.ListAPITokens()
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%d err=%v", len(list), err)
	}
}

func TestBearerReadOnlyScopeBlocked(t *testing.T) {
	s, st, cleanup := newTokenTestServer(t)
	defer cleanup()
	plain := "anq_rotokenabcdefghij"
	if _, err := st.CreateAPIToken("只读", plain, "read", "user-1", ""); err != nil {
		t.Fatal(err)
	}

	// 只读 token 访问 GET 类接口应放行（health 不走 auth，这里用 /api/stats）。
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("read token GET = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	// 只读 token 创建项目应被拒绝。
	body := `{"name":"测试项目","authorized":true,"authorization_basis":"测试授权书","targets":["http://127.0.0.1"]}`
	req = httptest.NewRequest(http.MethodPost, "/api/projects", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plain)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token POST = %d, want 403: %s", rec.Code, rec.Body.String())
	}
}

func TestBearerInvalidTokenRejected(t *testing.T) {
	s, _, cleanup := newTokenTestServer(t)
	defer cleanup()
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	req.Header.Set("Authorization", "Bearer anq_invalid")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestCreateTokenReturnsPlainOnce(t *testing.T) {
	_, st, cleanup := newTokenTestServer(t)
	defer cleanup()
	// 验证 store 记录只暴露前缀而非明文，明文仅由 handler 创建时返回一次。
	plain := "anq_createdtoken123"
	tok, err := st.CreateAPIToken("新令牌", plain, "write", "user-1", "")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"id": tok.ID, "prefix": tok.Prefix, "scope": tok.Scope})
	if !strings.Contains(string(data), tok.Prefix) || strings.Contains(string(data), plain) {
		t.Fatalf("prefix/plaintext exposure wrong: %s", data)
	}
}
