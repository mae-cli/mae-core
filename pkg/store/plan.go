package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/models"
)

// Insert a plan and all its steps atomically
func (s *Store) CreatePlan(ctx context.Context, p models.Plan, steps []models.PlanStep) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO plans (id, conversation_id, goal, status) VALUES (?, ?, ?, 'pending')`,
		p.ID, p.ConversationID, p.Goal); err != nil {
		return fmt.Errorf("insert plan: %w", err)
	}

	for i, st := range steps {
		tools, _ := json.Marshal(st.AllowedTools)
		deps, _ := json.Marshal(st.DependsOn)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO plan_steps (id, plan_id, position, goal, role, allowed_tools, depends_on)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			st.ID, p.ID, i, st.Goal, st.Role, string(tools), string(deps)); err != nil {
			return fmt.Errorf("insert step %s: %w", st.ID, err)
		}
	}
	return tx.Commit()
}

// Return all steps of a plan in planner order
func (s *Store) ListSteps(ctx context.Context, planID string) ([]models.PlanStep, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, plan_id, position, goal, role, allowed_tools, depends_on,
		        status, result, error, model, node_id, attempts
		 FROM plan_steps WHERE plan_id = ? ORDER BY position`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.PlanStep
	for rows.Next() {
		var st models.PlanStep
		var tools, deps string
		if err := rows.Scan(&st.ID, &st.PlanID, &st.Position, &st.Goal, &st.Role,
			&tools, &deps, &st.Status, &st.Result, &st.Error, &st.Model,
			&st.NodeID, &st.Attempts); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(tools), &st.AllowedTools)
		_ = json.Unmarshal([]byte(deps), &st.DependsOn)
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) MarkStepRunning(ctx context.Context, planID, stepID, model, nodeID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE plan_steps
		 SET status = 'running', model = ?, node_id = ?, attempts = attempts + 1,
		     started_at = CURRENT_TIMESTAMP
		 WHERE plan_id = ? AND id = ?`, model, nodeID, planID, stepID)
	return err
}

func (s *Store) MarkStepDone(ctx context.Context, planID, stepID, result string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE plan_steps SET status = 'done', result = ?, error = '', finished_at = CURRENT_TIMESTAMP
		 WHERE plan_id = ? AND id = ?`, result, planID, stepID)
	return err
}

// Record the error. status is StepFailed, or StepPending when retrying
func (s *Store) MarkStepFailed(ctx context.Context, planID, stepID, status, errMsg string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE plan_steps SET status = ?, error = ?, finished_at = CURRENT_TIMESTAMP
		 WHERE plan_id = ? AND id = ?`, status, errMsg, planID, stepID)
	return err
}

func (s *Store) MarkStepSkipped(ctx context.Context, planID, stepID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE plan_steps SET status = 'skipped', finished_at = CURRENT_TIMESTAMP
		 WHERE plan_id = ? AND id = ?`, planID, stepID)
	return err
}

func (s *Store) SetPlanStatus(ctx context.Context, planID, status, errMsg string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE plans SET status = ?, error = ?,
		   finished_at = CASE WHEN ? IN ('done','failed','partial') THEN CURRENT_TIMESTAMP ELSE finished_at END
		 WHERE id = ?`, status, errMsg, status, planID)
	return err
}

// Run once at manager startup: steps left 'running' by a
// crash go back to 'pending', and their plans back to 'pending' so they can resume
func (s *Store) ResetStuckPlans(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE plan_steps SET status = 'pending' WHERE status = 'running'`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE plans SET status = 'pending' WHERE status = 'running'`)
	return err
}
