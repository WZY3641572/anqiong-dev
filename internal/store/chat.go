package store

import (
	"database/sql"
	"errors"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

func (s *Store) CreateConversation(c *model.Conversation) error {
	c.ID = id.New()
	now := time.Now().UTC()
	c.CreatedAt = now
	c.UpdatedAt = now
	if c.Title == "" {
		c.Title = "新对话"
	}
	return s.exec("INSERT INTO conversations(id,title,project_id,provider_id,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
		c.ID, c.Title, c.ProjectID, c.ProviderID, c.CreatedBy, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
}

func (s *Store) ListConversations(limit int) ([]*model.Conversation, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	rows, err := s.db.Query(`SELECT c.id,c.title,c.project_id,c.provider_id,c.created_by,c.created_at,c.updated_at,
		(SELECT COUNT(*) FROM chat_messages m WHERE m.conversation_id=c.id)
		FROM conversations c ORDER BY c.updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Conversation{}
	for rows.Next() {
		var c model.Conversation
		var created, updated string
		if err := rows.Scan(&c.ID, &c.Title, &c.ProjectID, &c.ProviderID, &c.CreatedBy, &created, &updated, &c.MessageCount); err != nil {
			return nil, err
		}
		c.CreatedAt = ts(created)
		c.UpdatedAt = ts(updated)
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (s *Store) GetConversation(id string) (*model.Conversation, error) {
	var c model.Conversation
	var created, updated string
	err := s.queryRow(`SELECT id,title,project_id,provider_id,created_by,created_at,updated_at,
		(SELECT COUNT(*) FROM chat_messages m WHERE m.conversation_id=conversations.id)
		FROM conversations WHERE id=?`, id).Scan(&c.ID, &c.Title, &c.ProjectID, &c.ProviderID, &c.CreatedBy, &created, &updated, &c.MessageCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt = ts(created)
	c.UpdatedAt = ts(updated)
	return &c, nil
}

func (s *Store) UpdateConversation(c *model.Conversation) error {
	c.UpdatedAt = time.Now().UTC()
	return s.exec("UPDATE conversations SET title=?,project_id=?,provider_id=?,updated_at=? WHERE id=?",
		c.Title, c.ProjectID, c.ProviderID, c.UpdatedAt.Format(time.RFC3339Nano), c.ID)
}

func (s *Store) TouchConversation(id, title, projectID, providerID string) error {
	return s.exec("UPDATE conversations SET title=?,project_id=?,provider_id=?,updated_at=? WHERE id=?",
		title, projectID, providerID, now(), id)
}

func (s *Store) DeleteConversation(id string) error {
	if err := s.exec("DELETE FROM chat_messages WHERE conversation_id=?", id); err != nil {
		return err
	}
	return s.exec("DELETE FROM conversations WHERE id=?", id)
}

func (s *Store) AppendChatMessage(conversationID, role, content, meta string) (*model.ChatMessageRecord, error) {
	if meta == "" {
		meta = "{}"
	}
	created := time.Now().UTC()
	res, err := s.db.Exec("INSERT INTO chat_messages(conversation_id,role,content,meta_json,created_at) VALUES(?,?,?,?,?)",
		conversationID, role, content, meta, created.Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	mid, _ := res.LastInsertId()
	return &model.ChatMessageRecord{ID: mid, ConversationID: conversationID, Role: role, Content: content, Meta: meta, CreatedAt: created}, nil
}

func (s *Store) ListChatMessages(conversationID string, limit int) ([]*model.ChatMessageRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	rows, err := s.db.Query(`SELECT id,conversation_id,role,content,meta_json,created_at FROM (
		SELECT id,conversation_id,role,content,meta_json,created_at FROM chat_messages
		WHERE conversation_id=? ORDER BY id DESC LIMIT ?
	) ORDER BY id ASC`, conversationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.ChatMessageRecord{}
	for rows.Next() {
		var m model.ChatMessageRecord
		var created string
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.Meta, &created); err != nil {
			return nil, err
		}
		m.CreatedAt = ts(created)
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (s *Store) ClearChatMessages(conversationID string) error {
	return s.exec("DELETE FROM chat_messages WHERE conversation_id=?", conversationID)
}
