package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mae-cli/mae-core/pkg/models"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	s := NewStore(db)
	if err := s.InitSchema(context.Background()); err != nil {
		t.Fatalf("InitSchema: %v", err)
	}
	return s
}

func mustConv(t *testing.T, s *Store, id string) {
	t.Helper()
	if _, err := s.CreateConversation(context.Background(), id, "title-"+id); err != nil {
		t.Fatalf("CreateConversation(%s): %v", id, err)
	}
}

// -----------------------------------------------------------------------------
// Conversations
// -----------------------------------------------------------------------------

func TestConversationLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")

	conv, err := s.GetConversation(ctx, "c1")
	if err != nil || conv.ID != "c1" || conv.Title != "title-c1" {
		t.Fatalf("GetConversation = %+v err=%v", conv, err)
	}

	if taken, err := s.ConversationIDTaken(ctx, "c1"); err != nil || !taken {
		t.Fatalf("taken = %v err=%v", taken, err)
	}
	if taken, _ := s.ConversationIDTaken(ctx, "nope"); taken {
		t.Fatal("unknown id must not be taken")
	}

	// title updates
	if err := s.UpdateConversationTitle(ctx, "c1", "new"); err != nil {
		t.Fatal(err)
	}
	// conditional update: only when the title still matches
	if ok, err := s.UpdateConversationTitleIf(ctx, "c1", "wrong-old", "x"); err != nil || ok {
		t.Fatalf("If with wrong old = %v err=%v", ok, err)
	}
	if ok, err := s.UpdateConversationTitleIf(ctx, "c1", "new", "newer"); err != nil || !ok {
		t.Fatalf("If with right old = %v err=%v", ok, err)
	}
	if err := s.UpdateConversationTitle(ctx, "ghost", "x"); err != ErrConversationNotFound {
		t.Fatalf("missing conv err = %v, want ErrConversationNotFound", err)
	}

	// list excludes deleted
	mustConv(t, s, "c2")
	if list, err := s.ListConversations(ctx); err != nil || len(list) != 2 {
		t.Fatalf("list = %d err=%v", len(list), err)
	}
	if err := s.SoftDeleteConversation(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListConversations(ctx); len(list) != 1 || list[0].ID != "c2" {
		t.Fatalf("after delete list = %+v", list)
	}
	if trash, _ := s.ListTrashConversations(ctx); len(trash) != 1 || trash[0].ID != "c1" {
		t.Fatalf("trash = %+v", trash)
	}
	// a deleted conversation's ID is still taken (no reuse)
	if taken, _ := s.ConversationIDTaken(ctx, "c1"); !taken {
		t.Fatal("soft-deleted id must remain taken")
	}
	if _, err := s.GetConversation(ctx, "c1"); err == nil {
		t.Fatal("deleted conversation must not be returned by GetConversation")
	}

	// restore brings it back
	if err := s.RestoreConversation(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetConversation(ctx, "c1"); err != nil {
		t.Fatalf("restored: %v", err)
	}
	if err := s.RestoreConversation(ctx, "c1"); err != ErrConversationNotFound {
		t.Fatalf("double restore err = %v", err)
	}

	// hard delete cascades
	if err := s.HardDeleteConversation(ctx, "c2"); err != nil {
		t.Fatal(err)
	}
	if err := s.HardDeleteConversation(ctx, "c2"); err != ErrConversationNotFound {
		t.Fatalf("double hard delete err = %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversations WHERE id='c2'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("c2 rows = %d err=%v", n, err)
	}
}

func TestLatestConversationID(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "chat-001")
	mustConv(t, s, "chat-002")
	mustConv(t, s, "other-1")

	id, ok, err := s.LatestConversationID(ctx, "chat-")
	if err != nil || !ok || id == "" {
		t.Fatalf("latest = %q ok=%v err=%v", id, ok, err)
	}
	if id != "chat-001" && id != "chat-002" {
		t.Fatalf("prefix match wrong: %q", id)
	}
	if _, ok, _ := s.LatestConversationID(ctx, "nope-"); ok {
		t.Fatal("no match should be ok=false")
	}

	// deleted conversations are excluded
	_ = s.SoftDeleteConversation(ctx, id)
	id2, ok, _ := s.LatestConversationID(ctx, "chat-")
	if !ok || id2 == id {
		t.Fatalf("after delete latest = %q (was %q)", id2, id)
	}
}

func TestPurgeExpiredTrash(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "old")
	mustConv(t, s, "new")
	if err := s.SoftDeleteConversation(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if err := s.SoftDeleteConversation(ctx, "new"); err != nil {
		t.Fatal(err)
	}
	// age "old" beyond the retention window
	if _, err := s.db.ExecContext(ctx, `UPDATE conversations SET deleted_at = DATETIME('now','-40 days') WHERE id='old'`); err != nil {
		t.Fatal(err)
	}
	purged, err := s.PurgeExpiredTrash(ctx, 30)
	if err != nil || purged != 1 {
		t.Fatalf("purged = %d err=%v", purged, err)
	}
	if trash, _ := s.ListTrashConversations(ctx); len(trash) != 1 || trash[0].ID != "new" {
		t.Fatalf("trash after purge = %+v", trash)
	}
}

// -----------------------------------------------------------------------------
// Messages
// -----------------------------------------------------------------------------

func TestMessagesRecentOrderAndFilters(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")

	// insert with explicit timestamps so ordering is deterministic
	insert := func(id, role, content, ts string) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO messages (id, conversation_id, role, content, created_at) VALUES (?,?,?,?,?)`,
			id, "c1", role, content, ts); err != nil {
			t.Fatal(err)
		}
	}
	insert("m1", "user", "first", "2026-01-01 10:00:00")
	insert("m2", "assistant", "second", "2026-01-01 10:00:01")
	insert("m3", "tool", "tool output", "2026-01-01 10:00:02") // non-chat role excluded
	insert("m4", "user", "third", "2026-01-01 10:00:03")

	msgs, err := s.GetRecentMessages(ctx, "c1", 0) // default limit
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("got %d messages, want 3 (tool role excluded)", len(msgs))
	}
	// oldest-first despite the DESC+LIMIT query
	if msgs[0].ID != "m1" || msgs[1].ID != "m2" || msgs[2].ID != "m4" {
		t.Fatalf("order = %s %s %s, want m1 m2 m4", msgs[0].ID, msgs[1].ID, msgs[2].ID)
	}

	// limit bites the recent end
	msgs, err = s.GetRecentMessages(ctx, "c1", 2)
	if err != nil || len(msgs) != 2 || msgs[0].ID != "m2" || msgs[1].ID != "m4" {
		t.Fatalf("limit 2 = %+v err=%v", msgs, err)
	}

	// soft-deleted messages disappear
	if err := s.SoftDeleteMessage(ctx, "m4"); err != nil {
		t.Fatal(err)
	}
	msgs, _ = s.GetRecentMessages(ctx, "c1", 0)
	if len(msgs) != 2 || msgs[1].ID != "m2" {
		t.Fatalf("after soft delete = %+v", msgs)
	}

	if err := s.DeleteMessage(ctx, "m2"); err != nil {
		t.Fatal(err)
	}
	msgs, _ = s.GetRecentMessages(ctx, "c1", 0)
	if len(msgs) != 1 || msgs[0].ID != "m1" {
		t.Fatalf("after hard delete = %+v", msgs)
	}
}

func TestCreateMessage(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")
	m := &models.Message{ID: "m1", ConversationID: "c1", Role: "user", Content: "hi"}
	got, err := s.CreateMessage(ctx, m)
	if err != nil || got.ID != "m1" || got.Role != "user" || got.CreatedAt.IsZero() {
		t.Fatalf("CreateMessage = %+v err=%v", got, err)
	}
	// duplicate ID must fail (PK)
	if _, err := s.CreateMessage(ctx, m); err == nil {
		t.Fatal("duplicate message ID should fail")
	}
	// FK: unknown conversation must fail
	if _, err := s.CreateMessage(ctx, &models.Message{ID: "m2", ConversationID: "ghost", Role: "user", Content: "x"}); err == nil {
		t.Fatal("message for unknown conversation should fail (FK)")
	}
}

// -----------------------------------------------------------------------------
// Plans
// -----------------------------------------------------------------------------

func TestPlanLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")

	steps := []models.PlanStep{
		{ID: "a", Goal: "first", Role: "coder", AllowedTools: []string{"write_file"}, DependsOn: nil},
		{ID: "b", Goal: "second", Role: "chat", DependsOn: []string{"a"}},
	}
	if err := s.CreatePlan(ctx, models.Plan{ID: "p1", ConversationID: "c1", Goal: "g"}, steps); err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}

	got, err := s.ListSteps(ctx, "p1")
	if err != nil || len(got) != 2 {
		t.Fatalf("ListSteps = %+v err=%v", got, err)
	}
	if got[0].ID != "a" || got[1].ID != "b" { // position order preserved
		t.Fatalf("order = %s %s", got[0].ID, got[1].ID)
	}
	if got[0].Status != models.StepPending {
		t.Fatalf("initial status = %q", got[0].Status)
	}
	if len(got[0].AllowedTools) != 1 || got[0].AllowedTools[0] != "write_file" {
		t.Fatalf("tools json = %v", got[0].AllowedTools)
	}
	if len(got[1].DependsOn) != 1 || got[1].DependsOn[0] != "a" {
		t.Fatalf("deps json = %v", got[1].DependsOn)
	}

	if err := s.MarkStepRunning(ctx, "p1", "a", "model-x", "node-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkStepRunning(ctx, "p1", "a", "model-x", "node-1"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.ListSteps(ctx, "p1")
	if got[0].Status != models.StepRunning || got[0].Attempts != 2 || got[0].Model != "model-x" || got[0].NodeID != "node-1" {
		t.Fatalf("after running = %+v", got[0])
	}

	if err := s.MarkStepDone(ctx, "p1", "a", "the result"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.ListSteps(ctx, "p1")
	if got[0].Status != models.StepDone || got[0].Result != "the result" || got[0].Error != "" {
		t.Fatalf("after done = %+v", got[0])
	}

	if err := s.MarkStepFailed(ctx, "p1", "b", models.StepFailed, "boom"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.ListSteps(ctx, "p1")
	if got[1].Status != models.StepFailed || got[1].Error != "boom" {
		t.Fatalf("after failed = %+v", got[1])
	}

	if err := s.MarkStepSkipped(ctx, "p1", "b"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.ListSteps(ctx, "p1")
	if got[1].Status != models.StepSkipped {
		t.Fatalf("after skipped = %+v", got[1])
	}
}

func TestSetPlanStatusFinishedAt(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")
	if err := s.CreatePlan(ctx, models.Plan{ID: "p1", ConversationID: "c1", Goal: "g"}, []models.PlanStep{{ID: "a", Goal: "g", Role: "chat"}}); err != nil {
		t.Fatal(err)
	}

	if err := s.SetPlanStatus(ctx, "p1", "running", ""); err != nil {
		t.Fatal(err)
	}
	var fin sql.NullTime
	if err := s.db.QueryRowContext(ctx, `SELECT finished_at FROM plans WHERE id='p1'`).Scan(&fin); err != nil {
		t.Fatal(err)
	}
	if fin.Valid {
		t.Fatal("finished_at must stay NULL for non-terminal status")
	}

	if err := s.SetPlanStatus(ctx, "p1", "done", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT finished_at FROM plans WHERE id='p1'`).Scan(&fin); err != nil || !fin.Valid {
		t.Fatalf("finished_at must be set on done: valid=%v err=%v", fin.Valid, err)
	}
}

