package store

import (
	"database/sql"
	"errors"
	"time"

	"anqiong/internal/auth"
	"anqiong/internal/id"
	"anqiong/internal/model"
)

var (
	ErrTokenNotFound = errors.New("令牌不存在")
	ErrTokenExpired  = errors.New("令牌已过期")
	ErrTokenRevoked  = errors.New("令牌已撤销")
)

// CreateAPIToken 保存 token 哈希，返回不带明文的记录。明文由调用层生成并只返回一次。
func (s *Store) CreateAPIToken(name, plainToken, scope, createdBy, expiresAt string) (*model.APIToken, error) {
	t := &model.APIToken{
		ID: id.New(), Name: name, Prefix: tokenPrefix(plainToken), Scope: scope,
		CreatedBy: createdBy, CreatedAt: time.Now().UTC(),
	}
	if len(t.Prefix) > 12 {
		t.Prefix = t.Prefix[:12]
	}
	if expiresAt != "" {
		if parsed, err := time.Parse(time.RFC3339, expiresAt); err == nil {
			utc := parsed.UTC()
			t.ExpiresAt = &utc
		}
	}
	err := s.exec("INSERT INTO api_tokens(id,name,token_hash,prefix,scope,created_by,created_at,last_used_at,expires_at,revoked) VALUES(?,?,?,?,?,?,?,?,?,0)",
		t.ID, t.Name, auth.HashToken(plainToken), t.Prefix, t.Scope, t.CreatedBy,
		t.CreatedAt.Format(time.RFC3339Nano), "", dateString(t.ExpiresAt))
	return t, err
}

// ResolveAPIToken 用明文 token 查库并校验有效性；有效时更新时间戳。
func (s *Store) ResolveAPIToken(plainToken string) (*model.APIToken, error) {
	var t model.APIToken
	var created, lastUsed, expires string
	var revoked int
	err := s.db.QueryRow("SELECT id,name,prefix,scope,created_by,created_at,last_used_at,expires_at,revoked FROM api_tokens WHERE token_hash=?",
		auth.HashToken(plainToken)).Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &t.CreatedBy, &created, &lastUsed, &expires, &revoked)
	if err == sql.ErrNoRows {
		return nil, ErrTokenNotFound
	}
	if err != nil {
		return nil, err
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	if lastUsed != "" {
		parsed, _ := time.Parse(time.RFC3339Nano, lastUsed)
		t.LastUsedAt = &parsed
	}
	if expires != "" {
		parsed, _ := time.Parse(time.RFC3339Nano, expires)
		t.ExpiresAt = &parsed
		if time.Now().UTC().After(parsed) {
			return nil, ErrTokenExpired
		}
	}
	t.Revoked = revoked != 0
	if t.Revoked {
		return nil, ErrTokenRevoked
	}
	now := now()
	_ = s.exec("UPDATE api_tokens SET last_used_at=? WHERE id=?", now, t.ID)
	return &t, nil
}

func (s *Store) ListAPITokens() ([]*model.APIToken, error) {
	rows, err := s.db.Query("SELECT id,name,prefix,scope,created_by,created_at,last_used_at,expires_at,revoked FROM api_tokens ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.APIToken{}
	for rows.Next() {
		var t model.APIToken
		var created, lastUsed, expires string
		var revoked int
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &t.CreatedBy, &created, &lastUsed, &expires, &revoked); err != nil {
			return nil, err
		}
		t.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		if lastUsed != "" {
			p, _ := time.Parse(time.RFC3339Nano, lastUsed)
			t.LastUsedAt = &p
		}
		if expires != "" {
			p, _ := time.Parse(time.RFC3339Nano, expires)
			t.ExpiresAt = &p
		}
		t.Revoked = revoked != 0
		out = append(out, &t)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAPIToken(tokenID string) error {
	return s.exec("UPDATE api_tokens SET revoked=1 WHERE id=?", tokenID)
}

func (s *Store) DeleteAPIToken(tokenID string) error {
	return s.exec("DELETE FROM api_tokens WHERE id=?", tokenID)
}

func tokenPrefix(plain string) string {
	if len(plain) > 8 {
		return plain[:8]
	}
	return plain
}

func dateString(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}
