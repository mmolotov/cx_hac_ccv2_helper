package hac

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoginStatus(t *testing.T) {
	for code, want := range map[int]string{403: "closed by the IP filter", 404: "no HAC at", 503: "no pod is ready", 500: "HTTP 500"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			fmt.Fprint(w, "<html>error page</html>")
		}))
		err := newTestClient(srv.URL).Login("admin", "nimda")
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "<html>") {
			t.Errorf("HTTP %d: got %v, want %q without HTML", code, err, want)
		}
		if errors.Is(err, ErrNoHAC) != (code == 404) {
			t.Errorf("HTTP %d: ErrNoHAC = %v", code, errors.Is(err, ErrNoHAC))
		}
	}
}

// Every endpoint has to notice that HAC did not do the request, above all the writes: they return no data.
func TestPostFailures(t *testing.T) {
	calls := map[string]func(*Client) error{
		"flexsearch":  func(c *Client) error { _, err := c.ExecuteFlexSearch(QueryRequest{}); return err },
		"groovy":      func(c *Client) error { _, err := c.ExecuteScript(ScriptRequest{}); return err },
		"configstore": func(c *Client) error { return c.SetConfigProperty("k", "v") },
		"loglevel":    func(c *Client) error { return c.ChangeLogLevel("l", "INFO") },
		"cache":       func(c *Client) error { return c.ClearRegionCache() },
	}
	html := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html;charset=UTF-8")
			w.WriteHeader(code)
			fmt.Fprint(w, "<html>page</html>")
		}
	}
	answers := []struct {
		name, want string
		handler    http.HandlerFunc
	}{
		{"no session: redirect to the login page, HTTP 200", "got the login page", func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/login") {
				http.Redirect(w, r, "/login;jsessionid=1", http.StatusFound)
			}
		}},
		{"403", "HTTP 403", html(403)},
		{"503", "no pod is ready", html(503)},
		{"plain text error", "HTTP 500 Internal Server Error: boom", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}},
	}
	for _, a := range answers {
		srv := httptest.NewServer(a.handler)
		for name, call := range calls {
			err := call(newTestClient(srv.URL))
			if err == nil || !strings.Contains(err.Error(), a.want) || strings.Contains(err.Error(), "<html>") {
				t.Errorf("%s, %s: got %v, want %q without HTML", name, a.name, err, a.want)
			}
		}
		srv.Close()
	}
}

func TestExecuteAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	api, bo, sf := Target{Tag: "api", URL: srv.URL + "/api"}, Target{Tag: "bo", URL: srv.URL + "/bo"}, Target{Tag: "sf", URL: srv.URL + "/sf"}
	run := func(targets ...Target) (string, string) {
		warnings, err := ExecuteAll(targets, false, false, func(_ *Client, t Target) error {
			if t.Tag == "sf" {
				return errors.New("boom")
			}
			return nil
		})
		return strings.Join(warnings, "|"), fmt.Sprint(err)
	}

	if w, err := run(api, bo); !strings.HasPrefix(w, "api: no HAC at") || err != "<nil>" {
		t.Errorf("one aspect without HAC: warnings %q, err %s", w, err)
	}
	if w, err := run(api, bo, sf); !strings.HasPrefix(w, "api: no HAC at") || err != "sf: boom" {
		t.Errorf("no HAC and a failure: warnings %q, err %s", w, err)
	}
	if w, err := run(api, sf); w != "" || !strings.HasPrefix(err, "sf: boom\napi: no HAC at") {
		t.Errorf("nothing worked: warnings %q, err %s", w, err)
	}
}

// The logins do not wait for each other; the calls keep the order of the targets.
func TestExecuteAllLogsInAtOnce(t *testing.T) {
	var logins atomic.Int32
	all := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/login") {
			return
		}
		if logins.Add(1) == 3 {
			close(all)
		}
		select {
		case <-all:
		case <-time.After(5 * time.Second):
			t.Error("a login waits for the others")
		}
	}))
	defer srv.Close()
	var order []string
	_, err := ExecuteAll([]Target{{Tag: "a", URL: srv.URL}, {Tag: "b", URL: srv.URL}, {Tag: "c", URL: srv.URL}}, false, true,
		func(_ *Client, t Target) error {
			order = append(order, t.Tag)
			return nil
		})
	if err != nil || strings.Join(order, "") != "abc" {
		t.Errorf("order %v, err %v", order, err)
	}
}
