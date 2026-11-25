package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/chat"
	"github.com/mae-cli/mae-core/pkg/logger"
)

func interactiveLoop(ctx context.Context, svc *chat.Service, convID, first string, ap agent.Approver, tty bool, stdinReader *bufio.Reader) error {
	sent := 0
	defer func() {
		if sent > 0 {
			logger.PrintStderrInfo("Resume with: mae run -i -c   (or --chat %s)", convID)
			fmt.Fprintln(os.Stderr)
		}
	}()

	turn := func(p string) error {
		sent++
		turnCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
		defer stop()

		err := runTurn(turnCtx, svc, convID, p, ap, turnOpts{showWait: tty, verbose: flagVerbose})

		if ctx.Err() != nil {
			return ctx.Err()
		}

		switch {
		case errors.Is(err, context.Canceled):
			logger.PrintStderrInfo("Interrupted")
			fmt.Fprintln(os.Stderr)
		case err != nil:
			fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
		}

		return nil
	}

	if first != "" {
		if err := turn(first); err != nil {
			return err
		}
	}

	// Reuse the reader passed in so terminal approval and user input
	// do not compete for separate buffered readers.
	in := stdinReader

	for {
		if tty {
			fmt.Fprint(os.Stderr, "> ")
		}

		line, readErr := in.ReadString('\n')
		text := strings.TrimSpace(line)

		if text == "/exit" || text == "/quit" {
			return nil
		}

		if text != "" {
			if err := turn(text); err != nil {
				return err
			}
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				if tty {
					fmt.Fprintln(os.Stderr)
				}
				return nil
			}
			return readErr
		}
	}
}
