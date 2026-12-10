package cmd

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/portal"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/ui"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var configRefreshCmd = &cobra.Command{
	Use:   "refresh",
	Short: "Re-fetch environments and update aspect routes without changing configured URLs",
	RunE:  runConfigRefresh,
}

func init() {
	configCmd.AddCommand(configRefreshCmd)
}

func runConfigRefresh(_ *cobra.Command, _ []string) error {
	project, subscription := flagProject, flagSubscription

	projCfg, err := loadProject(project)
	if err != nil {
		return err
	}
	if projCfg.Type == "direct" {
		return fmt.Errorf("project %q is a direct project — config refresh is not applicable", project)
	}
	sub, err := subscriptionOf(projCfg, project, subscription)
	if err != nil {
		return err
	}

	client, err := portalSession(project, subscription, sub.SubscriptionID)
	if err != nil {
		return err
	}

	// Re-fetch routes for each environment.
	// On session expiry, re-authenticate once and retry.
	sessionRefreshed := false
	portalOK := false
	updatedCount := 0
	for envCode, env := range sub.Environments {
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Refreshing services for %s...", envCode))
		services, err := client.GetServices(sub.SubscriptionID, envCode)
		if errors.Is(err, portal.ErrSessionExpired) && !sessionRefreshed {
			spinner.Warning("Session expired, re-authenticating...")
			sessionRefreshed = true
			if authErr := portalRelogin(client, project, subscription, sub.SubscriptionID); authErr != nil {
				return authErr
			}
			services, err = client.GetServices(sub.SubscriptionID, envCode)
		}
		if err != nil {
			spinner.Warning(fmt.Sprintf("Skipping %s: %v", envCode, err))
			continue
		}
		spinner.Success(fmt.Sprintf("%s: %d service(s)", envCode, len(services)))
		portalOK = true

		for _, svc := range services {
			if !config.RelevantAspects[svc.Code] {
				continue
			}
			existing, exists := env.Aspects[svc.Code]
			if !exists {
				continue // only update known aspects; don't add new ones during refresh
			}
			existing.Routes = buildRoutes(svc)
			env.Aspects[svc.Code] = existing
			updatedCount++
		}
		sub.Environments[envCode] = env
	}

	if portalOK {
		keepPortalSession(client, project, subscription)
	}
	sub.LastUpdated = time.Now().UTC()
	projCfg.Subscriptions[subscription] = sub
	if err := config.SaveProject(project, *projCfg); err != nil {
		return fmt.Errorf("saving project config: %w", err)
	}

	pterm.Success.Printf("Refreshed %s/%s — updated routes for %d aspect(s)\n", project, subscription, updatedCount)
	return nil
}

// keepPortalSession saves the session again after a successful portal call: it renews the sliding expiry
// and keeps cookies the portal has renewed.
func keepPortalSession(client *portal.PortalClient, project, subscription string) {
	if err := portal.SaveSession(client, project, subscription); err != nil {
		pterm.Warning.Printf("Could not save session cache: %v\n", err)
	}
}

// refreshDoAuth loads SAP credentials from the vault and runs SAML authentication.
// Used for initial auth and for re-auth after session expiry.
// portalSession returns a portal client on the cached session, or after a SAML login when there is none.
func portalSession(project, subscription, subscriptionID string) (*portal.PortalClient, error) {
	client, err := portal.NewPortalClient()
	if err != nil {
		return nil, fmt.Errorf("creating portal client: %w", err)
	}
	client.Debug = flagDebug

	sess, err := portal.LoadSession(project, subscription)
	if err != nil {
		return nil, fmt.Errorf("loading session cache: %w", err)
	}
	if sess == nil {
		return client, portalRelogin(client, project, subscription, subscriptionID)
	}
	if err := portal.RestoreSession(client, sess); err != nil {
		return nil, fmt.Errorf("restoring session: %w", err)
	}
	pterm.Info.Println("Using cached portal session.")
	return client, nil
}

// portalLoginDisabled is set by hac mcp: there is no terminal for the OTP, the user logs in separately.
var portalLoginDisabled bool

// portalRelogin runs the SAML login on client (e.g. after portal.ErrSessionExpired) and caches the new session.
func portalRelogin(client *portal.PortalClient, project, subscription, subscriptionID string) error {
	portal.DeleteSession(project, subscription) //nolint:errcheck
	if portalLoginDisabled {
		return fmt.Errorf("no valid portal session for %s/%s: run 'hac auth login -p %s -s %s' in a terminal "+
			"(it asks for the OTP), then retry", project, subscription, project, subscription)
	}
	if err := refreshDoAuth(client, project, subscription, subscriptionID); err != nil {
		return err
	}
	if err := portal.SaveSession(client, project, subscription); err != nil {
		pterm.Warning.Printf("Could not save session cache: %v\n", err)
	}
	return nil
}

func refreshDoAuth(client *portal.PortalClient, project, subscription, subscriptionID string) error {
	masterPwd, err := vaultMasterPassword()
	if err != nil {
		return err
	}
	store, err := config.LoadCredentials(masterPwd)
	if err != nil {
		return fmt.Errorf("loading credentials vault: %w", err)
	}

	var sapLogin, sapPwd string
	if pc, ok := store.Projects[project]; ok {
		if sc, ok := pc.Subscriptions[subscription]; ok {
			sapLogin = sc.SAPLogin
			sapPwd = sc.SAPPassword
		}
	}
	if sapLogin == "" {
		sapLogin, err = ui.PromptText("SAP login (s-user)")
		if err != nil {
			return err
		}
	}
	if sapPwd == "" {
		sapPwd, err = ui.PromptPassword("SAP password")
		if err != nil {
			return err
		}
	}

	login := func() error {
		spinner, _ := pterm.DefaultSpinner.Start("Authenticating via SAML SSO...")
		if err := client.Authenticate(subscriptionID, portal.AuthConfig{SAPLogin: sapLogin, SAPPassword: sapPwd}); err != nil {
			spinner.Fail("Authentication failed")
			return err
		}
		spinner.Success("Authenticated")
		return nil
	}
	err = login()
	if !errors.Is(err, portal.ErrLoginRejected) {
		return err
	}

	// Most likely the password was rotated: ask once for the new one (more tries risk locking the S-user).
	pterm.Warning.Printfln("%v", err)
	if sapPwd, err = ui.PromptPassword(fmt.Sprintf("New SAP password for %s (Enter to abort)", sapLogin)); err != nil {
		return err
	}
	if sapPwd == "" {
		return portal.ErrLoginRejected
	}
	if err := login(); err != nil {
		return err
	}
	if updated := setSAPPassword(store, sapLogin, sapPwd); len(updated) > 0 {
		if err := config.SaveCredentials(store, masterPwd); err != nil {
			return fmt.Errorf("saving credentials vault: %w", err)
		}
		pterm.Success.Printf("New SAP password saved for %s: %s\n", sapLogin, strings.Join(updated, ", "))
	}
	return nil
}
