package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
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
