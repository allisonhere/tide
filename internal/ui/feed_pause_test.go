package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/allisonhere/tide/internal/db"
)

func pauseKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")} }

// Paused feeds are skipped by every bulk refresh: startup, the heartbeat, F
// and f on a folder all go through the queue.
func TestRefreshQueueSkipsPausedFeeds(t *testing.T) {
	m := refreshTestModel(t, 3, 0)
	m.feeds[0].Paused = true
	m.feeds[1].FolderPaused = true

	m.enqueueRefresh(m.feeds, false)

	if got := len(m.refreshing) + len(m.refreshQueue); got != 1 {
		t.Fatalf("expected only the active feed to be queued, got %d", got)
	}
	if !m.refreshing[3] {
		t.Fatal("expected the active feed to be fetched")
	}
}

func TestAutoRefreshTickSkipsPausedFeeds(t *testing.T) {
	m := refreshTestModel(t, 2, 30)
	m.feeds[0].Paused = true
	now := time.Now()
	m.feeds[0].LastFetched = now.Add(-time.Hour)
	m.feeds[1].LastFetched = now.Add(-time.Hour)

	m.handleAutoRefreshTick()

	if m.refreshing[1] || m.refreshQueued(1) {
		t.Fatal("expected the paused feed to be left alone by the heartbeat")
	}
	if !m.refreshing[2] {
		t.Fatal("expected the stale active feed to be fetched")
	}
}

// f on a single paused feed still fetches it, so a paused feed can be checked
// by hand without resuming it.
func TestRefreshKeyStillFetchesSelectedPausedFeed(t *testing.T) {
	m := refreshTestModel(t, 1, 0)
	m.feeds[0].Paused = true
	m.rebuildSidebar()
	m.focused = paneFeeds
	for i, row := range m.sidebarRows {
		if row.kind == rowKindFeed {
			m.sidebarCursor = i
		}
	}

	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	if cmd == nil || !next.(Model).refreshing[1] {
		t.Fatal("expected f to fetch the selected paused feed")
	}
}

func TestFeedManagerTogglesFeedAndFolderPause(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	folderID, _ := database.AddFolder("News", "")
	feedID, _ := database.AddFeed("https://example.com/feed", "Example", "")

	fm := NewFeedManager(database)
	fm.selectFeed(feedID)
	fm, cmd, _ := fm.Update(pauseKey(), DefaultKeys)
	if cmd == nil {
		t.Fatal("expected p on a feed to pause it")
	}
	msg, ok := cmd().(FeedPauseToggledMsg)
	if !ok || msg.Err != nil || !msg.Paused || msg.FeedID != feedID {
		t.Fatalf("pause feed msg = %+v", msg)
	}
	if got, _ := database.GetFeed(feedID); !got.Paused {
		t.Fatal("feed was not paused in the database")
	}

	fm.reload()
	fm.selectFolder(folderID)
	_, cmd, _ = fm.Update(pauseKey(), DefaultKeys)
	if cmd == nil {
		t.Fatal("expected p on a folder to pause it")
	}
	msg = cmd().(FeedPauseToggledMsg)
	if msg.Err != nil || !msg.Paused || msg.FolderID != folderID {
		t.Fatalf("pause folder msg = %+v", msg)
	}
	folders, _ := database.ListFolders()
	if !folders[0].Paused {
		t.Fatal("folder was not paused in the database")
	}

	// A second p resumes.
	fm.reload()
	fm.selectFeed(feedID)
	_, cmd, _ = fm.Update(pauseKey(), DefaultKeys)
	if msg := cmd().(FeedPauseToggledMsg); msg.Paused {
		t.Fatal("expected a second p to resume the feed")
	}
	if got, _ := database.GetFeed(feedID); got.Paused {
		t.Fatal("feed is still paused in the database")
	}
}

func TestPauseToggledMsgUpdatesOpenFeedManager(t *testing.T) {
	m := refreshTestModel(t, 2, 0)
	m.folders = []db.Folder{{ID: 7, Name: "News"}}
	m.feeds[1].FolderID = 7
	m.feedManager.setData(m.feeds, m.folders)

	next, _ := m.Update(FeedPauseToggledMsg{FolderID: 7, Name: "News", Paused: true})
	fm := next.(Model).feedManager
	if !fm.folders[0].Paused || !fm.feeds[1].FolderPaused || fm.feeds[0].FolderPaused {
		t.Fatalf("folder pause not applied to the open manager: folders %+v feeds %+v", fm.folders, fm.feeds)
	}
	if !strings.Contains(fm.statusMsg, "PAUSED REFRESH: NEWS") {
		t.Fatalf("status = %q", fm.statusMsg)
	}
	if got := refreshStateLine(fm.feeds[1].Paused, fm.feeds[1].FolderPaused); got != "[P] REFRESH: PAUSED BY FOLDER" {
		t.Fatalf("details line = %q", got)
	}
}

func TestSidebarMarksPausedFeedsAndFolders(t *testing.T) {
	m := refreshTestModel(t, 2, 0)
	m.folders = []db.Folder{{ID: 7, Name: "News", Paused: true}}
	m.feeds[0].Paused = true
	m.feeds[1].FolderID = 7
	m.feeds[1].FolderPaused = true

	if row := m.renderSidebarFeedRow(m.feeds[0], false, 40); !strings.Contains(row, "paused") {
		t.Errorf("paused feed row has no marker: %q", row)
	}
	// Feeds in a paused folder are covered by the folder's marker.
	if row := m.renderSidebarFeedRow(m.feeds[1], false, 40); strings.Contains(row, "paused") {
		t.Errorf("feed paused only by its folder should not repeat the marker: %q", row)
	}
	if row := m.renderFolderHeader(7, false, 40); !strings.Contains(row, "paused") {
		t.Errorf("paused folder header has no marker: %q", row)
	}
}
