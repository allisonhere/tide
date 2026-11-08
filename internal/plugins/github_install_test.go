package plugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestResolveGitHubPlugin(t *testing.T) {
	m := validManifest()
	m.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "run"}
	data, _ := json.Marshal(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/contents/" + ManifestName:
			_ = json.NewEncoder(w).Encode(map[string]any{"encoding": "base64", "content": base64.StdEncoding.EncodeToString(data)})
		case "/repos/owner/repo/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v" + m.Version, "body": "Fixes", "assets": []map[string]string{{"name": "tide-plugin-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip", "browser_download_url": "https://example.com/plugin.zip", "digest": "sha256:" + strings.Repeat("a", 64)}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	p, err := resolveGitHubPlugin(context.Background(), server.URL, "owner", "repo", "https://github.com/owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != m.ID || len(p.Releases) != 1 || p.Releases[0].Artifacts[0].SHA256 != strings.Repeat("a", 64) {
		t.Fatalf("resolved: %+v", p)
	}
	for _, invalid := range []string{"http://github.com/owner/repo", "https://github.com/owner/repo/tree/main", "https://evil.com/owner/repo", "https://github.com/owner/%2e%2e"} {
		if _, err := ResolveGitHubPlugin(context.Background(), invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}
