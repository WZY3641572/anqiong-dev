package store

import (
	"database/sql"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

func (s *Store) InsertFact(f *model.Fact) error {
	if f.ID == "" {
		f.ID = id.New()
	}
	if f.Status == "" {
		f.Status = model.FactObserved
	}
	if f.Confidence == "" {
		f.Confidence = "medium"
	}
	if f.Version <= 0 {
		f.Version = 1
	}
	nowT := time.Now().UTC()
	if f.CreatedAt.IsZero() {
		f.CreatedAt = nowT
	}
	f.UpdatedAt = nowT
	return s.exec(`INSERT INTO facts(id,project_id,task_id,statement,source,confidence,status,evidence,version,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		f.ID, f.ProjectID, f.TaskID, f.Statement, f.Source, f.Confidence, f.Status, f.Evidence,
		f.Version, f.CreatedBy, f.CreatedAt.Format(time.RFC3339Nano), f.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) ListFacts(projectID, taskID string, limit int) ([]*model.Fact, error) {
	if limit <= 0 || limit > 500 {
		limit = 120
	}
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	if taskID != "" {
		clauses = append(clauses, "task_id=?")
		args = append(args, taskID)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT id,project_id,task_id,statement,source,confidence,status,evidence,version,created_by,created_at,updated_at
		FROM facts WHERE `+joinAnd(clauses)+` ORDER BY updated_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Fact{}
	for rows.Next() {
		var f model.Fact
		var created, updated string
		if err := rows.Scan(&f.ID, &f.ProjectID, &f.TaskID, &f.Statement, &f.Source, &f.Confidence, &f.Status,
			&f.Evidence, &f.Version, &f.CreatedBy, &created, &updated); err != nil {
			return nil, err
		}
		f.CreatedAt, f.UpdatedAt = ts(created), ts(updated)
		out = append(out, &f)
	}
	return out, rows.Err()
}

func (s *Store) GetFact(factID string) (*model.Fact, error) {
	row := s.queryRow(`SELECT id,project_id,task_id,statement,source,confidence,status,evidence,version,created_by,created_at,updated_at
		FROM facts WHERE id=?`, factID)
	var f model.Fact
	var created, updated string
	if err := row.Scan(&f.ID, &f.ProjectID, &f.TaskID, &f.Statement, &f.Source, &f.Confidence, &f.Status,
		&f.Evidence, &f.Version, &f.CreatedBy, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	f.CreatedAt, f.UpdatedAt = ts(created), ts(updated)
	return &f, nil
}

func (s *Store) UpdateFact(f *model.Fact) error {
	if f.Version <= 0 {
		f.Version = 1
	}
	f.Version++
	f.UpdatedAt = time.Now().UTC()
	return s.exec(`UPDATE facts SET statement=?,source=?,confidence=?,status=?,evidence=?,version=?,updated_at=? WHERE id=?`,
		f.Statement, f.Source, f.Confidence, f.Status, f.Evidence, f.Version,
		f.UpdatedAt.Format(time.RFC3339Nano), f.ID)
}

func (s *Store) DeleteFact(factID string) error {
	return s.exec("DELETE FROM facts WHERE id=?", factID)
}

func (s *Store) InsertCapability(c *model.Capability) error {
	if c.ID == "" {
		c.ID = id.New()
	}
	if c.Status == "" {
		c.Status = model.CapabilityActive
	}
	if c.Kind == "" {
		c.Kind = model.CapabilityKindOther
	}
	nowT := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = nowT
	}
	c.UpdatedAt = nowT
	return s.exec(`INSERT INTO capabilities(id,project_id,task_id,name,kind,identity,entry,evidence,status,expires_at,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.ProjectID, c.TaskID, c.Name, c.Kind, c.Identity, c.Entry, c.Evidence, c.Status,
		timeText(c.ExpiresAt), c.CreatedBy, c.CreatedAt.Format(time.RFC3339Nano), c.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) ListCapabilities(projectID, taskID string, limit int) ([]*model.Capability, error) {
	if limit <= 0 || limit > 500 {
		limit = 120
	}
	clauses := []string{"1=1"}
	args := []any{}
	if projectID != "" {
		clauses = append(clauses, "project_id=?")
		args = append(args, projectID)
	}
	if taskID != "" {
		clauses = append(clauses, "task_id=?")
		args = append(args, taskID)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT id,project_id,task_id,name,kind,identity,entry,evidence,status,expires_at,created_by,created_at,updated_at
		FROM capabilities WHERE `+joinAnd(clauses)+` ORDER BY updated_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Capability{}
	for rows.Next() {
		var c model.Capability
		var expires, created, updated sql.NullString
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.TaskID, &c.Name, &c.Kind, &c.Identity, &c.Entry, &c.Evidence,
			&c.Status, &expires, &c.CreatedBy, &created, &updated); err != nil {
			return nil, err
		}
		c.ExpiresAt = nullTime(expires)
		c.CreatedAt, c.UpdatedAt = ts(created.String), ts(updated.String)
		c.Status = c.EffectiveStatus()
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (s *Store) GetCapability(capID string) (*model.Capability, error) {
	row := s.queryRow(`SELECT id,project_id,task_id,name,kind,identity,entry,evidence,status,expires_at,created_by,created_at,updated_at
		FROM capabilities WHERE id=?`, capID)
	var c model.Capability
	var expires, created, updated sql.NullString
	if err := row.Scan(&c.ID, &c.ProjectID, &c.TaskID, &c.Name, &c.Kind, &c.Identity, &c.Entry, &c.Evidence,
		&c.Status, &expires, &c.CreatedBy, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	c.ExpiresAt = nullTime(expires)
	c.CreatedAt, c.UpdatedAt = ts(created.String), ts(updated.String)
	c.Status = c.EffectiveStatus()
	return &c, nil
}

func (s *Store) UpdateCapability(c *model.Capability) error {
	c.UpdatedAt = time.Now().UTC()
	return s.exec(`UPDATE capabilities SET name=?,kind=?,identity=?,entry=?,evidence=?,status=?,expires_at=?,updated_at=? WHERE id=?`,
		c.Name, c.Kind, c.Identity, c.Entry, c.Evidence, c.Status, timeText(c.ExpiresAt),
		c.UpdatedAt.Format(time.RFC3339Nano), c.ID)
}

func (s *Store) DeleteCapability(capID string) error {
	return s.exec("DELETE FROM capabilities WHERE id=?", capID)
}

func (s *Store) GetResearch(projectID, taskID string) (*model.ResearchState, error) {
	facts, err := s.ListFacts(projectID, taskID, 200)
	if err != nil {
		return nil, err
	}
	caps, err := s.ListCapabilities(projectID, taskID, 200)
	if err != nil {
		return nil, err
	}
	intents, err := s.ListIntents(projectID, taskID, 200)
	if err != nil {
		return nil, err
	}
	state := &model.ResearchState{
		Facts: facts, Capabilities: caps, Intents: intents,
		FactStatus: map[string]int{}, CapStatus: map[string]int{}, IntentStatus: map[string]int{},
	}
	for _, f := range facts {
		state.FactStatus[f.Status]++
	}
	for _, c := range caps {
		state.CapStatus[c.Status]++
		if c.Status != model.CapabilityActive {
			state.Blocked++
		}
	}
	for _, in := range intents {
		state.IntentStatus[in.Status]++
		if in.Status == model.IntentBlocked {
			state.BlockedPlans++
		}
	}
	return state, nil
}

func joinAnd(clauses []string) string {
	if len(clauses) == 0 {
		return "1=1"
	}
	out := clauses[0]
	for _, c := range clauses[1:] {
		out += " AND " + c
	}
	return out
}

func timeText(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}
