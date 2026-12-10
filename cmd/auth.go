package cmd

import (
	"fmt"
	"time"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/portal"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Manage portal authentication",
}

var authLoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Authenticate against the CCV2 portal via SAML SSO",
	RunE:  runAuthLogin,
}

var authLogoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Remove the cached session for a project/subscription",
	RunE:  runAuthLogout,
}

func init() {
	rootCmd.AddCommand(authCmd)
	authCmd.AddCommand(authLoginCmd, authLogoutCmd)
}

// ---------------------------------------------------------------------------
// login
// ---------------------------------------------------------------------------

func runAuthLogin(_ *cobra.Command, _ []string) error {
	project, subscription := flagProject, flagSubscription

	projCfg, err := loadProject(project)
	if err != nil {
		return err
	}
	if projCfg.Type == "direct" {
		return fmt.Errorf("project %q is a direct project — portal auth is not applicable", project)
	}
	sub, err := subscriptionOf(projCfg, project, subscription)
	if err != nil {
		return err
	}

	// Check for valid cached session
	sess, err := portal.LoadSession(project, subscription)
	if err != nil {
		return fmt.Errorf("loading session cache: %w", err)
	}
	if sess != nil {
		pterm.Success.Printf("Already authenticated (session valid until %s)\n",
			sess.ExpiresAt.Format(time.RFC3339))
		return nil
	}

	client, err := portal.NewPortalClient()
	if err != nil {
		return fmt.Errorf("creating portal client: %w", err)
	}
	client.Debug = flagDebug
	return portalRelogin(client, project, subscription, sub.SubscriptionID)
}

// ---------------------------------------------------------------------------
// logout
// ---------------------------------------------------------------------------

func runAuthLogout(_ *cobra.Command, _ []string) error {
	project, subscription := flagProject, flagSubscription
	if err := portal.DeleteSession(project, subscription); err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}
	pterm.Success.Printf("Session for %s/%s removed.\n", project, subscription)
	return nil
}
