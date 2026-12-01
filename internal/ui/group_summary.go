package ui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/allisonhere/tide/internal/ai"
	"github.com/allisonhere/tide/internal/db"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var groupReferencePattern = regexp.MustCompile(`\[([0-9]+)\]`)

var groupCoverageLabels = map[string]string{db.CoverageAll: "All articles", db.CoverageWeek: "Past seven days", db.CoverageUnread: "Unread only"}

// groupConfirmThreshold is the article count above which generating asks for a
// second key press, since a run that size costs many requests.
const groupConfirmThreshold = 60

type groupKey struct {
	scope    db.SummaryScope
	coverage string
}

func (k groupKey) available() bool { return k.scope.Kind != "" }

type groupReader struct {
	active        bool
	sourceFocused bool
	key           groupKey
	seq           uint64
	loading       bool
	busy          map[groupKey]*groupJob
	count, calls  int
	confirming    bool
	// returnCoverage is the coverage shown before C was pressed, which Esc
	// goes back to. Empty when there is nothing to go back to.
	returnCoverage string
	autoGenerate   bool
	fingerprint    string
	cached         *db.GroupSummary
	titles         map[int64]string
	stated         []string
	learned        []string
	source, offset int
	err            string
}

type groupLoadedMsg struct {
	groupKey
	seq         uint64
	count       int
	calls       int
	fingerprint string
	cached      *db.GroupSummary
	titles      map[int64]string
	stated      []string
	learned     []string
	err         error
}

type groupGeneratedMsg struct {
	groupKey
	cancelled bool
	err       error
}

// summaryScope is what the selected sidebar row can summarize. Saved and
// remote-only rows have none: remote articles are not stored locally.
func (m Model) summaryScope() db.SummaryScope {
	if len(m.sidebarRows) == 0 {
		return db.SummaryScope{}
	}
	switch kind, id := m.currentSidebarSelection(); kind {
	case rowKindAllUnread:
		if len(m.localFeeds(0, false)) > 0 {
			return db.SummaryScope{Kind: db.ScopeAll}
		}
	case rowKindFolder:
		if id >= 0 && len(m.localFeeds(id, true)) > 0 {
			return db.SummaryScope{Kind: db.ScopeFolder, ID: id}
		}
	case rowKindFeed:
		if f := m.selectedFeed(); f != nil && !m.isRemoteFeed(f.ID) {
			return db.SummaryScope{Kind: db.ScopeFeed, ID: f.ID}
		}
	}
	return db.SummaryScope{}
}

func (m Model) groupKey() groupKey {
	if m.summarizer == nil {
		return groupKey{}
	}
	scope := m.summaryScope()
	if scope.Kind == "" {
		return groupKey{}
	}
	return groupKey{scope, summaryCoverage(m.summaryCoverages, scope)}
}

func summaryCoverage(coverages map[db.SummaryScope]string, scope db.SummaryScope) string {
	if coverage := coverages[scope]; coverage != "" {
		return coverage
	}
	return scope.DefaultCoverage()
}

func nextCoverage(coverage string) string {
	switch coverage {
	case db.CoverageAll:
		return db.CoverageWeek
	case db.CoverageWeek:
		return db.CoverageUnread
	}
	return db.CoverageAll
}

// summarizeSelection opens the selected row's summary from the feeds pane and
// generates it once loaded if there is none or it is out of date.
func (m Model) summarizeSelection() (tea.Model, tea.Cmd) {
	if m.summarizer == nil {
		m.setStatus("Configure AI in Settings to enable summaries", false)
		return m, m.clearStatusCmd()
	}
	if !m.groupKey().available() {
		m.setStatus("No summary for this row", false)
		return m, m.clearStatusCmd()
	}
	m.focused = paneArticles
	next, cmd := m.selectGroup()
	selected := next.(Model)
	selected.group.autoGenerate = true
	return selected, cmd
}

func (m Model) cycleGroupCoverage() (tea.Model, tea.Cmd) {
	previous := m.group.returnCoverage
	if previous == "" {
		previous = m.group.key.coverage
	}
	next, cmd := m.setGroupCoverage(nextCoverage(m.group.key.coverage))
	changed := next.(Model)
	if changed.group.err == "" {
		changed.group.returnCoverage = previous
		if changed.summaryCoverages[changed.group.key.scope] == previous {
			changed.group.returnCoverage = ""
		}
	}
	return changed, cmd
}

