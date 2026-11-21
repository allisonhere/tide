package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/plugins"
	"github.com/allisonhere/tide/sdk/go/pluginapi"
)

func TestDigestFiltersWindowFeedsAndReadState(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	articles := []article{
		{ID: 1, FeedID: 1, Title: "recent", PublishedAt: now.Add(-time.Hour)},
		{ID: 2, FeedID: 1, PublishedAt: now.Add(-24 * time.Hour)},
		{ID: 3, FeedID: 1, PublishedAt: now.Add(-24*time.Hour - time.Second)},
		{ID: 4, FeedID: 1, PublishedAt: now.Add(time.Second)},
		{ID: 5, FeedID: 1, PublishedAt: now.Add(-time.Minute), Read: true},
		{ID: 6, FeedID: 2, PublishedAt: now.Add(-time.Minute)},
		{ID: 7, FeedID: 99, PublishedAt: now.Add(-time.Minute)},
		{ID: 1, FeedID: 1, Title: "duplicate", PublishedAt: now.Add(-time.Hour)},
	}
	pref := preferences{FeedIDs: []int64{1}, UnreadOnly: true}
	config := options{24, 30, 5}
	feeds := []feed{{ID: 1, Title: "One"}, {ID: 2, Title: "Two"}}
	result := buildDigest(articles, feeds, pref, config, now)
	if len(result) != 2 || result[0].ID != 1 || result[1].ID != 2 {
		t.Fatalf("digest IDs: %+v", result)
	}
	pref.UnreadOnly = false
	result = buildDigest(articles, feeds, pref, config, now)
	if len(result) != 3 || result[0].ID != 5 {
		t.Fatal("read articles did not return")
	}
	pref.FeedIDs = nil
	if len(buildDigest(articles, feeds, pref, config, now)) != 0 {
		t.Fatal("empty explicit selection became all feeds")
	}
	pref.AllFeeds = true
	if len(buildDigest(articles, feeds, pref, config, now)) != 4 {
		t.Fatal("all-feed selection failed")
	}
}
func TestDigestCapsNoisyFeedsAndOrdersDeterministically(t *testing.T) {
	now := time.Now()
	articles := []article{{ID: 1, FeedID: 1, PublishedAt: now}, {ID: 3, FeedID: 1, PublishedAt: now}, {ID: 2, FeedID: 2, PublishedAt: now}, {ID: 4, FeedID: 3, PublishedAt: now.Add(-time.Hour)}}
	original := append([]article(nil), articles...)
	result := buildDigest(articles, []feed{{ID: 1, Title: "One"}, {ID: 2, Title: "Two"}, {ID: 3, Title: "Three"}}, preferences{AllFeeds: true}, options{24, 2, 1}, now)
	if len(result) != 2 || result[0].ID != 3 || result[1].ID != 2 {
		t.Fatalf("caps/order: %+v", result)
	}
	if !reflect.DeepEqual(original, articles) {
		t.Fatal("digest mutated its input")
	}
}

func TestSavedOnlyKeepsStarredHeadlinesWithoutMutatingInput(t *testing.T) {
	items := []article{{ID: 1, Starred: false}, {ID: 2, Starred: true}}
	result := onlySaved(items)
	if len(result) != 1 || result[0].ID != 2 || len(items) != 2 {
		t.Fatalf("saved-only filter: result=%+v input=%+v", result, items)
	}
}

