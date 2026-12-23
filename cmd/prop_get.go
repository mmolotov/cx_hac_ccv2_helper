package cmd

import (
	"fmt"
	"io"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var propGetOpts HACRunOpts

var propGetCmd = &cobra.Command{
	Use:   "get <key> [<key> ...]",
	Short: "Read SAP platform properties via HAC Groovy console",
	Example: `  hac prop get mail.smtp.server
  hac prop get build.version -a backoffice`,
	Args: cobra.MinimumNArgs(1),
	RunE: runPropGet,
}

func init() {
	propCmd.AddCommand(propGetCmd)
	addHACFlags(propGetCmd, &propGetOpts, allTargets)
}

func runPropGet(_ *cobra.Command, args []string) error {
	return runOnHAC(propGetOpts, func(client *hac.Client, _ hac.Target, out io.Writer) error {
		return execPropGet(client, out, args)
	})
}

func execPropGet(client *hac.Client, out io.Writer, keys []string) error {
	for _, key := range keys {
		// getString alone returns "" for a missing key, the same as for an empty value
		script := fmt.Sprintf("def c = configurationService.getConfiguration(); "+
			"c.containsKey(%[1]s) ? c.getString(%[1]s) : '(not set)'", groovyQuote(key))
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Reading %s...", key))
		result, err := client.ExecuteScript(hac.ScriptRequest{Script: script})
		if err == nil {
			err = result.Err()
		}
		if err != nil {
			spinner.Fail(key)
			return err
		}
		spinner.Success(key)
		fmt.Fprintf(out, "%s = %s\n", key, result.ExecutionResult)
	}
	return nil
}
