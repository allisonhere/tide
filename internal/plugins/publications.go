package plugins

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

func (h Host) handlePublication(ctx context.Context, method string, raw json.RawMessage) (any, *RPCError) {
	var p struct {
		Key         string    `json:"key"`
		SourceKey   string    `json:"source_key"`
		Title       string    `json:"title"`
		Description string    `json:"description"`
		Content     string    `json:"content"`
		PublishedAt time.Time `json:"published_at"`
		Limit       int       `json:"limit"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil, &RPCError{Code: -32602, Message: "invalid publication"}
	}
	p.Content = strings.ReplaceAll(strings.ReplaceAll(p.Content, "\r\n", "\n"), "\t", "    ")
	if !safeUIString(p.Content) || !safeUIString(p.Key) || strings.ContainsAny(p.Key, "\r\n") || !safeUIString(p.Title) || strings.ContainsAny(p.Title, "\r\n") || !safeUIString(p.Description) {
		return nil, &RPCError{Code: -32602, Message: "invalid publication"}
	}
	switch method {
	case "host/publications.list":
		if p.Limit <= 0 || p.Limit > 50 {
			p.Limit = 50
		}
		rows, err := h.DB.Query(`SELECT a.id,a.guid,a.title,a.published_at FROM articles a JOIN feeds f ON f.id=a.feed_id WHERE f.kind='plugin' AND f.plugin_id=? AND f.source_key=? ORDER BY a.published_at DESC,a.id DESC LIMIT ?`, h.PluginID, p.SourceKey, p.Limit)
		if err != nil {
			return nil, hostError(err)
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, at int64
			var key, title string
			if err := rows.Scan(&id, &key, &title, &at); err != nil {
				return nil, hostError(err)
			}
			items = append(items, map[string]any{"article_id": id, "key": key, "title": title, "published_at": time.Unix(at, 0)})
		}
		return map[string]any{"items": items}, hostError(rows.Err())

	case "host/publications.source", "host/publications.ensure":
		v, err := h.DB.EnsurePluginSource(h.PluginID, p.Key, p.Title, p.Description)
		if err == nil && h.PublicationsChanged != nil {
			_ = h.PublicationsChanged(ctx)
		}
		return v, hostError(err)
	case "host/publications.publish":
		v, err := h.DB.PublishEdition(h.PluginID, p.SourceKey, p.Key, p.Title, p.Content, p.PublishedAt)
		if err == nil && h.PublicationsChanged != nil {
			_ = h.PublicationsChanged(ctx)
		}
		return map[string]any{"article_id": v.ID, "ID": v.ID, "FeedID": v.FeedID, "Read": v.Read, "Starred": v.Starred, "Title": v.Title, "Content": v.Content, "PublishedAt": v.PublishedAt}, hostError(err)
	case "host/publications.get":
		v, err := h.DB.GetPublication(h.PluginID, p.SourceKey, p.Key)
		return v, hostError(err)
	}
	return nil, &RPCError{Code: -32601, Message: "unknown publication method"}
}