func (m Model) setGroupCoverage(coverage string) (tea.Model, tea.Cmd) {
	key := m.group.key
	if err := m.db.SetGroupCoverage(key.scope, coverage); err != nil {
		m.group.err = err.Error()
		return m, nil
	}
	if m.summaryCoverages == nil {
		m.summaryCoverages = map[db.SummaryScope]string{}
	}
	// Update notices the key change and reloads.
	m.summaryCoverages[key.scope] = coverage
	return m, nil
}

func (m Model) groupSelected() bool { return m.group.active && m.group.key == m.groupKey() }
func (m Model) articleBodyLines() int {
	lines := m.articlesPaneContentHeight() - m.paneHeaderHeight()
	if m.groupKey().available() {
		lines--
	}
	return lines
}

func (m Model) selectGroup() (tea.Model, tea.Cmd) {
	key := m.groupKey()
	m.group = groupReader{active: true, key: key, busy: m.group.busy, seq: m.group.seq}
	m.listOffset, m.articleCursor = 0, 0
	m.clearViewportArticle()
	m.noteContentArticleForImage(db.Article{})
	cmd := m.loadGroup()
	return m, cmd
}

func (m *Model) loadGroup() tea.Cmd {
	key := m.group.key
	m.group.seq++
	seq := m.group.seq
	m.group.loading = true
	database := m.db
	stated := append([]string(nil), m.cfg.AI.FocusTopics...)
	learning := m.cfg.AI.LearningEnabled
	return func() tea.Msg {
		msg := groupLoadedMsg{groupKey: key, seq: seq}
		learned, err := cachedLearnedTopics(database, learning, stated)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.stated, msg.learned = stated, learned
		topics := groupTopics(stated, learned)
		articles, fp, err := database.GroupSummaryInputs(key.scope, key.coverage, time.Now())
		if err != nil {
			msg.err = err
			return msg
		}
		msg.calls = ai.GroupCalls(articles)
		msg.count, msg.fingerprint = len(articles), groupInputFingerprint(fp, topics)
		msg.cached, msg.err = database.LoadGroupSummary(key.scope, key.coverage)
		msg.titles = map[int64]string{}
		if msg.cached != nil {
			for _, id := range msg.cached.SourceIDs {
				a, err := database.GetArticleByID(id)
				if err == nil {
					msg.titles[id] = a.Title
				}
			}
		}
		return msg
	}
}

func (m Model) finishGroupLoad(msg groupLoadedMsg) (tea.Model, tea.Cmd) {
	if !m.groupSelected() || m.group.key != msg.groupKey || m.group.seq != msg.seq {
		return m, nil
	}
	m.group.loading = false
	if msg.err != nil {
		m.group.err = msg.err.Error()
		return m, nil
	}
	m.group.count, m.group.fingerprint, m.group.cached, m.group.titles = msg.count, msg.fingerprint, msg.cached, msg.titles
	m.group.stated, m.group.learned = msg.stated, msg.learned
	m.group.calls = msg.calls
	if msg.cached != nil {
		m.group.source = clamp(m.group.source, 0, max(0, len(msg.cached.SourceIDs)-1))
	}
	if m.group.autoGenerate {
		m.group.autoGenerate = false
		if msg.cached == nil || msg.cached.Fingerprint != msg.fingerprint {
			return m.generateGroup()
		}
	}
	return m, nil
}

