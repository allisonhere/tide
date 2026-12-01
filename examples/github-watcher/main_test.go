package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/allisonhere/tide/sdk/go/pluginapi"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestParseRepo(t *testing.T) {
	for _, input := range []string{"owner/repo", "https://github.com/owner/repo", "https://github.com/owner/repo.git"} {
		got, err := parseRepo(input)
		if err != nil || got != "owner/repo" {
			t.Fatalf("%q -> %q %v", input, got, err)
		}
	}
	for _, input := range []string{"https://evil.example/owner/repo", "owner/repo/extra", "owner/<bad>"} {
		if _, err := parseRepo(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
func TestFetchRepoUsesPublicAPIAndSeparatesIssues(t *testing.T) {
	w := newWatcher()
	calls := 0
	w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		var body string
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases"):
			body = `[{"tag_name":"v1","name":"Release","html_url":"https://github.com/o/r/releases/tag/v1","published_at":"2026-01-01T00:00:00Z"}]`
		case strings.HasSuffix(r.URL.Path, "/issues"):
			body = `[{"title":"Bug","html_url":"https://github.com/o/r/issues/1"},{"title":"PR mixed in","pull_request":{"url":"x"}}]`
		case strings.HasSuffix(r.URL.Path, "/pulls"):
			body = `[{"title":"Fix","html_url":"https://github.com/o/r/pull/2"}]`
		case strings.HasSuffix(r.URL.Path, "/events"):
			body = `[{"type":"PushEvent","actor":{"login":"alice"}}]`
		default:
			body = `{"full_name":"o/r","stargazers_count":42}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"X-Ratelimit-Remaining": []string{"59"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	info, items, err := w.fetchRepo("o/r")
	if err != nil {
		t.Fatal(err)
	}
	if info.Stars != 42 || len(items) != 4 || calls != 5 {
		t.Fatalf("info=%+v items=%+v calls=%d", info, items, calls)
	}
	if items[1].Kind != "issue" || items[1].Title != "Bug" {
		t.Fatalf("issues not filtered: %+v", items)
	}
}
func TestWatcherCanvasWithinBounds(t *testing.T) {
	w := newWatcher()
	w.items = []item{{Kind: "release", Title: strings.Repeat("long", 80), Repo: "o/r"}}
	for _, size := range []int{8, 24, 80} {
		c := w.render(size, 12)
		if c.Width != size {
			t.Fatalf("width %d", c.Width)
		}
		for _, run := range c.Runs {
			if run.Y >= c.Height || len(run.Text) > size*4 {
				t.Fatalf("run outside bounds: %+v", run)
			}
		}
	}
}

func TestWatcherAuthenticationAndSafeFailures(t *testing.T) {
	for _, status := range []int{200, 401, 403, 500} {
		w := newWatcher()
		w.token = "test-private-token"
		w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer test-private-token" {
				t.Fatal("missing or misrouted credential")
			}
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"full_name":"private/repo"}`))}, nil
		})}
		var out repoInfo
		err := w.get("/repos/private/repo", &out)
		if status == 200 && (err != nil || out.FullName != "private/repo") {
			t.Fatal("private API request failed")
		}
		if status != 200 && (err == nil || strings.Contains(err.Error(), w.token)) {
			t.Fatal("unsafe API failure")
		}
	}
	w := newWatcher()
	w.token = "test-private-token"
	w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, fmt.Errorf("transport leaked %s", w.token) })}
	if err := w.get("/repos/o/r", &repoInfo{}); err == nil || strings.Contains(err.Error(), w.token) {
		t.Fatal("transport error leaked credential")
	}
}
func TestWatcherDoesNotFollowRedirectWithToken(t *testing.T) {
	w := newWatcher()
	w.token = "private-token"
	calls := 0
	w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.github.com/steal"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	if err := w.get("/repos/o/r", &repoInfo{}); err == nil || calls != 1 {
		t.Fatal("authenticated redirect followed")
	}
}

func TestWatcherLoadsHostSettingsAndStopsOnCredentialFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			toPluginR, toPluginW := io.Pipe()
			toHostR, toHostW := io.Pipe()
			defer toPluginR.Close()
			defer toPluginW.Close()
			defer toHostR.Close()
			defer toHostW.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			host := pluginapi.NewPeer(toHostR, toPluginW, func(_ context.Context, method string, _ json.RawMessage) (any, *pluginapi.RPCError) {
				if method == "host/settings.get" {
					return map[string]any{"value": "5", "found": true}, nil
				}
				if method == "host/secrets.get" {
					if fail {
						return nil, &pluginapi.RPCError{Code: -32603, Message: "private-token"}
					}
					return map[string]any{"value": "private-token", "found": true}, nil
				}
				return nil, &pluginapi.RPCError{Code: -32601}
			})
			w := newWatcher()
			w.peer = pluginapi.NewPeer(toPluginR, toHostW, nil)
			w.repos = []string{"private/repo"}
			calls := 0
			w.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "Bearer private-token" {
					t.Error("host token not applied")
				}
				body := "[]"
				if r.URL.Path == "/repos/private/repo" {
					body = `{"full_name":"private/repo"}`
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			go host.Serve(ctx)
			go w.peer.Serve(ctx)
			w.refresh()
			if fail {
				if calls != 0 || strings.Contains(w.status, "private-token") {
					t.Fatal("credential failure leaked token or fell back to anonymous")
				}
			} else if calls != 5 || w.pollMinutes != 5 {
				t.Fatal("host settings not applied")
			}
			data, _ := json.Marshal(w.render(80, 24))
			if strings.Contains(string(data), "private-token") {
				t.Fatal("token in watcher view")
			}
		})
	}
}

func TestRefreshIfDueWaitsForInterval(t *testing.T) {
	w := newWatcher()
	recent := time.Now().Add(-2 * time.Minute)
	w.lastRefresh = recent
	w.refreshIfDue()
	if !w.lastRefresh.Equal(recent) {
		t.Fatal("refreshed before the interval passed")
	}
	w.lastRefresh = time.Now().Add(-31 * time.Minute)
	w.refreshIfDue()
	if time.Since(w.lastRefresh) > time.Minute {
		t.Fatal("did not refresh when due")
	}
}