func TestBriefingSettingsExposeSavedNewsAndForecastLength(t *testing.T) {
	brief := defaultProfile("Settings test")
	fields := setupFields(brief)
	seen := map[string]bool{}
	for _, field := range fields {
		seen[field.Key] = true
	}
	if !seen["saved"] || !seen["unread"] || !seen["forecast_days"] || !seen["dashboard"] || !seen["publish"] {
		t.Fatalf("expected news, forecast, dashboard, and article controls in setup: %+v", fields)
	}
	p := newBriefing()
	p.show = &showcaseState{Draft: brief}
	p.chooseSetupField(context.Background(), setupField{Key: "saved"})
	if !p.show.Draft.SavedOnly {
		t.Fatal("saved-only setting did not toggle")
	}
	p.show.EditKey = "forecast_days"
	p.show.Input = "5"
	p.show.Editing = true
	p.applyShowInput(context.Background())
	if p.show.Draft.WeatherDays != 5 || p.show.Editing {
		t.Fatal("forecast length setting did not apply")
	}
	p.chooseSetupField(context.Background(), setupField{Key: "dashboard"})
	if p.show.Draft.Dashboard {
		t.Fatal("dashboard output setting did not toggle")
	}
	p.show.Draft.Publish = false
	if err := validateProfile(p.show.Draft); err == nil || !strings.Contains(err.Error(), "Dashboard view") {
		t.Fatal("briefing accepted with every output disabled")
	}
}

func TestHostSettingsRouteOpensActiveBriefingSettings(t *testing.T) {
	brief := defaultProfile("Workday")
	brief.Complete = true
	p := newBriefing()
	p.show = &showcaseState{Ready: true, Mode: "dashboard", Config: showcaseConfig{Version: 1, Active: brief.ID, Profiles: []profile{brief}}}
	p.showEvent(context.Background(), "settings")
	if p.show.Mode != "setup" || p.show.Draft.ID != brief.ID || p.show.DraftNew {
		t.Fatalf("settings route did not open the active briefing: %+v", p.show)
	}
	sections := setupSections(p.show.Draft)
	if sections[p.show.SettingsSection].Key != "output" || p.show.SettingsPane != 0 {
		t.Fatalf("settings route should land on Output sections navigation: %+v", p.show)
	}
}

func TestBriefingSettingsUseSectionDetailNavigation(t *testing.T) {
	p := newBriefing()
	p.show = &showcaseState{Mode: "setup", Draft: defaultProfile("Morning")}
	p.showEvent(context.Background(), "down")
	if setupSections(p.show.Draft)[p.show.SettingsSection].Key != "output" {
		t.Fatal("down in the sidebar did not select Output")
	}
	p.showEvent(context.Background(), "enter")
	if p.show.SettingsPane != 1 {
		t.Fatal("enter did not move focus into the settings detail pane")
	}
	p.showEvent(context.Background(), "down")
	if p.show.FieldCursor != 1 {
		t.Fatal("down in the detail pane did not select the next field")
	}
	p.showEvent(context.Background(), "left")
	if p.show.SettingsPane != 0 {
		t.Fatal("left did not return focus to the section pane")
	}
}

func TestBriefingSettingsCanvasIsResponsiveAndBounded(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {42, 16}, {12, 5}, {1, 1}} {
		s := &showcaseState{Mode: "setup", Draft: defaultProfile("Morning"), SettingsSection: 1, SettingsPane: 1}
		c := renderSetupCanvas(s, size[0], size[1])
		for _, run := range c.Runs {
			if run.X < 0 || run.Y < 0 || run.X >= c.Width || run.Y >= c.Height {
				t.Fatalf("%dx%d canvas contains out-of-bounds run: %+v", size[0], size[1], run)
			}
		}
	}
	c := renderSetupCanvas(&showcaseState{Mode: "setup", Draft: defaultProfile("Morning"), SettingsSection: 1, SettingsPane: 1}, 80, 24)
	var text strings.Builder
	for _, run := range c.Runs {
		text.WriteString(run.Text)
		text.WriteByte('\n')
	}
	for _, wanted := range []string{"GENERAL", "OUTPUT", "NEWS", "Dashboard view", "Daily reader article"} {
		if !strings.Contains(text.String(), wanted) {
			t.Errorf("settings canvas missing %q", wanted)
		}
	}
}

