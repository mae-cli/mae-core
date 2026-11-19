package cmd

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/logger"
	"github.com/mae-cli/mae-core/pkg/node"
	"github.com/spf13/cobra"
)

var mcpCmd = &cobra.Command{Use: "mcp", Short: "Manage MCP servers"}

func init() {
	var envs []string
	var force bool

	add := &cobra.Command{
		Use:   "add <name> [--env K=V] [--force] -- <command> [args...]",
		Short: "Add an MCP server",
		Example: "  mae mcp add fetch -- uvx mcp-server-fetch\n" +
			"  mae mcp add notion -- npx -y mcp-remote https://mcp.notion.com/mcp",
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 1 || len(args) < 2 {
				return fmt.Errorf("usage: mae mcp add <name> -- <command> [args...]")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			s := config.MCPServerSpec{Name: args[0], Command: args[1], Args: args[2:]}
			if len(envs) > 0 {
				s.Env = map[string]string{}
				for _, e := range envs {
					k, v, ok := strings.Cut(e, "=")
					if !ok || k == "" {
						return fmt.Errorf("invalid --env %q, want KEY=VALUE", e)
					}
					s.Env[k] = v
				}
			}
			dir, err := config.GetMaeDir()
			if err != nil {
				return err
			}
			if _, err := node.AddMCPServer(dir, s, force); err != nil {
				return err
			}
			if _, err := exec.LookPath(s.Command); err != nil {
				logger.PrintWarn("%q not found on PATH", s.Command)
			}
			logger.PrintOK("added %q (a running `mae run` picks it up automatically)", s.Name)
			return nil
		},
	}
	add.Flags().StringArrayVar(&envs, "env", nil, "env var KEY=VALUE (repeatable)")
	add.Flags().BoolVar(&force, "force", false, "replace an existing server with the same name")

	remove := &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm"},
		Short:   "Remove an MCP server",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.GetMaeDir()
			if err != nil {
				return err
			}
			if _, err := node.RemoveMCPServer(dir, args[0]); err != nil {
				return err
			}
			logger.PrintOK("removed %q", args[0])
			return nil
		},
	}

	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List configured MCP servers",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.GetMaeDir()
			if err != nil {
				return err
			}
			cfg, err := node.LoadNodeConfig(dir)
			if err != nil {
				return err
			}
			if len(cfg.MCPServers) == 0 {
				logger.PrintStderrInfo("no MCP servers configured")
				return nil
			}

			rows := make([][]string, 0, len(cfg.MCPServers))
			for _, s := range cfg.MCPServers {
				rows = append(rows, []string{
					s.Name,
					strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " ")),
				})
			}
			logger.PrintTable([]string{"NAME", "COMMAND"}, rows)
			fmt.Fprintln(logger.ConsoleOut())
			return nil
		},
	}

	mcpCmd.AddCommand(add, remove, list)
	rootCmd.AddCommand(mcpCmd)
}
