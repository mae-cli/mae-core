package cmd

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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

const cliChatPrefix = "cli-"

var (
	flagVerbose     bool
	flagChatID      string
	flagContinue    bool
	flagInteractive bool
)

var runCmd = &cobra.Command{
	Use:   "run [task]",
	Short: "Run a task, or hold an interactive chat with -i",
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 && !flagInteractive {
			return errors.New("requires a task (or use -i for an interactive session)")
		}
		return nil
	},
	RunE: runPrompt,
}

func init() {
	runCmd.Flags().BoolVarP(&flagVerbose, "verbose", "v", false, "print logs to stderr")
	runCmd.Flags().StringVar(&flagChatID, "chat", "", "continue a conversation by ID (a unique prefix is enough)")
	runCmd.Flags().BoolVarP(&flagContinue, "continue", "c", false, "continue the most recent conversation")
	runCmd.Flags().BoolVarP(&flagInteractive, "interactive", "i", false, "stay open for follow-up messages (/exit or Ctrl-D to quit)")

	rootCmd.AddCommand(runCmd)
}

func runPrompt(cmd *cobra.Command, args []string) error {
	// Prevent Cobra from printing usage text on runtime errors.
	cmd.SilenceUsage = true

	if flagChatID != "" && flagContinue {
		return errors.New("--chat and -c can't be used together")
	}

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
	// Database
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
	// Approver
	// -------------------------------------------------------------------------
	// Default to denying tool executions when running non-interactively (e.g., piped).
	stdinIsTTY := false
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		stdinIsTTY = true
	}
	var approver agent.Approver = agent.DenyApprover{}

	// -------------------------------------------------------------------------
	// Conversation selection
	// -------------------------------------------------------------------------
	// After this block convID is the full ID of an existing conversation, or ""
	// for a new one (which then gets a fresh ID).
	convID := flagChatID
	switch {
	case flagContinue:
		id, found, err := st.LatestConversationID(ctx, cliChatPrefix)
		if err != nil {
			return fmt.Errorf("find latest conversation: %w", err)
		}
		if !found {
			return errors.New("no previous conversation to continue; start one with `mae run <task>`")
		}
		convID = id
	case convID != "":
		convID, err = resolveChatID(ctx, st, convID)
		if err != nil {
			return err
		}
	}

	isNewChat := convID == ""
	if isNewChat {
		convID, err = newConversationID(ctx, st)
		if err != nil {
			return err
		}
	}

	switch {
	case flagInteractive:
		verb := "Continuing"
		if isNewChat {
			verb = "Starting"
		}
		logger.PrintInfo("%s chat %s (type /exit or press Ctrl-D to quit)", verb, convID)
	case isNewChat:
		logger.PrintInfo("Running task...")
	default:
		logger.PrintInfo("Continuing chat %s...", convID)
	}
	fmt.Fprintln(os.Stderr)

	chatSvc := &chat.Service{
		Mgr:       mgr,
		Store:     st,
		Registry:  registry,
		Approvers: approvers,
	}
	prompt := strings.Join(args, " ")

	if flagInteractive {
		return interactiveLoop(ctx, chatSvc, convID, prompt, approver, stdinIsTTY)
	}

	err = runTurn(ctx, chatSvc, convID, prompt, approver, false)
	if isNewChat {
		logger.PrintInfo("Conversation: %s (continue with -c or --chat %s)", convID, convID)
		fmt.Fprintln(os.Stderr)
	}
	return err
}

// Sends one prompt to a conversation and streams the reply.
// Tokens go to stdout so output can be piped cleanly; progress goes to stderr.
// If showWait is true, a "thinking..." line is shown on stderr until the first
// output arrives.
func runTurn(ctx context.Context, svc *chat.Service, convID, prompt string, ap agent.Approver, showWait bool) error {
	waiting := false
	clearWait := func() {
		if waiting {
			fmt.Fprint(os.Stderr, "\r\033[K") // back to line start, erase the line
			waiting = false
		}
	}
	if showWait {
		fmt.Fprint(os.Stderr, "  thinking...")
		waiting = true
	}

	sawTokens := false
	req := chat.Request{
		TaskID:         fmt.Sprintf("cli-%d", time.Now().UnixNano()),
		ConversationID: convID,
		Prompt:         prompt,
		Approver:       ap,
	}

	hooks := chat.Hooks{
		OnChunk: func(c *task.Chunk) error {
			clearWait() // the first chunk of any kind replaces the indicator

			switch c.Type {
			case task.ChunkToken:
				sawTokens = true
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

	res := svc.Run(ctx, req, hooks)
	clearWait() // covers turns that fail, are cancelled, or finish without streaming

	// If the model returned a full answer without streaming tokens, print it now.
	if !sawTokens && res.Answer != "" {
		fmt.Print(res.Answer)
	}
	fmt.Println()
	fmt.Fprintln(os.Stderr)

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

// Keeps the process alive and runs each line the user types as
// a new turn in the same conversation. If first is non-empty it is sent before
// the first prompt appears.
//
// Exit with /exit, /quit or Ctrl-D. Ctrl-C during a reply cancels that turn
// (the chat service discards it from history) and returns to the prompt.
func interactiveLoop(ctx context.Context, svc *chat.Service, convID, first string, ap agent.Approver, tty bool) error {
	sent := 0
	defer func() {
		// The conversation row is only created on the first message, so only
		// show a resume hint if something was actually sent.
		if sent > 0 {
			logger.PrintInfo("Resume with: mae run -i -c   (or --chat %s)", convID)
			fmt.Fprintln(os.Stderr)
		}
	}()

	// turn runs one prompt. It returns non-nil only if the whole session
	// should end (the parent context was cancelled).
	turn := func(p string) error {
		sent++
		turnCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
		defer stop()

		err := runTurn(turnCtx, svc, convID, p, ap, tty)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case errors.Is(err, context.Canceled):
			logger.PrintInfo("Interrupted")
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

	in := bufio.NewReader(os.Stdin)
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
					fmt.Fprintln(os.Stderr) // finish the prompt line after Ctrl-D
				}
				return nil
			}
			return readErr
		}
	}
}

// Returns a short ID like "cli-06fe63" that isn't used by
// any active or soft-deleted conversation.
func newConversationID(ctx context.Context, st *store.Store) (string, error) {
	for i := 0; i < 10; i++ {
		var b [3]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", fmt.Errorf("generate conversation id: %w", err)
		}
		id := cliChatPrefix + hex.EncodeToString(b[:])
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

// Accepts a full ID or a unique prefix, with or without "cli-".
func resolveChatID(ctx context.Context, st *store.Store, arg string) (string, error) {
	convs, err := st.ListConversations(ctx)
	if err != nil {
		return "", fmt.Errorf("list conversations: %w", err)
	}

	candidates := []string{arg}
	if !strings.HasPrefix(arg, cliChatPrefix) {
		candidates = append(candidates, cliChatPrefix+arg)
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
