package ui

import (
	tea "github.com/charmbracelet/bubbletea"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
)

func TestDeliberateInterestActions(t *testing.T) {
	m, d := newArticleFocusTestModel(t, config.DefaultConfig(), nil)
	defer d.Close()
	feed, err := d.AddFeed("https://example.org/feed", "Feed", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.UpsertArticle(db.Article{FeedID: feed, GUID: "learning", Link: "https://example.org/story", Title: "Story", PublishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	articles, err := d.ListArticles(feed)
	if err != nil {
		t.Fatal(err)
	}
	a := articles[0]
	m.filteredArticles = articles
	m.cfg.Display.Browser = "/bin/true"
	m.setArticleStarredCmd(a, true)()
	m.openBrowserCmd(a.Link)()
	evidence, err := d.InterestEvidence(time.Now())
	if err != nil || len(evidence) != 0 {
		t.Fatalf("disabled learning: %v %v", evidence, err)
	}
	m.cfg.AI.LearningEnabled = true
	m.setArticleStarredCmd(a, true)()
	evidence, err = d.InterestEvidence(time.Now())
	if err != nil || len(evidence) != 1 || !evidence[0].Starred {
		t.Fatalf("star: %v %v", evidence, err)
	}
	m.cfg.AI.LearningEnabled = false
	m.setArticleStarredCmd(a, false)()
	evidence, _ = d.InterestEvidence(time.Now())
	if len(evidence) != 0 {
		t.Fatal("unstar retained signal while learning was disabled")
	}
	m.cfg.AI.LearningEnabled = true
	m.cfg.Display.Browser = "/bin/false"
	if _, ok := m.openBrowserCmd(a.Link)().(ErrMsg); !ok {
		t.Fatal("failed browser launch succeeded")
	}
	evidence, _ = d.InterestEvidence(time.Now())
	if len(evidence) != 0 {
		t.Fatal("failed launch recorded")
	}
	m.cfg.Display.Browser = "/bin/true"
	m.openBrowserCmd("https://example.org/unrelated")()
	evidence, _ = d.InterestEvidence(time.Now())
	if len(evidence) != 0 {
		t.Fatal("nonarticle link recorded")
	}
	// Remote articles need no database row for browser learning.
	m.filteredArticles = []db.Article{{ID: 0, Link: "https://remote.org/story", Title: "Remote"}}
	m.openBrowserCmd(m.filteredArticles[0].Link)()
	evidence, err = d.InterestEvidence(time.Now())
	if err != nil || len(evidence) != 1 || evidence[0].URL != "https://remote.org/story" {
		t.Fatalf("browser: %v %v", evidence, err)
	}
}

func TestFocusTopicsChangeGroupFingerprint(t *testing.T) {
	base := "article fingerprint"
	if groupInputFingerprint(base, nil) != base {
		t.Fatal("old cache invalidated without topics")
	}
	if groupInputFingerprint(base, []string{"Linux"}) == base {
		t.Fatal("topics missing from fingerprint")
	}
	if groupInputFingerprint(base, []string{"Linux"}) == groupInputFingerprint(base, []string{"Privacy"}) {
		t.Fatal("changed topics retained fingerprint")
	}
}

func TestSettingsSaveStoresInterestEntries(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	m, d := newArticleFocusTestModel(t, config.DefaultConfig(), nil)
	defer d.Close()
	m.settings = newSettings(m.cfg, m.settingsUpdateState())
	m.settings.interestInputs[0].SetValue("Linux")
	m.settings.interestInputs[1].SetValue("Privacy, linux")
	m.overlay = overlaySettings
	next, _ := m.handleSettings(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(Model)
	saved, err := config.Load()
	if err != nil || len(saved.AI.FocusTopics) != 2 || saved.AI.FocusTopics[0] != "Linux" || saved.AI.FocusTopics[1] != "Privacy" {
		t.Fatalf("saved=%v err=%v", saved.AI.FocusTopics, err)
	}
}
