package cmd

import "github.com/spf13/cobra"

// propCmd reads/writes SAP platform properties. Not to be confused with `config` (this tool's own setup).
var propCmd = &cobra.Command{
	Use:        "prop",
	SuggestFor: []string{"configuration", "cfg"}, // old names
	Short:      "Read and write SAP platform properties via HAC",
}

func init() {
	rootCmd.AddCommand(propCmd)
}
