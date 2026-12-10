package cmd

import (
	"fmt"
	"io"
	"os"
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

const uptimeScript = `java.lang.management.ManagementFactory.getRuntimeMXBean().getStartTime()`

var uptimeCmd = &cobra.Command{
	Use:   "uptime",
	Short: "Show node start time and uptime via HAC Groovy console",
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
	uptimeCmd.Flags().StringVarP(&uptimeFormat, "format", "f", "datetime", "start time format: datetime (ISO) or timestamp (ms)")
}

func runUptime(_ *cobra.Command, _ []string) error {
	if err := checkFormat(uptimeFormat, "datetime", "timestamp"); err != nil {
		return err
	}
	// uptime labels every line itself, even for one node: which node it is matters here.
	return runOnHAC(uptimeOpts, func(client *hac.Client, target hac.Target, _ io.Writer) error {
		return execUptime(client, os.Stdout, target, uptimeFormat)
	})
}

func execUptime(client *hac.Client, w io.Writer, target hac.Target, format string) error {
	result, err := client.ExecuteScript(hac.ScriptRequest{Script: uptimeScript})
	if err != nil {
		return err
	}
	if result.HasError() {
		msg := strings.SplitN(result.StacktraceText, "\n", 2)[0]
		return fmt.Errorf("%s", msg)
	}

	raw := strings.TrimSpace(result.ExecutionResult)
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("unexpected start time value %q: %w", raw, err)
	}

	startTime := time.UnixMilli(ms)
	uptime := time.Since(startTime).Truncate(time.Second)

	switch format {
	case "timestamp":
		fmt.Fprintf(w, "[%s] started=%d  uptime=%s\n", targetLabel(target), ms, formatDuration(uptime))
	default:
		fmt.Fprintf(w, "[%s] started=%s  uptime=%s\n", targetLabel(target), startTime.Format(time.RFC3339), formatDuration(uptime))
	}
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
