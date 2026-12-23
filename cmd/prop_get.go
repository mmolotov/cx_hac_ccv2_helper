package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var propGetOpts HACRunOpts

var propGetCmd = &cobra.Command{
	Use:   "get <key> [<key> ...]",
	Short: "Read SAP platform properties via HAC Groovy console",
	Long: `Reads properties on every node. A * in a key matches any part of it, case-insensitive (quote it for the
shell); one mask prints up to 200 properties per node.`,
	Example: `  hac prop get mail.smtp.server
  hac prop get build.version -a backoffice
  hac prop get 'mail.*' -a backoffice`,
	Args: cobra.MinimumNArgs(1),
	RunE: runPropGet,
}

func init() {
	propCmd.AddCommand(propGetCmd)
	addHACFlags(propGetCmd, &propGetOpts, allTargets)
}

func runPropGet(_ *cobra.Command, args []string) error {
	return runOnHAC(propGetOpts, func(client *hac.Client, _ hac.Target, out io.Writer) error {
		return execPropGet(client, out, args, false)
	})
}

const maxProps = 200 // per mask and node: '*' matches thousands

var (
	secretKey = regexp.MustCompile(`(?i)pass(w|phrase)|pwd|secret|token|credential|salt|connection[-_.]?string|` +
		`(key|pw)([^a-z]|$)|(api|access|private)[-_.]?key`)
	// a connection string or URL with a secret in it: AccountKey=…, password=…, &sig=…, user:password@host
	secretValue = regexp.MustCompile(`(?i)(key|pwd|passw(or)?d|secret|token|sig)=|://[^/@\s]+:[^/@\s]+@`)
)

// isSecret tells which values an agent should not get by accident, most of all from a mask. It is no barrier: the
// agent can still run Groovy. An empty value, true and false give nothing away.
func isSecret(key, value string) bool {
	_, err := strconv.ParseBool(value)
	return err != nil && value != "" && (secretKey.MatchString(key) || secretValue.MatchString(value))
}

// propGetScript returns the [key, value] pairs that exist, as JSON. A key is looked up first: getString returns
// "" for a missing one, the same as for an empty value.
func propGetScript(key string) string {
	found := "[" + groovyQuote(key) + "].findAll { c.containsKey(it) }"
	if strings.Contains(key, "*") {
		mask := "(?i)" + strings.ReplaceAll(regexp.QuoteMeta(key), `\*`, ".*")
		found = "c.getKeys().findAll { it ==~ " + groovyQuote(mask) + " }.sort()"
	}
	return fmt.Sprintf("def c = configurationService.getConfiguration(); "+
		"groovy.json.JsonOutput.toJson(%s.take(%d).collect { [it, c.getString(it)] })", found, maxProps+1)
}

func execPropGet(client *hac.Client, out io.Writer, keys []string, hideSecrets bool) error {
	for _, key := range keys {
		spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Reading %s...", key))
		result, err := client.ExecuteScript(hac.ScriptRequest{Script: propGetScript(key)})
		if err == nil {
			err = result.Err()
		}
		var props [][2]string
		if err == nil {
			err = json.Unmarshal([]byte(result.ExecutionResult), &props)
		}
		if err != nil {
			spinner.Fail(key)
			return err
		}
		spinner.Success(key)
		if len(props) == 0 {
			fmt.Fprintf(out, "%s = (not set)\n", key)
		}
		for _, p := range props[:min(len(props), maxProps)] {
			if hideSecrets && isSecret(p[0], p[1]) {
				p[1] = "(hidden)"
			}
			fmt.Fprintf(out, "%s = %s\n", p[0], p[1])
		}
		if len(props) > maxProps {
			fmt.Fprintf(out, "(more than %d properties match %s: narrow the mask)\n", maxProps, key)
		}
	}
	return nil
}
