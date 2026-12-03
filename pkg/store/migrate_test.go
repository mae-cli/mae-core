package store

import (
	"context"
	"path/filepath"
	"testing"
)

func openRawStore(t *testing.T) *Store {
	t.Helper()
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return NewStore(db)
}

func userVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func tableExists(t *testing.T, s *Store, name string) bool {
	t.Helper()
	var one int
	err := s.db.QueryRowContext(context.Background(),
		`SELECT 1 FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&one)
	return err == nil && one == 1
}

func TestMigrateFreshDB(t *testing.T) {
	s := openRawStore(t)
	ctx := context.Background()

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if v := userVersion(t, s); v != SchemaVersion {
		t.Fatalf("user_version = %d, want %d", v, SchemaVersion)
	}
	for _, tbl := range []string{"conversations", "messages", "models", "node_inventory", "tasks", "task_steps", "plans", "plan_steps"} {
		if !tableExists(t, s, tbl) {
			t.Errorf("table %s missing after migrate", tbl)
		}
	}

	// idempotent: re-running changes nothing
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if v := userVersion(t, s); v != SchemaVersion {
		t.Fatalf("user_version after re-run = %d, want %d", v, SchemaVersion)
	}
}

// Applies only the v1 baseline by hand and stamps user_version=1, simulating
// a database created by the pre-versioning build.
func makeV1DB(t *testing.T) *Store {
	t.Helper()
	s := openRawStore(t)
	ctx := context.Background()
	for i, stmt := range migrationStatements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("v1 statement %d: %v", i+1, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, `PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMigrateFromV1PreservesDataAndFixesFK(t *testing.T) {
	s := makeV1DB(t)
	ctx := context.Background()

	// seed some data that must survive the migration
	if _, err := s.CreateConversation(ctx, "c1", "keep me"); err != nil {
		t.Fatal(err)
	}

	// at v1 the node_inventory FK points at a non-existent column, so any
	// insert fails with a foreign key mismatch
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO models (id, family, category, max_context_tokens, capabilities_json) VALUES ('m1','fam','chat',8192,'[]')`); err != nil {
		t.Fatal(err)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO node_inventory (node_id, node_address, model_id, registration_hash) VALUES ('n1','localhost:1','m1','h')`)
	if err == nil {
		t.Fatal("v1 schema should reject node_inventory inserts (broken FK)")
	}

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("Migrate v1->v2: %v", err)
	}
	if v := userVersion(t, s); v != SchemaVersion {
		t.Fatalf("user_version = %d, want %d", v, SchemaVersion)
	}

	// data preserved
	conv, err := s.GetConversation(ctx, "c1")
	if err != nil || conv.Title != "keep me" {
		t.Fatalf("conversation lost: %+v err=%v", conv, err)
	}

	// FK now valid: the same insert must succeed
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO node_inventory (node_id, node_address, model_id, registration_hash) VALUES ('n1','localhost:1','m1','h')`); err != nil {
		t.Fatalf("node_inventory insert after v2: %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_inventory`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("node_inventory rows = %d err=%v", n, err)
	}

	// index recreated by the migration
	var one int
	err = s.db.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type='index' AND name='idx_node_inventory_routing'`).Scan(&one)
	if err != nil || one != 1 {
		t.Fatal("idx_node_inventory_routing missing after v2")
	}
}

func TestMigrateFreshDBHasWorkingNodeInventoryFK(t *testing.T) {
	s := openRawStore(t)
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO models (id, family, category, max_context_tokens, capabilities_json) VALUES ('m1','fam','chat',8192,'[]')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO node_inventory (node_id, node_address, model_id, registration_hash) VALUES ('n1','localhost:1','m1','h')`); err != nil {
		t.Fatalf("fresh v2 DB must accept node_inventory rows: %v", err)
	}
}

func TestMigrateSkipsAppliedVersions(t *testing.T) {
	s := makeV1DB(t)
	ctx := context.Background()
	// stamp as fully up to date: Migrate must be a no-op
	if _, err := s.db.ExecContext(ctx, `PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, s); v != 99 {
		t.Fatalf("user_version changed from 99 to %d", v)
	}
	// v1 schema untouched: broken FK still there (proves v2 did not run)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO models (id, family, category, max_context_tokens, capabilities_json) VALUES ('m','f','chat',1,'[]')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO node_inventory (node_id, node_address, model_id, registration_hash) VALUES ('n','a','m','h')`); err == nil {
		t.Fatal("v2 should not have run; insert must still fail")
	}
}

func TestInitSchemaAliasMigrates(t *testing.T) {
	s := openRawStore(t)
	if err := s.InitSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, s); v != SchemaVersion {
		t.Fatalf("InitSchema alias: user_version = %d, want %d", v, SchemaVersion)
	}
}
