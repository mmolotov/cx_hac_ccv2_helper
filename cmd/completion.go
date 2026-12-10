package cmd

import (
	"maps"
	"slices"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/spf13/cobra"
)

// Shell completion of flag values from the project YAML files (no vault, no network).

func completeProjects(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	names, _ := config.ListProjects()
	return names, cobra.ShellCompDirectiveNoFileComp
}

func completeSubscriptions(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	p, _ := config.LoadProject(flagProject)
	if p == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return slices.Sorted(maps.Keys(p.Subscriptions)), cobra.ShellCompDirectiveNoFileComp
}

func completeEnvironments(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	p, _ := config.LoadProject(flagProject)
	if p == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return slices.Sorted(maps.Keys(p.Subscriptions[flagSubscription].Environments)), cobra.ShellCompDirectiveNoFileComp
}

func completeAspects(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return append(slices.Sorted(maps.Keys(config.AspectAliases)), allTargets), cobra.ShellCompDirectiveNoFileComp
}

func completeNodes(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	p, _ := config.LoadProject(flagProject)
	if p == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	envCode, _ := cmd.Flags().GetString("environment")
	var routes []string
	for _, a := range p.Subscriptions[flagSubscription].Environments[envCode].Aspects {
		routes = append(routes, a.Routes...)
	}
	slices.Sort(routes)
	return routes, cobra.ShellCompDirectiveNoFileComp
}
