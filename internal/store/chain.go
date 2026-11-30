package store

import (
	"database/sql"
	"fmt"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

func (s *Store) CreateChain(c *model.Chain) error {
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	if c.ID == "" {
		c.ID = id.New()
	}
	if c.Status == "" {
		c.Status = model.ChainOpen
	}
	c.DepthLabel = model.DepthLabel(c.Depth)
	return s.exec(`INSERT INTO chains(id,project_id,task_id,finding_id,title,depth,status,close_reason,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.ProjectID, c.TaskID, c.FindingID, c.Title, c.Depth, c.Status, c.CloseReason,
		c.CreatedBy, c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano))
}

const chainSelect = `SELECT id,project_id,task_id,finding_id,title,depth,status,close_reason,created_by,created_at,updated_at,closed_at FROM chains`

func (s *Store) scanChain(row interface{ Scan(...any) error }) (*model.Chain, error) {
	c := &model.Chain{}
	var created, updated string
	var closed sql.NullString
	if err := row.Scan(&c.ID, &c.ProjectID, &c.TaskID, &c.FindingID, &c.Title, &c.Depth, &c.Status,
		&c.CloseReason, &c.CreatedBy, &created, &updated, &closed); err != nil {
		return nil, err
	}
	c.CreatedAt = ts(created)
	c.UpdatedAt = ts(updated)
	if closed.Valid && closed.String != "" {
		t := ts(closed.String)
		c.ClosedAt = &t
	}
	c.DepthLabel = model.DepthLabel(c.Depth)
	return c, nil
}

func (s *Store) GetChain(chainID string) (*model.Chain, error) {
	c, err := s.scanChain(s.db.QueryRow(chainSelect+" WHERE id=?", chainID))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (s *Store) GetChainByFinding(findingID string) (*model.Chain, error) {
	if findingID == "" {
		return nil, ErrNotFound
	}
	c, err := s.scanChain(s.db.QueryRow(chainSelect+" WHERE finding_id=?", findingID))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (s *Store) ListChains(projectID, taskID, status string, limit int) ([]*model.Chain, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	query := chainSelect + " WHERE 1=1"
	args := []any{}
	if projectID != "" {
		query += " AND project_id=?"
		args = append(args, projectID)
	}
	if taskID != "" {
		query += " AND task_id=?"
		args = append(args, taskID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	query += " ORDER BY updated_at DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Chain{}
	for rows.Next() {
		c, err := s.scanChain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) UpdateChainDepth(chainID string, depth int) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.exec("UPDATE chains SET depth=?,updated_at=? WHERE id=? AND status=?", depth, now, chainID, model.ChainOpen)
}

func (s *Store) CloseChain(chainID, status, reason string) error {
	now := time.Now().UTC()
	return s.exec("UPDATE chains SET status=?,close_reason=?,updated_at=?,closed_at=? WHERE id=?",
		status, reason, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), chainID)
}

func (s *Store) ReopenChain(chainID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.exec("UPDATE chains SET status=?,close_reason='',closed_at=NULL,updated_at=? WHERE id=?",
		model.ChainOpen, now, chainID)
}

func (s *Store) AddChainAttempt(a *model.ChainAttempt) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	res, err := s.db.Exec(`INSERT INTO chain_attempts(chain_id,depth,payload,evidence,verdict,note,created_at)
		VALUES(?,?,?,?,?,?,?)`,
		a.ChainID, a.Depth, a.Payload, a.Evidence, a.Verdict, a.Note, a.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	a.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) ListChainAttempts(chainID string, limit int) ([]*model.ChainAttempt, error) {
	if limit <= 0 || limit > 1000 {
		limit = 300
	}
	rows, err := s.db.Query(`SELECT id,chain_id,depth,payload,evidence,verdict,note,created_at
		FROM chain_attempts WHERE chain_id=? ORDER BY id DESC LIMIT ?`, chainID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.ChainAttempt{}
	for rows.Next() {
		a := &model.ChainAttempt{}
		var created string
		if err := rows.Scan(&a.ID, &a.ChainID, &a.Depth, &a.Payload, &a.Evidence, &a.Verdict, &a.Note, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = ts(created)
		out = append(out, a)
	}
	return out, nil
}

func (s *Store) ChainStats(chainID string) (attempts, blocked, exploited int, lastVerdict string, err error) {
	err = s.queryRow(`SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN verdict='blocked' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN verdict='exploited' THEN 1 ELSE 0 END),0)
		FROM chain_attempts WHERE chain_id=?`, chainID).Scan(&attempts, &blocked, &exploited)
	if err != nil {
		return
	}
	_ = s.queryRow("SELECT verdict FROM chain_attempts WHERE chain_id=? ORDER BY id DESC LIMIT 1", chainID).Scan(&lastVerdict)
	return
}

// BlockedVariantsAtDepth counts distinct blocked payloads for one depth step.
func (s *Store) BlockedVariantsAtDepth(chainID string, depth int) (int, error) {
	var n int
	err := s.queryRow(`SELECT COUNT(DISTINCT payload) FROM chain_attempts
		WHERE chain_id=? AND depth=? AND verdict='blocked' AND payload<>''`, chainID, depth).Scan(&n)
	return n, err
}

// IdleStreak counts attempts since the last exploited one. It drives the
// stop-loss hint: three idle attempts suggest a stop-loss round, six suggest
// halting the chain and re-planning.
func (s *Store) IdleStreak(chainID string) (int, error) {
	var n int
	err := s.queryRow(`SELECT COUNT(*) FROM chain_attempts
		WHERE chain_id=? AND id > COALESCE((SELECT MAX(id) FROM chain_attempts WHERE chain_id=? AND verdict='exploited'), 0)`,
		chainID, chainID).Scan(&n)
	return n, err
}

// LastAttemptDepth returns the depth of the most recent attempt. It is used
// for the blocked-variant gate because the chain depth only advances on an
// exploited attempt, while a blocked attempt can sit one step deeper.
func (s *Store) LastAttemptDepth(chainID string) (int, error) {
	var depth int
	err := s.queryRow("SELECT depth FROM chain_attempts WHERE chain_id=? ORDER BY id DESC LIMIT 1", chainID).Scan(&depth)
	return depth, err
}

func (s *Store) DeleteChainsForProject(projectID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM chain_attempts WHERE chain_id IN (SELECT id FROM chains WHERE project_id=?)", projectID); err != nil {
		return fmt.Errorf("delete chain attempts: %w", err)
	}
	if _, err := tx.Exec("DELETE FROM chains WHERE project_id=?", projectID); err != nil {
		return fmt.Errorf("delete chains: %w", err)
	}
	return tx.Commit()
}