func TestResetStuckPlans(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")
	if err := s.CreatePlan(ctx, models.Plan{ID: "p1", ConversationID: "c1", Goal: "g"}, []models.PlanStep{{ID: "a", Goal: "g", Role: "chat"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkStepRunning(ctx, "p1", "a", "m", "n"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPlanStatus(ctx, "p1", "running", ""); err != nil {
		t.Fatal(err)
	}

	if err := s.ResetStuckPlans(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := s.ListSteps(ctx, "p1")
	if got[0].Status != models.StepPending {
		t.Fatalf("stuck step = %q, want pending", got[0].Status)
	}
	var status string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM plans WHERE id='p1'`).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("plan status = %q err=%v", status, err)
	}
}

// -----------------------------------------------------------------------------
// Tasks
// -----------------------------------------------------------------------------

func TestTaskLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")

	if err := s.CreateTask(ctx, "t1", "c1", "do something", "chat"); err != nil {
		t.Fatal(err)
	}

	if err := s.UpdateTaskPlacement(ctx, "t1", "model-a", "node-a"); err != nil {
		t.Fatal(err)
	}
	// empty values keep the old ones
	if err := s.UpdateTaskPlacement(ctx, "t1", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTaskPlacement(ctx, "t1", "model-b", ""); err != nil {
		t.Fatal(err)
	}
	tasks, err := s.ListTasks(ctx, "c1", 0)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks = %+v err=%v", tasks, err)
	}
	tr := tasks[0]
	if tr.Model != "model-b" || tr.NodeID != "node-a" || tr.Status != "running" || tr.Kind != "chat" {
		t.Fatalf("task = %+v", tr)
	}
	var steps []map[string]any
	if err := json.Unmarshal(tr.Steps, &steps); err != nil || len(steps) != 0 {
		t.Fatalf("default steps should be []: %s", tr.Steps)
	}

	// save steps snapshot
	if err := s.SaveTaskSteps(ctx, "t1", []map[string]string{{"type": "phase", "name": "chat"}}); err != nil {
		t.Fatal(err)
	}
	tasks, _ = s.ListTasks(ctx, "c1", 0)
	var steps2 []map[string]string
	if err := json.Unmarshal(tasks[0].Steps, &steps2); err != nil || len(steps2) != 1 || steps2[0]["name"] != "chat" {
		t.Fatalf("steps = %s", tasks[0].Steps)
	}
	if err := s.SaveTaskSteps(ctx, "ghost", []any{}); err == nil {
		t.Fatal("SaveTaskSteps on missing task should error")
	}

	// finish only works while running
	if err := s.FinishTask(ctx, "t1", "completed", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(ctx, "t1", "failed", "x"); err == nil {
		t.Fatal("second FinishTask must fail (not running anymore)")
	}
	tasks, _ = s.ListTasks(ctx, "c1", 0)
	if tasks[0].Status != "completed" || tasks[0].FinishedAt == nil {
		t.Fatalf("finished task = %+v", tasks[0])
	}
}

func TestInterruptRunningTasks(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")
	if err := s.CreateTask(ctx, "t1", "c1", "g", "chat"); err != nil {
		t.Fatal(err)
	}
	if err := s.InterruptRunningTasks(ctx); err != nil {
		t.Fatal(err)
	}
	tasks, _ := s.ListTasks(ctx, "c1", 0)
	if len(tasks) != 1 || tasks[0].Status != "failed" || tasks[0].Error != "interrupted by restart" {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestListTasksLimitClamp(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")
	// limit 0 and >200 both clamp to 50; just verify the query works with clamps
	if _, err := s.ListTasks(ctx, "c1", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListTasks(ctx, "c1", 99999); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreConversationKeepsIndividuallyDeletedMessages(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustConv(t, s, "c1")
	for _, m := range []*models.Message{
		{ID: "m1", ConversationID: "c1", Role: "user", Content: "keep"},
		{ID: "m2", ConversationID: "c1", Role: "user", Content: "discard"},
	} {
		if _, err := s.CreateMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	// a turn discarded on its own (e.g. a cancelled run), then the whole
	// conversation is trashed and restored
	if err := s.SoftDeleteMessage(ctx, "m2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SoftDeleteConversation(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreConversation(ctx, "c1"); err != nil {
		t.Fatal(err)
	}

	conv, err := s.GetConversation(ctx, "c1")
	if err != nil {
		t.Fatalf("restored conversation: %v", err)
	}
	if len(conv.Messages) != 1 || conv.Messages[0].ID != "m1" {
		t.Fatalf("messages after restore = %+v, want only m1 (m2 was discarded earlier)", conv.Messages)
	}
}
