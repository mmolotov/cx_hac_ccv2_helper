package hac

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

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

// DialTarget is dial with a progress message.
func DialTarget(t *Target, debug bool) (*Client, error) {
	label := fmt.Sprintf("Logging in to HAC (%s)", t.URL)
	if t.Route != "" {
		label += " [node: " + t.Route + "]"
	}
	spinner, _ := pterm.DefaultSpinner.Start(label + "...")
	client, err := dial(t, debug)
	if err != nil {
		spinner.Fail("HAC login failed")
		return nil, err
	}
	spinner.Success("HAC authenticated")
	return client, nil
}

// dial creates an authenticated HAC Client for a single Target. It puts the pod that answered into t.Tag and
// t.Route: pods get new names on every deployment, and for an unknown name the balancer picks a pod itself and
// tells which one in the ROUTE cookie.
func dial(t *Target, debug bool) (*Client, error) {
	client, err := NewClient(t.URL)
	if err != nil {
		return nil, fmt.Errorf("creating HAC client: %w", err)
	}
	client.Debug = debug
	if t.Route != "" {
		client.SetRoute(t.Route)
	}
	if err := client.Login(t.Login, t.Password); err != nil {
		return nil, err
	}
	if pod := strings.TrimPrefix(client.cookie("ROUTE"), "."); pod != "" && pod != t.Route {
		if t.Exact {
			return nil, fmt.Errorf("no running node %s, the balancer picked %s: nothing was executed (see 'config refresh')", t.Route, pod)
		}
		aspect, _, _ := strings.Cut(t.Tag, "/")
		t.Tag, t.Route = aspect+"/"+pod, pod
	}
	return client, nil
}

// ExecuteAll logs in to all targets at once, because the logins take most of the time, then calls fn on them one by
// one: a script that commits must not run on two nodes at a time. The error names every failed target with its
// reason. A target without HAC is only a warning if another target worked: with every aspect selected that is
// expected. The same goes for one closed by its IP filter or without a connection, but not for a write: the node is
// there and did not get the change.
func ExecuteAll(targets []Target, debug, writes bool, fn func(*Client, Target) error) (warnings []string, err error) {
	dialed, clients, errs := slices.Clone(targets), make([]*Client, len(targets)), make([]error, len(targets))
	spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Logging in to HAC on %d node(s)...", len(targets)))
	var wg sync.WaitGroup
	for i := range dialed {
		wg.Go(func() { clients[i], errs[i] = dial(&dialed[i], debug) })
	}
	wg.Wait()
	spinner.Info("HAC login finished")

	var failed, skipped []error
	for i, t := range dialed {
		err := errs[i]
		if err == nil {
			if len(targets) > 1 {
				pterm.DefaultSection.Printf("Target: %s\n", t.Tag)
			}
			err = fn(clients[i], t)
		}
		if errors.Is(err, ErrNoHAC) || !writes && (errors.Is(err, ErrIPFilter) || errors.Is(err, ErrNoConnection)) {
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
