package cmd

import (
	"fmt"
	"os"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// version is set at build time via -ldflags "-X github.com/mmolotov/cx_hac_ccv2_helper/cmd.version=...".
var version = "dev"

var (
	flagProject      string
	flagSubscription string
	flagDebug        bool
)

// rootCmd is the base command.
var rootCmd = &cobra.Command{
	Use:   "hac",
	Short: "CLI for SAP Commerce HAC (local or CCV2 via portal SSO)",
	Long: `hac runs FlexibleSearch, Groovy and admin actions against SAP Commerce HAC,
for local/direct installs or CCV2 environments discovered through the Cloud Portal.

Set HAC_PROJECT, HAC_SUBSCRIPTION and HAC_ENVIRONMENT to avoid repeating -p, -s and -e.`,
	Version:       version,
	SilenceErrors: true, // Execute prints the error once
	PersistentPreRun: func(cmd *cobra.Command, _ []string) {
		cmd.SilenceUsage = true // flags and args are valid by now: runtime errors need no usage dump
		if config.IsLegacyConfigDir() {
			home, _ := os.UserHomeDir()
			pterm.Warning.WithWriter(os.Stderr).Printfln("Using legacy config dir ./%s (contains credentials and session cookies). "+
				"Move it out of the working directory: mkdir -p %s/.config && mv %s %s/.config/hac",
				config.LegacyConfigDir, home, config.LegacyConfigDir, home)
		}
	},
}

// Execute is the entry point called from main.go.
func Execute() {
	// stdout carries only data (query results, script output); messages and spinners go to stderr.
	pterm.SetDefaultOutput(os.Stderr)
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	pf := rootCmd.PersistentFlags()
	pf.StringVarP(&flagProject, "project", "p", envOr(envProject, defaultProject), "project name (env "+envProject+")")
	pf.StringVarP(&flagSubscription, "subscription", "s", envOr(envSubscription, defaultSubscription), "subscription alias (env "+envSubscription+")")
	pf.BoolVar(&flagDebug, "debug", false, "dump HTTP traffic (portal and HAC) to stderr")
	_ = rootCmd.RegisterFlagCompletionFunc("project", completeProjects)
	_ = rootCmd.RegisterFlagCompletionFunc("subscription", completeSubscriptions)
}
