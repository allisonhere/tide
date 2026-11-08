package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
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
