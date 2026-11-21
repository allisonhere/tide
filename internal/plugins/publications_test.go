package plugins

import (
	"encoding/json"
	"github.com/allisonhere/tide/internal/db"
	"path/filepath"
	"testing"
	"time"
)

func TestPublicationHostPermissionAndOwnership(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, id := range []string{"dev.example.one", "dev.example.two"} {
		database.SavePlugin(db.PluginInstallation{ID: id, Version: "1.0.0", Path: filepath.Join(t.TempDir(), "plugin"), Enabled: true})
	}
	h := Host{DB: database, PluginID: "dev.example.one"}
	source := json.RawMessage(`{"key":"morning","title":"Morning briefing"}`)
	if _, err := h.Handler(t.Context(), "host/publications.source", source); err == nil || err.Code != -32001 {
		t.Fatal("publication did not require grant")
	}
	database.GrantPluginPermission(h.PluginID, "publications.write")
	if _, err := h.Handler(t.Context(), "host/publications.source", source); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"source_key": "morning", "key": "2026-11-09/base", "title": "Morning", "content": "# Hello\n\nStory", "published_at": time.Now()})
	result, rpcErr := h.Handler(t.Context(), "host/publications.publish", raw)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if result.(map[string]any)["article_id"].(int64) <= 0 {
		t.Fatal("missing article identifier")
	}
	list, rpcErr := h.Handler(t.Context(), "host/publications.list", json.RawMessage(`{"source_key":"morning","limit":1}`))
	if rpcErr != nil || len(list.(map[string]any)["items"].([]map[string]any)) != 1 {
		t.Fatal("published history missing")
	}
	database.GrantPluginPermission("dev.example.two", "publications.write")
	h.PluginID = "dev.example.two"
	if _, err := h.Handler(t.Context(), "host/publications.publish", raw); err == nil {
		t.Fatal("cross-plugin publish succeeded")
	}
	if _, err := h.Handler(t.Context(), "host/publications.get", json.RawMessage(`{"source_key":"morning","key":"2026-11-09/base"}`)); err == nil || err.Code != -32004 {
		t.Fatal("cross-plugin read succeeded")
	}
}
