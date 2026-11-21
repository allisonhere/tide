package pluginapi

import (
	"context"
	"time"
)

type PublicationSource struct {
	ID                               int64
	Title, Kind, PluginID, SourceKey string
	Active                           bool
}
type Edition struct {
	ID, FeedID     int64
	Title, Content string
	PublishedAt    time.Time
	Read, Starred  bool
}

func (p *Peer) EnsurePublicationSource(ctx context.Context, key, title, description string) (PublicationSource, error) {
	var out PublicationSource
	err := p.Call(ctx, "host/publications.source", map[string]string{"key": key, "title": title, "description": description}, &out)
	return out, err
}
func (p *Peer) PublishEdition(ctx context.Context, source, key, title, content string, published time.Time) (Edition, error) {
	var out Edition
	err := p.Call(ctx, "host/publications.publish", map[string]any{"source_key": source, "key": key, "title": title, "content": content, "published_at": published}, &out)
	return out, err
}
func (p *Peer) GetEdition(ctx context.Context, source, key string) (Edition, error) {
	var out Edition
	err := p.Call(ctx, "host/publications.get", map[string]string{"source_key": source, "key": key}, &out)
	return out, err
}

// EditionInfo is an immutable edition's identity in a plugin-owned source.
type EditionInfo struct {
	ArticleID   int64     `json:"article_id"`
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	PublishedAt time.Time `json:"published_at"`
}

func (p *Peer) ListEditions(ctx context.Context, source string, limit int) ([]EditionInfo, error) {
	var out struct {
		Items []EditionInfo `json:"items"`
	}
	err := p.Call(ctx, "host/publications.list", map[string]any{"source_key": source, "limit": limit}, &out)
	return out.Items, err
}
