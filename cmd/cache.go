package cmd

import (
	"fmt"
	"io"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var cacheClearOpts HACRunOpts

var cacheCmd = &cobra.Command{
	Use:   "cache",
	Short: "Cache management",
}

var cacheClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Clear region cache via HAC",
	Args:  cobra.NoArgs,
	RunE:  runCacheClear,
}

func init() {
	rootCmd.AddCommand(cacheCmd)
	cacheCmd.AddCommand(cacheClearCmd)
	addHACFlags(cacheClearCmd, &cacheClearOpts, allTargets)
	addWriteFlags(cacheClearCmd, &cacheClearOpts)
}

func runCacheClear(_ *cobra.Command, _ []string) error {
	return runOnHAC(cacheClearOpts, func(client *hac.Client, target hac.Target, _ io.Writer) error {
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Clearing cache on %s...", target.Tag))
		if err := client.ClearRegionCache(); err != nil {
			spinner.Fail(fmt.Sprintf("Failed: %v", err))
			return err
		}
		spinner.Success("Cache cleared")
		return nil
	})
}