func TestNestedSettingsSelectionsShareModalLanguage(t *testing.T) {
	p := newBriefing()
	p.feeds = []feed{{ID: 1, Title: "Design Notes"}, {ID: 2, Title: "World News"}}
	p.draft = map[int64]bool{1: true}
	p.show = &showcaseState{
		Draft:     defaultProfile("Morning"),
		Locations: []location{{Name: "Chicago, Illinois"}, {Name: "Chicago Heights, Illinois"}},
	}
	p.show.Draft.Calendars = []calendarConnection{{Name: "Work"}}
	for _, tc := range []struct {
		mode, wanted string
	}{
		{"feeds", "Choose feeds"},
		{"order", "Section order"},
		{"calendars", "Connected calendars"},
		{"locations", "Choose a location"},
	} {
		p.show.Mode = tc.mode
		for _, size := range [][2]int{{80, 20}, {30, 8}, {1, 1}} {
			c := p.renderSetupSelection(size[0], size[1])
			var output strings.Builder
			for _, run := range c.Runs {
				if run.X < 0 || run.Y < 0 || run.X >= c.Width || run.Y >= c.Height {
					t.Fatalf("%s %dx%d contains out-of-bounds run: %+v", tc.mode, size[0], size[1], run)
				}
				output.WriteString(run.Text)
				output.WriteByte('\n')
			}
			if size[0] == 80 && !strings.Contains(output.String(), tc.wanted) {
				t.Errorf("%s picker missing %q", tc.mode, tc.wanted)
			}
		}
	}
}

func TestFeedPickerSupportsPagingAndEnds(t *testing.T) {
	p := newBriefing()
	for i := range 12 {
		p.feeds = append(p.feeds, feed{ID: int64(i + 1), Title: "Feed"})
	}
	p.show = &showcaseState{Mode: "feeds", Draft: defaultProfile("Morning")}
	p.showEvent(context.Background(), "pgdown")
	if p.feedCursor != 5 {
		t.Fatalf("page down moved to %d, want 5", p.feedCursor)
	}
	p.showEvent(context.Background(), "end")
	if p.feedCursor != 11 {
		t.Fatalf("end moved to %d, want 11", p.feedCursor)
	}
	p.showEvent(context.Background(), "home")
	if p.feedCursor != 0 {
		t.Fatalf("home moved to %d, want 0", p.feedCursor)
	}
}

func TestManifestHasDefaultsForNewBriefings(t *testing.T) {
	data, err := os.ReadFile("tide-plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := plugins.ParseManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := manifest.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) < 11 {
		t.Fatalf("expected comprehensive defaults in Plugin Manager settings, got %d", len(fields))
	}
	for _, wanted := range []string{"default_include_terms", "default_saved_only", "default_weather_days", "default_dashboard", "default_publish"} {
		found := false
		for _, field := range fields {
			found = found || field.Key == wanted
		}
		if !found {
			t.Errorf("missing plugin default %q", wanted)
		}
	}
}

func TestPluginManagerDefaultsSeedNewBriefingProfile(t *testing.T) {
	p := newBriefing()
	fixture := &hostFixture{settings: map[string]string{
		"default_include_terms": "science, design",
		"default_exclude_terms": "sports",
		"default_unread_only":   "false",
		"default_saved_only":    "true",
		"default_weather_days":  "5",
		"default_fahrenheit":    "true",
		"default_dashboard":     "false",
		"default_publish":       "false",
	}}
	connectHost(t, p, fixture.handle)
	profile, err := p.loadProfileDefaults(t.Context(), defaultProfile("New"))
	if err != nil {
		t.Fatal(err)
	}
	if profile.Include != "science, design" || profile.Exclude != "sports" || profile.Prefs.UnreadOnly || !profile.SavedOnly || profile.WeatherDays != 5 || !profile.Fahrenheit || profile.Dashboard || profile.Publish {
		t.Fatalf("plugin settings did not seed new profile: %+v", profile)
	}
}

func connectHost(t *testing.T, p *briefing, handler pluginapi.Handler) {
	t.Helper()
	pluginR, pluginW := io.Pipe()
	hostR, hostW := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); pluginR.Close(); pluginW.Close(); hostR.Close(); hostW.Close() })
	host := pluginapi.NewPeer(hostR, pluginW, handler)
	p.peer = pluginapi.NewPeer(pluginR, hostW, nil)
	go host.Serve(ctx)
	go p.peer.Serve(ctx)
}