func (m Model) generateGroup() (tea.Model, tea.Cmd) {
	key := m.group.key
	if m.group.busy[key] != nil || m.group.loading || m.group.count == 0 {
		return m, nil
	}
	generator, ok := m.summarizer.(ai.Generator)
	if !ok {
		m.group.err = "This provider cannot generate group summaries."
		return m, nil
	}
	if m.group.count > groupConfirmThreshold && !m.group.confirming {
		m.group.confirming = true
		m.group.offset = 0
		return m, nil
	}
	m.group.confirming = false
	// Generating accepts the coverage on screen.
	m.group.returnCoverage = ""
	timeout := max(15*time.Minute, time.Duration(m.group.calls)*30*time.Second)
	if m.group.busy == nil {
		m.group.busy = make(map[groupKey]*groupJob)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	job := &groupJob{started: time.Now(), cancel: cancel}
	m.group.busy[key] = job
	m.group.offset = 0
	m.group.err = ""
	database := m.db
	stated := append([]string(nil), m.cfg.AI.FocusTopics...)
	learning := m.cfg.AI.LearningEnabled
	return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
		defer cancel()
		msg := groupGeneratedMsg{groupKey: key}
		articles, fp, err := database.GroupSummaryInputs(key.scope, key.coverage, time.Now())
		if err != nil || len(articles) == 0 {
			msg.err = err
			return msg
		}
		var learned []string
		if learning {
			// Inference failing must never block the summary; the previous
			// learned topics (if any) are used instead.
			job.set(groupStageInterests, 0, 0)
			learned, _ = ai.RefreshLearnedInterests(ctx, generator, database, time.Now())
			learned = dropStated(learned, stated)
		}
		topics := groupTopics(stated, learned)
		themes, err := ai.SummarizeGroupFocused(ctx, generator, articles, ai.GroupFocus{Stated: stated, Learned: learned}, job.report)
		// A cancelled run must not replace the saved summary, even if the last
		// reply arrived first.
		if errors.Is(ctx.Err(), context.Canceled) {
			msg.cancelled = true
			return msg
		}
		if err != nil {
			msg.err = err
			return msg
		}
		cached := db.GroupSummary{GeneratedAt: time.Now(), ArticleCount: len(articles), Fingerprint: groupInputFingerprint(fp, topics)}
		indexes := map[int64]int{}
		var paragraphs []string
		for _, theme := range themes {
			var refs []string
			for _, id := range theme.SourceIDs {
				if indexes[id] == 0 {
					cached.SourceIDs = append(cached.SourceIDs, id)
					indexes[id] = len(cached.SourceIDs)
				}
				refs = append(refs, fmt.Sprintf("[%d]", indexes[id]))
			}
			paragraphs = append(paragraphs, theme.Text+" "+strings.Join(refs, " "))
		}
		cached.Text = strings.Join(paragraphs, "\n\n")
		msg.err = database.SaveGroupSummary(key.scope, key.coverage, cached)
		return msg
	})
}

func (m Model) finishGroupGeneration(msg groupGeneratedMsg) (tea.Model, tea.Cmd) {
	delete(m.group.busy, msg.groupKey)
	var status tea.Cmd
	if msg.cancelled {
		m.setStatus("Summary cancelled", false)
		status = m.clearStatusCmd()
	}
	if !m.groupSelected() || m.group.key != msg.groupKey {
		return m, status
	}
	if msg.err != nil {
		m.group.err = msg.err.Error()
	}
	cmd := m.loadGroup()
	return m, tea.Batch(cmd, status)
}

