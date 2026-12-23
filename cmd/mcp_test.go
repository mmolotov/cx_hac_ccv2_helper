package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpSession connects a client on protocol version (empty = latest) to the hac MCP server in memory;
// elicit nil = a client without elicitation.
func mcpSession(t *testing.T, version string, elicit func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error)) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := newMCPServer().Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, &mcp.ClientOptions{ElicitationHandler: elicit}).
		Connect(ctx, ct, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// callText returns the tool's text and whether it failed; a protocol error counts as a failure too.
func callText(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err.Error(), true
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestMCPToolsListed(t *testing.T) {
	t.Setenv("HAC_HELPER_CONFIG_DIR", t.TempDir()) // the server reads the config for its instructions
	res, err := mcpSession(t, "", nil).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		// the embedded target fields (deployed: environments) must be part of every schema
		schema, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(schema), `"environment`) {
			t.Errorf("%s: no environment in input schema", tool.Name)
		}
	}
	var documented []string
	for _, m := range readmeToolRowRe.FindAllStringSubmatch(readmeSections(t)["MCP server"], -1) {
		documented = append(documented, m[1])
	}
	slices.Sort(documented)
	if !slices.Equal(names, documented) {
		t.Errorf("tools = %v, the table in the README has %v", names, documented)
	}
}

// Production and commit calls stop at the confirmation, before vault or network are touched, on the current
// protocol (multi round-trip) and on an older one (legacy elicitation). A call that cannot work is not asked about.
func TestMCPConfirmation(t *testing.T) {
	startFakeHAC(t, &fakeHAC{}, map[string][]string{"backoffice": {"backoffice-1"}})
	t.Setenv(envVaultPasswordCmd, "exit 3") // a confirmed call stops at the vault
	const confirmed = envVaultPasswordCmd + " failed"
	answer := func(action string) func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		return func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			return &mcp.ElicitResult{Action: action}, nil
		}
	}
	decline := answer("decline")
	notAsked := func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		t.Error("the user was asked about a call that cannot work")
		return &mcp.ElicitResult{Action: "accept"}, nil
	}
	cases := []struct {
		name   string
		elicit func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error)
		tool   string
		args   map[string]any
		want   string
	}{
		{"prod read, no elicitation", nil, "flexsearch", map[string]any{"environment": "p1", "query": "SELECT {PK} FROM {Product}"}, "elicitation"},
		{"prod read, declined", decline, "uptime", map[string]any{"environment": "p1"}, "did not confirm"},
		{"prod cron jobs, declined", decline, "cronjobs", map[string]any{"environment": "p1", "cronjob": "cj1"}, "did not confirm"},
		{"commit, declined", decline, "groovy", map[string]any{"environment": "d1", "script": "1", "commit": true}, "did not confirm"},
		{"prop_set on d1, declined", decline, "prop_set", map[string]any{"properties": map[string]any{"a": "1"}}, "did not confirm"},
		{"loglevel, bad level", decline, "loglevel", map[string]any{"loggers": map[string]any{"x": "LOUD"}}, "invalid log level"},
		{"loglevel, accepted", answer("accept"), "loglevel", map[string]any{"loggers": map[string]any{"x": "debug"}}, confirmed},
		{"prod read, accepted", answer("accept"), "prop_get", map[string]any{"environment": "p1", "keys": []string{"a"}}, confirmed},
		{"prod without access", notAsked, "uptime", map[string]any{"environment": "p2"}, `"p2" is not available to this S-user in subscription "t1" (available: d1, p1)`},
		{"prod, unknown aspect", notAsked, "uptime", map[string]any{"environment": "p1", "aspect": "api"}, `aspect "api" not found`},
	}
	for _, version := range []string{"", "2025-06-18"} {
		for _, tc := range cases {
			t.Run(version+" "+tc.name, func(t *testing.T) {
				text, isErr := callText(t, mcpSession(t, version, tc.elicit), tc.tool, tc.args)
				if !isErr || !strings.Contains(text, tc.want) {
					t.Errorf("got isError=%v %q, want error containing %q", isErr, text, tc.want)
				}
			})
		}
	}
}

