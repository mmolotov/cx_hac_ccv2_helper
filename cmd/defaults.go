package cmd

import "os"

// Default values shared across commands as flag defaults.
const (
	defaultProject      = "local"
	defaultSubscription = "t1"
	defaultEnvironment  = "d1"
	defaultAspect       = "backoffice"
	defaultHACPath      = "/hac"
	allTargets          = "all" // -a / -e value: every configured aspect / environment
)

// Environment variables that override the built-in defaults of -p, -s and -e.
const (
	envProject      = "HAC_PROJECT"
	envSubscription = "HAC_SUBSCRIPTION"
	envEnvironment  = "HAC_ENVIRONMENT"
	// envVaultPasswordCmd is a shell command that prints the vault master password (Keychain, 1Password…).
	envVaultPasswordCmd = "HAC_VAULT_PASSWORD_CMD" //nolint:gosec // a variable name, not a credential
)

// envOr returns the value of the environment variable key, or def when it is unset or empty.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
