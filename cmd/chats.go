package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/logger"
	"github.com/mae-cli/mae-core/pkg/models"
	"github.com/spf13/cobra"
)

func newChatsCmd(open storeOpener) *cobra.Command {
	c := &cobra.Command{
		Use:     "chats",
		Aliases: []string{"history"},
		Short:   "Manage past conversations",
	}

	c.AddCommand(
		newChatsListCmd(open),
		newChatsDeleteCmd(open),
	)

	return c
}

func newChatsListCmd(open storeOpener) *cobra.Command {
	var trash bool

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List conversations",
		Args:    cobra.NoArgs,

		RunE: func(cmd *cobra.Command, _ []string) error {
			appCfg, err := config.InitConfig()
			if err != nil {
				return fmt.Errorf("init config: %w", err)
			}

			st, cleanup, err := open(cmd.Context(), appCfg.DBPath)
			if err != nil {
				return err
			}
			defer cleanup()

			list := st.ListConversations
			if trash {
				list = st.ListTrashConversations
			}

			convs, err := list(cmd.Context())
			if err != nil {
				return fmt.Errorf("list conversations: %w", err)
			}

			if len(convs) == 0 {
				logger.PrintInfo("No conversations found")
				fmt.Fprintln(os.Stderr)
				return nil
			}

			rows := make([][]string, 0, len(convs))

			for _, c := range convs {
				rows = append(rows, []string{
					c.ID,
					c.CreatedAt.Local().Format(time.DateTime),
					c.Title,
				})
			}

			logger.PrintTable(
				[]string{"ID", "CREATED", "TITLE"},
				rows,
			)
			fmt.Fprintln(os.Stderr)

			return nil
		},
	}

	cmd.Flags().BoolVar(
		&trash,
		"trash",
		false,
		"List deleted conversations",
	)

	return cmd
}

func newChatsDeleteCmd(open storeOpener) *cobra.Command {
	var hard, yes bool

	cmd := &cobra.Command{
		Use:     "rm <id>...",
		Aliases: []string{"delete"},
		Args:    cobra.MinimumNArgs(1),
		Short:   "Move conversations to the trash (--hard to remove permanently)",

		RunE: func(cmd *cobra.Command, args []string) error {
			appCfg, err := config.InitConfig()
			if err != nil {
				return fmt.Errorf("init config: %w", err)
			}

			st, cleanup, err := open(cmd.Context(), appCfg.DBPath)
			if err != nil {
				return err
			}
			defer cleanup()

			ctx := cmd.Context()

			cands, err := st.ListConversations(ctx)
			if err != nil {
				return fmt.Errorf("list conversations: %w", err)
			}

			if hard {
				// Allow purging conversations that are already in the trash.
				trash, err := st.ListTrashConversations(ctx)
				if err != nil {
					return fmt.Errorf("list trashed conversations: %w", err)
				}

				cands = append(cands, trash...)
			}

			// Resolve every ID before deleting anything.
			ids := make([]string, 0, len(args))

			for _, arg := range args {
				id, err := resolveID(cands, arg)
				if err != nil {
					return err
				}

				ids = append(ids, id)
			}

			if hard && !yes {
				if !confirm(cmd, fmt.Sprintf(
					"Permanently delete %d conversation(s)?",
					len(ids),
				)) {
					logger.PrintWarn("Deletion aborted")
					fmt.Fprintln(os.Stderr)
					return nil
				}
			}

			var errs []error

			for _, id := range ids {
				del := st.SoftDeleteConversation

				if hard {
					del = st.HardDeleteConversation
				}

				if err := del(ctx, id); err != nil {
					err = fmt.Errorf("%s: %w", id, err)
					errs = append(errs, err)

					logger.PrintErr("Failed to delete conversation %s: %v", id, err)
					fmt.Fprintln(os.Stderr)
					continue
				}

				if hard {
					logger.PrintOK("Permanently deleted conversation %s", id)
					fmt.Fprintln(os.Stderr)
				} else {
					logger.PrintOK("Moved conversation %s to trash", id)
					fmt.Fprintln(os.Stderr)
				}
			}

			return errors.Join(errs...)
		},
	}

	cmd.Flags().BoolVar(
		&hard,
		"hard",
		false,
		"Delete permanently",
	)

	cmd.Flags().BoolVarP(
		&yes,
		"yes",
		"y",
		false,
		"Skip confirmation",
	)

	return cmd
}

// Exact match wins; otherwise a unique prefix.
func resolveID(convs []*models.Conversation, arg string) (string, error) {
	var matches []string

	for _, c := range convs {
		if c.ID == arg {
			return c.ID, nil
		}

		if strings.HasPrefix(c.ID, arg) {
			matches = append(matches, c.ID)
		}
	}

	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no conversation matches %q", arg)

	case 1:
		return matches[0], nil

	default:
		return "", fmt.Errorf(
			"%q is ambiguous (%d matches)",
			arg,
			len(matches),
		)
	}
}

func confirm(cmd *cobra.Command, msg string) bool {
	fmt.Fprintf(cmd.ErrOrStderr(), "%s [y/N] ", msg)

	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && len(line) == 0 {
		return false
	}

	answer := strings.ToLower(strings.TrimSpace(line))

	return answer == "y" || answer == "yes"
}
