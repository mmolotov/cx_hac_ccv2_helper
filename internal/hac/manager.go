package hac

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mmolotov/cx_hac_ccv2_helper/internal/config"
	"github.com/pterm/pterm"
)

// Target represents a single resolved HAC connection point.
type Target struct {
	Tag      string // display name, e.g. "backoffice" or "backoffice/node-abc"
	URL      string // full HAC base URL (including /hac path)
	Login    string
	Password string
	Route    string // empty means no node pinning
	Exact    bool   // Route was asked for by name (--node): no other pod may answer
}

// ResolveTargetsDirect builds a single Target for a direct project.
func ResolveTargetsDirect(projCfg *config.ProjectConfig, hacPwd string) []Target {
	user := projCfg.HACUser
	if user == "" {
		user = "admin"
	}
	return []Target{{
		Tag:      "direct",
		URL:      strings.TrimRight(projCfg.HACURL, "/"),
		Login:    user,
		Password: hacPwd,
	}}
}

// ResolveTargetsCCV2 builds the list of Targets for the given aspects, expanding
// each aspect into per-route targets where configured. node overrides config routes
// when non-empty (targets a specific cluster node). hacPath (e.g. "/hac") is
// appended to each aspect URL.
func ResolveTargetsCCV2(
	aspects []config.Aspect,
	login, password string,
	node, hacPath string,
) []Target {
	var targets []Target
	for _, aspect := range aspects {
		hacURL := strings.TrimRight(aspect.URL, "/") + hacPath

		routes := []string{""}
		if node != "" {
			routes = []string{node}
		} else if len(aspect.Routes) > 0 {
			routes = aspect.Routes
		}

		for _, route := range routes {
			tag := aspect.Code
			if route != "" {
				tag = aspect.Code + "/" + route
			}
			targets = append(targets, Target{
				Tag:      tag,
				URL:      hacURL,
				Login:    login,
				Password: password,
				Route:    route,
				Exact:    node != "",
			})
		}
	}
	return targets
}

// DialTarget creates an authenticated HAC Client for a single Target. It puts the pod that answered into t.Tag and
// t.Route: pods get new names on every deployment, and for an unknown name the balancer picks a pod itself and
// tells which one in the ROUTE cookie.
func DialTarget(t *Target, debug bool) (*Client, error) {
	client, err := NewClient(t.URL)
	if err != nil {
		return nil, fmt.Errorf("creating HAC client: %w", err)
	}
	client.Debug = debug
	if t.Route != "" {
		client.SetRoute(t.Route)
	}

	label := fmt.Sprintf("Logging in to HAC (%s)", t.URL)
	if t.Route != "" {
		label += " [node: " + t.Route + "]"
	}
	spinner, _ := pterm.DefaultSpinner.Start(label + "...")
	if err := client.Login(t.Login, t.Password); err != nil {
		spinner.Fail("HAC login failed")
		return nil, err
	}
	if pod := strings.TrimPrefix(client.cookie("ROUTE"), "."); pod != "" && pod != t.Route {
		if t.Exact {
			spinner.Fail("Another node answered")
			return nil, fmt.Errorf("no running node %s, the balancer picked %s: nothing was executed (see 'config refresh')", t.Route, pod)
		}
		aspect, _, _ := strings.Cut(t.Tag, "/")
		t.Tag, t.Route = aspect+"/"+pod, pod
	}
	spinner.Success("HAC authenticated")
	return client, nil
}

// ExecuteAll dials each target and calls fn. The error names every failed target with its reason. A target
// without HAC or closed by its IP filter is only a warning if another target worked: with every aspect selected
// that is expected. A write still fails on the filter: the node is there and did not get the change.
func ExecuteAll(targets []Target, debug, writes bool, fn func(*Client, Target) error) (warnings []string, err error) {
	var failed, skipped []error
	for _, t := range targets {
		if len(targets) > 1 {
			pterm.DefaultSection.Printf("Target: %s\n", t.Tag)
		}
		client, err := DialTarget(&t, debug)
		if err == nil {
			err = fn(client, t)
		}
		if errors.Is(err, ErrNoHAC) || !writes && errors.Is(err, ErrIPFilter) {
			skipped = append(skipped, fmt.Errorf("%s: %w", t.Tag, err))
		} else if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", t.Tag, err))
		}
	}
	if len(failed)+len(skipped) == len(targets) {
		failed = append(failed, skipped...)
	} else {
		for _, e := range skipped {
			warnings = append(warnings, e.Error()+", skipped")
		}
	}
	return warnings, errors.Join(failed...)
}
