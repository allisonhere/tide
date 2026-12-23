package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
)

// startWithFolders launches a model over database with one feed in folder 10
// and one uncategorized, as a fresh start of the app would.
func startWithFolders(t *testing.T, database *db.DB, cfg config.Config) Model {
	t.Helper()
	m := NewModel(database, cfg, "v1.0.0", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	next, _ = next.(Model).Update(FeedsLoadedMsg{
		Feeds: []db.Feed{
			{ID: 1, Title: "Alpha", URL: "https://example.com/1", FolderID: 10},
			{ID: 2, Title: "Beta", URL: "https://example.com/2"},
		},
		Folders: []db.Folder{{ID: 10, Name: "Tech"}},
	})
	return next.(Model)
}

func toggleFolder(t *testing.T, m Model, folderID int64) Model {
	t.Helper()
	for i, row := range m.sidebarRows {
		if row.kind == rowKindFolder && row.folderID == folderID {
			m.sidebarCursor = i
			next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			return next.(Model)
		}
	}
	t.Fatalf("no row for folder %d", folderID)
	return m
}

func openFolderDB(t *testing.T) *db.DB {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestCollapsedFoldersSurviveRestart(t *testing.T) {
	database := openFolderDB(t)
	cfg := config.DefaultConfig()

	m := startWithFolders(t, database, cfg)
	m = toggleFolder(t, m, 10)
	toggleFolder(t, m, 0)

	m = startWithFolders(t, database, cfg)
	if m.sidebarRowForFeed(1) >= 0 || m.sidebarRowForFeed(2) >= 0 {
		t.Fatalf("both folders should start collapsed, got %+v", m.sidebarRows)
	}

	toggleFolder(t, m, 10)
	m = startWithFolders(t, database, cfg)
	if m.sidebarRowForFeed(1) < 0 || m.sidebarRowForFeed(2) >= 0 {
		t.Fatalf("only Uncategorized should start collapsed, got %+v", m.sidebarRows)
	}
}

func TestRememberFoldersOffStartsExpanded(t *testing.T) {
	database := openFolderDB(t)
	cfg := config.DefaultConfig()
	toggleFolder(t, startWithFolders(t, database, cfg), 10)

	cfg.Display.RememberFolders = false
	m := startWithFolders(t, database, cfg)
	if m.sidebarRowForFeed(1) < 0 {
		t.Fatal("folder should start expanded with the setting off")
	}

	// Turning the setting on saves what is on screen, not the older state.
	m = toggleFolder(t, m, 0)
	m.settings = newSettings(m.cfg, m.settingsUpdateState())
	m.settings.rememberFolders = true
	m.settings.setFocusedPane(settingsPaneSidebar)
	m.overlay = overlaySettings
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	m = startWithFolders(t, database, next.(Model).cfg)
	if m.sidebarRowForFeed(1) < 0 || m.sidebarRowForFeed(2) >= 0 {
		t.Fatalf("only Uncategorized should start collapsed, got %+v", m.sidebarRows)
	}
}
