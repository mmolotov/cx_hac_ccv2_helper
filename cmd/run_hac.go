package cmd

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/ui"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// HACRunOpts configures target resolution for HAC execution.
// Project and subscription come from the global -p/-s flags.
type HACRunOpts struct {
	Environment string
	Aspects     []string // aspect aliases or full codes; empty or "all": every configured aspect
	HACPath     string   // e.g. "/hac"
	Node        string   // optional: pin requests to a specific cluster node (ROUTE cookie)
	OneNode     bool     // one replica per aspect instead of every replica (groovy without --all-nodes)
	Label       bool     // prefix every output line with the node even when there is only one (uptime)
	Writes      bool     // changes state: production (p*) environments need confirmation
	Yes         bool     // --yes: skip that confirmation
}

// addHACFlags registers the target flags shared by every HAC command (-e, -a, --hac-path) into o.
func addHACFlags(cmd *cobra.Command, o *HACRunOpts, defaultAspects ...string) {
	f := cmd.Flags()
	f.StringVarP(&o.Environment, "environment", "e", envOr(envEnvironment, defaultEnvironment), "environment code (env "+envEnvironment+")")
	f.StringSliceVarP(&o.Aspects, "aspect", "a", defaultAspects, "aspect(s): api, backoffice, processing, storefront, all (or a full CCV2 code)")
	f.StringVar(&o.HACPath, "hac-path", defaultHACPath, "path to HAC within the aspect URL")
	f.StringVar(&o.Node, "node", "", "pin to one cluster node by replica name (ROUTE cookie); picks its aspect")
	_ = cmd.RegisterFlagCompletionFunc("environment", completeEnvironments)
	_ = cmd.RegisterFlagCompletionFunc("aspect", completeAspects)
	_ = cmd.RegisterFlagCompletionFunc("node", completeNodes)
}

// addWriteFlags marks o as state-changing and registers --yes to skip the production confirmation.
func addWriteFlags(cmd *cobra.Command, o *HACRunOpts) {
	o.Writes = true
	cmd.Flags().BoolVarP(&o.Yes, "yes", "y", false, "do not ask for confirmation on production (p*) environments")
}

// runOnHAC resolves HAC targets from config + vault, then calls fn on each target.
// Supports both direct and CCV2 project types. fn writes its data to out: stdout, where every line
// starts with "[node] " when there are several targets, so saved output still shows its source.
func runOnHAC(opts HACRunOpts, fn func(c *hac.Client, t hac.Target, out io.Writer) error) error {
	warnings, err := runOnHACTo(os.Stdout, opts, fn)
	for _, w := range warnings {
		pterm.Warning.Println(w)
	}
	return err
}

// runOnHACTo is runOnHAC writing to w instead of stdout. It returns the warnings, because the MCP server
// has to pass them to the agent: pterm output is off there.
func runOnHACTo(w io.Writer, opts HACRunOpts, fn func(c *hac.Client, t hac.Target, out io.Writer) error) (warnings []string, err error) {
	targets, err := resolveHACTargets(opts)
	if err != nil {
		return nil, err
	}
	done, outdated := map[string]bool{}, false
	warnings, err = hac.ExecuteAll(targets, flagDebug, opts.Writes, func(c *hac.Client, t hac.Target) error {
		// t names the pod that answered. The config does not have it, or two of its pods ended up here: they are gone.
		// shortcut: a pod added while the others keep their names goes unnoticed, ask the portal if that ever matters.
		outdated = outdated || done[t.Tag] || !slices.Contains(targets, t)
		if done[t.Tag] {
			return nil
		}
		done[t.Tag] = true
		out := w
		if len(targets) > 1 || opts.Label {
			out = &prefixWriter{w: w, prefix: []byte("[" + targetLabel(t) + "] ")}
		}
		return fn(c, t, out)
	})
	if sub, ok := currentSubscription(); ok && outdated && !opts.OneNode {
		warnings = append(warnings, fmt.Sprintf("the node list in the config is outdated (last refresh: %s): the balancer "+
			"picked the nodes itself, other running nodes may have been missed. To update the list: hac config refresh -p %s -s %s",
			refreshedAt(sub), flagProject, flagSubscription))
	}
	return warnings, err
}

// targetLabel names a target in data output: the replica name (it already includes the aspect), else the tag.
func targetLabel(t hac.Target) string {
	if t.Route != "" {
		return t.Route
	}
	return t.Tag
}

