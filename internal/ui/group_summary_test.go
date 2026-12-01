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
	if m.groupKey().available() || strings.Contains(m.renderArticlesPane(), "Group summary") {
		t.Fatal("summary available without AI")
	}
	m.summarizer = provider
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
	next, load = m.Update(runGeneration(t, generate))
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
	next, load = m.Update(runGeneration(t, generate))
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

func TestGroupSummaryScopesFromFeedsPane(t *testing.T) {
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
	m.summarizer = provider
	if m.feeds, err = d.ListFeeds(); err != nil {
		t.Fatal(err)
	}
	if m.folders, err = d.ListFolders(); err != nil {
		t.Fatal(err)
	}
	m.rebuildSidebar()
	pressS := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}}
	// run delivers a command's message and returns the follow-up command.
	run := func(cmd tea.Cmd) tea.Cmd {
		t.Helper()
		if cmd == nil {
			t.Fatal("missing command")
		}
		next, follow := m.Update(cmd())
		m = next.(Model)
		return follow
	}
	open := func(kind sidebarRowKind) tea.Cmd {
		t.Helper()
		for i, r := range m.sidebarRows {
			if r.kind == kind {
				m.sidebarCursor = i
			}
		}
		m.focused, m.group.active = paneFeeds, false
		next, cmd := m.Update(pressS)
		m = next.(Model)
		if !m.groupSelected() {
			t.Fatalf("row %v: summary not opened", kind)
		}
		return cmd
	}
	for i, tc := range []struct {
		row   sidebarRowKind
		scope db.SummaryScope
	}{
		{rowKindAllUnread, db.SummaryScope{Kind: db.ScopeAll}},
		{rowKindFolder, db.SummaryScope{Kind: db.ScopeFolder, ID: folder}},
		{rowKindFeed, db.SummaryScope{Kind: db.ScopeFeed, ID: feed}},
	} {
		generate := run(open(tc.row))
		next, reload := m.Update(runGeneration(t, generate))
		m = next.(Model)
		run(reload)
		if m.group.key.scope != tc.scope || m.group.cached == nil || provider.calls != i+1 {
			t.Fatalf("%+v: calls=%d group=%+v", tc.scope, provider.calls, m.group)
		}
		// A current summary is shown without another request.
		if again := run(open(tc.row)); again != nil || provider.calls != i+1 {
			t.Fatalf("%+v: regenerated a current summary", tc.scope)
		}
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}})
	m = next.(Model)
	if m.group.key.coverage != db.CoverageWeek {
		t.Fatalf("coverage did not cycle: %+v", m.group.key)
	}
	stored, err := d.GroupCoverages()
	if err != nil || stored[m.group.key.scope] != db.CoverageWeek {
		t.Fatalf("coverage not saved: %+v %v", stored, err)
	}

	for i, r := range m.sidebarRows {
		if r.kind == rowKindSaved {
			m.sidebarCursor = i
		}
	}
	m.focused, m.group.active = paneFeeds, false
	next, _ = m.Update(pressS)
	if next.(Model).groupSelected() {
		t.Fatal("Saved has a summary")
	}
}

func TestGroupSummaryConfirmsLargeRuns(t *testing.T) {
	m := Model{summarizer: &readerGroupProvider{}}
	m.group = groupReader{active: true, count: groupConfirmThreshold + 1, calls: 31}
	next, cmd := m.generateGroup()
	m = next.(Model)
	if cmd != nil || !m.group.confirming {
		t.Fatal("large run started without confirmation")
	}
	m.styles = BuildStyles(CatppuccinMocha, "comfortable", "square")
	if !strings.Contains(m.groupContent(100), "about 31 AI calls") {
		t.Fatal(m.groupContent(100))
	}
	if _, cmd = m.generateGroup(); cmd == nil {
		t.Fatal("second press did not generate")
	}
}

// runGeneration runs the work in a generate command, which is batched with the
// spinner tick.
func runGeneration(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd != nil {
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				if msg, ok := c().(groupGeneratedMsg); ok {
					return msg
				}
			}
		}
	}
	t.Fatal("no generation command")
	return nil
}

