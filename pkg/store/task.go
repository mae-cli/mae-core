package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/models"
)

func (s *Store) CreateTask(ctx context.Context, id, convID, goal, kind string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO tasks (id, conversation_id, goal, kind) VALUES (?, ?, ?, ?)`,
		id, convID, goal, kind)
	return err
}

// UpdateTaskPlacement records the latest node and model (called as chunks arrive).
func (s *Store) UpdateTaskPlacement(ctx context.Context, id, model, nodeID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET model = CASE WHEN ? != '' THEN ? ELSE model END,
		                  node_id = CASE WHEN ? != '' THEN ? ELSE node_id END
		 WHERE id = ?`, model, model, nodeID, nodeID, id)
	return err
}

func (s *Store) FinishTask(ctx context.Context, id, status, errMsg string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET status = ?, error = ?, finished_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND status = 'running'`,
		status, errMsg, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("finish task: no running task %q", id)
	}
	return nil
}

func (s *Store) ListTasks(ctx context.Context, convID string, limit int) ([]models.TaskRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, conversation_id, goal, kind, status, model, node_id, error, started_at, finished_at, steps
		 FROM tasks WHERE conversation_id = ? ORDER BY started_at DESC LIMIT ?`, convID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.TaskRecord
	for rows.Next() {
		var t models.TaskRecord
		var fin sql.NullTime
		var stepsJSON string
		if err := rows.Scan(&t.ID, &t.ConversationID, &t.Goal, &t.Kind, &t.Status,
			&t.Model, &t.NodeID, &t.Error, &t.StartedAt, &fin, &stepsJSON); err != nil {
			return nil, err
		}
		if fin.Valid {
			t.FinishedAt = &fin.Time
		}
		if stepsJSON == "" {
			stepsJSON = "[]"
		}
		t.Steps = json.RawMessage(stepsJSON)
		out = append(out, t)
	}
	return out, rows.Err()
}

// InterruptRunningTasks runs once at manager startup.
func (s *Store) InterruptRunningTasks(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET status = 'failed', error = 'interrupted by restart',
		        finished_at = CURRENT_TIMESTAMP
		 WHERE status = 'running'`)
	return err
}

// Store the final step snapshot for a task.
func (s *Store) SaveTaskSteps(ctx context.Context, taskID string, steps any) error {
	b, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET steps = ? WHERE id = ?`, string(b), taskID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("save steps: no task row %q", taskID)
	}
	return nil
}
