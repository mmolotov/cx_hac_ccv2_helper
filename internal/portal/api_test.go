package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// toServer sends every request to srv, keeping path and query (the API URLs are absolute).
type toServer struct{ srv *httptest.Server }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	u, _ := url.Parse(t.srv.URL)
	r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(r)
}

func TestGetDeploymentsAndBuild(t *testing.T) {
	var gotQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/subscriptions/sub1/deployments":
			gotQuery = r.URL.Query()
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"count":2,"value":[{"code":"d2","buildCode":"b2","status":"DEPLOYED","deployedTimestamp":"2025-12-10T08:00:00Z"},{"code":"d1","status":"UNDEPLOYED"}]}`)) //nolint:errcheck
		case "/v2/subscriptions/sub1/builds/b2":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"code":"b2","name":"rel","branch":"main","buildVersion":"2211.30-b2"}`)) //nolint:errcheck
		default:
			w.Header().Set("Content-Type", "text/html") // what the portal sends once the session is gone
			w.Write([]byte("<html>login</html>"))       //nolint:errcheck
		}
	}))
	defer srv.Close()
	c := newTestPortalClient(&http.Client{Transport: toServer{srv}}, nil)

	deps, err := c.GetDeployments("sub1", "p1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 2 || deps[0].BuildCode != "b2" || deps[0].Status != "DEPLOYED" {
		t.Errorf("deployments = %+v", deps)
	}
	if gotQuery.Get("environmentCode") != "p1" || gotQuery.Get("$top") != "10" || gotQuery.Get("$orderby") != "scheduledTimestamp desc" {
		t.Errorf("query = %v", gotQuery)
	}

	b, err := c.GetBuild("sub1", "b2")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "rel" || b.Branch != "main" || b.CommerceVersion() != "2211.30" {
		t.Errorf("build = %+v", b)
	}

	if _, err := c.GetBuild("sub1", "gone"); !errors.Is(err, ErrSessionExpired) {
		t.Errorf("HTML response: err = %v, want ErrSessionExpired", err)
	}
}

func TestBuildInfo(t *testing.T) {
	// Shape of the v2 BuildDetailDTO (Cloud Portal management API).
	raw := `{"code":"20251210.3","name":"release-25.12","branch":"release/25.12",
		"buildVersion":"2211.30-20251210.3","applicationDefinitionVersion":"2211",
		"properties":[{"key":"other","value":"x"},{"key":"project.repository.revision","value":"a1b2c3d4e5"}]}`
	var b BuildInfo
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		t.Fatal(err)
	}
	if got := b.CommerceVersion(); got != "2211.30" {
		t.Errorf("CommerceVersion = %q, want 2211.30", got)
	}
	if got := b.Revision(); got != "a1b2c3d4e5" {
		t.Errorf("Revision = %q, want a1b2c3d4e5", got)
	}
	if got := (BuildInfo{BuildVersion: "2211.30"}).CommerceVersion(); got != "2211.30" {
		t.Errorf("CommerceVersion without suffix = %q", got)
	}
	// Real portal response (2026): the patch is only in the commerce-suite image property.
	if err := json.Unmarshal([]byte(`{"buildVersion":"2211-jdk21.20-2211jdk21-20261113-020246-20261209.2-733f845-develop",
		"properties":[{"key":"product.images.platform.components.commerce-suite.version","value":"2211-jdk21.20"}]}`), &b); err != nil {
		t.Fatal(err)
	}
	if got := b.CommerceVersion(); got != "2211-jdk21.20" {
		t.Errorf("CommerceVersion from property = %q, want 2211-jdk21.20", got)
	}
	if got := (BuildInfo{}).Revision(); got != "" {
		t.Errorf("Revision without properties = %q", got)
	}
}
