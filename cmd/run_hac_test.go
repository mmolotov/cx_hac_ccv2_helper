package cmd

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/spf13/cobra"
)

func TestNewHACClientRequiresOneAspect(t *testing.T) {
	for _, aspects := range [][]string{nil, {"api", "backoffice"}, {allTargets}} {
		if _, err := newHACClient(HACRunOpts{Aspects: aspects}); err == nil {
			t.Errorf("aspects %v: expected error", aspects)
		}
	}
}

func TestAddHACFlagsEnvDefault(t *testing.T) {
	t.Setenv(envEnvironment, "s1")
	var o HACRunOpts
	cmd := &cobra.Command{}
	addHACFlags(cmd, &o, defaultAspect)
	if err := cmd.ParseFlags(nil); err != nil {
		t.Fatal(err)
	}
	if o.Environment != "s1" || len(o.Aspects) != 1 || o.Aspects[0] != defaultAspect || o.HACPath != defaultHACPath {
		t.Errorf("unexpected defaults: %+v", o)
	}
	if err := cmd.ParseFlags([]string{"-e", "p1", "-a", "api", "-a", "storefront"}); err != nil {
		t.Fatal(err)
	}
	if o.Environment != "p1" || len(o.Aspects) != 2 {
		t.Errorf("flags not applied: %+v", o)
	}
}

func TestAspectsForNode(t *testing.T) {
	api := config.Aspect{Code: "hcs_platform_api", Routes: []string{"api-1", "api-2"}}
	bo := config.Aspect{Code: "hcs_platform_backoffice", Routes: []string{"bo-1"}}
	env := config.Environment{Code: "p1", Aspects: map[string]config.Aspect{api.Code: api, bo.Code: bo}}

	tests := []struct {
		name     string
		selected []config.Aspect
		node     string
		want     string // aspect code; "" = error
	}{
		{"known node picks its aspect over -a", []config.Aspect{bo}, "api-2", api.Code},
		{"known node with -a all", []config.Aspect{api, bo}, "bo-1", bo.Code},
		{"unknown node keeps single aspect", []config.Aspect{bo}, "bo-new", bo.Code},
		{"unknown node with several aspects", []config.Aspect{api, bo}, "bo-new", ""},
	}
	for _, tt := range tests {
		got, err := aspectsForNode(env, tt.selected, tt.node)
		if tt.want == "" {
			if err == nil {
				t.Errorf("%s: expected error, got %v", tt.name, got)
			}
			continue
		}
		if err != nil || len(got) != 1 || got[0].Code != tt.want {
			t.Errorf("%s: got %v, %v; want %s", tt.name, got, err, tt.want)
		}
	}
}

func TestPrefixWriter(t *testing.T) {
	var buf bytes.Buffer
	w := &prefixWriter{w: &buf, prefix: []byte("[n1] ")}
	fmt.Fprintln(w, "a\nb") // several lines in one write
	fmt.Fprint(w, "c = ")   // a line split over writes
	fmt.Fprintln(w, "1")
	n, err := fmt.Fprint(w, "tail") // no trailing newline
	if err != nil || n != 4 {
		t.Fatalf("Write = %d, %v; want 4, nil", n, err)
	}
	want := "[n1] a\n[n1] b\n[n1] c = 1\n[n1] tail"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}
