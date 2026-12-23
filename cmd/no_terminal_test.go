//go:build unix

package cmd

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
)

// HAC credentials that are not saved are asked for. Without a terminal (hac mcp, the shell of an agent) that fails, and
// the error has to say how to save them. The test runs itself again without a terminal, or it would ask the developer.
func TestMissingHACCreds(t *testing.T) {
	if os.Getenv("HAC_TEST_NO_TERMINAL") == "" {
		c := exec.Command(os.Args[0], "-test.run=^TestMissingHACCreds$")
		c.Env = append(os.Environ(), "HAC_TEST_NO_TERMINAL=1")
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
		return
	}
	startFakeHAC(t, &fakeHAC{}, map[string][]string{"backoffice": {"backoffice-1"}})
	if err := config.SaveProject("plain", config.ProjectConfig{Type: "direct", HACURL: "http://127.0.0.1:1/hac"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, project string
		saved         config.SubCreds
		want          string
	}{
		{"nothing saved", "fake", config.SubCreds{}, "'hac credentials edit fake -s t1 -e d1'"},
		{"only the login saved", "fake", config.SubCreds{DefaultHACLogin: "admin"}, "'hac credentials edit fake -s t1 -e d1'"},
		{"direct project", "plain", config.SubCreds{}, "'hac credentials edit plain'"},
	} {
		if err := config.SaveCredentials(&config.CredentialsStore{Projects: map[string]config.ProjectCreds{
			"fake": {Subscriptions: map[string]config.SubCreds{"t1": tc.saved}}}}, "pw"); err != nil {
			t.Fatal(err)
		}
		flagProject = tc.project
		_, err := resolveHACTargets(HACRunOpts{Environment: "d1", Aspects: []string{"backoffice"}})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %s", tc.name, err, tc.want)
		}
	}
}
