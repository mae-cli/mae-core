package cmd

import (
	"context"
	"os"

	"github.com/mae-cli/mae-core/pkg/config"
	"github.com/mae-cli/mae-core/pkg/logger"
	"github.com/spf13/cobra"
)

var noColor bool

var rootCmd = &cobra.Command{
	Use:     "mae",
	Short:   "Multi Agent Engine",
	Version: config.Version,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		logger.SetConsoleOutput(cmd.OutOrStdout())

		cfg, err := config.InitConfig()
		if err != nil {
			return err
		}

		// CLI flag (--no-color) overrides config.json and env vars
		logger.SetNoColor(noColor || cfg.NoColor)
		return nil
	},
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&noColor, "no-color", false, "Disable colored output")

	rootCmd.AddCommand(runCmd)
	rootCmd.AddCommand(newChatsCmd(openStore))
}

func Execute(ctx context.Context) {
	if err := rootCmd.ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}

// NewBaseRootCmd exposes the base command for external modules (like mae-cluster) to extend
func NewBaseRootCmd() *cobra.Command {
	return rootCmd
}
