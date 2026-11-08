package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestRegistryFetchAndSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"plugins":[{"id":"dev.example.demo","name":"Demo","author":"Ada","license":"MIT","category":"News","keywords":["github"],"releases":[{"version":"1.0.0","api_range":"1.x","artifacts":[{"platform":"linux/amd64","url":"https://example.com/demo.zip","sha256":"` + strings.Repeat("a", 64) + `"}]}]}]}`))
	}))
	defer server.Close()
	r, err := FetchRegistry(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(SearchCatalog(r, "github")) != 1 || len(SearchCatalog(r, "missing")) != 0 {
		t.Fatal("catalog search failed")
	}
	if _, err := FetchRegistry(context.Background(), "http://example.com/registry.json"); err == nil {
		t.Fatal("insecure registry accepted")
	}
}

func TestAvailableUpdatesPicksNewestCompatible(t *testing.T) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	p := CatalogPlugin{ID: "dev.example.demo", Releases: []CatalogRelease{
		{Version: "1.0.0", APIRange: "1.x", Artifacts: []Artifact{{Platform: platform}}},
		{Version: "1.2.0", APIRange: "1.x", Artifacts: []Artifact{{Platform: platform}}},
		{Version: "2.0.0", APIRange: "2.x", Artifacts: []Artifact{{Platform: platform}}},
	}}
	release, _, ok := p.CompatibleArtifact()
	if !ok || release.Version != "1.2.0" {
		t.Fatalf("compatible: %+v %v", release, ok)
	}
	r := Registry{Version: 1, Plugins: []CatalogPlugin{p}}
	if got := AvailableUpdates(r, map[string]string{p.ID: "1.1.0"}); len(got) != 1 {
		t.Fatalf("updates: %+v", got)
	}
	if got := AvailableUpdates(r, map[string]string{p.ID: "1.2.0"}); len(got) != 0 {
		t.Fatalf("unexpected updates: %+v", got)
	}
}
func TestTideVersionCompatibility(t *testing.T) {
	for _, tc := range []struct {
		current, constraint string
		want                bool
	}{
		{"v0.2.0", ">=0.1.0 <1.0.0", true},
		{"v0.0.38", ">=0.1.0", false},
		{"v1.2.0", "<1.0.0", false},
		{"dev", ">=0.1.0", true},
		{"v1.0.0", "garbage", false},
	} {
		if got := tideCompatible(tc.current, tc.constraint); got != tc.want {
			t.Errorf("%q %q: %v", tc.current, tc.constraint, got)
		}
	}
}
func TestRegistryRejectsTerminalControls(t *testing.T) {
	r := Registry{Version: 1, Plugins: []CatalogPlugin{{ID: "dev.example.demo", Name: "Demo\x1b[31m", Author: "Ada", License: "MIT"}}}
	if err := r.Validate(); err == nil {
		t.Fatal("accepted terminal escape in registry")
	}
}
