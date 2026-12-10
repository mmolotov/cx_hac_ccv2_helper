package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var validLogLevels = map[string]bool{
	"TRACE": true,
	"DEBUG": true,
	"INFO":  true,
	"WARN":  true,
	"ERROR": true,
	"FATAL": true,
	"OFF":   true,
}

var logLevelOpts HACRunOpts

var logLevelCmd = &cobra.Command{
	Use:   "loglevel <logger>=<LEVEL> [<logger>=<LEVEL> ...]",
	Short: "Change Log4j logger levels via HAC",
	Example: `  hac loglevel de.hybris.platform.order=DEBUG
  hac loglevel de.hybris.platform.order=DEBUG com.example.MyService=WARN -a backoffice
  hac loglevel com.example.MyService=TRACE --node api-8477ccd75c-jwxwn`,
	Args: cobra.MinimumNArgs(1),
	RunE: runLogLevel,
}

func init() {
	rootCmd.AddCommand(logLevelCmd)
	addHACFlags(logLevelCmd, &logLevelOpts, allTargets)
	addWriteFlags(logLevelCmd, &logLevelOpts)
}

func runLogLevel(_ *cobra.Command, args []string) error {
	pairs, err := parseKVPairs(args)
	if err != nil {
		return err
	}
	if err := checkLogLevels(pairs); err != nil {
		return err
	}

	return runOnHAC(logLevelOpts, func(client *hac.Client, _ hac.Target, _ io.Writer) error {
		return execLogLevel(client, pairs)
	})
}

// checkLogLevels rejects an unknown level (any case) before anything is sent to HAC.
func checkLogLevels(pairs []configKV) error {
	for _, p := range pairs {
		if !validLogLevels[strings.ToUpper(p.value)] {
			return fmt.Errorf("invalid log level %q for %q; valid levels: TRACE DEBUG INFO WARN ERROR FATAL OFF", p.value, p.key)
		}
	}
	return nil
}

func execLogLevel(client *hac.Client, pairs []configKV) error {
	for _, p := range pairs {
		level := strings.ToUpper(p.value)
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Setting %s → %s...", p.key, level))
		if err := client.ChangeLogLevel(p.key, level); err != nil {
			spinner.Fail(fmt.Sprintf("Failed: %v", err))
			return err
		}
		spinner.Success(fmt.Sprintf("%s → %s", p.key, level))
	}
	return nil
}
