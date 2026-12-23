package cmd

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/portal"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/ui"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var configListCreds bool

var configListCmd = &cobra.Command{
	Use:   "list",
	Short: "List configured projects: subscriptions, environments, config age, portal session",
	Example: `  hac config list
  hac config list --creds   # also the stored S-user / HAC password (asks for the vault password)`,
	Args: cobra.NoArgs,
	RunE: runConfigList,
}

var configRemoveCmd = &cobra.Command{
	Use:   "remove <project>",
	Short: "Remove a project (or one subscription with -s): config, stored credentials and portal sessions",
	Example: `  hac config remove old-shop
  hac config remove my-shop -s t2   # only subscription t2`,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeProjects,
	RunE:              runConfigRemove,
}

func init() {
	configCmd.AddCommand(configListCmd, configRemoveCmd)
	configListCmd.Flags().BoolVar(&configListCreds, "creds", false, "also show stored credentials (asks for the vault password)")
}

func runConfigList(_ *cobra.Command, _ []string) error {
	names, err := config.ListProjects()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		pterm.Info.Println("No projects configured — run 'config setup'.")
		return nil
	}
	var store *config.CredentialsStore
	if configListCreds {
		if store, err = loadVault(); err != nil {
			return err
		}
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	header := "PROJECT\tTYPE\tSUBSCRIPTION\tENVIRONMENTS\tUPDATED\tSESSION"
	if store != nil {
		header += "\tCREDENTIALS"
	}
	fmt.Fprintln(w, header)
	for _, name := range names {
		projCfg, err := config.LoadProject(name)
		if err != nil || projCfg == nil {
			fmt.Fprintf(w, "%s\t?\t-\t-\t-\t-\n", name)
			continue
		}
		if projCfg.Type == "direct" {
			row := fmt.Sprintf("%s\tdirect\t-\t%s\t-\t-", name, projCfg.HACURL)
			if store != nil {
				row += "\tHAC password " + setOrNot(store.Projects[name].HACPassword)
			}
			fmt.Fprintln(w, row)
			continue
		}
		for _, alias := range slices.Sorted(maps.Keys(projCfg.Subscriptions)) {
			sub := projCfg.Subscriptions[alias]
			session := "-"
			if sess, _ := portal.LoadSession(name, alias); sess != nil {
				session = "until " + sess.ExpiresAt.Local().Format("15:04")
			}
			row := fmt.Sprintf("%s\tccv2\t%s\t%s\t%s\t%s", name, alias,
				strings.Join(slices.Sorted(maps.Keys(sub.Environments)), ","), refreshedAt(sub), session)
			if store != nil {
				row += "\t" + orNotSet(store.Projects[name].Subscriptions[alias].SAPLogin)
			}
			fmt.Fprintln(w, row)
		}
	}
	return w.Flush()
}

// refreshedAt formats the time of the last config refresh, "-" if unknown.
func refreshedAt(sub config.Subscription) string {
	if sub.LastUpdated.IsZero() {
		return "-"
	}
	return sub.LastUpdated.Local().Format("2006-01-02 15:04")
}

func setOrNot(s string) string {
	if s == "" {
		return "not set"
	}
	return "set"
}

func runConfigRemove(_ *cobra.Command, args []string) error {
	project := args[0]
	projCfg, err := loadProject(project)
	if err != nil {
		return err
	}
	// Only an explicit -s narrows the removal: the default/env subscription must never do it silently.
	oneSub := rootCmd.PersistentFlags().Changed("subscription")
	var subs []string
	what := fmt.Sprintf("project %q", project)
	if oneSub {
		if _, err := subscriptionOf(projCfg, project, flagSubscription); err != nil {
			return err
		}
		subs = []string{flagSubscription}
		what = fmt.Sprintf("subscription %s/%s", project, flagSubscription)
	} else {
		subs = slices.Collect(maps.Keys(projCfg.Subscriptions))
	}

	ok, err := ui.PromptConfirm(fmt.Sprintf("Remove %s: config, stored credentials and portal sessions", what))
	if err != nil {
		return err
	}
	if !ok {
		pterm.Info.Println("Aborted.")
		return nil
	}

	// Vault first: a wrong master password stops the removal before any file is touched.
	masterPwd, err := vaultMasterPassword()
	if err != nil {
		return err
	}
	store, err := config.LoadCredentials(masterPwd)
	if err != nil {
		return fmt.Errorf("loading credentials vault: %w", err)
	}
	if pc, ok := store.Projects[project]; ok {
		if oneSub {
			delete(pc.Subscriptions, subs[0])
			store.Projects[project] = pc
		} else {
			delete(store.Projects, project)
		}
		if err := config.SaveCredentials(store, masterPwd); err != nil {
			return fmt.Errorf("saving credentials vault: %w", err)
		}
	}

	for _, s := range subs {
		if err := portal.DeleteSession(project, s); err != nil {
			pterm.Warning.Printf("Could not delete session %s/%s: %v\n", project, s, err)
		}
	}

	if oneSub {
		delete(projCfg.Subscriptions, subs[0])
	}
	if !oneSub || len(projCfg.Subscriptions) == 0 {
		err = config.DeleteProject(project)
	} else {
		err = config.SaveProject(project, *projCfg)
	}
	if err != nil {
		return err
	}
	pterm.Success.Printf("Removed %s.\n", what)
	return nil
}
