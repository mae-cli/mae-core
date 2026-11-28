package cmd

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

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
	flagDebug       bool
	flagChatID      string
	flagContinue    bool
	flagInteractive bool
	flagYes         bool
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
	runCmd.Flags().BoolVarP(&flagVerbose, "verbose", "v", false, "show tool arguments and fuller error details")
	runCmd.Flags().BoolVar(&flagDebug, "debug", false, "print internal logs to stderr")
	runCmd.Flags().StringVar(&flagChatID, "chat", "", "continue a conversation by ID (a unique prefix is enough)")
	runCmd.Flags().BoolVarP(&flagContinue, "continue", "c", false, "continue the most recent conversation")
	runCmd.Flags().BoolVarP(&flagInteractive, "interactive", "i", false, "stay open for follow-up messages (/exit or Ctrl-D to quit)")
	runCmd.Flags().BoolVarP(&flagYes, "yes", "y", false, "auto-approve destructive tool calls (for non-interactive/scripted runs; each call is logged)")
}

func runPrompt(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true

	if flagChatID != "" && flagContinue {
		return errors.New("--chat and -c can't be used together")
	}

	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()

	if !flagDebug {
		cleanup, err := logger.InitLogger()
		if err != nil {
			logger.Discard()
		} else {
			defer cleanup()
		}
	}

	appCfg, err := config.InitConfig()
	if err != nil {
		return fmt.Errorf("init config: %w", err)
	}

	nodeCfg, err := node.LoadNodeConfig(appCfg.MaeDir)
	if err != nil {
		return fmt.Errorf("load node config: %w", err)
	}

	stdinIsTTY := false
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		stdinIsTTY = true
	}

	// Interactive runs may install/start missing prerequisites after a y/N
	// prompt; headless runs fail fast (ollama) or warn (podman) instead.
	if err := ensurePrereqs(ctx, cmd, stdinIsTTY); err != nil {
		return err
	}

	// Initialize store
	st, closeStore, err := openStore(ctx, appCfg.DBPath)
	if err != nil {
		return err
	}
	defer closeStore()

	registry := task.NewTaskRegistry()
	approvers := task.NewApproverRegistry()
	mgr := manager.New(0, nodeCfg, st, registry, approvers, manager.Options{})

	// Begin the manager loop
	if err := startManager(ctx, mgr); err != nil {
		return err
	}

	stdinReader := bufio.NewReader(os.Stdin)
	var approver agent.Approver = agent.DenyApprover{}

	switch {
	case flagYes:
		// Scripted runs have no human at the prompt: approve each
		// destructive call once (never "always") and log it for audit.
		approver = agent.AutoApprove{}
		logger.PrintStderrWarn("--yes: auto-approving destructive tool calls this run")
	default:
		if stdinIsTTY {
			approver = agent.NewTerminalApprover(stdinReader, logger.ConsoleErr())
		}
	}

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
		logger.PrintStderrInfo("%s chat %s (type /exit or press Ctrl-D to quit)", verb, convID)
	case isNewChat:
		logger.PrintStderrInfo("Running task...")
	default:
		logger.PrintStderrInfo("Continuing chat %s...", convID)
	}
	fmt.Fprintln(os.Stderr)

	chatSvc := &chat.Service{
		Mgr:       mgr,
		Store:     st,
		Registry:  registry,
		Approvers: approvers,
		Titler:    mgr,
	}

	prompt := strings.Join(args, " ")

	if flagInteractive {
		err := interactiveLoop(ctx, chatSvc, convID, prompt, approver, stdinIsTTY, stdinReader)
		chatSvc.Drain(ctx)
		return err
	}

	err = runTurn(ctx, chatSvc, convID, prompt, approver, turnOpts{verbose: flagVerbose})

	// Wait for background title generation before the CLI exits.
	chatSvc.Drain(ctx)

	if isNewChat {
		logger.PrintStderrInfo("Conversation: %s (continue with -c or --chat %s)", convID, convID)
		fmt.Fprintln(os.Stderr)
	}

	return err
}

func newConversationID(ctx context.Context, st *store.Store) (string, error) {
	for range 10 {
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
				return c.ID, nil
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
