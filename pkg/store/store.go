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
		id           TEXT PRIMARY KEY,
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

// SchemaVersion is the latest schema version this build knows.
// It is stored in SQLite's PRAGMA user_version.
const SchemaVersion = 2

type migration struct {
	version    int
	name       string
	statements []string
}

// migrations are applied in order, each in its own transaction, skipping
// versions the database already has. v1 is the original baseline (kept as
// CREATE IF NOT EXISTS, so it is also the upgrade path for existing DBs,
// which have user_version = 0).
var migrations = []migration{
	{version: 1, name: "baseline schema", statements: migrationStatements},
	{
		version: 2,
		name:    "node_inventory: fix model FK (models has id, not model_id)",
		statements: []string{
			// SQLite cannot ALTER a foreign key: recreate the table and copy.
			`DROP TABLE IF EXISTS node_inventory_new`,
			`CREATE TABLE node_inventory_new (
				id                INTEGER PRIMARY KEY AUTOINCREMENT,
				node_id           TEXT NOT NULL,
				node_address      TEXT NOT NULL,
				model_id          TEXT NOT NULL,
				registration_hash TEXT NOT NULL,
				status            TEXT DEFAULT 'online',
				last_heartbeat    DATETIME DEFAULT CURRENT_TIMESTAMP,
				FOREIGN KEY(model_id) REFERENCES models(id) ON DELETE CASCADE,
				UNIQUE(node_id, model_id)
			)`,
			`INSERT INTO node_inventory_new (id, node_id, node_address, model_id, registration_hash, status, last_heartbeat)
			 SELECT id, node_id, node_address, model_id, registration_hash, status, last_heartbeat FROM node_inventory`,
			`DROP TABLE node_inventory`,
			`ALTER TABLE node_inventory_new RENAME TO node_inventory`,
			`CREATE INDEX IF NOT EXISTS idx_node_inventory_routing ON node_inventory(model_id, status)`,
		},
	},
}

// Migrate brings the database to SchemaVersion: it reads PRAGMA user_version
// and applies every pending migration in its own transaction, stamping
// user_version after each one.
func (s *Store) Migrate(ctx context.Context) error {
	var current int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&current); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		if err := s.applyMigration(ctx, m); err != nil {
			return fmt.Errorf("migrate to v%d (%s): %w", m.version, m.name, err)
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, m migration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Defer FK enforcement until commit so table rebuilds (copy step)
	// cannot fail mid-migration on rows that reference not-yet-existing parents.
	if _, err := tx.ExecContext(ctx, `PRAGMA defer_foreign_keys(ON)`); err != nil {
		return err
	}
	for i, stmt := range m.statements {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("statement %d: %w", i+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
		return fmt.Errorf("set user_version: %w", err)
	}
	return tx.Commit()
}

// InitSchema is kept for external modules (mae-cluster); it now runs Migrate.
func (s *Store) InitSchema(ctx context.Context) error { return s.Migrate(ctx) }
