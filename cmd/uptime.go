package cmd

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/spf13/cobra"
)

var (
	uptimeOpts   HACRunOpts
	uptimeFormat string
)

const uptimeScript = `"${java.lang.management.ManagementFactory.getRuntimeMXBean().getStartTime()} ` +
	`${configurationService.getConfiguration().getString('build.version', '')}"`

var uptimeCmd = &cobra.Command{
	Use:   "uptime",
	Short: "Show node start time, uptime and build version via HAC Groovy console",
	Example: `  hac uptime
  hac uptime --format timestamp
  hac uptime -a backoffice -a api
  hac uptime --node api-8477ccd75c-jwxwn`,
	Args: cobra.NoArgs,
	RunE: runUptime,
}

func init() {
	rootCmd.AddCommand(uptimeCmd)
	addHACFlags(uptimeCmd, &uptimeOpts, allTargets)
	uptimeOpts.Label = true // which node it is matters here, also when there is only one
	uptimeCmd.Flags().StringVarP(&uptimeFormat, "format", "f", "datetime", "start time format: datetime (ISO) or timestamp (ms)")
}

func runUptime(_ *cobra.Command, _ []string) error {
	if err := checkFormat(uptimeFormat, "datetime", "timestamp"); err != nil {
		return err
	}
	return runOnHAC(uptimeOpts, func(client *hac.Client, _ hac.Target, out io.Writer) error {
		return execUptime(client, out, uptimeFormat)
	})
}

func execUptime(client *hac.Client, w io.Writer, format string) error {
	result, err := client.ExecuteScript(hac.ScriptRequest{Script: uptimeScript})
	if err == nil {
		err = result.Err()
	}
	if err != nil {
		return err
	}

	raw, build, _ := strings.Cut(strings.TrimSpace(result.ExecutionResult), " ")
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("unexpected start time value %q: %w", raw, err)
	}

	startTime := time.UnixMilli(ms)
	uptime := time.Since(startTime).Truncate(time.Second)
	started := raw
	if format != "timestamp" {
		started = startTime.Format(time.RFC3339)
	}
	fmt.Fprintf(w, "started=%s  uptime=%s  build=%s\n", started, formatDuration(uptime), build)
	return nil
}

// formatDuration formats a duration as "Xd Xh Xm Xs".
func formatDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	seconds := int(d.Seconds()) % 60

	parts := make([]string, 0, 4)
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	parts = append(parts, fmt.Sprintf("%ds", seconds))
	return strings.Join(parts, " ")
}
