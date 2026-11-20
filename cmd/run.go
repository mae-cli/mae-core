package cmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mae-cli/mae-core/pkg/agent"
	"github.com/mae-cli/mae-core/pkg/chat"
	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/logger"
	"github.com/mae-cli/mae-core/pkg/manager"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/mae-cli/mae-core/pkg/store"
	"github.com/mae-cli/mae-core/pkg/task"
	"github.com/spf13/cobra"
)

var (
	flagVerbose bool
	flagChatID  string
)

var runCmd = &cobra.Command{
	Use:   "run [task]",
	Short: "Run a single task",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runPrompt,
}

func init() {
	runCmd.Flags().BoolVarP(&flagVerbose, "verbose", "v", false, "print logs to stderr")
	runCmd.Flags().StringVar(&flagChatID, "chat", "", "continue an existing conversation by ID")

	rootCmd.AddCommand(runCmd)
}

func runPrompt(cmd *cobra.Command, args []string) error {
	// Prevent Cobra from printing usage text on runtime errors.
	cmd.SilenceUsage = true

	// Create a cancellable context so background workers (like the manager)
	// shut down cleanly before deferred resources (like the DB) are closed.
	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()

	// -------------------------------------------------------------------------
	// Configuration & Logging
	// -------------------------------------------------------------------------
	appCfg, err := config.InitConfig()
	if err != nil {
		return fmt.Errorf("init config: %w", err)
	}

	if !flagVerbose {
		cleanup, err := logger.InitLogger()
		if err != nil {
			logger.Discard()
		} else {
			defer cleanup()
		}
	}

	nodeCfg, err := node.LoadNodeConfig(appCfg.MaeDir)
	if err != nil {
		return fmt.Errorf("load node config: %w", err)
	}

	// -------------------------------------------------------------------------
	// Database & Conversation Validation
	// -------------------------------------------------------------------------
	db, err := store.OpenDB(appCfg.DBPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	st := store.NewStore(db)
	if err := st.InitSchema(ctx); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}

	// -------------------------------------------------------------------------
	// Task Manager Initialization
	// -------------------------------------------------------------------------
	registry := task.NewTaskRegistry()
	approvers := task.NewApproverRegistry()
	mgr := manager.New(0, nodeCfg, st, registry, approvers, manager.Options{})

	errCh := make(chan error, 1)
	go func() {
		errCh <- mgr.Start(ctx)
	}()

	select {
	case <-mgr.Ready():
		// Manager is ready to accept tasks.
	case err := <-errCh:
		return fmt.Errorf("manager failed to start: %w", err)
	case <-ctx.Done():
		return ctx.Err()
	}

	// -------------------------------------------------------------------------
	// Approver & Chat Execution
	// -------------------------------------------------------------------------
	// Default to denying tool executions when running non-interactively (e.g., piped).
	var approver agent.Approver = agent.DenyApprover{}
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		approver = agent.NewTerminalApprover(os.Stdin, os.Stderr)
	}

	convID := flagChatID
	isNewChat := convID == ""
	if isNewChat {
		convID, err = newConversationID(ctx, st)
		if err != nil {
			return err
		}
	} else {
		convID, err = resolveChatID(ctx, st, convID)
		if err != nil {
			return err
		}
	}

	if isNewChat {
		logger.PrintInfo("Running task...")
	} else {
		logger.PrintInfo("Continuing chat %s...", convID)
	}
	fmt.Fprintln(os.Stderr)

	sawTokens := false
	req := chat.Request{
		TaskID:         fmt.Sprintf("cli-%d", time.Now().UnixNano()),
		ConversationID: convID,
		Prompt:         strings.Join(args, " "),
		Approver:       approver,
	}

	hooks := chat.Hooks{
		OnChunk: func(c *task.Chunk) error {
			switch c.Type {
			case task.ChunkToken:
				sawTokens = true
				// Keep raw tokens on stdout so output can be piped cleanly.
				fmt.Print(c.Content)

			case task.ChunkToolCall:
				logger.Info("tool call", "skill", c.Skill)
				if sawTokens {
					fmt.Fprintln(os.Stderr)
					sawTokens = false
				}
				logger.PrintInfo("Calling %s...", c.Skill)

			case task.ChunkToolResult:
				logger.Info("tool result", "skill", c.Skill)
				logger.PrintOK("%s done", c.Skill)
				fmt.Fprintln(os.Stderr)
			}
			return nil
		},
	}

	chatSvc := &chat.Service{
		Mgr:       mgr,
		Store:     st,
		Registry:  registry,
		Approvers: approvers,
	}
	res := chatSvc.Run(ctx, req, hooks)

	// -------------------------------------------------------------------------
	// Final Output & Exit Status
	// -------------------------------------------------------------------------
	// If the model returned a full answer without streaming tokens, print it now.
	if !sawTokens && res.Answer != "" {
		fmt.Print(res.Answer)
	}
	fmt.Println()
	fmt.Fprintln(os.Stderr)

	if isNewChat {
		logger.PrintInfo("Conversation: %s (continue with --chat %s)", convID, convID)
		fmt.Fprintln(os.Stderr)
	}

	switch res.Status {
	case task.StatusCompleted:
		return nil
	case task.StatusCancelled:
		return context.Canceled
	default:
		if res.Err != nil {
			return res.Err
		}
		return fmt.Errorf("task ended with unexpected status: %v", res.Status)
	}
}

// newConversationID returns a short ID like "cli-06fe63" that isn't used by
// any active or soft-deleted conversation.
func newConversationID(ctx context.Context, st *store.Store) (string, error) {
	for i := 0; i < 10; i++ {
		var b [3]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", fmt.Errorf("generate conversation id: %w", err)
		}
		id := "cli-" + hex.EncodeToString(b[:])
		taken, err := st.ConversationIDTaken(ctx, id)
		if err != nil {
			return "", err
		}
		if !taken {
			return id, nil
		}
	}
	return "", errors.New("could not generate a unique conversation ID")
}

// resolveChatID accepts a full ID or a unique prefix, with or without "cli-".
func resolveChatID(ctx context.Context, st *store.Store, arg string) (string, error) {
	convs, err := st.ListConversations(ctx)
	if err != nil {
		return "", fmt.Errorf("list conversations: %w", err)
	}

	candidates := []string{arg}
	if !strings.HasPrefix(arg, "cli-") {
		candidates = append(candidates, "cli-"+arg)
	}

	for _, p := range candidates {
		var matches []string
		for _, c := range convs {
			if c.ID == p {
				return c.ID, nil // exact match always wins
			}
			if strings.HasPrefix(c.ID, p) {
				matches = append(matches, c.ID)
			}
		}
		switch {
		case len(matches) == 1:
			return matches[0], nil
		case len(matches) > 1:
			if len(matches) > 5 {
				matches = append(matches[:5], "...")
			}
			return "", fmt.Errorf("%q matches several conversations (%s); use more characters",
				arg, strings.Join(matches, ", "))
		}
	}
	return "", fmt.Errorf("no such conversation %q", arg)
}
