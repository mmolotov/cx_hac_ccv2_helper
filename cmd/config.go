package cmd

import "github.com/spf13/cobra"

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Set up hac itself: projects, environments, routes (SAP properties: see prop)",
}

func init() {
	rootCmd.AddCommand(configCmd)
}