type hostFixture struct {
	feeds                  []feed
	articles               []article
	offsets                []int
	stored                 []byte
	opened                 int64
	failSave, failArticles bool
	settings               map[string]string
}

func (h *hostFixture) handle(_ context.Context, method string, raw json.RawMessage) (any, *pluginapi.RPCError) {
	var params struct {
		Key           string `json:"key"`
		Value         []byte `json:"value"`
		ID            int64  `json:"id"`
		Limit, Offset int
	}
	if json.Unmarshal(raw, &params) != nil {
		return nil, &pluginapi.RPCError{Code: -32602}
	}
	switch method {
	case "host/storage.get":
		return map[string]any{"found": h.stored != nil, "value": h.stored}, nil
	case "host/storage.put":
		if h.failSave {
			return nil, &pluginapi.RPCError{Code: -32603}
		}
		h.stored = append([]byte(nil), params.Value...)
		return nil, nil
	case "host/settings.get":
		values := map[string]string{"lookback_hours": "24", "max_articles": "30", "per_feed": "5", "default_include_terms": "", "default_exclude_terms": "", "default_unread_only": "true", "default_saved_only": "false", "default_weather_days": "1", "default_fahrenheit": "false", "default_dashboard": "true", "default_publish": "true"}
		for k, v := range h.settings {
			values[k] = v
		}
		return map[string]any{"value": values[params.Key], "found": false}, nil
	case "host/feeds.list":
		return h.feeds, nil
	case "host/articles.list":
		if h.failArticles {
			return nil, &pluginapi.RPCError{Code: -32603}
		}
		h.offsets = append(h.offsets, params.Offset)
		start := min(len(h.articles), params.Offset)
		end := min(len(h.articles), start+params.Limit)
		return h.articles[start:end], nil
	case "host/articles.open":
		h.opened = params.ID
		return nil, nil
	}
	return nil, &pluginapi.RPCError{Code: -32601}
}
func TestRefreshPaginatesAndPreservesPreviousBriefingOnFailure(t *testing.T) {
	now := time.Now()
	host := &hostFixture{feeds: []feed{{ID: 1, Title: "Chosen"}, {ID: 2, Title: "Other"}}}
	pref, _ := json.Marshal(preferences{FeedIDs: []int64{1}, UnreadOnly: true})
	host.stored = pref
	for i := 0; i < 100; i++ {
		host.articles = append(host.articles, article{ID: int64(i + 1), FeedID: 2, PublishedAt: now.Add(-time.Duration(i) * time.Minute)})
	}
	host.articles = append(host.articles, article{ID: 101, FeedID: 1, Title: "Chosen headline", PublishedAt: now.Add(-2 * time.Hour)})
	p := newBriefing()
	connectHost(t, p, host.handle)
	p.refresh(t.Context(), now)
	if len(p.articles) != 1 || p.articles[0].ID != 101 || !reflect.DeepEqual(host.offsets, []int{0, 100}) {
		t.Fatalf("pagination/filtering failed: %+v %v", p.articles, host.offsets)
	}
	p.event(t.Context(), "enter")
	if host.opened != 101 {
		t.Fatal("article did not open in Tide")
	}
	host.failArticles = true
	p.dirty = true
	p.refresh(t.Context(), now)
	if len(p.articles) != 1 || p.status == "" || !p.dirty {
		t.Fatal("failed refresh discarded prior digest or hid failure")
	}
}
func TestFeedSelectionAndUnreadChoicePersist(t *testing.T) {
	now := time.Now()
	host := &hostFixture{feeds: []feed{{ID: 1, Title: "One"}, {ID: 2, Title: "Two"}}, articles: []article{{ID: 1, FeedID: 1, PublishedAt: now}, {ID: 2, FeedID: 2, PublishedAt: now, Read: true}}}
	p := newBriefing()
	connectHost(t, p, host.handle)
	p.refresh(t.Context(), now)
	p.event(t.Context(), "f")
	p.event(t.Context(), " ")
	p.event(t.Context(), "enter")
	var saved preferences
	if json.Unmarshal(host.stored, &saved) != nil || saved.AllFeeds || !reflect.DeepEqual(saved.FeedIDs, []int64{2}) {
		t.Fatal("feed choices not saved")
	}
	p.refresh(t.Context(), now)
	if len(p.articles) != 0 {
		t.Fatal("read article unexpectedly included")
	}
	p.event(t.Context(), "u")
	p.refresh(t.Context(), now)
	if len(p.articles) != 1 || p.articles[0].ID != 2 {
		t.Fatal("read/unread toggle failed")
	}
	// A new plugin process restores the same choices from plugin storage.
	restored := newBriefing()
	connectHost(t, restored, host.handle)
	restored.refresh(t.Context(), now)
	if restored.prefs.UnreadOnly || restored.prefs.AllFeeds || len(restored.articles) != 1 {
		t.Fatal("choices not restored")
	}
	host.failSave = true
	before := p.prefs.UnreadOnly
	p.event(t.Context(), "u")
	if p.prefs.UnreadOnly != before || p.status == "" {
		t.Fatal("failed save changed active preference")
	}
	p.event(t.Context(), "f")
	p.event(t.Context(), "n")
	p.event(t.Context(), "b")
	if p.choosingFeeds || !reflect.DeepEqual(p.prefs.FeedIDs, []int64{2}) {
		t.Fatal("cancel changed feed choices")
	}
}
func TestInvalidSettingsDoNotSilentlyFallBack(t *testing.T) {
	p := newBriefing()
	host := &hostFixture{settings: map[string]string{"lookback_hours": "0"}}
	connectHost(t, p, host.handle)
	p.refresh(t.Context(), time.Now())
	if !strings.Contains(p.status, "Hours to include") || len(host.offsets) > 0 {
		t.Fatal("invalid time window accepted")
	}
}
func TestCanvasIsSafeAndSelectionScrolls(t *testing.T) {
	p := newBriefing()
	p.feeds = []feed{{ID: 1, Title: "Feed\x1b[31m\n悪意"}}
	p.draft = map[int64]bool{1: true}
	for i := 0; i < 50; i++ {
		p.articles = append(p.articles, article{ID: int64(i + 1), FeedID: 1, Title: "Headline " + strings.Repeat("界", 30) + "\x1b\n\t"})
	}
	p.cursor = 49
	for _, size := range []struct{ w, h int }{{80, 24}, {16, 8}, {1, 1}} {
		for _, choose := range []bool{false, true} {
			p.choosingFeeds = choose
			frame := p.render(size.w, size.h)
			raw, _ := json.Marshal(frame)
			var checked plugins.Canvas
			json.Unmarshal(raw, &checked)
			if err := checked.Validate(size.w, size.h); err != nil {
				t.Fatalf("unsafe canvas %dx%d: %v", size.w, size.h, err)
			}
			if !choose && size.h >= 8 {
				found := false
				for _, run := range frame.Runs {
					found = found || run.Reverse
				}
				if !found {
					t.Fatal("selected article is off-screen")
				}
			}
		}
	}
}

func TestRefreshStopsAtScanBudget(t *testing.T) {
	now := time.Now()
	host := &hostFixture{feeds: []feed{{ID: 1, Title: "Busy feed"}}}
	for i := 0; i < 1001; i++ {
		host.articles = append(host.articles, article{ID: int64(i + 1), FeedID: 1, PublishedAt: now.Add(-time.Duration(i) * time.Second)})
	}
	p := newBriefing()
	connectHost(t, p, host.handle)
	p.refresh(t.Context(), now)
	if p.scanned != 1000 || len(host.offsets) != 10 || host.offsets[9] != 900 || len(p.articles) != 5 {
		t.Fatal("scan budget or per-feed limit not respected")
	}
	frame := p.render(120, 24)
	found := false
	for _, run := range frame.Runs {
		found = found || strings.Contains(run.Text, "Scanned newest 1,000")
	}
	if !found {
		t.Fatal("scan limit was hidden from user")
	}
}