// prefixWriter writes prefix at the start of every line (like kubectl logs --prefix).
type prefixWriter struct {
	w      io.Writer
	prefix []byte
	inLine bool // the last write did not end with a newline
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		if !p.inLine {
			if _, err := p.w.Write(p.prefix); err != nil {
				return 0, err
			}
		}
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line = b[:i+1]
		}
		if _, err := p.w.Write(line); err != nil {
			return 0, err
		}
		p.inLine = line[len(line)-1] != '\n'
		b = b[len(line):]
	}
	return n, nil
}

// newHACClient resolves config + credentials and returns a single authenticated
// HAC client (first resolved target). Used by single-target commands (flexsearch, enumcodes).
func newHACClient(opts HACRunOpts) (*hac.Client, error) {
	if len(opts.Aspects) != 1 || opts.Aspects[0] == allTargets {
		return nil, fmt.Errorf("this command runs on exactly one aspect, got -a %s", strings.Join(opts.Aspects, ","))
	}
	targets, err := resolveHACTargets(opts)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no targets resolved for aspect %q in environment %q", opts.Aspects[0], opts.Environment)
	}
	return hac.DialTarget(&targets[0], flagDebug)
}

// selectAspects loads the project and picks the aspects of opts from it (none for a direct project). It asks nothing
// and needs no vault: a wrong -p/-s/-e/-a/--node has to fail before the user confirms or types anything.
func selectAspects(opts HACRunOpts) (*config.ProjectConfig, []config.Aspect, error) {
	projCfg, err := loadProject(flagProject)
	if err != nil || projCfg.Type == "direct" {
		return projCfg, nil, err
	}
	sub, err := subscriptionOf(projCfg, flagProject, flagSubscription)
	if err != nil {
		return nil, nil, err
	}
	env, err := environmentOf(sub, flagSubscription, opts.Environment)
	if err != nil {
		return nil, nil, err
	}

	all := len(opts.Aspects) == 0 || slices.Contains(opts.Aspects, allTargets)
	aspects, err := config.ResolveAspects(env, opts.Aspects, all)
	if err != nil {
		return nil, nil, err
	}
	if opts.Node != "" {
		if aspects, err = aspectsForNode(env, aspects, opts.Node); err != nil {
			return nil, nil, err
		}
	}
	if opts.OneNode {
		for i := range aspects { // aspects are copies: the config is not changed
			if len(aspects[i].Routes) > 1 {
				aspects[i].Routes = aspects[i].Routes[:1] // same node choice as single-target commands
			}
		}
	}
	return projCfg, aspects, nil
}

// resolveHACTargets is the shared core that loads config + vault and returns
// fully resolved HAC targets for both direct and CCV2 project types.
func resolveHACTargets(opts HACRunOpts) ([]hac.Target, error) {
	project, subscription := flagProject, flagSubscription
	projCfg, aspects, err := selectAspects(opts)
	if err != nil {
		return nil, err
	}

	if projCfg.Type == "direct" {
		store, err := loadVault()
		if err != nil {
			return nil, err
		}
		hacPwd := ""
		if pc, ok := store.Projects[project]; ok {
			hacPwd = pc.HACPassword
		}
		if hacPwd == "" {
			hacPwd, err = ui.PromptPassword("HAC password")
			if err != nil {
				return nil, missingHACCreds(err, project)
			}
		}
		return hac.ResolveTargetsDirect(projCfg, hacPwd), nil
	}

	if opts.Writes && !opts.Yes && strings.HasPrefix(opts.Environment, "p") {
		if err := confirmProduction(project, subscription, opts, aspects); err != nil {
			return nil, err
		}
	}

	store, err := loadVault()
	if err != nil {
		return nil, err
	}
	login, password := config.ResolveHACCreds(store, project, subscription, opts.Environment)
	edit := fmt.Sprintf("%s -s %s -e %s", project, subscription, opts.Environment)
	if login == "" {
		login, err = ui.PromptText("HAC username")
		if err != nil {
			return nil, missingHACCreds(err, edit)
		}
	}
	if password == "" {
		password, err = ui.PromptPassword("HAC password")
		if err != nil {
			return nil, missingHACCreds(err, edit)
		}
	}
	return hac.ResolveTargetsCCV2(aspects, login, password, opts.Node, opts.HACPath), nil
}

// missingHACCreds explains a failed prompt: hac mcp and the shell of an agent have no terminal to ask on. editArgs are
// those of 'hac credentials edit'.
func missingHACCreds(err error, editArgs string) error {
	return fmt.Errorf("the HAC login or password is not saved: run 'hac credentials edit %s' in a terminal, then retry (%w)",
		editArgs, err)
}

