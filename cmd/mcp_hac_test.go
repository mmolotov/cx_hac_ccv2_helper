package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/hac"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pterm/pterm"
)

// fakeHAC serves the HAC of several aspects under /<aspect>/hac.
type fakeHAC struct {
	status   map[string]int      // aspect -> HTTP status of every page (the balancer's answer); -1 = the connection breaks
	badLogin map[string]bool     // aspect -> the credentials are rejected
	pods     map[string][]string // aspect -> running pods; for any other ROUTE the balancer picks the first and says so
	answer   map[string]any      // JSON answer of the consoles

	mu    sync.Mutex
	calls []string // the pod of every request that does something
}

func (h *fakeHAC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	aspect, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	w.Header().Set("Content-Type", "text/html")
	if h.status[aspect] == -1 {
		panic(http.ErrAbortHandler)
	}
	if code := h.status[aspect]; code != 0 {
		w.WriteHeader(code)
		fmt.Fprint(w, "<html>error page</html>")
		return
	}
	pod := ""
	if c, err := r.Cookie("ROUTE"); err == nil { // the first one counts, as in Apache
		pod = strings.TrimPrefix(c.Value, ".")
	}
	if pods := h.pods[aspect]; len(pods) > 0 && !slices.Contains(pods, pod) {
		pod = pods[0]
		http.SetCookie(w, &http.Cookie{Name: "ROUTE", Value: "." + pod, Path: "/"})
	}
	switch path {
	case "hac/login", "hac/":
	case "hac/j_spring_security_check":
		if h.badLogin[aspect] {
			http.Redirect(w, r, "/"+aspect+"/hac/login?error", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/"+aspect+"/hac/", http.StatusFound)
	default:
		h.mu.Lock()
		h.calls = append(h.calls, pod)
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(h.answer)
	}
}

// startFakeHAC configures project fake/t1, environments d1 and p1, with the given pods per aspect.
func startFakeHAC(t *testing.T, h *fakeHAC, routes map[string][]string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	t.Setenv("HAC_HELPER_CONFIG_DIR", t.TempDir())
	t.Setenv(envVaultPasswordCmd, "printf pw")
	aspects := map[string]config.Aspect{}
	for a, pods := range routes {
		code := config.AspectAliases[a][0]
		aspects[code] = config.Aspect{Code: code, URL: srv.URL + "/" + a, Routes: pods}
	}
	if err := config.SaveProject("fake", config.ProjectConfig{Type: "ccv2", Subscriptions: map[string]config.Subscription{
		"t1": {LastUpdated: time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local), Environments: map[string]config.Environment{
			"d1": {Code: "d1", Aspects: aspects}, "p1": {Code: "p1", Aspects: aspects}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveCredentials(&config.CredentialsStore{Projects: map[string]config.ProjectCreds{
		"fake": {Subscriptions: map[string]config.SubCreds{"t1": {DefaultHACLogin: "admin", DefaultHACPassword: "nimda"}}},
	}}, "pw"); err != nil {
		t.Fatal(err)
	}
	project, subscription := flagProject, flagSubscription
	flagProject, flagSubscription = "fake", "t1"
	pterm.DisableOutput() // as hac mcp does: nothing the agent needs may go through pterm
	t.Cleanup(func() { flagProject, flagSubscription = project, subscription; pterm.EnableOutput() })
}

func accept(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
	return &mcp.ElicitResult{Action: "accept"}, nil
}

// The agent sees why a call failed, node by node, and an aspect without HAC or closed to us does not fail a read.
func TestMCPFailureReasons(t *testing.T) {
	started := map[string]any{"executionResult": "1760000000000 2211.28-develop"}
	props := func(json string) *fakeHAC { return &fakeHAC{answer: map[string]any{"executionResult": json}} }
	cases := []struct {
		name    string
		hac     *fakeHAC
		tool    string
		args    map[string]any
		isError bool
		want    []string
	}{
		{"VPN off", &fakeHAC{status: map[string]int{"backoffice": 403}}, "flexsearch", map[string]any{"query": "q"}, true,
			[]string{"HTTP 403", "VPN"}},
		{"VPN on, storefront closed by its IP filter", &fakeHAC{status: map[string]int{"storefront": 403}, answer: started}, "uptime", nil, false,
			[]string{"[backoffice-1] started=2025", "  build=2211.28-develop\n", "warning: hcs_platform_storefront/storefront-1: ", "HTTP 403, closed by the IP filter", ", skipped\n"}},
		{"a write misses the closed storefront", &fakeHAC{status: map[string]int{"storefront": 403}}, "prop_set",
			map[string]any{"properties": map[string]any{"a": "1"}}, true,
			[]string{"[backoffice-1] a = 1\n", "error: hcs_platform_storefront/storefront-1: ", "HTTP 403, closed by the IP filter"}},
		{"no connection to api", &fakeHAC{status: map[string]int{"api": -1}, answer: started}, "uptime", nil, false,
			[]string{"[backoffice-1] started=2025", "[storefront-1] started=2025", "warning: hcs_platform_api/api-1: no connection: ", "EOF, skipped\n"}},
		{"a write without a connection to api", &fakeHAC{status: map[string]int{"api": -1}}, "prop_set",
			map[string]any{"properties": map[string]any{"a": "1"}}, true,
			[]string{"[backoffice-1] a = 1\n", "error: hcs_platform_api/api-1: no connection: "}},
		{"empty property", props(`[[["a.b",""]]]`), "prop_get", map[string]any{"keys": []string{"a.b"}}, false,
			[]string{"[backoffice-1] a.b = \n"}},
		{"no such property", props(`[[],[["a.c","1"]]]`), "prop_get", map[string]any{"keys": []string{"a.b", "a.c"}}, false,
			[]string{"[backoffice-1] a.b = (not set)\n[backoffice-1] a.c = 1\n"}},
		{"mask over a secret", props(`[[["a.b","1"],["a.password","hush"]]]`), "prop_get", map[string]any{"keys": []string{"a.*"}}, false,
			[]string{"[backoffice-1] a.b = 1\n[backoffice-1] a.password = (hidden)\n[storefront-1]"}},
		{"mask over too much", props("[[" + strings.Repeat(`["a.b","1"],`, maxProps) + `["a.last","1"]]]`), "prop_get", map[string]any{"keys": []string{"a.*"}}, false,
			[]string{"[backoffice-1] a.b = 1\n[backoffice-1] (more than 200 properties match a.*: narrow the mask)\n"}},
		{"cron job", &fakeHAC{answer: map[string]any{"headers": []string{"cron_job", "active"}, "resultList": [][]any{{"cj1", "1"}}}},
			"cronjobs", map[string]any{"cronjob": "cj1"}, false, []string{"[\n  {\n    \"cron_job\": \"cj1\",\n    \"active\": \"1\"\n  }\n]\n"}},
		{"cron jobs without a filter", &fakeHAC{}, "cronjobs", nil, true, []string{"error: one of cronjob, job or bean is required"}},
		{"bad query", &fakeHAC{answer: map[string]any{"exception": map[string]any{"message": "unknown type Foo"}, "exceptionStackTrace": "frames"}},
			"flexsearch", map[string]any{"query": "q"}, true, []string{"error: query error: unknown type Foo\n"}},
		{"api without HAC", &fakeHAC{status: map[string]int{"api": 404}, answer: started}, "uptime", nil, false,
			[]string{"[backoffice-1] started=2025", "[storefront-1] started=2025", "warning: hcs_platform_api/api-1: no HAC"}},
		{"one node down, one login rejected", &fakeHAC{status: map[string]int{"api": 503}, badLogin: map[string]bool{"storefront": true}, answer: started},
			"uptime", nil, true, []string{"[backoffice-1] started=2025", "hcs_platform_api/api-1: ", "HTTP 503", "hcs_platform_storefront/storefront-1: HAC authentication failed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			startFakeHAC(t, tc.hac, map[string][]string{"api": {"api-1"}, "backoffice": {"backoffice-1"}, "storefront": {"storefront-1"}})
			text, isErr := callText(t, mcpSession(t, "", accept), tc.tool, tc.args)
			if isErr != tc.isError || strings.Contains(text, "<html>") {
				t.Errorf("isError = %v, want %v without HTML: %q", isErr, tc.isError, text)
			}
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("%q is missing in %q", w, text)
				}
			}
		})
	}
}

// A deployment renames the pods. The output names the pods that really answered, none of them is written twice,
// and the agent learns that others may have been missed.
func TestMCPOutdatedPods(t *testing.T) {
	h := &fakeHAC{pods: map[string][]string{"backoffice": {"backoffice-new"}, "storefront": {"storefront-1"}}}
	startFakeHAC(t, h, map[string][]string{"backoffice": {"backoffice-old1", "backoffice-old2"}, "storefront": {"storefront-1"}})
	set := func(aspect string) string {
		t.Helper()
		h.calls = nil
		text, isErr := callText(t, mcpSession(t, "", accept), "prop_set", map[string]any{"aspect": aspect, "properties": map[string]any{"a": "1"}})
		if isErr {
			t.Errorf("%s: %s", aspect, text)
		}
		return text
	}

	text := set("all")
	if !strings.HasPrefix(text, "[backoffice-new] a = 1\n[storefront-1] a = 1\nwarning: the node list in the config is outdated (last refresh: 2026-12-10 12:00)") {
		t.Errorf("outdated config: %q", text)
	}
	if got := strings.Join(h.calls, ","); got != "backoffice-new,storefront-1" {
		t.Errorf("written to %s", got)
	}
	if text := set("storefront"); text != "a = 1\n" {
		t.Errorf("up-to-date config: %q", text)
	}
	h.pods["storefront"] = []string{"storefront-new"} // one new pod for one old: only its name gives it away
	if text := set("storefront"); !strings.HasPrefix(text, "a = 1\nwarning: the node list in the config is outdated") {
		t.Errorf("one renamed pod: %q", text)
	}

	// a pod asked for by name must not be replaced
	h.calls = nil
	_, err := runOnHACTo(io.Discard, HACRunOpts{Environment: "d1", HACPath: defaultHACPath, Node: "backoffice-old1"},
		func(c *hac.Client, _ hac.Target, _ io.Writer) error { return c.ClearRegionCache() })
	if err == nil || !strings.Contains(err.Error(), "no running node backoffice-old1, the balancer picked backoffice-new") || h.calls != nil {
		t.Errorf("--node on a pod that is gone: %v, calls %q", err, h.calls)
	}
}

func TestMCPInstructions(t *testing.T) {
	startFakeHAC(t, &fakeHAC{}, map[string][]string{"backoffice": nil, "api": nil})
	got := mcpSession(t, "", nil).InitializeResult().Instructions
	for _, want := range []string{"project fake, subscription t1", "Environment d1, aspects: hcs_platform_api, hcs_platform_backoffice.\nEnvironment p1,", "VPN"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in %q", want, got)
		}
	}
	flagProject = "no-such-project" // the server starts anyway, the calls say what is wrong
	if got := mcpInstructions(); strings.Contains(got, "Environment") {
		t.Errorf("instructions without a config: %q", got)
	}
}