func TestGroupSummaryProgressAndCancel(t *testing.T) {
	m, d := newArticleFocusTestModel(t, config.DefaultConfig(), nil)
	defer d.Close()
	feed, err := d.AddFeed("https://example.org/rss", "Example", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.UpsertArticle(db.Article{FeedID: feed, GUID: "1", Title: "Story", PublishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	articles, err := d.ListArticles(feed)
	if err != nil {
		t.Fatal(err)
	}
	provider := &readerGroupProvider{id: articles[0].ID}
	m.summarizer = provider
	if m.feeds, err = d.ListFeeds(); err != nil {
		t.Fatal(err)
	}
	m.rebuildSidebar()
	m.selectSidebarFeed(feed)
	m.focused = paneArticles
	next, load := m.selectGroup()
	m = next.(Model)
	next, _ = m.Update(load())
	m = next.(Model)
	scope := m.group.key.scope
	if err = d.SaveGroupSummary(scope, m.group.key.coverage, db.GroupSummary{Text: "earlier", GeneratedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	next, generate := m.generateGroup()
	m = next.(Model)
	job := m.group.busy[m.group.key]
	if job == nil || !m.spinnerVisible() {
		t.Fatal("no running job")
	}
	job.report(42, 150, false)
	view := m.groupContent(80)
	for _, want := range []string{"Reading articles", "42 of 150 AI calls · 28%", "about ", "Cancel"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	if m.groupStatusPart() != "" {
		t.Fatal("status repeats visible progress")
	}
	m.group.active = false
	if got := m.groupStatusPart(); got != "summarizing 28%" {
		t.Fatalf("status: %q", got)
	}
	m.group.active = true

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if !strings.Contains(m.groupContent(80), "Cancelling") {
		t.Fatal(m.groupContent(80))
	}
	next, _ = m.Update(runGeneration(t, generate))
	m = next.(Model)
	if len(m.group.busy) != 0 || m.group.err != "" || m.statusMsg != "Summary cancelled" {
		t.Fatalf("after cancel: %+v %q", m.group, m.statusMsg)
	}
	cached, err := d.LoadGroupSummary(scope, m.group.key.coverage)
	if err != nil || cached == nil || cached.Text != "earlier" {
		t.Fatalf("cancel replaced the saved summary: %+v %v", cached, err)
	}
}

func TestGroupSummaryEscapeUndoesCoverageChange(t *testing.T) {
	m, d := newArticleFocusTestModel(t, config.DefaultConfig(), nil)
	defer d.Close()
	feed, err := d.AddFeed("https://example.org/rss", "Example", "")
	if err != nil {
		t.Fatal(err)
	}
	m.summarizer = &readerGroupProvider{}
	if m.feeds, err = d.ListFeeds(); err != nil {
		t.Fatal(err)
	}
	m.rebuildSidebar()
	m.selectSidebarFeed(feed)
	m.focused = paneArticles
	scope := db.SummaryScope{Kind: db.ScopeFeed, ID: feed}
	if err = d.SaveGroupSummary(scope, db.CoverageAll, db.GroupSummary{Text: "saved overview", GeneratedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	next, load := m.selectGroup()
	m = next.(Model)
	next, _ = m.Update(load())
	m = next.(Model)
	press := func(key tea.KeyMsg) {
		t.Helper()
		next, cmd := m.Update(key)
		m = next.(Model)
		if cmd != nil {
			if msg, ok := cmd().(groupLoadedMsg); ok {
				next, _ = m.Update(msg)
				m = next.(Model)
			}
		}
	}
	pressC := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'C'}}
	for _, focus := range []pane{paneArticles, paneContent} {
		m.focused = focus
		press(pressC)
		press(pressC)
		if m.group.key.coverage != db.CoverageUnread || !strings.Contains(m.groupContent(80), "Back to All articles") {
			t.Fatalf("after C: %s", m.groupContent(80))
		}
		press(tea.KeyMsg{Type: tea.KeyEsc})
		if m.group.key.coverage != db.CoverageAll || m.focused != focus || !strings.Contains(m.groupContent(80), "saved overview") {
			t.Fatalf("after esc: focus=%d %s", m.focused, m.groupContent(80))
		}
	}
	// With nothing to undo, Esc leaves the content pane as before.
	press(tea.KeyMsg{Type: tea.KeyEsc})
	if m.focused != paneArticles {
		t.Fatalf("focus: %d", m.focused)
	}
	// A full cycle ends where it began, so there is nothing to undo.
	for range 3 {
		press(pressC)
	}
	if m.group.returnCoverage != "" {
		t.Fatalf("return coverage: %q", m.group.returnCoverage)
	}
}
