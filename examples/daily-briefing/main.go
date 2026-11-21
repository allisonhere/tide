package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/allisonhere/tide/sdk/go/pluginapi"
	"github.com/mattn/go-runewidth"
)

const scanLimit = 1000

type article struct {
	ID, FeedID    int64
	Title         string
	Link          string
	Categories    []string
	PublishedAt   time.Time
	Read, Starred bool
}
type feed struct {
	ID    int64
	Title string
	Kind  string
}
type preferences struct {
	AllFeeds   bool    `json:"all_feeds"`
	FeedIDs    []int64 `json:"feed_ids"`
	UnreadOnly bool    `json:"unread_only"`
}
type options struct{ Hours, MaxArticles, PerFeed int }
type briefing struct {
	// Peer dispatches handlers concurrently. Serialize view, input, and event
	// state; host replies are handled independently by Peer.Serve.
	mu                 sync.Mutex
	show               *showcaseState
	peer               *pluginapi.Peer
	prefs              preferences
	config             options
	feeds              []feed
	articles           []article
	cursor, feedCursor int
	choosingFeeds      bool
	draft              map[int64]bool
	draftAll           bool
	loaded, dirty      bool
	refreshed          time.Time
	scanned            int
	status             string
}

func newBriefing() *briefing {
	return &briefing{prefs: preferences{AllFeeds: true, UnreadOnly: true}, config: options{24, 30, 5}, dirty: true}
}
func main() {
	p := newBriefing()
	p.peer = pluginapi.NewPeer(os.Stdin, os.Stdout, p.handle)
	_ = p.peer.Serve(context.Background())
}
func (p *briefing) handle(ctx context.Context, method string, raw json.RawMessage) (any, *pluginapi.RPCError) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch method {
	case "tide/initialize":
		return map[string]string{"api": "1"}, nil
	case "view/visibility":
		var visibility struct {
			Visible bool `json:"visible"`
		}
		_ = json.Unmarshal(raw, &visibility)
		p.setVisible(visibility.Visible)
		return nil, nil
	case "event/notify":
		var e struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Type == "feed.refreshed" || e.Type == "article.read_changed" || e.Type == "article.star_changed" {
			p.dirty = true
			if p.show != nil {
				for key := range p.show.Cache {
					if strings.HasSuffix(key, ":news") {
						delete(p.show.Cache, key)
					}
				}
				if p.show.Visible && p.show.Mode == "dashboard" && !p.show.Busy {
					p.startDashboard(true, false)
				}
			}
		}
		return nil, nil
	case "view/render":
		var size struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		_ = json.Unmarshal(raw, &size)
		p.ensureShowcase()
		p.setVisible(true)
		return map[string]any{"mode": "canvas", "canvas": p.showRender(size.Width, size.Height)}, nil
	case "view/event":
		var e struct {
			Key string `json:"key"`
		}
		_ = json.Unmarshal(raw, &e)
		p.ensureShowcase()
		p.showEvent(ctx, e.Key)
		return nil, nil
	}
	return nil, &pluginapi.RPCError{Code: -32601, Message: "unknown method"}
}
func (p *briefing) call(ctx context.Context, method string, params, out any) error {
	callCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	return p.peer.Call(callCtx, method, params, out)
}
func (p *briefing) loadPreferences(ctx context.Context) error {
	var stored struct {
		Found bool   `json:"found"`
		Value []byte `json:"value"`
	}
	if err := p.call(ctx, "host/storage.get", map[string]string{"key": "preferences"}, &stored); err != nil {
		return fmt.Errorf("Couldn't load briefing choices. Press r to retry.")
	}
	pref := preferences{AllFeeds: true, UnreadOnly: true}
	if stored.Found {
		if json.Unmarshal(stored.Value, &pref) != nil || len(pref.FeedIDs) > 1000 {
			return fmt.Errorf("The saved briefing choices could not be read.")
		}
		for _, id := range pref.FeedIDs {
			if id <= 0 {
				return fmt.Errorf("The saved feed choices could not be read.")
			}
		}
	}
	p.prefs = pref
	p.loaded = true
	return nil
}
func (p *briefing) loadOptions(ctx context.Context) (options, error) {
	result := options{}
	for _, s := range []struct {
		key, title string
		max        int
		target     *int
	}{{"lookback_hours", "Hours to include", 168, &result.Hours}, {"max_articles", "Maximum articles", 100, &result.MaxArticles}, {"per_feed", "Maximum articles per feed", 20, &result.PerFeed}} {
		value, _, err := p.peer.GetSetting(ctx, s.key)
		if err != nil {
			return result, fmt.Errorf("Couldn't load plugin settings. Press r to retry.")
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 1 || n > s.max {
			return result, fmt.Errorf("%s must be 1–%d. Change it in plugin settings.", s.title, s.max)
		}
		*s.target = n
	}
	return result, nil
}
func (p *briefing) refresh(ctx context.Context, now time.Time) {
	if p.peer == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	if !p.loaded {
		if err := p.loadPreferences(ctx); err != nil {
			p.status = err.Error()
			return
		}
	}
	config, err := p.loadOptions(ctx)
	if err != nil {
		p.status = err.Error()
		return
	}
	if !p.dirty && config == p.config && now.Sub(p.refreshed) < time.Minute {
		return
	}
	var feeds []feed
	if err := p.call(ctx, "host/feeds.list", map[string]any{}, &feeds); err != nil {
		p.status = "Couldn't load feeds. Press r to retry."
		return
	}
	sort.Slice(feeds, func(i, j int) bool {
		left, right := strings.ToLower(feeds[i].Title), strings.ToLower(feeds[j].Title)
		if left == right {
			return feeds[i].ID < feeds[j].ID
		}
		return left < right
	})
	var articles []article
	cutoff := now.Add(-time.Duration(config.Hours) * time.Hour)
	for offset := 0; offset < scanLimit; offset += 100 {
		var batch []article
		if err := p.call(ctx, "host/articles.list", map[string]int{"limit": 100, "offset": offset}, &batch); err != nil {
			p.status = "Couldn't refresh articles. Press r to retry; the previous briefing is still shown."
			return
		}
		articles = append(articles, batch...)
		if len(batch) < 100 || batch[len(batch)-1].PublishedAt.Before(cutoff) {
			break
		}
	}
	selectedID := int64(0)
	if p.cursor < len(p.articles) {
		selectedID = p.articles[p.cursor].ID
	}
	p.articles = buildDigest(articles, feeds, p.prefs, config, now)
	p.feeds = feeds
	if p.choosingFeeds && p.draftAll {
		for _, f := range feeds {
			p.draft[f.ID] = true
		}
	}
	p.config = config
	p.scanned = len(articles)
	p.refreshed = now
	p.dirty = false
	p.status = ""
	p.cursor = 0
	for i, a := range p.articles {
		if a.ID == selectedID {
			p.cursor = i
			break
		}
	}
	if p.feedCursor >= len(p.feeds) {
		p.feedCursor = max(0, len(p.feeds)-1)
	}
}
func buildDigest(articles []article, feeds []feed, pref preferences, config options, now time.Time) []article {
	allowed := map[int64]bool{}
	for _, f := range feeds {
		if f.Kind == "plugin" {
			continue
		}
		if pref.AllFeeds {
			allowed[f.ID] = true
		} else {
			for _, id := range pref.FeedIDs {
				if f.ID == id {
					allowed[id] = true
					break
				}
			}
		}
	}
	cutoff := now.Add(-time.Duration(config.Hours) * time.Hour)
	sorted := append([]article(nil), articles...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].PublishedAt.Equal(sorted[j].PublishedAt) {
			return sorted[i].ID > sorted[j].ID
		}
		return sorted[i].PublishedAt.After(sorted[j].PublishedAt)
	})
	counts := map[int64]int{}
	seen := map[int64]bool{}
	var result []article
	for _, a := range sorted {
		if a.ID <= 0 || seen[a.ID] || !allowed[a.FeedID] || a.PublishedAt.Before(cutoff) || a.PublishedAt.After(now) || (pref.UnreadOnly && a.Read) || counts[a.FeedID] >= config.PerFeed {
			continue
		}
		seen[a.ID] = true
		counts[a.FeedID]++
		result = append(result, a)
		if len(result) >= config.MaxArticles {
			break
		}
	}
	return result
}
func (p *briefing) savePreferences(ctx context.Context, pref preferences) bool {
	data, err := json.Marshal(pref)
	if err == nil {
		err = p.call(ctx, "host/storage.put", map[string]any{"key": "preferences", "value": data}, nil)
	}
	if err != nil {
		p.status = "Couldn't save your choices. Try again."
		return false
	}
	p.prefs = pref
	p.dirty = true
	p.status = ""
	return true
}
func (p *briefing) event(ctx context.Context, key string) {
	if p.choosingFeeds {
		switch key {
		case "j", "down":
			p.feedCursor = min(max(0, len(p.feeds)-1), p.feedCursor+1)
		case "k", "up":
			p.feedCursor = max(0, p.feedCursor-1)
		case " ":
			if p.feedCursor < len(p.feeds) {
				id := p.feeds[p.feedCursor].ID
				p.draft[id] = !p.draft[id]
				p.draftAll = false
			}
		case "a":
			p.draftAll = true
			for _, f := range p.feeds {
				p.draft[f.ID] = true
			}
		case "n":
			p.draftAll = false
			p.draft = map[int64]bool{}
		case "b":
			p.choosingFeeds = false
			p.status = ""
		case "enter":
			pref := p.prefs
			pref.AllFeeds = p.draftAll
			pref.FeedIDs = nil
			if !pref.AllFeeds {
				for _, f := range p.feeds {
					if p.draft[f.ID] {
						pref.FeedIDs = append(pref.FeedIDs, f.ID)
					}
				}
			}
			if p.savePreferences(ctx, pref) {
				p.choosingFeeds = false
				p.cursor = 0
			}
		}
		return
	}
	switch key {
	case "j", "down":
		p.cursor = min(max(0, len(p.articles)-1), p.cursor+1)
	case "k", "up":
		p.cursor = max(0, p.cursor-1)
	case "r":
		p.dirty = true
		p.status = ""
	case "f":
		p.choosingFeeds = true
		p.feedCursor = 0
		p.draftAll = p.prefs.AllFeeds
		p.draft = map[int64]bool{}
		for _, f := range p.feeds {
			p.draft[f.ID] = p.prefs.AllFeeds
			for _, id := range p.prefs.FeedIDs {
				if f.ID == id {
					p.draft[f.ID] = true
				}
			}
		}
	case "u":
		pref := p.prefs
		pref.UnreadOnly = !pref.UnreadOnly
		if p.savePreferences(ctx, pref) {
			p.cursor = 0
		}
	case "enter", "o":
		if p.cursor < len(p.articles) {
			if err := p.call(ctx, "host/articles.open", map[string]int64{"id": p.articles[p.cursor].ID}, nil); err != nil {
				p.status = "Couldn't open this article. It may have been removed; press r to refresh."
			}
		}
	}
}