// Claude Code shows three lines of a question, so they have to be enough: all of a short call, or its purpose and a link
// to the full text, which is there until the answer. A long call without a purpose is not asked about.
func TestMCPConfirmationText(t *testing.T) {
	startFakeHAC(t, &fakeHAC{}, map[string][]string{"backoffice": {"backoffice-1"}})
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	script := strings.Repeat("import a.b.C\n", 5) + "modelService.removeAll(items)\n"
	longLine := "SELECT {pk} FROM {Product} WHERE {code} IN (" + strings.Repeat("'1234567', ", 9) + "'1')"
	const commit, link = "Groovy with COMMIT on fake/t1/d1, aspect backoffice", "file://"
	for _, tc := range []struct {
		name, tool string
		args       map[string]any
		want       []string // the first three lines; nil = the user is not asked
		full       string   // what the linked file has to contain
	}{
		{"short script", "groovy", map[string]any{"commit": true, "script": "a.stop()\nb.stop()\n"},
			[]string{commit, "a.stop()", "b.stop()"}, ""},
		{"short script with a purpose", "groovy", map[string]any{"commit": true, "script": "a.stop()", "purpose": "stop\n\n\na"},
			[]string{commit, "The agent says: stop a", "a.stop()"}, ""},
		{"one line too many", "groovy", map[string]any{"commit": true, "script": "a.stop()\nb.stop()", "purpose": "x"},
			[]string{commit, "The agent says: x", link}, "\n\na.stop()\nb.stop()"},
		{"long script", "groovy", map[string]any{"commit": true, "script": script, "purpose": "remove the test items"},
			[]string{commit, "The agent says: remove the test items", link}, commit + "\nThe agent says: remove the test items\n\n" + script},
		{"long script without a purpose", "groovy", map[string]any{"commit": true, "script": script}, nil, ""},
		{"one long line", "flexsearch", map[string]any{"environment": "p1", "query": longLine, "purpose": "x"},
			[]string{"PRODUCTION: Query on fake/t1/p1, aspect backoffice", "The agent says: x", link}, longLine},
		{"cron jobs", "cronjobs", map[string]any{"environment": "p1", "cronjob": "cj1"},
			[]string{"PRODUCTION: Find cron jobs on fake/t1/p1, aspect backoffice", "{cj.code} = 'cj1'"}, ""},
		{"a long purpose does not hide a short call", "cronjobs", map[string]any{"environment": "p1", "cronjob": "cj1", "purpose": longLine},
			[]string{"PRODUCTION: Find cron jobs on fake/t1/p1, aspect backoffice", "The agent says: " + longLine, "{cj.code} = 'cj1'"}, ""},
		{"properties", "prop_set", map[string]any{"properties": map[string]any{"b": "2", "a": "1\n2\n3"}, "purpose": "x"},
			[]string{"Set properties on fake/t1/d1, aspect all", "The agent says: x", link}, "\n\na = 1\n2\n3\nb = 2\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			var full []byte
			text, _ := callText(t, mcpSession(t, "", func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				got = strings.Split(r.Params.Message, "\n")
				got = got[:min(3, len(got))]
				if path, ok := strings.CutPrefix(got[len(got)-1], link); ok {
					got[2] = link
					path, _, _ = strings.Cut(path, " ")
					full, _ = os.ReadFile(path)
				}
				return &mcp.ElicitResult{Action: "decline"}, nil
			}), tc.tool, tc.args)
			if !slices.Equal(got, tc.want) || !strings.Contains(string(full), tc.full) {
				t.Errorf("question %q, want %q; file %q", got, tc.want, full)
			}
			if tc.want == nil && !strings.Contains(text, "again with purpose") {
				t.Errorf("the agent is not told what is missing: %q", text)
			}
			if left, _ := os.ReadDir(tmp); len(left) != 0 {
				t.Errorf("the file is still there after the answer: %v", left)
			}
		})
	}
}

func TestVaultMasterPasswordCmd(t *testing.T) {
	t.Setenv(envVaultPasswordCmd, `printf 'se cret\n'`)
	if got, err := vaultMasterPassword(); err != nil || got != "se cret" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, c := range []string{"exit 3", "true"} { // failing command, no output
		t.Setenv(envVaultPasswordCmd, c)
		if _, err := vaultMasterPassword(); err == nil {
			t.Errorf("%q: want error", c)
		}
	}
}

// Under hac mcp a missing or rejected portal session ends in a hint to log in on a terminal, without a login
// attempt, and the stale session file is gone so that 'hac auth login' really logs in.
func TestPortalReloginDisabled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HAC_HELPER_CONFIG_DIR", dir)
	sess := filepath.Join(dir, "sessions", "proj_t1.json")
	if err := os.MkdirAll(filepath.Dir(sess), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sess, []byte(`{"cookies":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	portalLoginDisabled = true
	t.Cleanup(func() { portalLoginDisabled = false })

	err := portalRelogin(nil, "proj", "t1", "sub-id") // nil client: a login attempt would panic
	if err == nil || !strings.Contains(err.Error(), "hac auth login -p proj -s t1") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(sess); !os.IsNotExist(err) {
		t.Errorf("session file still there: %v", err)
	}
}
