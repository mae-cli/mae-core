package cmd

import (
	"context"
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
	"github.com/mae-cli/mae-core/pkg/telegram"

	"github.com/spf13/cobra"
)

var runCmd = &cobra.Command{
	Use:   "run [task]",
	Short: "Run a single task",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runPrompt,
}

func init() {
	runCmd.Flags().BoolP("verbose", "v", false, "print logs to stderr")
	runCmd.Flags().String("chat", "", "continue an existing conversation by ID")

	rootCmd.AddCommand(runCmd)
}

func runPrompt(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	ctx := cmd.Context()
	prompt := strings.Join(args, " ")

	appCfg, err := config.InitConfig()
	if err != nil {
		return err
	}

	verbose, _ := cmd.Flags().GetBool("verbose")
	if !verbose {
		cleanup, err := logger.InitLogger()
		if err != nil {
			logger.Discard()
		} else {
			defer cleanup()
		}
	}

	nodeCfg, err := node.LoadNodeConfig(appCfg.MaeDir)
	if err != nil {
		return err
	}
	db, err := store.OpenDB(appCfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()
	st := store.NewStore(db)
	if err := st.InitSchema(ctx); err != nil {
		return err
	}

	registry := task.NewTaskRegistry()
	approvers := task.NewApproverRegistry()
	notifier := telegram.NewNotifier("", "") // no remote approvals from the CLI
	mgr := manager.New(0, nodeCfg, st, registry, approvers, notifier, manager.Options{})

	errCh := make(chan error, 1)
	go func() { errCh <- mgr.Start(ctx) }()
	select {
	case <-mgr.Ready():
	case err := <-errCh:
		return fmt.Errorf("manager failed to start: %w", err)
	case <-ctx.Done():
		return ctx.Err()
	}

	var ap agent.Approver = agent.DenyApprover{}
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		ap = agent.NewTerminalApprover(os.Stdin, os.Stderr)
	}

	convID, _ := cmd.Flags().GetString("chat")
	isNewChat := convID == ""
	if isNewChat {
		convID = fmt.Sprintf("cli-%d", time.Now().UnixNano())
		logger.PrintStderrInfo("Running task...")
	} else {
		if _, err := st.GetConversation(ctx, convID); err != nil {
			return fmt.Errorf("no such conversation %q", convID)
		}
		logger.PrintStderrInfo("Continuing chat %s...", convID)
	}
	fmt.Fprintln(os.Stderr)

	svc := &chat.Service{Mgr: mgr, Store: st, Registry: registry, Approvers: approvers}
	sawTokens := false
	res := svc.Run(ctx, chat.Request{
		TaskID:         fmt.Sprintf("cli-%d", time.Now().UnixNano()),
		ConversationID: convID, Prompt: prompt, Approver: ap,
	}, chat.Hooks{
		OnChunk: func(c *task.Chunk) error {
			switch c.Type {
			case task.ChunkToken:
				sawTokens = true
				fmt.Print(c.Content) // Keep raw tokens on stdout for clean piping
			case task.ChunkToolCall:
				logger.Info("tool call", "skill", c.Skill)
				if sawTokens {
					fmt.Fprintln(os.Stderr)
					sawTokens = false
				}
				logger.PrintStderrInfo("Running %s...", c.Skill)
			case task.ChunkToolResult:
				logger.Info("tool result", "skill", c.Skill)
				logger.PrintStderrOK("%s done", c.Skill)
				fmt.Fprintln(os.Stderr)
			}
			return nil
		},
	})

	if !sawTokens && res.Answer != "" {
		fmt.Print(res.Answer)
	}
	fmt.Println()
	fmt.Fprintln(os.Stderr)
	if isNewChat {
		logger.PrintStderrInfo("Conversation: %s (continue with --chat %s)", convID, convID)
		fmt.Fprintln(os.Stderr)
	}

	switch res.Status {
	case task.StatusCompleted:
		return nil
	case task.StatusCancelled:
		return context.Canceled
	default:
		return res.Err
	}
}
