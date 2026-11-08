package plugins

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"

	"github.com/allisonhere/tide/internal/db"
)

// Host serves permission-controlled plugin-initiated JSON-RPC requests. Tide
// does not pass a database handle, secrets, or unrestricted filesystem APIs to
// the plugin process.
type Host struct {
	DB          *db.DB
	PluginID    string
	OpenArticle func(context.Context, int64) error
	Notify      func(context.Context, string) error
	CopyText    func(context.Context, string) error
}
type HostArticle struct {
	db.Article
	FeedTitle string `json:"FeedTitle"`
}

func (h Host) Handler(ctx context.Context, method string, raw json.RawMessage) (any, *RPCError) {
	if h.DB == nil {
		return nil, &RPCError{Code: -32603, Message: "host storage unavailable"}
	}
	var p struct {
		ID      int64  `json:"id"`
		Key     string `json:"key"`
		Value   []byte `json:"value"`
		Read    bool   `json:"read"`
		Starred bool   `json:"starred"`
		Query   string `json:"query"`
		Limit   int    `json:"limit"`
		Offset  int    `json:"offset"`
		URL     string `json:"url"`
		Path    string `json:"path"`
		Content string `json:"content"`
		Mode    string `json:"mode"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &RPCError{Code: -32602, Message: "invalid parameters"}
		}
	}
	permission := map[string]string{
		"host/articles.get": "articles.metadata.read", "host/articles.search": "articles.metadata.read", "host/articles.list": "articles.metadata.read",
		"host/articles.read": "articles.state.write", "host/articles.star": "articles.state.write",
		"host/articles.open":        "articles.open",
		"host/notifications.create": "notifications.create", "host/clipboard.write": "clipboard.write",
		"host/feeds.list": "feeds.read", "host/storage.get": "storage", "host/storage.put": "storage", "host/storage.delete": "storage",
		"host/browser.open": "browser.open",
		"host/export.roots": "export.write", "host/export.write": "export.write",
	}[method]
	if permission == "" {
		return nil, &RPCError{Code: -32601, Message: "unknown host method"}
	}
	grants, err := h.DB.ListPluginPermissions(h.PluginID)
	if err != nil {
		return nil, hostError(err)
	}
	if !hasGrant(grants, permission) {
		return nil, &RPCError{Code: -32001, Message: "permission denied: " + permission}
	}
	select {
	case <-ctx.Done():
		return nil, hostError(ctx.Err())
	default:
	}
	switch method {
	case "host/articles.get":
		a, err := h.DB.GetArticleByID(p.ID)
		if err != nil {
			return nil, hostError(err)
		}
		if !hasGrant(grants, "articles.content.read") {
			a.Content = ""
			a.Summary = ""
		}
		feed, _ := h.DB.GetFeed(a.FeedID)
		return HostArticle{Article: a, FeedTitle: feed.Title}, nil
	case "host/articles.search":
		if p.Limit <= 0 || p.Limit > 100 {
			p.Limit = 100
		}
		items, err := h.DB.SearchArticles(p.Query, false, p.Limit)
		if err != nil {
			return nil, hostError(err)
		}
		if !hasGrant(grants, "articles.content.read") {
			for i := range items {
				items[i].Content = ""
				items[i].Summary = ""
			}
		}
		return items, nil
	case "host/articles.list":
		items, err := h.DB.ListRecentArticles(p.Limit, p.Offset)
		if err != nil {
			return nil, hostError(err)
		}
		if !hasGrant(grants, "articles.content.read") {
			for i := range items {
				items[i].Content = ""
				items[i].Summary = ""
			}
		}
		return items, nil
	case "host/articles.read":
		return nil, hostError(h.DB.MarkRead(p.ID, p.Read))
	case "host/articles.star":
		return nil, hostError(h.DB.SetStarred(p.ID, p.Starred))
	case "host/articles.open":
		if p.ID <= 0 || h.OpenArticle == nil {
			return nil, &RPCError{Code: -32602, Message: "invalid article ID or UI unavailable"}
		}
		if _, err := h.DB.GetArticleByID(p.ID); err != nil {
			return nil, hostError(err)
		}
		return nil, hostError(h.OpenArticle(ctx, p.ID))
	case "host/notifications.create":
		if h.Notify == nil || p.Content == "" || len(p.Content) > 512 || !safeUIString(p.Content) || strings.Contains(p.Content, "\n") {
			return nil, &RPCError{Code: -32602, Message: "invalid notification"}
		}
		return nil, hostError(h.Notify(ctx, p.Content))
	case "host/clipboard.write":
		if h.CopyText == nil || len(p.Content) > 1<<20 {
			return nil, &RPCError{Code: -32602, Message: "invalid clipboard content"}
		}
		return nil, hostError(h.CopyText(ctx, p.Content))
	case "host/feeds.list":
		items, err := h.DB.ListFeeds()
		return items, hostError(err)
	case "host/storage.get":
		value, err := h.DB.GetPluginValue(h.PluginID, p.Key)
		if errors.Is(err, sql.ErrNoRows) {
			return map[string]any{"found": false}, nil
		}
		if err != nil {
			return nil, hostError(err)
		}
		return map[string]any{"found": true, "value": value}, nil
	case "host/storage.put":
		return nil, hostError(h.DB.PutPluginValue(h.PluginID, p.Key, p.Value))
	case "host/storage.delete":
		return nil, hostError(h.DB.DeletePluginValue(h.PluginID, p.Key))
	case "host/browser.open":
		parsed, err := url.Parse(p.URL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return nil, &RPCError{Code: -32602, Message: "invalid browser URL"}
		}
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", p.URL)
		case "darwin":
			cmd = exec.Command("open", p.URL)
		default:
			cmd = exec.Command("xdg-open", p.URL)
		}
		if err := cmd.Start(); err != nil {
			return nil, hostError(err)
		}
		go cmd.Wait()
		return nil, nil
	case "host/export.roots":
		paths, err := h.DB.ListPluginExportRoots(h.PluginID)
		return paths, hostError(err)
	case "host/export.write":
		result, err := h.WriteExport(p.Path, p.Content, p.Mode)
		return result, hostError(err)
	}
	return nil, &RPCError{Code: -32601, Message: "unknown host method"}
}
func hasGrant(grants []string, p string) bool {
	for _, g := range grants {
		if g == p {
			return true
		}
	}
	return false
}
func hostError(err error) *RPCError {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return &RPCError{Code: -32004, Message: "not found"}
	}
	if errors.Is(err, ErrPermission) {
		return &RPCError{Code: -32001, Message: "permission denied"}
	}
	return &RPCError{Code: -32603, Message: fmt.Sprintf("host operation failed: %v", err)}
}
