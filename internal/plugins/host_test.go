package plugins

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/allisonhere/tide/internal/db"
)

func TestHostPermissionBroker(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	id := "dev.example.demo"
	if err := database.SavePlugin(db.PluginInstallation{ID: id, Version: "1.0.0", Path: filepath.Join(t.TempDir(), "plugin")}); err != nil {
		t.Fatal(err)
	}
	feedID, err := database.AddFeed("https://example.com/feed", "Example", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpsertArticle(db.Article{FeedID: feedID, GUID: "one", Title: "Test", Content: "private body", Summary: "private summary"}); err != nil {
		t.Fatal(err)
	}
	articles, err := database.ListArticles(feedID)
	if err != nil || len(articles) != 1 {
		t.Fatalf("articles: %v %v", articles, err)
	}
	h := Host{DB: database, PluginID: id}
	params, _ := json.Marshal(map[string]any{"id": articles[0].ID})
	if _, rpcErr := h.Handler(t.Context(), "host/articles.get", params); rpcErr == nil || rpcErr.Code != -32001 {
		t.Fatalf("expected denial, got %v", rpcErr)
	}
	if err := database.GrantPluginPermission(id, "articles.metadata.read"); err != nil {
		t.Fatal(err)
	}
	opened := int64(0)
	h.OpenArticle = func(_ context.Context, articleID int64) error { opened = articleID; return nil }
	if _, rpcErr := h.Handler(t.Context(), "host/articles.open", params); rpcErr == nil || rpcErr.Code != -32001 {
		t.Fatalf("open without grant: %v", rpcErr)
	}
	if err := database.GrantPluginPermission(id, "articles.open"); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/articles.open", params); rpcErr != nil || opened != articles[0].ID {
		t.Fatalf("open action: %d %v", opened, rpcErr)
	}
	notified, copied := "", ""
	h.Notify = func(_ context.Context, message string) error { notified = message; return nil }
	h.CopyText = func(_ context.Context, content string) error { copied = content; return nil }
	if _, rpcErr := h.Handler(t.Context(), "host/notifications.create", json.RawMessage(`{"content":"Hello"}`)); rpcErr == nil || rpcErr.Code != -32001 {
		t.Fatalf("notification without grant: %v", rpcErr)
	}
	if err := database.GrantPluginPermission(id, "notifications.create"); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/notifications.create", json.RawMessage(`{"content":"Hello"}`)); rpcErr != nil || notified != "Hello" {
		t.Fatalf("notification: %q %v", notified, rpcErr)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/notifications.create", json.RawMessage(`{"content":"\u001b[31m"}`)); rpcErr == nil || rpcErr.Code != -32602 {
		t.Fatalf("control notification accepted: %v", rpcErr)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/clipboard.write", json.RawMessage(`{"content":"Copy me"}`)); rpcErr == nil || rpcErr.Code != -32001 {
		t.Fatalf("clipboard without grant: %v", rpcErr)
	}
	if err := database.GrantPluginPermission(id, "clipboard.write"); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/clipboard.write", json.RawMessage(`{"content":"Copy me"}`)); rpcErr != nil || copied != "Copy me" {
		t.Fatalf("clipboard: %q %v", copied, rpcErr)
	}
	got, rpcErr := h.Handler(t.Context(), "host/articles.get", params)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	article := got.(HostArticle).Article
	if article.Content != "" || article.Summary != "" {
		t.Fatal("content leaked under metadata grant")
	}
	if err := database.GrantPluginPermission(id, "articles.content.read"); err != nil {
		t.Fatal(err)
	}
	got, rpcErr = h.Handler(t.Context(), "host/articles.get", params)
	if rpcErr != nil || got.(HostArticle).Content != "private body" {
		t.Fatalf("content grant failed: %v %v", got, rpcErr)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/storage.put", json.RawMessage(`{"key":"x","value":"dmFsdWU="}`)); rpcErr == nil || rpcErr.Code != -32001 {
		t.Fatal("storage allowed without grant")
	}
	if err := database.GrantPluginPermission(id, "storage"); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/storage.put", json.RawMessage(`{"key":"x","value":"dmFsdWU="}`)); rpcErr != nil {
		t.Fatal(rpcErr)
	}
	got, rpcErr = h.Handler(t.Context(), "host/storage.get", json.RawMessage(`{"key":"x"}`))
	if rpcErr != nil || string(got.(map[string]any)["value"].([]byte)) != "value" {
		t.Fatalf("storage get: %v %v", got, rpcErr)
	}
}
