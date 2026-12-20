package main

import "github.com/spf13/cobra"

// Execute runs the Harness CLI.
func Execute() error {
	return newRootCmd().Execute()
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "harness",
		Short:        "Open the Harness desktop window",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runApp(cfg)
		},
	}
	cmd.Flags().String(keyConfig, "", "path to a YAML config file")
	cmd.Flags().String("title", "", "window title")
	cmd.Flags().Int("width", 0, "window width")
	cmd.Flags().Int("height", 0, "window height")
	return cmd
}
