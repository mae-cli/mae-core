package cmd

import (
	"context"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/store"
)

type storeOpener func(context.Context, string) (*store.Store, func(), error)

func openStore(ctx context.Context, dbPath string) (*store.Store, func(), error) {
	db, err := store.OpenDB(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}

	cleanup := func() {
		_ = db.Close()
	}

	st := store.NewStore(db)

	if err := st.Migrate(ctx); err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("migrate database schema: %w", err)
	}

	return st, cleanup, nil
}
