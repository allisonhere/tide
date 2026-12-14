package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
)

// manyFeeds returns n feeds, the second half of them inside folder 7.
func manyFeeds(n int) ([]db.Feed, []db.Folder) {
	feeds := make([]db.Feed, n)
	for i := range feeds {
		feeds[i] = db.Feed{ID: int64(i + 1), Title: fmt.Sprintf("Feed %02d", i+1), URL: fmt.Sprintf("https://example.com/%d", i+1)}
		if i >= n/2 {
			feeds[i].FolderID = 7
		}
	}
	return feeds, []db.Folder{{ID: 7, Name: "Folder"}}
}

func pressKey(t *testing.T, m Model, key string, times int) Model {
	t.Helper()
	for range times {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		m = next.(Model)
	}
	return m
}

// Issue #17: a feed list taller than the window pushed the status bar and the
// pane's bottom border off screen, and the cursor walked out of view.
func TestFeedsPaneScrollsLongListWithinWindow(t *testing.T) {
	for _, borders := range []bool{true, false} {
		cfg := config.DefaultConfig()
		cfg.Display.ShowPaneBorders = borders
		m := NewModel(nil, cfg, "v1.0.0", false)
		next, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
		m = next.(Model)
		feeds, folders := manyFeeds(60)
		next, _ = m.Update(FeedsLoadedMsg{Feeds: feeds, Folders: folders})
		m = next.(Model)
		m.focused = paneFeeds

		check := func(when string) {
			t.Helper()
			lines := strings.Split(ansi.Strip(m.View()), "\n")
			if len(lines) != m.height {
				t.Fatalf("borders=%v %s: rendered %d lines, want %d", borders, when, len(lines), m.height)
			}
			if !strings.Contains(lines[len(lines)-2], "60 feeds") && !strings.Contains(lines[len(lines)-3], "60 feeds") {
				t.Fatalf("borders=%v %s: feed pane footer is not at the bottom of the pane", borders, when)
			}
			kind, id := m.currentSidebarSelection()
			if kind != rowKindFeed {
				return
			}
			want := fmt.Sprintf("Feed %02d", id)
			if !strings.Contains(strings.Join(lines, "\n"), want) {
				t.Fatalf("borders=%v %s: selected %q is not on screen", borders, when, want)
			}
		}

		check("at top")
		m = pressKey(t, m, "j", 45)
		check("after scrolling down")
		offset := m.sidebarOffset
		if offset == 0 {
			t.Fatalf("borders=%v: expected the sidebar to scroll, offset stayed 0", borders)
		}
		// One step back up stays inside the window, so it must not scroll.
		m = pressKey(t, m, "k", 1)
		if m.sidebarOffset != offset {
			t.Fatalf("borders=%v: moving up inside the window scrolled from %d to %d", borders, offset, m.sidebarOffset)
		}
		m = pressKey(t, m, "j", 100)
		check("at bottom")
		m = pressKey(t, m, "k", 100)
		check("back at top")
		if m.sidebarOffset != 0 {
			t.Fatalf("borders=%v: back at the top, offset is %d", borders, m.sidebarOffset)
		}
	}
}

func TestFeedManagerListScrollsToCursor(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m = next.(Model)
	feeds, folders := manyFeeds(60)
	m.feedManager = NewRemoteFeedManager("Remote", feeds, folders)
	m.overlay = overlayFeedManager

	check := func(when string) {
		t.Helper()
		view := ansi.Strip(m.View())
		if got := strings.Count(view, "\n") + 1; got != m.height {
			t.Fatalf("%s: rendered %d lines, want %d", when, got, m.height)
		}
		want := "FOLDER"
		if row := m.feedManager.selectedFeedRow(); row != nil {
			want = strings.ToUpper(row.Title)
		}
		if !strings.Contains(view, want) {
			t.Fatalf("%s: selected %q is not on screen", when, want)
		}
	}

	check("at top")
	m = pressKey(t, m, "j", 40)
	check("after scrolling down")
	offset := m.feedManager.listOffset
	if offset == 0 {
		t.Fatal("expected the manager list to scroll, offset stayed 0")
	}
	m = pressKey(t, m, "k", 1)
	if m.feedManager.listOffset != offset {
		t.Fatalf("moving up inside the window scrolled from %d to %d", offset, m.feedManager.listOffset)
	}
	m = pressKey(t, m, "j", 100)
	check("at bottom")
	m = pressKey(t, m, "k", 100)
	check("back at top")
}
