package store

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
	_ "modernc.org/sqlite/vec"
)

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// Individual schema statements grouped logically
var migrationStatements = []string{
	// Conversations
	`CREATE TABLE IF NOT EXISTS conversations (
		id         TEXT PRIMARY KEY,
		title      TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		deleted_at DATETIME NULL
	);`,
	`CREATE INDEX IF NOT EXISTS idx_conversations_active ON conversations(deleted_at, created_at DESC);`,
	`CREATE INDEX IF NOT EXISTS idx_conversations_trash ON conversations(deleted_at DESC) WHERE deleted_at IS NOT NULL;`,

	// Messages
	`CREATE TABLE IF NOT EXISTS messages (
		id              TEXT PRIMARY KEY,
		conversation_id TEXT NOT NULL,
		role            TEXT NOT NULL,
		content         TEXT NOT NULL,
		node_id         TEXT,
		model           TEXT,
		created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		deleted_at      DATETIME NULL,
		FOREIGN KEY(conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
	);`,
	`CREATE INDEX IF NOT EXISTS idx_messages_conv_active ON messages(conversation_id, deleted_at, created_at ASC);`,

	// Models
	`CREATE TABLE IF NOT EXISTS models (
		model_id           TEXT PRIMARY KEY,
		family             TEXT NOT NULL,
		category           TEXT NOT NULL,
		max_context_tokens INTEGER NOT NULL,
		is_active          INTEGER DEFAULT 1,
		capabilities_json  TEXT NOT NULL,
		updated_at         DATETIME DEFAULT CURRENT_TIMESTAMP
	);`,

	// Node Inventory
	`CREATE TABLE IF NOT EXISTS node_inventory (
		id                INTEGER PRIMARY KEY AUTOINCREMENT,
		node_id           TEXT NOT NULL,
		node_address      TEXT NOT NULL,
		model_id          TEXT NOT NULL,
		registration_hash TEXT NOT NULL,
		status            TEXT DEFAULT 'online',
		last_heartbeat    DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(model_id) REFERENCES models(model_id) ON DELETE CASCADE,
		UNIQUE(node_id, model_id)
	);`,
	`CREATE INDEX IF NOT EXISTS idx_node_inventory_routing ON node_inventory(model_id, status);`,

	// Tasks
	`CREATE TABLE IF NOT EXISTS tasks (
		id              TEXT PRIMARY KEY,
		conversation_id TEXT NOT NULL,
		goal            TEXT NOT NULL,
		kind            TEXT NOT NULL DEFAULT 'chat',
		status          TEXT NOT NULL DEFAULT 'running',
		model           TEXT NOT NULL DEFAULT '',
		node_id         TEXT NOT NULL DEFAULT '',
		error           TEXT NOT NULL DEFAULT '',
		steps           TEXT NOT NULL DEFAULT '[]',
		started_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		finished_at     DATETIME NULL,
		FOREIGN KEY(conversation_id) REFERENCES conversations(id) ON DELETE CASCADE
	);`,
	`CREATE INDEX IF NOT EXISTS idx_tasks_conv ON tasks(conversation_id, started_at DESC);`,

	// Task Steps
	`CREATE TABLE IF NOT EXISTS task_steps (
		task_id    TEXT NOT NULL,
		id         TEXT NOT NULL,
		position   INTEGER NOT NULL,
		type       TEXT NOT NULL,
		name       TEXT NOT NULL,
		status     TEXT NOT NULL,
		node_id    TEXT NOT NULL DEFAULT '',
		model      TEXT NOT NULL DEFAULT '',
		input      TEXT NOT NULL DEFAULT '',
		output     TEXT NOT NULL DEFAULT '',
		error      TEXT NOT NULL DEFAULT '',
		started_at DATETIME NULL,
		ended_at   DATETIME NULL,
		PRIMARY KEY (task_id, id),
		FOREIGN KEY(task_id) REFERENCES tasks(id) ON DELETE CASCADE
	);`,

	// Plans
	`CREATE TABLE IF NOT EXISTS plans (
		id              TEXT PRIMARY KEY,
		conversation_id TEXT NOT NULL,
		task_id         TEXT NULL,
		goal            TEXT NOT NULL,
		status          TEXT NOT NULL DEFAULT 'pending',
		error           TEXT NOT NULL DEFAULT '',
		created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		finished_at     DATETIME NULL,
		FOREIGN KEY(conversation_id) REFERENCES conversations(id) ON DELETE CASCADE,
		FOREIGN KEY(task_id) REFERENCES tasks(id) ON DELETE CASCADE
	);`,
	`CREATE INDEX IF NOT EXISTS idx_plans_conv ON plans(conversation_id, created_at DESC);`,
	`CREATE INDEX IF NOT EXISTS idx_plans_task ON plans(task_id);`,

	// Plan steps
	`CREATE TABLE IF NOT EXISTS plan_steps (
		id            TEXT NOT NULL,
		plan_id       TEXT NOT NULL,
		position      INTEGER NOT NULL,
		goal          TEXT NOT NULL,
		role          TEXT NOT NULL,
		allowed_tools TEXT NOT NULL DEFAULT '[]',
		depends_on    TEXT NOT NULL DEFAULT '[]',
		status        TEXT NOT NULL DEFAULT 'pending',
		result        TEXT NOT NULL DEFAULT '',
		error         TEXT NOT NULL DEFAULT '',
		model         TEXT NOT NULL DEFAULT '',
		node_id       TEXT NOT NULL DEFAULT '',
		attempts      INTEGER NOT NULL DEFAULT 0,
		started_at    DATETIME NULL,
		finished_at   DATETIME NULL,
		PRIMARY KEY (plan_id, id),
		FOREIGN KEY(plan_id) REFERENCES plans(id) ON DELETE CASCADE
	);`,
	`CREATE INDEX IF NOT EXISTS idx_plan_steps_status ON plan_steps(plan_id, status);`,

	// TODO: implement RAG
	// Embeddings
	// `CREATE VIRTUAL TABLE IF NOT EXISTS message_embeddings USING vec0(
	// 	message_id TEXT PRIMARY KEY,
	// 	embedding  float[768]
	// );`,
}

// InitSchema executes all schema creation statements sequentially
func (s *Store) InitSchema(ctx context.Context) error {
	for i, stmt := range migrationStatements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("failed to execute schema statement %d: %w", i+1, err)
		}
	}

	return nil
}
