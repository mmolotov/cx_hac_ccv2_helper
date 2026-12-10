package cmd

import (
	"testing"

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
