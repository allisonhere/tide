package db

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// EnsurePluginSource creates an owned, non-network reader source. Ownership
// survives uninstall so its archived editions retain their provenance.
func (d *DB) EnsurePluginSource(plugin, key, title, description string) (Feed, error) {
	if plugin == "" || key == "" || len(key) > 128 || title == "" || len(title) > 256 || len(description) > 4096 {
		return Feed{}, errors.New("invalid publication source")
	}
	tx, err := d.Begin()
	if err != nil {
		return Feed{}, err
	}
	defer tx.Rollback()
	var enabled bool
	if err := tx.QueryRow(`SELECT enabled FROM plugin_installations WHERE id=?`, plugin).Scan(&enabled); err != nil {
		return Feed{}, err
	}
	if !enabled {
		return Feed{}, errors.New("plugin is disabled")
	}
	sourceURL := "tide-plugin://" + plugin + "/" + url.PathEscape(key)
	// Refresh plugin-owned source metadata when an existing briefing is renamed.
	// Restrict the conflict update to the exact identity so a URL collision with
	// an unrelated feed cannot change that feed's metadata.
	_, err = tx.Exec(`INSERT INTO feeds(url,title,description,kind,plugin_id,source_key) VALUES(?,?,?,'plugin',?,?)
		ON CONFLICT DO UPDATE SET title=excluded.title, description=excluded.description
		WHERE feeds.kind='plugin' AND feeds.plugin_id=excluded.plugin_id AND feeds.source_key=excluded.source_key`, sourceURL, title, description, plugin, key)
	if err != nil {
		return Feed{}, err
	}
	var id int64
	if err := tx.QueryRow(`SELECT id FROM feeds WHERE kind='plugin' AND plugin_id=? AND source_key=?`, plugin, key).Scan(&id); err != nil {
		return Feed{}, err
	}
	if err := tx.Commit(); err != nil {
		return Feed{}, err
	}
	return d.GetFeed(id)
}

func (d *DB) GetPublication(plugin, source, key string) (Article, error) {
	return scanArticle(d.QueryRow(`SELECT `+qualifiedArticleColumns()+` FROM articles a JOIN feeds f ON f.id=a.feed_id WHERE f.kind='plugin' AND f.plugin_id=? AND f.source_key=? AND a.guid=?`, plugin, source, key))
}
func qualifiedArticleColumns() string {
	parts := strings.Split(articleColumns, ",")
	for i, p := range parts {
		parts[i] = "a." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ",")
}

// PublishEdition inserts a snapshot once. A retry of an existing key returns
// that original article without changing its content or reading state.
func (d *DB) PublishEdition(plugin, source, key, title, content string, published time.Time) (Article, error) {
	if key == "" || len(key) > 256 || title == "" || len(title) > 512 || len(content) > 512<<10 || published.IsZero() {
		return Article{}, errors.New("invalid edition")
	}
	tx, err := d.Begin()
	if err != nil {
		return Article{}, err
	}
	defer tx.Rollback()
	var feedID int64
	err = tx.QueryRow(`SELECT f.id FROM feeds f JOIN plugin_installations p ON p.id=f.plugin_id WHERE f.kind='plugin' AND f.plugin_id=? AND f.source_key=? AND p.enabled=1`, plugin, source).Scan(&feedID)
	if err != nil {
		return Article{}, fmt.Errorf("owned active publication source required: %w", err)
	}
	_, err = tx.Exec(`INSERT INTO articles(feed_id,guid,title,content,published_at,author) VALUES(?,?,?,?,?,?) ON CONFLICT(feed_id,guid) DO NOTHING`, feedID, key, title, content, published.Unix(), plugin)
	if err != nil {
		return Article{}, err
	}
	if err := tx.Commit(); err != nil {
		return Article{}, err
	}
	return d.GetPublication(plugin, source, key)
}
