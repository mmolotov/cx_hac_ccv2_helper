package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// configKV holds a single key=value pair (prop set, loglevel).
type configKV struct{ key, value string }

// parseKVPairs parses a slice of "key=value" strings into configKV pairs.
func parseKVPairs(args []string) ([]configKV, error) {
	pairs := make([]configKV, 0, len(args))
	for _, arg := range args {
		idx := strings.IndexByte(arg, '=')
		if idx < 1 {
			return nil, fmt.Errorf("invalid argument %q: expected key=value format", arg)
		}
		pairs = append(pairs, configKV{key: arg[:idx], value: arg[idx+1:]})
	}
	return pairs, nil
}

var propSetOpts HACRunOpts

var propSetCmd = &cobra.Command{
	Use:   "set <key>=<value> [<key>=<value> ...]",
	Short: "Write SAP platform properties to the HAC config store (runtime, not persisted)",
	Example: `  hac prop set mail.smtp.server=localhost
  hac prop set a.b=1 c.d=2 -e s1 -a backoffice`,
	Args: cobra.MinimumNArgs(1),
	RunE: runPropSet,
}

func init() {
	propCmd.AddCommand(propSetCmd)
	addHACFlags(propSetCmd, &propSetOpts, allTargets)
	addWriteFlags(propSetCmd, &propSetOpts)
}

func runPropSet(_ *cobra.Command, args []string) error {
	pairs, err := parseKVPairs(args)
	if err != nil {
		return err
	}
	return runOnHAC(propSetOpts, func(client *hac.Client, _ hac.Target, _ io.Writer) error {
		return execPropSet(client, pairs)
	})
}

func execPropSet(client *hac.Client, pairs []configKV) error {
	for _, p := range pairs {
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Setting %s...", p.key))
		if err := client.SetConfigProperty(p.key, p.value); err != nil {
			spinner.Fail(fmt.Sprintf("Failed: %v", err))
			return err
		}
		spinner.Success(fmt.Sprintf("%s = %s", p.key, p.value))
	}
	return nil
}