func (m Model) groupContent(width int) string {
	g := m.group
	coverage := groupCoverageLabels[g.key.coverage]
	if g.key.scope.Kind == db.ScopeAll {
		coverage = "Everything · " + coverage
	}
	lines := []string{"Group summary", fmt.Sprintf("%s · %d matching articles", coverage, g.count)}
	if emphasis := groupEmphasis(g.stated, g.learned); emphasis != "" {
		lines = append(lines, emphasis)
	}
	switch {
	case g.busy[g.key] != nil:
		lines = append(lines, "")
		lines = append(lines, g.busy[g.key].lines(m.spinner.View(), width, m.styles.PlainUI, time.Now())...)
	case g.loading:
		lines = append(lines, "Loading…")
	case g.count == 0:
		lines = append(lines, "No articles match this coverage.")
	case g.confirming:
		lines = append(lines, fmt.Sprintf("%d articles, about %d AI calls. Press s again to continue.", g.count, g.calls))
	case g.cached == nil:
		lines = append(lines, "s  Generate    C  Coverage")
	default:
		lines = append(lines, "s  Refresh    C  Coverage")
	}
	if g.returnCoverage != "" && g.busy[g.key] == nil {
		lines = append(lines, "esc  Back to "+groupCoverageLabels[g.returnCoverage])
	}
	if g.err != "" {
		lines = append(lines, g.err)
	}
	if c := g.cached; c != nil {
		info := fmt.Sprintf("%d articles · %s", c.ArticleCount, c.GeneratedAt.Local().Format("Jan 2, 2006 15:04"))
		if c.Fingerprint != g.fingerprint {
			info += " · Out of date"
		}
		lines = append(lines, info, "", c.Text)
		if len(c.SourceIDs) > 0 {
			lines = append(lines, "", "Sources")
			for i, id := range c.SourceIDs {
				title := g.titles[id]
				if title == "" {
					title = "Unavailable article"
				}
				prefix := "  "
				if g.sourceFocused && i == g.source {
					prefix = "› "
				}
				lines = append(lines, fmt.Sprintf("%s[%d] %s", prefix, i+1, title))
			}
			lines = append(lines, "↑/↓  Select source    Enter  Open in Tide")
		}
	}
	plain := ansi.Wrap(ansi.Strip(strings.Join(lines, "\n")), max(1, width), "")
	bg := m.styles.Theme.Bg
	base := lipgloss.NewStyle().Background(bg).Foreground(m.styles.Theme.Fg)
	accent := base.Foreground(accentReadableOn(m.styles.Theme.BorderFocus, bg, 4.5))
	heading := accent.Bold(true)
	rendered := strings.Split(plain, "\n")
	selected := false
	for i, line := range rendered {
		if strings.HasPrefix(line, "  [") {
			selected = false
		}
		if strings.HasPrefix(line, "› ") {
			selected = true
		}
		switch {
		case line == "Group summary" || line == "Sources":
			rendered[i] = heading.Render(line)
			selected = false
		case selected && line != "↑/↓  Select source    Enter  Open in Tide":
			rendered[i] = heading.Render(line)
		default:
			line = groupReferencePattern.ReplaceAllStringFunc(line, func(ref string) string {
				return accent.Bold(true).Render(ref) + base.Render("")
			})
			rendered[i] = base.Render(line)
		}
	}
	return strings.Join(rendered, "\n")
}

func (m Model) groupViewport(width, height int) viewport.Model {
	vp := viewport.New(width, height)
	vp.SetContent(m.groupContent(width))
	vp.SetYOffset(m.group.offset)
	return vp
}

func (m Model) groupKeypress(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case keyMatches(msg, m.keys.Summary):
		return m.generateGroup()
	case msg.String() == "C":
		return m.cycleGroupCoverage()
	case keyMatches(msg, m.keys.NextLink), keyMatches(msg, m.keys.PrevLink):
		c := m.group.cached
		if c != nil && len(c.SourceIDs) > 0 {
			d := 1
			if keyMatches(msg, m.keys.PrevLink) {
				d = -1
			}
			m.group.source = (m.group.source + d + len(c.SourceIDs)) % len(c.SourceIDs)
			m.group.sourceFocused = true
			m.revealGroupSource()
			m.setStatus(fmt.Sprintf("[%d] %s", m.group.source+1, m.group.titles[c.SourceIDs[m.group.source]]), false)
			return m, m.clearStatusCmd()
		}
	case keyMatches(msg, m.keys.OpenBrowser):
		return m.openGroupSource()
	case keyMatches(msg, m.keys.Enter):
		if m.focused == paneContent && m.group.sourceFocused {
			return m.openGroupSource()
		}
		m.focused = paneContent
	case keyMatches(msg, m.keys.Back):
		job := m.group.busy[m.group.key]
		if job == nil && m.group.returnCoverage != "" {
			next, cmd := m.setGroupCoverage(m.group.returnCoverage)
			restored := next.(Model)
			if restored.group.err == "" {
				restored.group.returnCoverage = ""
			}
			return restored, cmd
		}
		if job != nil && m.focused == paneArticles {
			job.stop()
		}
		m.focused = paneArticles
	case keyMatches(msg, m.keys.Down):
		if m.focused == paneContent {
			vp := m.groupViewport(m.contentPaneContentWidth(), m.contentBodyHeight())
			if c := m.group.cached; c != nil && len(c.SourceIDs) > 0 && (m.group.sourceFocused || vp.AtBottom()) {
				if m.group.sourceFocused {
					m.group.source = min(m.group.source+1, len(c.SourceIDs)-1)
				} else {
					m.group.source = 0
				}
				m.group.sourceFocused = true
				m.revealGroupSource()
				return m, nil
			}
			vp.ScrollDown(1)
			m.group.offset = vp.YOffset
			return m, nil
		}
		if len(m.filteredArticles) > 0 {
			m.group.active = false
			m.articleCursor = 0
			a := m.filteredArticles[0]
			m.setViewportArticle(a)
			cmd := m.focusedArticleChangedCmd(a)
			return m, cmd
		}
	case keyMatches(msg, m.keys.Up):
		if m.focused == paneContent {
			if m.group.sourceFocused {
				if m.group.source > 0 {
					m.group.source--
					m.revealGroupSource()
					return m, nil
				}
				m.group.sourceFocused = false
			}
			m.group.offset = max(0, m.group.offset-1)
		}
	case keyMatches(msg, m.keys.Left), keyMatches(msg, m.keys.Right), keyMatches(msg, m.keys.NextPane), keyMatches(msg, m.keys.PrevPane), keyMatches(msg, m.keys.Settings), keyMatches(msg, m.keys.Quit), keyMatches(msg, m.keys.Help), keyMatches(msg, m.keys.FeedManager), keyMatches(msg, m.keys.Search), keyMatches(msg, m.keys.ThemePicker), keyMatches(msg, m.keys.UnreadOnly), keyMatches(msg, m.keys.Refresh), keyMatches(msg, m.keys.RefreshAll), keyMatches(msg, m.keys.MarkAllRead), keyMatches(msg, m.keys.Add), keyMatches(msg, m.keys.UpdateInstall), keyMatches(msg, m.keys.UpdateIgnore), msg.String() == "P":
		return m.handleMainKey(msg)
	}
	return m, nil
}

