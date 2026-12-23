package cmd

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/portal"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// deployedLookback is how many recent deployments of an environment are searched for the DEPLOYED one.
const deployedLookback = 10

var (
	deployedEnvs []string
	deployedOut  queryOutput
)

var deployedCmd = &cobra.Command{
	Use:   "deployed",
	Short: "Show the build deployed on CCV2 environments: commerce version, build, branch/tag and commit",
	Long: `Show what is deployed on CCV2 environments, from the Cloud Portal (not HAC):
the SAP Commerce version, the build code and name, the Git branch/tag the build was started from,
the commit it was built from, and when and by whom it was deployed.

A newer deployment that is still running or has failed is reported as a warning.`,
	Example: `  hac deployed                  # -e from HAC_ENVIRONMENT, else d1
  hac deployed -e s1 -e p1
  hac deployed -e all -f json`,
	Args: cobra.NoArgs,
	RunE: runDeployed,
}

func init() {
	rootCmd.AddCommand(deployedCmd)
	f := deployedCmd.Flags()
	f.StringSliceVarP(&deployedEnvs, "environment", "e", []string{envOr(envEnvironment, defaultEnvironment)},
		"environment code(s), or all (env "+envEnvironment+")")
	addOutputFlags(deployedCmd, &deployedOut)
	_ = deployedCmd.RegisterFlagCompletionFunc("environment",
		func(cmd *cobra.Command, args []string, s string) ([]string, cobra.ShellCompDirective) {
			envs, d := completeEnvironments(cmd, args, s)
			return append(envs, allTargets), d
		})
}

func runDeployed(_ *cobra.Command, _ []string) error {
	if err := deployedOut.resolve(); err != nil {
		return err
	}
	result, warnings, err := deployedResult(deployedEnvs)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		pterm.Warning.Println(w)
	}
	return deployedOut.write(result)
}

// deployedResult returns one row per environment of envs ("all" = every one) with what is deployed there.
func deployedResult(envs []string) (result *hac.QueryResult, warnings []string, err error) {
	project, subscription := flagProject, flagSubscription
	projCfg, err := loadProject(project)
	if err != nil {
		return nil, nil, err
	}
	if projCfg.Type == "direct" {
		return nil, nil, fmt.Errorf("project %q is a direct project — it has no Cloud Portal deployments", project)
	}
	sub, err := subscriptionOf(projCfg, project, subscription)
	if err != nil {
		return nil, nil, err
	}
	if slices.Contains(envs, allTargets) {
		envs = slices.Sorted(maps.Keys(sub.Environments))
	}
	envs, warnings = availableEnvs(sub, subscription, envs)
	if len(envs) == 0 && len(warnings) > 0 {
		return nil, nil, errors.New(strings.Join(warnings, "\n"))
	}

	client, err := portalSession(project, subscription, sub.SubscriptionID)
	if err != nil {
		return nil, nil, err
	}

	result = &hac.QueryResult{Headers: []string{"env", "build", "name", "commerce", "branch", "revision", "deployed", "by"}}
	builds := map[string]*portal.BuildInfo{} // one build is often deployed to several environments
	relogged := false
	for _, env := range envs {
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Fetching deployment of %s...", env))
		row, rowWarnings, err := deployedRow(client, sub.SubscriptionID, env, builds)
		if errors.Is(err, portal.ErrSessionExpired) && !relogged {
			spinner.Warning("Portal session expired, re-authenticating...")
			relogged = true
			if err := portalRelogin(client, project, subscription, sub.SubscriptionID); err != nil {
				return nil, nil, err
			}
			row, rowWarnings, err = deployedRow(client, sub.SubscriptionID, env, builds)
		}
		if err != nil {
			spinner.Fail(env)
			return nil, nil, fmt.Errorf("%s: %w (run with --debug to see the portal response)", env, err)
		}
		spinner.Success(env)
		if row != nil {
			result.Results = append(result.Results, row)
		}
		warnings = append(warnings, rowWarnings...)
	}
	keepPortalSession(client, project, subscription)
	return result, warnings, nil
}

// availableEnvs splits envs into those of sub and a message for each of the others.
func availableEnvs(sub config.Subscription, subscription string, envs []string) (available, missing []string) {
	for _, e := range envs {
		if _, err := environmentOf(sub, subscription, e); err != nil {
			missing = append(missing, err.Error())
		} else {
			available = append(available, e)
		}
	}
	return available, missing
}

// deployedRow returns the result row for env, or nil (with a warning) when nothing is deployed there.
func deployedRow(client *portal.PortalClient, subscriptionID, env string, builds map[string]*portal.BuildInfo) (row []any, warnings []string, err error) {
	deps, err := client.GetDeployments(subscriptionID, env, deployedLookback)
	if err != nil {
		return nil, nil, err
	}
	current, newer := currentDeployment(deps)
	if newer != nil {
		warnings = append(warnings, fmt.Sprintf("%s: newer deployment %s of build %s is %s", env, newer.Code, newer.BuildCode, newer.Status))
	}
	if current == nil {
		return nil, append(warnings, fmt.Sprintf("%s: no DEPLOYED build among the last %d deployments", env, len(deps))), nil
	}
	b, ok := builds[current.BuildCode]
	if !ok {
		if b, err = client.GetBuild(subscriptionID, current.BuildCode); err != nil {
			return nil, nil, err
		}
		builds[current.BuildCode] = b
	}
	return []any{env, b.Code, b.Name, b.CommerceVersion(), b.Branch, b.Revision(), current.DeployedTimestamp, current.CreatedBy}, warnings, nil
}

// currentDeployment picks the DEPLOYED deployment from deps (newest first) and, if the newest one is
// something else (running, scheduled, failed), returns that one as newer.
func currentDeployment(deps []portal.DeploymentInfo) (current, newer *portal.DeploymentInfo) {
	i := slices.IndexFunc(deps, func(d portal.DeploymentInfo) bool { return d.Status == "DEPLOYED" })
	if i >= 0 {
		current = &deps[i]
	}
	if len(deps) > 0 && i != 0 {
		newer = &deps[0]
	}
	return current, newer
}
