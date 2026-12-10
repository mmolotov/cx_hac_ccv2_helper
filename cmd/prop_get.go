package cmd

import (
	"fmt"
	"io"
	"strings"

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
		script := fmt.Sprintf("configurationService.getConfiguration().getString(%s)", groovyQuote(key))
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Reading %s...", key))
		result, err := client.ExecuteScript(hac.ScriptRequest{Script: script})
		if err != nil {
			spinner.Fail(fmt.Sprintf("Request failed: %v", err))
			return err
		}
		if result.HasError() {
			spinner.Fail("Script error")
			msg := strings.SplitN(result.StacktraceText, "\n", 2)[0]
			return fmt.Errorf("%s", msg)
		}
		spinner.Success(key)
		val := result.ExecutionResult
		if val == "" || val == "null" {
			pterm.Warning.Printf("%s = (not set)\n", key)
		} else {
			fmt.Fprintf(out, "%s = %s\n", key, val)
		}
	}
	return nil
}