func (m Model) openGroupSource() (tea.Model, tea.Cmd) {
	c := m.group.cached
	if c == nil || len(c.SourceIDs) == 0 {
		return m, nil
	}
	a, err := m.db.GetArticleByID(c.SourceIDs[m.group.source])
	if err != nil {
		m.setStatus("Source article is unavailable", true)
		return m, m.clearStatusCmd()
	}
	load := m.openSearchResult(db.SearchResult{Article: a})
	if m.pendingArticleID != a.ID {
		return m, load
	}
	m.group.active = false
	m.focused = paneContent
	// A cited article may be older than the feed's normal first page.
	return m, func() tea.Msg {
		result := load()
		if rows, ok := result.(ArticlesLoadedMsg); ok && rows.Err == nil {
			for _, row := range rows.Articles {
				if row.ID == a.ID {
					return rows
				}
			}
			rows.Articles = append(rows.Articles, a)
			return rows
		}
		return result
	}
}

// Keep the selected reference visible even when its title wraps.
func (m *Model) revealGroupSource() {
	width, height := m.contentPaneContentWidth(), m.contentBodyHeight()
	content := m.groupContent(width)
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasPrefix(ansi.Strip(line), "› ") {
			if i < m.group.offset {
				m.group.offset = i
			}
			if i >= m.group.offset+height {
				m.group.offset = i - height + 1
			}
			return
		}
	}
}

func groupInputFingerprint(articles string, topics []string) string {
	if len(topics) == 0 {
		return articles
	}
	data, _ := json.Marshal(topics)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(articles), data...)))
}

// cachedLearnedTopics reads previously inferred topics without calling the
// provider, so loading a summary never costs a request.
func cachedLearnedTopics(database *db.DB, enabled bool, stated []string) ([]string, error) {
	if !enabled || database == nil {
		return nil, nil
	}
	learned, err := database.LearnedInterestTopics()
	return dropStated(learned, stated), err
}

func dropStated(learned, stated []string) []string {
	var out []string
	for _, topic := range learned {
		dup := false
		for _, s := range stated {
			if strings.EqualFold(s, topic) {
				dup = true
			}
		}
		if !dup {
			out = append(out, topic)
		}
	}
	return out
}

func groupTopics(stated, learned []string) []string {
	return append(append([]string(nil), stated...), learned...)
}

func groupEmphasis(stated, learned []string) string {
	var parts []string
	if len(stated) > 0 {
		parts = append(parts, "Focus: "+strings.Join(stated, ", "))
	}
	if len(learned) > 0 {
		parts = append(parts, "Learned: "+strings.Join(learned, ", "))
	}
	return strings.Join(parts, " · ")
}
