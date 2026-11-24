package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

func awarenessToken() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return id.New() + id.New()
	}
	return hex.EncodeToString(b)
}

func (s *Store) CreateAwarenessCampaign(c *model.AwarenessCampaign, targets []*model.AwarenessTarget) error {
	if c.ID == "" {
		c.ID = id.New()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.Status == "" {
		c.Status = model.AwarenessReady
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO awareness_campaigns(id,project_id,name,subject,sender_name,template,base_url,status,created_by,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.ProjectID, c.Name, c.Subject, c.SenderName, c.Template, c.BaseURL, c.Status, c.CreatedBy, c.CreatedAt.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range targets {
		email := strings.ToLower(strings.TrimSpace(t.Email))
		if email == "" || seen[email] {
			continue
		}
		seen[email] = true
		if t.ID == "" {
			t.ID = id.New()
		}
		if t.Token == "" {
			t.Token = awarenessToken()
		}
		if t.CreatedAt.IsZero() {
			t.CreatedAt = time.Now().UTC()
		}
		t.CampaignID = c.ID
		t.Email = email
		t.Link = strings.TrimRight(c.BaseURL, "/") + "/a/" + t.Token
		if _, err := tx.Exec(`INSERT INTO awareness_targets(id,campaign_id,email,name,department,token,created_at)
			VALUES(?,?,?,?,?,?,?)`, t.ID, t.CampaignID, t.Email, t.Name, t.Department, t.Token, t.CreatedAt.Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	c.Targets = len(seen)
	return tx.Commit()
}

func (s *Store) ListAwarenessCampaigns(projectID string) ([]*model.AwarenessCampaign, error) {
	query := `SELECT c.id,c.project_id,p.name,c.name,c.subject,c.sender_name,c.template,c.base_url,c.status,c.created_by,c.created_at,
		(SELECT COUNT(*) FROM awareness_targets t WHERE t.campaign_id=c.id),
		(SELECT COUNT(*) FROM awareness_targets t WHERE t.campaign_id=c.id AND t.clicked_at IS NOT NULL),
		(SELECT COUNT(*) FROM awareness_targets t WHERE t.campaign_id=c.id AND t.reported_at IS NOT NULL)
		FROM awareness_campaigns c LEFT JOIN projects p ON p.id=c.project_id`
	args := []any{}
	if projectID != "" {
		query += ` WHERE c.project_id=?`
		args = append(args, projectID)
	}
	query += ` ORDER BY c.created_at DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.AwarenessCampaign{}
	for rows.Next() {
		var c model.AwarenessCampaign
		var created string
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.ProjectName, &c.Name, &c.Subject, &c.SenderName, &c.Template, &c.BaseURL, &c.Status, &c.CreatedBy, &created, &c.Targets, &c.Clicked, &c.Reported); err != nil {
			return nil, err
		}
		c.CreatedAt = ts(created)
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (s *Store) GetAwarenessCampaign(campaignID string) (*model.AwarenessCampaign, error) {
	rows, err := s.db.Query(`SELECT c.id,c.project_id,p.name,c.name,c.subject,c.sender_name,c.template,c.base_url,c.status,c.created_by,c.created_at,
		(SELECT COUNT(*) FROM awareness_targets t WHERE t.campaign_id=c.id),
		(SELECT COUNT(*) FROM awareness_targets t WHERE t.campaign_id=c.id AND t.clicked_at IS NOT NULL),
		(SELECT COUNT(*) FROM awareness_targets t WHERE t.campaign_id=c.id AND t.reported_at IS NOT NULL)
		FROM awareness_campaigns c LEFT JOIN projects p ON p.id=c.project_id WHERE c.id=?`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, ErrNotFound
	}
	var c model.AwarenessCampaign
	var created string
	if err := rows.Scan(&c.ID, &c.ProjectID, &c.ProjectName, &c.Name, &c.Subject, &c.SenderName, &c.Template, &c.BaseURL, &c.Status, &c.CreatedBy, &created, &c.Targets, &c.Clicked, &c.Reported); err != nil {
		return nil, err
	}
	c.CreatedAt = ts(created)
	return &c, nil
}

func (s *Store) ListAwarenessTargets(campaignID string) ([]*model.AwarenessTarget, error) {
	rows, err := s.db.Query(`SELECT t.id,t.campaign_id,t.email,t.name,t.department,t.token,t.clicked_at,t.reported_at,t.created_at,c.base_url
		FROM awareness_targets t JOIN awareness_campaigns c ON c.id=t.campaign_id
		WHERE t.campaign_id=? ORDER BY t.department, t.email`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.AwarenessTarget{}
	for rows.Next() {
		var t model.AwarenessTarget
		var clicked, reported sql.NullString
		var created, base string
		if err := rows.Scan(&t.ID, &t.CampaignID, &t.Email, &t.Name, &t.Department, &t.Token, &clicked, &reported, &created, &base); err != nil {
			return nil, err
		}
		t.CreatedAt = ts(created)
		if clicked.Valid {
			v := ts(clicked.String)
			t.ClickedAt = &v
		}
		if reported.Valid {
			v := ts(reported.String)
			t.ReportedAt = &v
		}
		t.Link = strings.TrimRight(base, "/") + "/a/" + t.Token
		out = append(out, &t)
	}
	return out, rows.Err()
}

func (s *Store) GetAwarenessTargetByToken(token string) (*model.AwarenessTarget, *model.AwarenessCampaign, error) {
	var t model.AwarenessTarget
	var c model.AwarenessCampaign
	var clicked, reported sql.NullString
	var created, ccreated string
	err := s.db.QueryRow(`SELECT t.id,t.campaign_id,t.email,t.name,t.department,t.token,t.clicked_at,t.reported_at,t.created_at,
		c.project_id,c.name,c.subject,c.sender_name,c.template,c.base_url,c.status,c.created_by,c.created_at
		FROM awareness_targets t JOIN awareness_campaigns c ON c.id=t.campaign_id WHERE t.token=?`, token).
		Scan(&t.ID, &t.CampaignID, &t.Email, &t.Name, &t.Department, &t.Token, &clicked, &reported, &created,
			&c.ProjectID, &c.Name, &c.Subject, &c.SenderName, &c.Template, &c.BaseURL, &c.Status, &c.CreatedBy, &ccreated)
	if err == sql.ErrNoRows {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	t.CreatedAt = ts(created)
	if clicked.Valid {
		v := ts(clicked.String)
		t.ClickedAt = &v
	}
	if reported.Valid {
		v := ts(reported.String)
		t.ReportedAt = &v
	}
	t.Link = strings.TrimRight(c.BaseURL, "/") + "/a/" + t.Token
	c.CreatedAt = ts(ccreated)
	return &t, &c, nil
}

func (s *Store) AddAwarenessEvent(campaignID, targetID, kind, ipHash, uaHash string) (bool, error) {
	if kind != "clicked" && kind != "reported" {
		return false, fmt.Errorf("invalid awareness event")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	nowValue := time.Now().UTC()
	res, err := tx.Exec(`INSERT OR IGNORE INTO awareness_events(campaign_id,target_id,type,ip_hash,ua_hash,ts)
		VALUES(?,?,?,?,?,?)`, campaignID, targetID, kind, ipHash, uaHash, nowValue.Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false, nil
	}
	if kind == "clicked" {
		_, err = tx.Exec(`UPDATE awareness_targets SET clicked_at=COALESCE(clicked_at,?) WHERE id=?`, nowValue.Format(time.RFC3339Nano), targetID)
	} else {
		_, err = tx.Exec(`UPDATE awareness_targets SET reported_at=COALESCE(reported_at,?) WHERE id=?`, nowValue.Format(time.RFC3339Nano), targetID)
	}
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) DeleteAwarenessCampaign(campaignID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM awareness_events WHERE campaign_id=?`, campaignID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM awareness_targets WHERE campaign_id=?`, campaignID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM awareness_campaigns WHERE id=?`, campaignID); err != nil {
		return err
	}
	return tx.Commit()
}
