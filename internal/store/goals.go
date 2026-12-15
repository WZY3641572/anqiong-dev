package store

import (
	"database/sql"
	"time"

	"anqiong/internal/id"
	"anqiong/internal/model"
)

// task_goals 是任务总览页的目标账本。它刻意保持简单：只有一段短句、
// 一个状态和一个来源。Planner 的 intent 负责执行闸门，这里负责可见性与
// 指挥员中途下发的指令，两者不混用；ref 把 Agent 自动拆出的子任务与
// intent 对应起来，让状态可以回写。

func (s *Store) InsertTaskGoal(g *model.TaskGoal) error {
	if g.ID == "" {
		g.ID = id.New()
	}
	if g.Kind == "" {
		g.Kind = model.GoalKindGoal
	}
	if g.Status == "" {
		g.Status = model.GoalPending
	}
	if g.Source == "" {
		g.Source = "user"
	}
	nowT := time.Now().UTC()
	g.CreatedAt = nowT
	g.UpdatedAt = nowT
	if g.Sort == 0 {
		var maxSort sql.NullInt64
		_ = s.db.QueryRow("SELECT MAX(sort) FROM task_goals WHERE task_id=?", g.TaskID).Scan(&maxSort)
		g.Sort = int(maxSort.Int64) + 10
	}
	return s.exec(`INSERT INTO task_goals(id,project_id,task_id,text,kind,status,source,note,ref,sort,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		g.ID, g.ProjectID, g.TaskID, g.Text, g.Kind, g.Status, g.Source, g.Note, g.Ref, g.Sort, g.CreatedBy,
		g.CreatedAt.Format(time.RFC3339Nano), g.UpdatedAt.Format(time.RFC3339Nano))
}

func (s *Store) ListTaskGoals(taskID string) ([]*model.TaskGoal, error) {
	rows, err := s.db.Query(`SELECT id,project_id,task_id,text,kind,status,source,note,ref,sort,created_by,created_at,updated_at
		FROM task_goals WHERE task_id=? ORDER BY sort, created_at`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*model.TaskGoal{}
	for rows.Next() {
		var g model.TaskGoal
		var created, updated string
		if err := rows.Scan(&g.ID, &g.ProjectID, &g.TaskID, &g.Text, &g.Kind, &g.Status, &g.Source,
			&g.Note, &g.Ref, &g.Sort, &g.CreatedBy, &created, &updated); err != nil {
			return nil, err
		}
		g.CreatedAt, g.UpdatedAt = ts(created), ts(updated)
		out = append(out, &g)
	}
	return out, rows.Err()
}

func (s *Store) GetTaskGoal(goalID string) (*model.TaskGoal, error) {
	row := s.queryRow(`SELECT id,project_id,task_id,text,kind,status,source,note,ref,sort,created_by,created_at,updated_at
		FROM task_goals WHERE id=?`, goalID)
	var g model.TaskGoal
	var created, updated string
	if err := row.Scan(&g.ID, &g.ProjectID, &g.TaskID, &g.Text, &g.Kind, &g.Status, &g.Source,
		&g.Note, &g.Ref, &g.Sort, &g.CreatedBy, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	g.CreatedAt, g.UpdatedAt = ts(created), ts(updated)
	return &g, nil
}

func (s *Store) UpdateTaskGoal(g *model.TaskGoal) error {
	g.UpdatedAt = time.Now().UTC()
	return s.exec(`UPDATE task_goals SET text=?,kind=?,status=?,note=?,sort=?,updated_at=? WHERE id=?`,
		g.Text, g.Kind, g.Status, g.Note, g.Sort, g.UpdatedAt.Format(time.RFC3339Nano), g.ID)
}

func (s *Store) DeleteTaskGoal(goalID string) error {
	return s.exec("DELETE FROM task_goals WHERE id=?", goalID)
}

func (s *Store) DeleteTaskGoalsByTask(taskID string) error {
	return s.exec("DELETE FROM task_goals WHERE task_id=?", taskID)
}