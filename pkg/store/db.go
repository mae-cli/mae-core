package store

import (
	"database/sql"
	"fmt"
)

func OpenDB(path string) (*sql.DB, error) {
	dsn := fmt.Sprintf(
		"%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)",
		path,
	)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	// SQLite only supports one concurrent writer. Setting MaxOpenConns(1)
	// serializes all database access through a single connection, preventing
	// "database is locked" errors. This is the MOST IMPORTANT setting.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0) // Connections are not closed due to age

	return db, nil
}
