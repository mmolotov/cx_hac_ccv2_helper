package cmd

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/mmolotov/cx_hac_ccv2_helper/internal/portal"
)

func TestCurrentDeployment(t *testing.T) {
	d := func(code, status string) portal.DeploymentInfo {
		return portal.DeploymentInfo{Code: code, Status: status}
	}
	tests := []struct {
		name           string
		deps           []portal.DeploymentInfo
		current, newer string // codes; "" = nil
	}{
		{"deployed is newest", []portal.DeploymentInfo{d("3", "DEPLOYED"), d("2", "UNDEPLOYED")}, "3", ""},
		{"newer one running", []portal.DeploymentInfo{d("4", "DEPLOYING"), d("3", "DEPLOYED")}, "3", "4"},
		{"newer one failed", []portal.DeploymentInfo{d("4", "FAIL"), d("3", "DEPLOYED")}, "3", "4"},
		{"nothing deployed", []portal.DeploymentInfo{d("1", "FAIL")}, "", "1"},
		{"no deployments", nil, "", ""},
	}
	code := func(p *portal.DeploymentInfo) string {
		if p == nil {
			return ""
		}
		return p.Code
	}
	for _, tt := range tests {
		cur, newer := currentDeployment(tt.deps)
		if code(cur) != tt.current || code(newer) != tt.newer {
			t.Errorf("%s: got current=%q newer=%q, want %q %q", tt.name, code(cur), code(newer), tt.current, tt.newer)
		}
	}
}

func TestAvailableEnvs(t *testing.T) {
	sub := config.Subscription{Environments: map[string]config.Environment{"d1": {}, "s1": {}}}
	got, missing := availableEnvs(sub, "t1", []string{"d1", "p1", "s1"})
	if strings.Join(got, ",") != "d1,s1" || len(missing) != 1 || !strings.Contains(missing[0], `"p1" is not available`) {
		t.Errorf("got %q, missing %q", got, missing)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// What is wrong with the deployments is returned, not printed: hac mcp shows no pterm output.
func TestDeployedRowWarnings(t *testing.T) {
	const failed, deployed = `{"code":"3","buildCode":"c","status":"FAIL"}`, `{"code":"2","buildCode":"b","status":"DEPLOYED"}`
	cases := []struct {
		deployments, warnings string
		row                   bool
	}{
		{deployed, "", true},
		{failed + "," + deployed, "d1: newer deployment 3 of build c is FAIL", true},
		{failed, "d1: newer deployment 3 of build c is FAIL|d1: no DEPLOYED build among the last 1 deployments", false},
	}
	for _, tc := range cases {
		client, err := portal.NewPortalClient()
		if err != nil {
			t.Fatal(err)
		}
		client.HTTPClient().Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"value":[` + tc.deployments + `]}`)), Request: r}, nil
		})
		row, warnings, err := deployedRow(client, "sub", "d1", map[string]*portal.BuildInfo{"b": {Code: "b"}})
		if err != nil || (row != nil) != tc.row || strings.Join(warnings, "|") != tc.warnings {
			t.Errorf("%s: row %v, warnings %q, err %v", tc.deployments, row, warnings, err)
		}
	}
}
