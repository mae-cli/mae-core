package cmd

import (
	"context"
	"fmt"

	"github.com/mae-cli/mae-core/pkg/manager"
)

func startManager(ctx context.Context, mgr *manager.Manager) error {
	errCh := make(chan error, 1)

	go func() {
		errCh <- mgr.Start(ctx)
	}()

	select {
	case <-mgr.Ready():
		return nil
	case err := <-errCh:
		return fmt.Errorf("manager failed to start: %w", err)
	case <-ctx.Done():
		return ctx.Err()
	}
}