// loadProject loads a project config; a missing project is an error that lists the configured ones.
func loadProject(project string) (*config.ProjectConfig, error) {
	projCfg, err := config.LoadProject(project)
	if err != nil {
		return nil, fmt.Errorf("loading project config: %w", err)
	}
	if projCfg == nil {
		names, _ := config.ListProjects()
		return nil, fmt.Errorf("project %q not found (available: %s) — use -p or %s, or run 'config setup'",
			project, strings.Join(names, ", "), envProject)
	}
	return projCfg, nil
}

// subscriptionOf returns a subscription of a ccv2 project; a missing one is an error that lists the others.
func subscriptionOf(projCfg *config.ProjectConfig, project, subscription string) (config.Subscription, error) {
	sub, ok := projCfg.Subscriptions[subscription]
	if !ok {
		return sub, fmt.Errorf("subscription %q not found under project %q (available: %s)",
			subscription, project, strings.Join(slices.Sorted(maps.Keys(projCfg.Subscriptions)), ", "))
	}
	return sub, nil
}

// environmentOf returns an environment of sub. A missing one is normal: an S-user may have access to only some of them.
func environmentOf(sub config.Subscription, subscription, code string) (config.Environment, error) {
	env, ok := sub.Environments[code]
	if !ok {
		return env, fmt.Errorf("environment %q is not available to this S-user in subscription %q (available: %s)",
			code, subscription, strings.Join(slices.Sorted(maps.Keys(sub.Environments)), ", "))
	}
	return env, nil
}

// currentSubscription returns the config of -p/-s; false: a direct project, which has none, or no config.
func currentSubscription() (sub config.Subscription, ok bool) {
	if projCfg, err := loadProject(flagProject); err == nil {
		sub, ok = projCfg.Subscriptions[flagSubscription]
	}
	return sub, ok
}

// aspectsForNode returns the aspect whose configured routes include node, so --node works without -a.
// Routes change only on 'config refresh': for an unknown node a single selected aspect is kept as is.
func aspectsForNode(env config.Environment, selected []config.Aspect, node string) ([]config.Aspect, error) {
	for _, a := range env.Aspects {
		if slices.Contains(a.Routes, node) {
			return []config.Aspect{a}, nil
		}
	}
	if len(selected) == 1 {
		return selected, nil
	}
	return nil, fmt.Errorf("node %q not found in the routes of environment %q — pass -a <aspect> or run 'config refresh'",
		node, env.Code)
}

// confirmProduction asks before a state-changing command runs on a production (p*) environment.
func confirmProduction(project, subscription string, opts HACRunOpts, aspects []config.Aspect) error {
	codes := make([]string, len(aspects))
	for i, a := range aspects {
		codes[i] = a.Code
		if opts.Node == "" && len(a.Routes) > 1 {
			codes[i] += fmt.Sprintf(" ×%d nodes", len(a.Routes))
		}
	}
	where := strings.Join(codes, ", ")
	if opts.Node != "" {
		where += " / node " + opts.Node
	}
	pterm.Warning.Printf("PRODUCTION %s/%s/%s: %s\n", project, subscription, opts.Environment, where)
	ok, err := ui.PromptConfirm("This changes state on production. Continue")
	if err != nil {
		return fmt.Errorf("%w (non-interactive run: pass --yes to confirm)", err)
	}
	if !ok {
		return fmt.Errorf("aborted")
	}
	return nil
}

// vaultMasterPassword returns the output of $HAC_VAULT_PASSWORD_CMD without the trailing newline, if set
// (e.g. `security find-generic-password -s hac-vault -w`), else asks for the password.
func vaultMasterPassword() (string, error) {
	command := os.Getenv(envVaultPasswordCmd)
	if command == "" {
		pwd, err := ui.PromptPassword("Vault master password")
		if err != nil {
			return "", fmt.Errorf("%w (without a terminal set %s)", err, envVaultPasswordCmd)
		}
		return pwd, nil
	}
	// shortcut: runs through sh, so not on Windows; add cmd /c there if it is ever needed.
	c := exec.Command("sh", "-c", command) //nolint:gosec // the user's own command from their environment
	c.Stderr = os.Stderr                   // the command's own messages; stdout is the password
	out, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("%s failed: %w", envVaultPasswordCmd, err)
	}
	pwd := strings.TrimRight(string(out), "\r\n")
	if pwd == "" {
		return "", fmt.Errorf("%s printed no password", envVaultPasswordCmd)
	}
	return pwd, nil
}

func loadVault() (*config.CredentialsStore, error) {
	masterPwd, err := vaultMasterPassword()
	if err != nil {
		return nil, err
	}
	store, err := config.LoadCredentials(masterPwd)
	if err != nil {
		return nil, fmt.Errorf("loading credentials: %w", err)
	}
	return store, nil
}
