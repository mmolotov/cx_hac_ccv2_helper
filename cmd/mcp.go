package cmd

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Serve HAC tools to AI agents over MCP (stdio)",
	Long: `Runs a Model Context Protocol server on stdin/stdout for one project/subscription (-p/-s).

Tools: flexsearch (FlexibleSearch or SQL, rollback), groovy (rollback unless commit), cronjobs, prop_get
(values that look like secrets are hidden), uptime, prop_set, loglevel (HAC); deployed (Cloud Portal).
The user confirms in the MCP client (elicitation), every time:
  - any call on a production (p*) environment;
  - groovy with commit=true, prop_set, loglevel.
A client without elicitation gets an error for these instead.

There is no terminal here: set HAC_VAULT_PASSWORD_CMD so the vault opens without a prompt. Portal login
(2FA) is not available: deployed asks the user to run 'hac auth login' when there is no session. Claude Code:
  claude mcp add hac -e HAC_VAULT_PASSWORD_CMD='security find-generic-password -s hac-vault -w' -- hac mcp -p myproject -s t1`,
	Args: cobra.NoArgs,
	RunE: runMCP,
}

func init() {
	rootCmd.AddCommand(mcpCmd)
}

func runMCP(cmd *cobra.Command, _ []string) error {
	in, out, err := ui.DetachStdio()
	if err != nil {
		return err
	}
	pterm.DisableOutput()      // spinners and messages: nobody reads the server's stderr
	portalLoginDisabled = true // the OTP needs a terminal: the user runs 'hac auth login' instead
	return newMCPServer().Run(cmd.Context(), &mcp.IOTransport{Reader: in, Writer: out})
}

// mcpInstructions is what the agent reads when the session starts: what it would else learn from failed calls.
func mcpInstructions() string {
	var b strings.Builder
	fmt.Fprintf(&b, "SAP Commerce HAC tools for project %s, subscription %s.\n", flagProject, flagSubscription)
	sub, ok := currentSubscription()
	if !ok {
		return b.String()
	}
	for _, code := range slices.Sorted(maps.Keys(sub.Environments)) {
		fmt.Fprintf(&b, "Environment %s, aspects: %s.\n", code,
			strings.Join(slices.Sorted(maps.Keys(sub.Environments[code].Aspects)), ", "))
	}
	b.WriteString("This S-user has no access to any other environment. That is normal: do not try them.\n" +
		"HAC needs the VPN: if no aspect can be reached (HTTP 403, no connection), ask the user to check it, do not " +
		"retry. If another aspect answers, the VPN is fine and that one is closed to us.\n" +
		"One call covers one environment: to compare environments, send a call for each of them in parallel.\n")
	return b.String()
}

func newMCPServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "hac", Version: version}, &mcp.ServerOptions{Instructions: mcpInstructions()})
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	mcp.AddTool(s, &mcp.Tool{
		Name: "flexsearch",
		Description: "Run a FlexibleSearch query (or plain SQL with sql=true) on one aspect (default backoffice), " +
			"in rollback mode; returns rows as a JSON array of objects. An enum attribute comes back as a PK: join its " +
			"enum type to get the code. Production (p*) needs the user's confirmation.",
		Annotations: readOnly,
	}, mcpFlexsearch)
	mcp.AddTool(s, &mcp.Tool{
		Name: "groovy",
		Description: "Run a Groovy script on one node of an aspect (default backoffice; 'all' = one node per aspect). " +
			"Rollback mode unless commit=true. Date.format() does not exist here, use SimpleDateFormat. HAC may report an " +
			"exception without its line: to find it, catch the exception and print the stack trace. " +
			"Production (p*) or commit=true needs the user's confirmation.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, mcpGroovy)
	mcp.AddTool(s, &mcp.Tool{
		Name: "cronjobs",
		Description: "Find cron jobs by CronJob code, Job code or Spring bean: status, result, last start and end, active, " +
			"and one row per trigger with its cron expression, active and next run (null if the trigger or the cron job is " +
			"off: it will not run). A trigger without a cron expression runs at an interval or a time of day (the relative, " +
			"day, hour, minute and second of Trigger). A trigger set on the job itself is not shown. " +
			"Production (p*) needs the user's confirmation.",
		Annotations: readOnly,
	}, mcpCronJobs)
	mcp.AddTool(s, &mcp.Tool{
		Name: "prop_get",
		Description: "Read platform properties (key = value, or key = (not set)) on every node of the aspect(s) (default all). " +
			"A * in a key is a mask, e.g. mail.* or *timeout*: up to 200 properties per node, so pass one aspect with it. " +
			"A value that looks like a secret comes back as (hidden): the user can read it with 'hac prop get' in a terminal.",
		Annotations: readOnly,
	}, mcpPropGet)
	mcp.AddTool(s, &mcp.Tool{
		Name: "prop_set",
		Description: "Set platform properties in the HAC config store on every node of the aspect(s) (default all). " +
			"Runtime only, lost on restart. Always needs the user's confirmation.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, mcpPropSet)
	mcp.AddTool(s, &mcp.Tool{
		Name: "loglevel",
		Description: "Change Log4j logger levels (TRACE DEBUG INFO WARN ERROR FATAL OFF) on every node of the aspect(s) " +
			"(default all). Runtime only, lost on restart. Always needs the user's confirmation.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, mcpLogLevel)
	mcp.AddTool(s, &mcp.Tool{
		Name: "deployed",
		Description: "What is deployed on CCv2 environments, from the Cloud Portal (not HAC): commerce version, build, " +
			"branch, revision, when and by whom. Needs a portal session: if there is none, the user runs 'hac auth login'. " +
			"The build alone is also in uptime, without the portal.",
		Annotations: readOnly,
	}, mcpDeployed)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "uptime",
		Description: "Start time, uptime and build version of every node of the aspect(s) (default all).",
		Annotations: readOnly,
	}, mcpUptime)
	return s
}

// mcpTarget is the common part of every HAC tool's input; the project and subscription are the server's -p/-s.
type mcpTarget struct {
	Environment string `json:"environment,omitempty" jsonschema:"environment code from the server instructions (default: $HAC_ENVIRONMENT or d1); p* is production"`
	Aspect      string `json:"aspect,omitempty" jsonschema:"api, backoffice, processing, storefront, all, or a full CCv2 aspect code"`
	Purpose     string `json:"purpose,omitempty" jsonschema:"for a call the user has to confirm: what it does and why, one sentence of up to 80 characters in the user's language; required if the script, query or values take more than two lines"`
}

func (t mcpTarget) opts(defAspect string) HACRunOpts {
	return HACRunOpts{
		Environment: cmp.Or(t.Environment, envOr(envEnvironment, defaultEnvironment)),
		Aspects:     []string{cmp.Or(t.Aspect, defAspect)},
		HACPath:     defaultHACPath,
	}
}

// mcpConfirm asks the user through the client (elicitation) before a production call or a write. It returns
// the result to send: the question first, then an error if declined; nil = go on, with opts.Yes set so
// resolveHACTargets does not prompt on a terminal. The SDK turns the question into a legacy elicitation
// for clients before protocol 2026-07-28; a client that cannot ask the user gets an error: fails closed.
func mcpConfirm(req *mcp.CallToolRequest, opts *HACRunOpts, purpose, what, body string) *mcp.CallToolResult {
	prod := strings.HasPrefix(opts.Environment, "p")
	if !prod && !opts.Writes {
		return nil
	}
	if _, _, err := selectAspects(*opts); err != nil {
		return textResult("", err) // no question about a call that cannot work
	}
	what = fmt.Sprintf("%s on %s/%s/%s, aspect %s", what, flagProject, flagSubscription, opts.Environment,
		strings.Join(opts.Aspects, ","))
	if prod {
		what = "PRODUCTION: " + what
	}
	question, file, err := confirmText(what, purpose, body)
	if err != nil {
		return textResult("", err)
	}
	answer, ok := req.Params.InputResponses["confirm"].(*mcp.ElicitResult)
	if !ok {
		return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{"confirm": &mcp.ElicitParams{
			Mode:            "form",
			Message:         question,
			RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		}}}
	}
	os.Remove(file)
	if answer.Action != "accept" {
		return textResult("", errors.New("the user did not confirm this call"))
	}
	opts.Yes = true
	return nil
}

// confirmText is the question to the user. Claude Code shows three lines of it, cut at the width of the terminal, and
// cannot show the rest (anthropics/claude-code#102766). If the call does not fit, these are the target, the purpose and
// a link to a file with the full text. The file is named after its content: the call with the answer gets the same one
// and removes it. shortcut: without an answer it stays in the temp directory, clean up on exit if that matters.
func confirmText(what, purpose, body string) (question, file string, err error) {
	if purpose = strings.Join(strings.Fields(purpose), " "); purpose != "" {
		what += "\nThe agent says: " + purpose
	}
	question = strings.TrimRight(what+"\n"+body, "\n")
	tooWide := func(line string) bool { return utf8.RuneCountInString(line) > 100 }
	if strings.Count(question, "\n") <= 2 && !slices.ContainsFunc(strings.Split(body, "\n"), tooWide) {
		return question, "", nil
	}
	if purpose == "" {
		return "", "", errors.New("the user has to confirm this call, but it is too long for the question: " +
			"send it again with purpose, one short sentence on what it does")
	}
	file = filepath.Join(os.TempDir(), fmt.Sprintf("hac-%.4x.txt", sha256.Sum256([]byte(question))))
	link := "file:///" + strings.TrimPrefix(filepath.ToSlash(file), "/") // starts its line, to be whole in 80 columns
	return what + "\n" + link + " (full text)\n\n" + body, file, os.WriteFile(file, []byte(what+"\n\n"+body), 0o600)
}

// textResult returns the output with the error appended, so the agent sees both.
func textResult(out string, err error) *mcp.CallToolResult {
	if err != nil {
		out += "error: " + err.Error() + "\n"
	}
	return &mcp.CallToolResult{IsError: err != nil, Content: []mcp.Content{&mcp.TextContent{Text: out}}}
}

// runOnHACOutput is runOnHACTo into a string that ends with the warnings.
func runOnHACOutput(opts HACRunOpts, fn func(c *hac.Client, t hac.Target, out io.Writer) error) (string, error) {
	var b strings.Builder
	warnings, err := runOnHACTo(&b, opts, fn)
	writeWarnings(&b, warnings)
	return b.String(), err
}

func writeWarnings(w io.Writer, warnings []string) {
	for _, s := range warnings {
		fmt.Fprintf(w, "warning: %s\n", s)
	}
}

type flexsearchIn struct {
	mcpTarget
	Query    string `json:"query" jsonschema:"FlexibleSearch query, or SQL when sql is true"`
	SQL      bool   `json:"sql,omitempty" jsonschema:"run the query as plain SQL"`
	MaxCount int    `json:"max_count,omitempty" jsonschema:"row limit (default 200)"`
}

func mcpFlexsearch(_ context.Context, req *mcp.CallToolRequest, in flexsearchIn) (*mcp.CallToolResult, any, error) {
	return mcpQuery(req, in, "Query", in.Query)
}

// mcpQuery confirms with what and body, then runs the query.
func mcpQuery(req *mcp.CallToolRequest, in flexsearchIn, what, body string) (*mcp.CallToolResult, any, error) {
	opts := in.opts(defaultAspect)
	if res := mcpConfirm(req, &opts, in.Purpose, what, body); res != nil {
		return res, nil, nil
	}
	client, err := newHACClient(opts)
	if err != nil {
		return textResult("", err), nil, nil
	}
	q := hac.QueryRequest{Query: in.Query, MaxCount: cmp.Or(in.MaxCount, 200)}
	var result *hac.QueryResult
	if in.SQL {
		result, err = client.ExecuteSQL(q)
	} else {
		result, err = client.ExecuteFlexSearch(q)
	}
	if err != nil {
		return textResult("", err), nil, nil
	}
	var b strings.Builder
	if err := printQueryJSON(&b, result); err != nil {
		return textResult("", err), nil, nil
	}
	if len(result.Results) >= q.MaxCount {
		fmt.Fprintf(&b, "(%d rows = max_count: the result is probably truncated)\n", q.MaxCount)
	}
	return textResult(b.String(), nil), nil, nil
}

type cronJobsIn struct {
	mcpTarget
	CronJob  string `json:"cronjob,omitempty" jsonschema:"CronJob code; at least one of cronjob, job and bean is required"`
	Job      string `json:"job,omitempty" jsonschema:"Job code"`
	Bean     string `json:"bean,omitempty" jsonschema:"Spring bean ID of the ServicelayerJob"`
	Like     bool   `json:"like,omitempty" jsonschema:"match a part of the code, case-insensitive (default: exact)"`
	MaxCount int    `json:"max_count,omitempty" jsonschema:"row limit, the last started first (default 50)"`
}

func mcpCronJobs(_ context.Context, req *mcp.CallToolRequest, in cronJobsIn) (*mcp.CallToolResult, any, error) {
	where, err := cronJobsCondition(in.CronJob, in.Job, in.Bean, in.Like)
	if err != nil {
		return textResult("", err), nil, nil
	}
	q := flexsearchIn{mcpTarget: in.mcpTarget, Query: fmt.Sprintf(cronJobsQuery, where), MaxCount: cmp.Or(in.MaxCount, 50)}
	return mcpQuery(req, q, "Find cron jobs", where)
}

type groovyIn struct {
	mcpTarget
	Script string `json:"script" jsonschema:"Groovy script"`
	Commit bool   `json:"commit,omitempty" jsonschema:"commit the transaction (default: rollback)"`
}

func mcpGroovy(_ context.Context, req *mcp.CallToolRequest, in groovyIn) (*mcp.CallToolResult, any, error) {
	opts := in.opts(defaultAspect)
	opts.OneNode = true
	opts.Writes = in.Commit
	what := "Groovy (rollback)"
	if in.Commit {
		what = "Groovy with COMMIT"
	}
	if res := mcpConfirm(req, &opts, in.Purpose, what, in.Script); res != nil {
		return res, nil, nil
	}
	scripts := []namedScript{{name: "inline", script: in.Script}}
	out, err := runOnHACOutput(opts, func(c *hac.Client, _ hac.Target, out io.Writer) error {
		return executeScripts(c, out, scripts, in.Commit)
	})
	return textResult(out, err), nil, nil
}

type propGetIn struct {
	mcpTarget
	Keys []string `json:"keys" jsonschema:"property keys or masks with *"`
}

func mcpPropGet(_ context.Context, req *mcp.CallToolRequest, in propGetIn) (*mcp.CallToolResult, any, error) {
	opts := in.opts(allTargets)
	if res := mcpConfirm(req, &opts, in.Purpose, "Read properties", strings.Join(in.Keys, ", ")); res != nil {
		return res, nil, nil
	}
	out, err := runOnHACOutput(opts, func(c *hac.Client, _ hac.Target, out io.Writer) error {
		return execPropGet(c, out, in.Keys, true)
	})
	return textResult(out, err), nil, nil
}

// sortedPairs turns a JSON object into key=value pairs in key order (a stable confirmation text).
func sortedPairs(m map[string]string) ([]configKV, error) {
	if len(m) == 0 {
		return nil, errors.New("nothing to set")
	}
	pairs := make([]configKV, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		pairs = append(pairs, configKV{key: k, value: m[k]})
	}
	return pairs, nil
}

// mcpWrite confirms, then runs exec on every target and reports each pair it set.
func mcpWrite(req *mcp.CallToolRequest, in mcpTarget, what string, pairs []configKV,
	exec func(*hac.Client, []configKV) error) *mcp.CallToolResult {
	var body strings.Builder
	for _, p := range pairs {
		fmt.Fprintf(&body, "%s = %s\n", p.key, p.value)
	}
	opts := in.opts(allTargets)
	opts.Writes = true
	if res := mcpConfirm(req, &opts, in.Purpose, what, body.String()); res != nil {
		return res
	}
	return textResult(runOnHACOutput(opts, func(c *hac.Client, _ hac.Target, out io.Writer) error {
		if err := exec(c, pairs); err != nil {
			return err
		}
		_, err := io.WriteString(out, body.String())
		return err
	}))
}

type propSetIn struct {
	mcpTarget
	Properties map[string]string `json:"properties" jsonschema:"property key to value"`
}

func mcpPropSet(_ context.Context, req *mcp.CallToolRequest, in propSetIn) (*mcp.CallToolResult, any, error) {
	pairs, err := sortedPairs(in.Properties)
	if err != nil {
		return textResult("", err), nil, nil
	}
	return mcpWrite(req, in.mcpTarget, "Set properties", pairs, execPropSet), nil, nil
}

type logLevelIn struct {
	mcpTarget
	Loggers map[string]string `json:"loggers" jsonschema:"logger name to level: TRACE DEBUG INFO WARN ERROR FATAL OFF"`
}

func mcpLogLevel(_ context.Context, req *mcp.CallToolRequest, in logLevelIn) (*mcp.CallToolResult, any, error) {
	pairs, err := sortedPairs(in.Loggers)
	if err == nil {
		err = checkLogLevels(pairs)
	}
	if err != nil {
		return textResult("", err), nil, nil
	}
	return mcpWrite(req, in.mcpTarget, "Change log levels", pairs, execLogLevel), nil, nil
}

type deployedIn struct {
	Environments []string `json:"environments,omitempty" jsonschema:"environment codes, or all (default: $HAC_ENVIRONMENT or d1)"`
}

func mcpDeployed(_ context.Context, _ *mcp.CallToolRequest, in deployedIn) (*mcp.CallToolResult, any, error) {
	envs := in.Environments
	if len(envs) == 0 {
		envs = []string{envOr(envEnvironment, defaultEnvironment)}
	}
	result, warnings, err := deployedResult(envs)
	if err != nil {
		return textResult("", err), nil, nil
	}
	var b strings.Builder
	err = printQueryJSON(&b, result)
	writeWarnings(&b, warnings)
	return textResult(b.String(), err), nil, nil
}

func mcpUptime(_ context.Context, req *mcp.CallToolRequest, in mcpTarget) (*mcp.CallToolResult, any, error) {
	opts := in.opts(allTargets)
	opts.Label = true
	if res := mcpConfirm(req, &opts, in.Purpose, "Uptime", ""); res != nil {
		return res, nil, nil
	}
	return textResult(runOnHACOutput(opts, func(c *hac.Client, _ hac.Target, out io.Writer) error {
		return execUptime(c, out, "datetime")
	})), nil, nil
}