type cellRun struct {
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Text    string `json:"text"`
	Bold    bool   `json:"bold,omitempty"`
	Dim     bool   `json:"dim,omitempty"`
	Reverse bool   `json:"reverse,omitempty"`
}
type canvas struct {
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Runs   []cellRun `json:"runs"`
}

func cleanText(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)), " ")
}
func (p *briefing) render(width, height int) canvas {
	width = max(1, min(width, 200))
	height = max(1, min(height, 100))
	c := canvas{Width: width, Height: height}
	used := map[int]bool{}
	add := func(y int, text string, bold, dim, selected bool) {
		if y < 0 || y >= height || used[y] {
			return
		}
		used[y] = true
		c.Runs = append(c.Runs, cellRun{X: 0, Y: y, Text: runewidth.Truncate(cleanText(text), width, ""), Bold: bold, Dim: dim, Reverse: selected})
	}
	if p.choosingFeeds {
		add(0, "Choose feeds", true, false, false)
		if height >= 4 {
			label := "Choose which feeds appear in your briefing."
			if p.draftAll {
				label = "All feeds, including feeds you add later."
			}
			add(1, label, false, true, false)
		}
		if height >= 6 && p.status != "" {
			add(2, p.status, false, false, false)
		}
		capacity := max(0, height-6)
		start := max(0, p.feedCursor-capacity+1)
		for i := start; i < len(p.feeds) && i < start+capacity; i++ {
			f := p.feeds[i]
			check := "[ ] "
			if p.draft[f.ID] {
				check = "[x] "
			}
			prefix := "  "
			if i == p.feedCursor {
				prefix = "› "
			}
			title := f.Title
			if cleanText(title) == "" {
				title = "Untitled feed"
			}
			add(4+i-start, prefix+check+title, i == p.feedCursor, false, i == p.feedCursor)
		}
		if len(p.feeds) == 0 {
			add(4, "Add feeds in Tide, then return to your briefing.", false, true, false)
		}
		if height >= 8 {
			add(height-2, "↑/↓ Choose · Space Toggle · Enter Apply", false, true, false)
			add(height-1, "a All feeds · n None · b Cancel · Esc Plugins", false, true, false)
		}
		return c
	}
	add(0, "Daily Briefing", true, false, false)
	feedNames := map[int64]string{}
	for _, f := range p.feeds {
		feedNames[f.ID] = f.Title
	}
	sources := map[int64]bool{}
	for _, a := range p.articles {
		sources[a.FeedID] = true
	}
	if height >= 4 {
		add(1, fmt.Sprintf("%d articles · %d feeds · Last %d hours", len(p.articles), len(sources), p.config.Hours), false, true, false)
	}
	if height >= 6 {
		status := p.status
		if status == "" {
			status = "Unread only"
			if !p.prefs.UnreadOnly {
				status = "Read and unread"
			}
			if !p.refreshed.IsZero() {
				status += " · Updated " + p.refreshed.Format("15:04")
			}
			if p.scanned >= scanLimit {
				status += " · Scanned newest 1,000 articles"
			}
		}
		add(2, status, false, true, false)
	}
	capacity := max(0, (height-6)/2)
	start := max(0, p.cursor-capacity+1)
	for i := start; i < len(p.articles) && i < start+capacity; i++ {
		a := p.articles[i]
		prefix := "  "
		if i == p.cursor {
			prefix = "› "
		}
		title := a.Title
		if cleanText(title) == "" {
			title = "Untitled article"
		}
		y := 4 + (i-start)*2
		add(y, prefix+title, i == p.cursor, a.Read, i == p.cursor)
		name := feedNames[a.FeedID]
		if cleanText(name) == "" {
			name = "Untitled feed"
		}
		detail := "  " + name + " · " + a.PublishedAt.Format("Mon 15:04")
		if a.Starred {
			detail += " · Saved"
		}
		add(y+1, detail, false, true, false)
	}
	if len(p.articles) == 0 {
		message := "No articles match this briefing."
		hint := "Press u to include read articles, or change the time window in plugin settings."
		if p.status != "" {
			message = "The briefing could not be refreshed."
			hint = "Fix the issue shown above, then press r to try again."
		} else if len(p.feeds) == 0 {
			message = "Your briefing starts with your feeds."
			hint = "Add feeds in Tide, then press r to refresh."
		} else if !p.prefs.AllFeeds && len(p.prefs.FeedIDs) == 0 {
			message = "No feeds selected."
			hint = "Press f to choose the feeds for your briefing."
		}
		add(4, message, false, false, false)
		add(5, hint, false, true, false)
	}
	if height >= 8 {
		add(height-2, "↑/↓ Choose · Enter Open article · f Choose feeds", false, true, false)
		add(height-1, "u Read/unread · r Refresh · Esc Plugins", false, true, false)
	}
	return c
}
