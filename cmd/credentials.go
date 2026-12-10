package cmd

import "github.com/spf13/cobra"

// credsCmd edits secrets only; listing and removing projects is done by 'config list' / 'config remove'.
var credsCmd = &cobra.Command{
	Use:   "credentials",
	Short: "Edit passwords in the encrypted credentials vault (projects: see config list/remove)",
}

func init() {
	rootCmd.AddCommand(credsCmd)
}
