package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

func (s *Store) InsertIntent(in *model.Intent) error {
	if in.ID == "" {
		in.ID = id.New()
	}
	if in.Status == "" {
		in.Status = model.IntentPlanned
	}
	if in.Requires == nil {
		in.Requires = []string{}
	}
	req, _ := json.Marshal(in.Requires)
	nowT := time.Now().UTC()
	if in.CreatedAt.IsZero() {
		in.CreatedAt = nowT
	}
	in.UpdatedAt = nowT
	return s.exec(`INSERT INTO intents(id,project_id,task_id,title,action,precondition,stop_condition,negative_control,requires_json,status,blocked_reason,note,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		in.ID, in.ProjectID, in.TaskID, in.Title, in.Action, in.Precondition, in.StopCondition, in.NegativeControl,
		string(req), in.Status, in.BlockedReason, in.Note, in.CreatedBy,
		in.CreatedAt.Format(time.RFC3339Nano), in.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) ListIntents(projectID, taskID string, limit int) ([]*model.Intent, error) {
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
	rows, err := s.db.Query(`SELECT id,project_id,task_id,title,action,precondition,stop_condition,negative_control,requires_json,status,blocked_reason,note,created_by,created_at,updated_at
		FROM intents WHERE `+joinAnd(clauses)+` ORDER BY updated_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.Intent{}
	for rows.Next() {
		var in model.Intent
		var requires, created, updated string
		if err := rows.Scan(&in.ID, &in.ProjectID, &in.TaskID, &in.Title, &in.Action, &in.Precondition,
			&in.StopCondition, &in.NegativeControl, &requires, &in.Status, &in.BlockedReason, &in.Note,
			&in.CreatedBy, &created, &updated); err != nil {
			return nil, err
		}
		in.Requires = jsonStrings(requires)
		in.CreatedAt, in.UpdatedAt = ts(created), ts(updated)
		out = append(out, &in)
	}
	return out, rows.Err()
}

func (s *Store) GetIntent(intentID string) (*model.Intent, error) {
	row := s.queryRow(`SELECT id,project_id,task_id,title,action,precondition,stop_condition,negative_control,requires_json,status,blocked_reason,note,created_by,created_at,updated_at
		FROM intents WHERE id=?`, intentID)
	var in model.Intent
	var requires, created, updated string
	if err := row.Scan(&in.ID, &in.ProjectID, &in.TaskID, &in.Title, &in.Action, &in.Precondition,
		&in.StopCondition, &in.NegativeControl, &requires, &in.Status, &in.BlockedReason, &in.Note,
		&in.CreatedBy, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	in.Requires = jsonStrings(requires)
	in.CreatedAt, in.UpdatedAt = ts(created), ts(updated)
	return &in, nil
}

func (s *Store) UpdateIntent(in *model.Intent) error {
	if in.Requires == nil {
		in.Requires = []string{}
	}
	req, _ := json.Marshal(in.Requires)
	in.UpdatedAt = time.Now().UTC()
	return s.exec(`UPDATE intents SET title=?,action=?,precondition=?,stop_condition=?,negative_control=?,requires_json=?,status=?,blocked_reason=?,note=?,updated_at=? WHERE id=?`,
		in.Title, in.Action, in.Precondition, in.StopCondition, in.NegativeControl, string(req),
		in.Status, in.BlockedReason, in.Note, in.UpdatedAt.Format(time.RFC3339Nano), in.ID)
}

func (s *Store) DeleteIntentsByTask(taskID string) error {
	return s.exec("DELETE FROM intents WHERE task_id=?", taskID)
}

func (s *Store) DeleteIntent(intentID string) error {
	return s.exec("DELETE FROM intents WHERE id=?", intentID)
}
