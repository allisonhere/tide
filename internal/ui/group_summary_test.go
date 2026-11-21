package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	tea "github.com/charmbracelet/bubbletea"
)

type readerGroupProvider struct {
	calls int
	fail  bool
	id    int64
}

func (*readerGroupProvider) ProviderName() string { return "local test" }
func (*readerGroupProvider) Summarize(context.Context, string, string) (string, error) {
	return "", errors.New("unexpected article summary")
}
func (p *readerGroupProvider) Generate(context.Context, string) (string, error) {
	p.calls++
	if p.fail {
		return "", errors.New("offline")
	}
	return fmt.Sprintf(`[{"text":"Theme from across the folder.","source_ids":[%d]}]`, p.id), nil
}

func TestGroupSummaryReader(t *testing.T) {
	m, d := newArticleFocusTestModel(t, config.DefaultConfig(), nil)
	defer d.Close()
	folder, err := d.AddFolder("Work", "")
	if err != nil {
		t.Fatal(err)
	}
	feed, err := d.AddFeed("https://example.org/rss", "Example", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.SetFeedFolder(feed, folder); err != nil {
		t.Fatal(err)
	}
	if err = d.UpsertArticle(db.Article{FeedID: feed, GUID: "1", Title: "First story", PublishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	articles, err := d.ListArticles(feed)
	if err != nil {
		t.Fatal(err)
	}
	provider := &readerGroupProvider{id: articles[0].ID}
	m.feeds, err = d.ListFeeds()
	if err != nil {
		t.Fatal(err)
	}
	m.folders, err = d.ListFolders()
	if err != nil {
		t.Fatal(err)
	}
	m.rebuildSidebar()
	for i, r := range m.sidebarRows {
		if r.kind == rowKindFolder && r.folderID == folder {
			m.sidebarCursor = i
			break
		}
	}
	m.folders[0].SummaryEnabled = true
	if m.groupKey().id != 0 || strings.Contains(m.renderArticlesPane(), "Group summary") {
		t.Fatal("summary available without AI")
	}
	m.folders[0].SummaryEnabled = false
	m.summarizer = provider
	if m.groupKey().id != 0 {
		t.Fatal("summary available without opt-in")
	}
	m.folders[0].SummaryEnabled = true
	if !strings.Contains(m.renderArticlesPane(), "Group summary") {
		t.Fatal("missing pinned row")
	}
	m.filteredArticles = articles
	m.focused = paneFeeds
	next, load := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = next.(Model)
	if load == nil || !m.groupSelected() {
		t.Fatal("pinned summary unavailable on pane entry")
	}
	next, _ = m.Update(load())
	m = next.(Model)
	if provider.calls != 0 || m.group.count != 1 {
		t.Fatalf("opening: calls=%d count=%d", provider.calls, m.group.count)
	}
	next, generate := m.groupKeypress(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m = next.(Model)
	if _, duplicate := m.generateGroup(); duplicate != nil {
		t.Fatal("duplicate generation")
	}
	next, load = m.Update(generate())
	m = next.(Model)
	next, _ = m.Update(load())
	m = next.(Model)
	if provider.calls != 1 || m.group.cached == nil || !strings.Contains(m.renderContentPane(), "Theme from") {
		t.Fatalf("generation: %+v", m.group)
	}
	stored, _ := d.GetArticleByID(provider.id)
	if stored.Read {
		t.Fatal("summary marked source read")
	}
	if err = d.UpdateArticleContent(provider.id, "updated evidence"); err != nil {
		t.Fatal(err)
	}
	load = m.loadGroup()
	next, _ = m.Update(load())
	m = next.(Model)
	if !strings.Contains(m.groupViewport(100, 22).View(), "Out of date") {
		t.Fatal("missing stale state")
	}
	provider.fail = true
	next, generate = m.generateGroup()
	m = next.(Model)
	next, load = m.Update(generate())
	m = next.(Model)
	next, _ = m.Update(load())
	m = next.(Model)
	if m.group.err == "" || m.group.cached == nil {
		t.Fatal("failed refresh lost cache or error")
	}
	// The first story now falls beyond the feed's normal result limit.
	var newer []db.Article
	for i := 0; i < 105; i++ {
		newer = append(newer, db.Article{FeedID: feed, GUID: fmt.Sprintf("later-%d", i), PublishedAt: time.Now().Add(time.Hour)})
	}
	if _, err := d.UpsertArticles(newer); err != nil {
		t.Fatal(err)
	}
	next, load = m.openGroupSource()
	m = next.(Model)
	next, _ = m.Update(load())
	m = next.(Model)
	if m.contentArticleID != provider.id || m.groupSelected() {
		t.Fatal("source did not open")
	}
}
