package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/portal"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/ui"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var credsSAPNoVerify bool

var credsSAPPasswordCmd = &cobra.Command{
	Use:   "sap-password",
	Short: "Store a new SAP (S-user) password after a rotation, in every subscription that uses it",
	Long: `Store a new SAP password for an S-user in every project/subscription of the vault that logs in
with it. The new password is checked with a portal login first (skip with --no-verify); nothing is
saved if the login fails.

The S-user is picked automatically when the vault holds only one, otherwise from a menu.
An expired password must be changed in the SAP portal first.

A rejected password is also caught at login time ('auth login', 'config refresh', 'deployed'):
hac then asks for the new password, retries and saves it the same way.`,
	Example: `  hac credentials sap-password
  hac credentials sap-password --no-verify`,
	Args: cobra.NoArgs,
	RunE: runCredsSAPPassword,
}

func init() {
	credsCmd.AddCommand(credsSAPPasswordCmd)
	credsSAPPasswordCmd.Flags().BoolVar(&credsSAPNoVerify, "no-verify", false, "save without checking the password with a portal login")
}

func runCredsSAPPassword(_ *cobra.Command, _ []string) error {
	masterPwd, err := ui.PromptPassword("Vault master password")
	if err != nil {
		return err
	}
	store, err := config.LoadCredentials(masterPwd)
	if err != nil {
		return fmt.Errorf("loading credentials vault: %w", err)
	}

	logins := sapLogins(store)
	var login string
	switch len(logins) {
	case 0:
		return fmt.Errorf("no SAP login stored in the vault — run 'config setup' or 'credentials edit'")
	case 1:
		login = logins[0]
	default:
		if login, err = ui.PromptSelect("S-user", logins); err != nil {
			return err
		}
	}

	pwd, err := ui.PromptPassword(fmt.Sprintf("New SAP password for %s", login))
	if err != nil {
		return err
	}
	if pwd == "" {
		return fmt.Errorf("empty password, nothing changed")
	}

	if !credsSAPNoVerify {
		if err := verifySAPLogin(store, login, pwd); err != nil {
			return fmt.Errorf("%w — nothing saved", err)
		}
	}

	updated := setSAPPassword(store, login, pwd)
	if err := config.SaveCredentials(store, masterPwd); err != nil {
		return fmt.Errorf("saving credentials vault: %w", err)
	}
	pterm.Success.Printf("New SAP password saved for %s: %s\n", login, strings.Join(updated, ", "))
	return nil
}

// verifySAPLogin logs in to the portal as login with pwd, via the first configured subscription that
// uses it, and caches the new session for that subscription.
func verifySAPLogin(store *config.CredentialsStore, login, pwd string) error {
	for _, ps := range sapSubscriptions(store, login) {
		project, subscription, _ := strings.Cut(ps, "/")
		projCfg, err := config.LoadProject(project)
		if err != nil || projCfg == nil {
			continue
		}
		sub, ok := projCfg.Subscriptions[subscription]
		if !ok {
			continue
		}
		client, err := portal.NewPortalClient()
		if err != nil {
			return err
		}
		client.Debug = flagDebug
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Checking the new password: portal login for %s...", ps))
		if err := client.Authenticate(sub.SubscriptionID, portal.AuthConfig{SAPLogin: login, SAPPassword: pwd}); err != nil {
			spinner.Fail("Portal login failed")
			return err
		}
		spinner.Success("Portal login OK")
		if err := portal.SaveSession(client, project, subscription); err != nil {
			pterm.Warning.Printf("Could not save session cache: %v\n", err)
		}
		return nil
	}
	return errors.New("no configured subscription uses this S-user, cannot verify — use --no-verify")
}

// sapLogins returns the distinct SAP logins stored in the vault (case-insensitive), sorted.
func sapLogins(store *config.CredentialsStore) []string {
	seen := map[string]bool{}
	var logins []string
	for _, pc := range store.Projects {
		for _, sc := range pc.Subscriptions {
			if key := strings.ToLower(sc.SAPLogin); sc.SAPLogin != "" && !seen[key] {
				seen[key] = true
				logins = append(logins, sc.SAPLogin)
			}
		}
	}
	slices.SortFunc(logins, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return logins
}

// sapSubscriptions returns the vault subscriptions ("project/subscription", sorted) that log in as login.
func sapSubscriptions(store *config.CredentialsStore, login string) []string {
	var out []string
	for project, pc := range store.Projects {
		for subscription, sc := range pc.Subscriptions {
			if strings.EqualFold(sc.SAPLogin, login) {
				out = append(out, project+"/"+subscription)
			}
		}
	}
	slices.Sort(out)
	return out
}

// sapPasswordOf returns the password stored for login in any subscription of the vault.
func sapPasswordOf(store *config.CredentialsStore, login string) (string, bool) {
	for _, ps := range sapSubscriptions(store, login) {
		project, subscription, _ := strings.Cut(ps, "/")
		return store.Projects[project].Subscriptions[subscription].SAPPassword, true
	}
	return "", false
}

// setSAPPassword stores password in every vault subscription that logs in as login and returns them.
func setSAPPassword(store *config.CredentialsStore, login, password string) []string {
	updated := sapSubscriptions(store, login)
	for _, ps := range updated {
		project, subscription, _ := strings.Cut(ps, "/")
		sc := store.Projects[project].Subscriptions[subscription]
		sc.SAPPassword = password
		store.Projects[project].Subscriptions[subscription] = sc
	}
	return updated
}
