package ui

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/plugins"
	tea "github.com/charmbracelet/bubbletea"
)

func TestPluginManagerLocalArchiveInstall(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	manifest := plugins.Manifest{ID: "dev.example.archive", Name: "Archive", Description: "A test plugin", Author: "Example", License: "MIT", Version: "1.0.0", APIRange: "1.x", TideRange: ">=0.1.0", Entrypoints: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "run"}, Permissions: []string{"storage"}}
	data, _ := json.Marshal(manifest)
	archivePath := filepath.Join(t.TempDir(), "plugin.zip")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, entry := range []struct {
		name string
		data []byte
		mode os.FileMode
	}{{plugins.ManifestName, data, 0600}, {"run", []byte("binary"), 0700}} {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		header.SetMode(entry.mode)
		out, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	m := NewModel(database, config.DefaultConfig(), "v1.0.0", false)
	m.SetPluginRuntime(nil, plugins.Installer{Root: t.TempDir(), Store: database})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	m = next.(Model)
	m.pluginManager.input.SetValue(archivePath)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.pluginManager.mode != "review" || m.pluginManager.archiveSHA == "" {
		t.Fatal("archive review missing")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(Model)
	next, cmd = m.Update(cmd())
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if len(m.pluginManager.items) != 1 || m.pluginManager.items[0].ID != manifest.ID {
		t.Fatalf("archive install: %+v", m.pluginManager.items)
	}
}

func TestPluginRemoveClearsRetainedVersionsForReinstall(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	root := t.TempDir()
	source := t.TempDir()
	manifest := plugins.Manifest{ID: "dev.example.remove", Name: "Remove", Description: "test", Author: "Example", License: "MIT", Version: "1.0.0", APIRange: "1.x", TideRange: ">=0.1.0", Entrypoints: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "run"}}
	writeManifest := func() {
		data, _ := json.Marshal(manifest)
		if err := os.WriteFile(filepath.Join(source, plugins.ManifestName), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest()
	if err := os.WriteFile(filepath.Join(source, "run"), []byte("binary"), 0700); err != nil {
		t.Fatal(err)
	}
	installer := plugins.Installer{Root: root, Store: database}
	first, err := installer.InstallDirectory(source, plugins.Approval{Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	manifest.Version = "1.1.0"
	writeManifest()
	second, err := installer.InstallDirectory(source, plugins.Approval{Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(database, config.DefaultConfig(), "v1.3.6", false)
	m.SetPluginRuntime(nil, installer)
	msg := m.removePluginCmd(second)().(pluginManagerMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if _, err := os.Stat(filepath.Dir(first.Path)); !os.IsNotExist(err) {
		t.Fatalf("plugin directory survived removal: %v", err)
	}
	if _, err := installer.InstallDirectory(source, plugins.Approval{Confirmed: true}); err != nil {
		t.Fatalf("reinstall failed: %v", err)
	}
}

func TestPluginManagerCatalogKeys(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"plugins":[{"id":"dev.example.demo","name":"Demo","author":"Ada","license":"MIT","category":"News","keywords":["reader"],"permissions":[],"releases":[]}]}`))
	}))
	defer server.Close()
	m := NewModel(database, config.DefaultConfig(), "v1.0.0", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("u")})
	m = next.(Model)
	m.pluginManager.input.SetValue(server.URL)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.pluginManager.mode != "catalog" || !strings.Contains(m.View(), "Demo") {
		t.Fatalf("catalog not displayed: %s", m.View())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	m = next.(Model)
	m.pluginManager.input.SetValue("missing")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if !strings.Contains(m.View(), "No plugins match your search") {
		t.Fatal("catalog search failed")
	}
}

func TestPluginManagerUpdatesView(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := database.SavePlugin(db.PluginInstallation{ID: "dev.example.demo", Version: "1.0.0", Path: t.TempDir(), Enabled: false}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"plugins":[{"id":"dev.example.demo","name":"Demo","author":"Ada","license":"MIT","releases":[{"version":"1.2.0","api_range":"1.x","tide_range":">=1.0.0","artifacts":[{"platform":"` + runtime.GOOS + `/` + runtime.GOARCH + `","url":"https://example.com/demo.zip","sha256":"` + strings.Repeat("a", 64) + `"}]}]}]}`))
	}))
	defer server.Close()
	cfg := config.DefaultConfig()
	cfg.Plugins.RegistryURL = server.URL
	m := NewModel(database, cfg, "v1.3.6", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("U")})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if !m.pluginManager.updatesOnly || !strings.Contains(m.View(), "Plugin updates") || !strings.Contains(m.View(), "1.2.0") {
		t.Fatalf("updates view: %s", m.View())
	}
}

func TestPluginArticleOpenActionSelectsReaderArticle(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	feedID, err := database.AddFeed("https://example.com/feed", "Example", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpsertArticle(db.Article{FeedID: feedID, GUID: "one", Title: "Article"}); err != nil {
		t.Fatal(err)
	}
	articles, err := database.ListArticles(feedID)
	if err != nil || len(articles) != 1 {
		t.Fatalf("articles: %v %v", articles, err)
	}
	m := NewModel(database, config.DefaultConfig(), "v1.3.6", false)
	m.sidebarRows = []sidebarRow{{kind: rowKindFeed, feedID: feedID}}
	m.overlay = overlayPlugins
	next, cmd := m.Update(plugins.UIAction{PluginID: "dev.example.story-threads", ArticleID: articles[0].ID})
	m = next.(Model)
	if cmd == nil || m.overlay != overlayNone || m.pendingArticleID != articles[0].ID || m.focused != paneContent {
		t.Fatalf("article action did not navigate: %+v", m)
	}
}
func TestPluginNotificationActionUsesTideStatus(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "dev", false)
	next, _ := m.Update(plugins.UIAction{PluginID: "dev.example.demo", Notification: "Export complete"})
	m = next.(Model)
	if m.statusMsg != "Export complete" {
		t.Fatalf("notification: %q", m.statusMsg)
	}
}
func TestPluginDeclarativeFocusNavigation(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "dev", false)
	m.pluginManager = pluginManagerState{mode: "view", items: []db.PluginInstallation{{ID: "dev.example.demo", Enabled: true}}, frame: plugins.ViewFrame{Mode: "declarative", Document: plugins.Document{Version: 1, Root: plugins.Component{Type: "column", Children: []plugins.Component{{Type: "button", ID: "one", Text: "One"}, {Type: "button", ID: "two", Text: "Two"}}}}}, focusID: "one"}
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(Model)
	if m.pluginManager.focusID != "two" {
		t.Fatalf("tab focus: %q", m.pluginManager.focusID)
	}
	m.pluginManager.busy = false
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = next.(Model)
	if m.pluginManager.focusID != "one" {
		t.Fatalf("reverse tab focus: %q", m.pluginManager.focusID)
	}
}

func TestPluginManagerLocalInstallAndKeys(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	source := t.TempDir()
	manifest := plugins.Manifest{ID: "dev.example.demo", Name: "Demo", Description: "A test plugin", Author: "Example", License: "MIT", Version: "1.0.0", APIRange: "1.x", TideRange: ">=0.1.0", Entrypoints: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "run"}, Permissions: []string{"storage"}}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(source, plugins.ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "run"), []byte("binary"), 0700); err != nil {
		t.Fatal(err)
	}
	m := NewModel(database, config.DefaultConfig(), "v1.0.0", false)
	m.SetPluginRuntime(nil, plugins.Installer{Root: t.TempDir(), Store: database})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	m = next.(Model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
	m = next.(Model)
	if m.overlay != overlaySettings || m.settings.activeSection != ssPlugins || cmd == nil {
		t.Fatal("P did not open Plugin Manager")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if !strings.Contains(m.View(), "No plugins installed") {
		t.Fatal("empty manager not rendered")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
	m = next.(Model)
	m.pluginManager.input.SetValue(source)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.pluginManager.mode != "review" || !strings.Contains(m.View(), "Save its own data in Tide") {
		t.Fatal("permission review missing")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(Model)
	next, cmd2 := m.Update(cmd())
	m = next.(Model)
	next, _ = m.Update(cmd2())
	m = next.(Model)
	if len(m.pluginManager.items) != 1 || !m.pluginManager.items[0].Enabled {
		t.Fatalf("installed list: %+v", m.pluginManager.items)
	}
	if !strings.Contains(m.View(), "Demo") || strings.Contains(m.View(), "Package  ") {
		t.Fatal("installed plugin should show its friendly name without technical details")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t")})
	m = next.(Model)
	if !strings.Contains(m.View(), "(storage)") {
		t.Fatal("approved permissions missing from technical details")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	exportRoot := t.TempDir()
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = next.(Model)
	m.pluginManager.input.SetValue(exportRoot)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.pluginManager.mode != "export_review" {
		t.Fatal("export root review missing")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	roots, err := database.ListPluginExportRoots(manifest.ID)
	if err != nil || len(roots) != 1 || roots[0] != exportRoot {
		t.Fatalf("export roots: %v %v", roots, err)
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
	m = next.(Model)
	next, cmd2 = m.Update(cmd())
	m = next.(Model)
	next, _ = m.Update(cmd2())
	m = next.(Model)
	if m.pluginManager.items[0].Enabled {
		t.Fatal("disable key failed")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.overlay != overlaySettings || m.settings.focusedPane != settingsPaneSidebar {
		t.Fatal("escape did not return to the Settings sections")
	}
	// q discards Settings, so the test never writes a config file.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m = next.(Model)
	if m.overlay != overlayNone {
		t.Fatal("closing Settings did not restore reader")
	}
}

func TestPluginViewEscapesWithoutChangingArticlePosition(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	m := NewModel(database, config.DefaultConfig(), "v1.0.0", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	m.articleCursor = 3
	m.listOffset = 2
	m.viewport.YOffset = 4
	m.overlay = overlayPlugins
	m.pluginManager = pluginManagerState{mode: "view", items: []db.PluginInstallation{{ID: "dev.example.demo", Enabled: true}}, frame: plugins.ViewFrame{Mode: "declarative", Document: plugins.Document{Version: 1, Root: plugins.Component{Type: "heading", Text: "Plugin dashboard"}}}}
	if !strings.Contains(m.View(), "Plugin dashboard") {
		t.Fatal("plugin-owned view missing")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.pluginManager.mode != "list" || m.articleCursor != 3 || m.listOffset != 2 || m.viewport.YOffset != 4 {
		t.Fatal("return from plugin view changed article state")
	}
}

func TestPluginDiagnosticsNavigation(t *testing.T) {
	m := Model{width: 80, height: 24}
	m.pluginManager.items = []db.PluginInstallation{{ID: "demo"}}
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	m = next.(Model)
	if m.pluginManager.mode != "diagnostics" || !strings.Contains(m.renderPluginManager(), "No diagnostics captured") {
		t.Fatal("logs did not open")
	}
	m.pluginManager.diagnosticLines = []string{"first", "second"}
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	if m.pluginManager.diagnosticOffset != 1 {
		t.Fatal("logs did not scroll")
	}
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.pluginManager.mode != "list" {
		t.Fatal("logs did not close")
	}
}

func TestPluginSecretSettingsMaskAndClearInput(t *testing.T) {
	m := Model{width: 80, height: 24}
	m.pluginManager.mode = "settings"
	m.pluginManager.items = []db.PluginInstallation{{ID: "dev.example.demo"}}
	m.pluginManager.settings = []plugins.SettingValue{{Field: plugins.SettingField{Key: "token", Title: "Access token", Secret: true}, Configured: true}}
	if !strings.Contains(m.renderPluginManager(), "configured") {
		t.Fatal("secret status missing")
	}
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	m.pluginManager.input.SetValue("super-secret-token")
	if strings.Contains(m.renderPluginManager(), "super-secret-token") {
		t.Fatal("secret visible while editing")
	}
	next, cmd := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || m.pluginManager.input.Value() != "" || strings.Contains(m.renderPluginManager(), "super-secret-token") {
		t.Fatal("secret retained after submission")
	}
	m.pluginManager.busy = false
	m.pluginManager.mode = "setting_edit"
	m.pluginManager.input.SetValue("cancelled-secret")
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.pluginManager.input.Value() != "" || m.pluginManager.mode != "settings" {
		t.Fatal("secret retained on cancel")
	}
}

func TestPluginManagerFitsTerminal(t *testing.T) {
	for _, size := range []struct{ width, height int }{{100, 32}, {80, 24}, {40, 12}, {10, 5}, {1, 1}} {
		for _, mode := range []string{"list", "catalog", "settings", "diagnostics"} {
			t.Run(fmt.Sprintf("%s/%dx%d", mode, size.width, size.height), func(t *testing.T) {
				m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
				m.width = size.width
				m.height = size.height
				m.overlay = overlayPlugins
				m.pluginManager.mode = mode
				view := m.View()
				if got := lipgloss.Height(view); got > size.height {
					t.Fatalf("view height %d exceeds terminal height %d; top of screen is clipped", got, size.height)
				}
				if got := lipgloss.Width(view); got > size.width {
					t.Fatalf("view width %d exceeds terminal width %d", got, size.width)
				}
				if size.width >= 12 && size.height >= 5 && !strings.Contains(view, "Plugins") && !strings.Contains(view, "TIDE") && !strings.Contains(view, "Browse") {
					t.Fatal("manager title missing")
				}
			})
		}
	}
}

func TestPluginManagerEntryPointsFitTerminal(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, entry := range []string{"shortcut", "settings"} {
		t.Run(entry, func(t *testing.T) {
			m := NewModel(database, config.DefaultConfig(), "v1.0.0", false)
			next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			m = next.(Model)
			var cmd tea.Cmd
			if entry == "shortcut" {
				next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
				m = next.(Model)
			} else {
				next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("S")})
				m = next.(Model)
				for m.settings.activeSection != ssPlugins {
					next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyDown})
					m = next.(Model)
				}
				next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
				m = next.(Model)
			}
			if m.overlay != overlaySettings || m.settings.activeSection != ssPlugins || cmd == nil {
				t.Fatal("manager did not open inside Settings")
			}
			next, _ = m.Update(cmd())
			m = next.(Model)
			view := m.View()
			if lipgloss.Height(view) != 24 || lipgloss.Width(view) != 80 || !strings.Contains(view, "No plugins installed") {
				t.Fatal("manager frame is blank or exceeds terminal bounds")
			}
		})
	}
}

func TestPluginManagerGuidedAddFlow(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.width = 80
	m.height = 24
	m.overlay = overlayPlugins
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = next.(Model)
	if m.pluginManager.mode != "add_menu" || !strings.Contains(m.View(), "From a folder or ZIP file") {
		t.Fatal("add flow is not discoverable")
	}
	if strings.Contains(m.View(), "registry URL") || strings.Contains(m.View(), "sha256") {
		t.Fatal("technical details in add menu")
	}
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.pluginManager.mode != "path" || !strings.Contains(m.View(), "Enter Review plugin") {
		t.Fatal("menu did not open the folder input")
	}
	if strings.Contains(m.View(), "No plugins installed") {
		t.Fatal("installation form repeated the installed list")
	}
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.pluginManager.mode != "list" {
		t.Fatal("cancel did not return to installed plugins")
	}
}
func TestPluginManagerHomeAndActionsUseFriendlyNames(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.width = 80
	m.height = 24
	m.overlay = overlayPlugins
	id := "dev.example.demo"
	m.pluginManager.items = []db.PluginInstallation{{ID: id, Version: "1.2.3", Path: "/private/package", Enabled: false}}
	m.pluginManager.info = map[string]pluginDisplayInfo{id: {Name: "Friendly Reader", Description: "Organize your articles."}}
	view := m.View()
	if !strings.Contains(view, "Friendly Reader") || !strings.Contains(view, "Organize your articles") {
		t.Fatal("plugin purpose is missing")
	}
	for _, technical := range []string{id, "/private/package", "registry URL", "SHA-256", "rollback"} {
		if strings.Contains(view, technical) {
			t.Fatalf("technical content %q on home", technical)
		}
	}
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.pluginManager.mode != "actions" || !strings.Contains(m.View(), "Turn on") {
		t.Fatal("disabled plugin silently ignored Enter")
	}
	if strings.Contains(m.View(), "Choose export folder") {
		t.Fatal("irrelevant export action")
	}
	// Settings remains reachable without memorising a shortcut.
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, cmd := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || !m.pluginManager.busy {
		t.Fatal("settings menu action failed")
	}
}
func TestPluginReviewKeepsDecisionVisible(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.width = 60
	m.height = 16
	m.overlay = overlayPlugins
	m.pluginManager.mode = "review"
	m.pluginManager.pending = plugins.Manifest{Name: "Reader", Version: "1.0.0", Author: "Ada", Description: "A useful reader.", Permissions: []string{"network", "storage", "settings.read", "settings.write", "secrets.read", "articles.metadata.read", "articles.content.read", "browser.open", "export.write"}}
	view := m.View()
	if !strings.Contains(view, "y Add plugin") || !strings.Contains(view, "n Cancel") {
		t.Fatal("decision controls scrolled out of view")
	}
	if !strings.Contains(view, "Connect to the internet") || strings.Contains(view, "settings.read") {
		t.Fatal("permissions are not explained")
	}
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	if m.pluginManager.flowOffset != 1 {
		t.Fatal("review cannot scroll")
	}
	if lipgloss.Height(m.View()) > 16 {
		t.Fatal("review overflows the terminal")
	}
}

func TestPluginManagerEmptyActionMenuReturnsHome(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.pluginManager.mode = "actions"
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.pluginManager.mode != "list" {
		t.Fatal("empty action menu did not recover")
	}
}
func TestPluginHomeScrollKeepsSelectionVisible(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.width = 80
	m.height = 24
	m.overlay = overlayPlugins
	for i := 0; i < 50; i++ {
		m.pluginManager.items = append(m.pluginManager.items, db.PluginInstallation{ID: fmt.Sprintf("dev.example.plugin-%d", i)})
	}
	m.pluginManager.cursor = 49
	if !strings.Contains(m.View(), "plugin-49") || lipgloss.Height(m.View()) != 24 {
		t.Fatal("selected plugin scrolled out of the terminal")
	}
}

func TestIncludedPluginPickerUsesNormalApproval(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	source := t.TempDir()
	manifest := plugins.Manifest{ID: "dev.example.included", Name: "Included Reader", Description: "A useful reader", Author: "Tide", License: "MIT", Version: "1.0.0", APIRange: "1.x", TideRange: ">=0.1.0", Entrypoints: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "plugin"}}
	data, _ := json.Marshal(manifest)
	os.WriteFile(filepath.Join(source, plugins.ManifestName), data, 0600)
	os.WriteFile(filepath.Join(source, "plugin"), []byte("fixture"), 0700)
	m := NewModel(database, config.DefaultConfig(), "v1.0.0", false)
	m.width = 80
	m.height = 24
	m.overlay = overlayPlugins
	m.SetPluginRuntime(nil, plugins.Installer{Root: t.TempDir(), Store: database})
	m.pluginManager.bundled = []plugins.BundledPlugin{{Path: source, Manifest: manifest}}
	if !strings.Contains(m.View(), "Choose a plugin") {
		t.Fatal("empty state does not offer included plugins")
	}
	next, _ := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = next.(Model)
	if !strings.Contains(m.View(), "Included with Tide") {
		t.Fatal("included plugins not discoverable in Add")
	}
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.pluginManager.mode != "bundled" || !strings.Contains(m.View(), manifest.Name) {
		t.Fatal("included picker missing")
	}
	next, cmd := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.pluginManager.mode != "review" {
		t.Fatal("included plugin bypassed review")
	}
	items, err := database.ListPlugins()
	if err != nil || len(items) != 0 {
		t.Fatal("installed before approval")
	}
	next, cmd = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(Model)
	msg := cmd().(pluginManagerMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	next, cmd = m.Update(msg)
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if len(m.pluginManager.items) != 1 || !strings.Contains(m.View(), manifest.Name) {
		t.Fatal("included plugin was not installed")
	}
}

func TestPluginManagementUsesCenteredModalOverReadingLayout(t *testing.T) {
	for _, mode := range []string{"list", "add_menu", "actions", "advanced", "bundled", "path", "review", "catalog", "settings", "setting_edit", "diagnostics", "details", "remove"} {
		t.Run(mode, func(t *testing.T) {
			m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
			next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			m = next.(Model)
			baseline := strings.Split(ansi.Strip(m.View()), "\n")
			m.overlay = overlayPlugins
			m.pluginManager.mode = mode
			m.pluginManager.items = []db.PluginInstallation{{ID: "dev.example.demo", Version: "1.0.0", Enabled: true}}
			m.pluginManager.info = map[string]pluginDisplayInfo{"dev.example.demo": {Name: "Reader"}}
			view := m.View()
			lines := strings.Split(ansi.Strip(view), "\n")
			if lipgloss.Width(view) != 120 || lipgloss.Height(view) != 40 {
				t.Fatal("modal changed the terminal frame dimensions")
			}
			if lines[0] != baseline[0] || lines[len(lines)-1] != baseline[len(baseline)-1] {
				t.Fatal("reading layout was replaced instead of retained behind the modal")
			}
			if !strings.Contains(ansi.Strip(view), "tide · plugins") {
				t.Fatal("missing TideMail-style titled modal frame")
			}
			width, height := pluginManagementSize(m.width, m.height)
			box := m.renderPluginManagementModal()
			if lipgloss.Width(box) > width+2 || lipgloss.Height(box) > height+2 {
				t.Fatal("modal exceeds its bounded size")
			}
		})
	}
}
func TestPluginWorkspaceUsesCenteredModalOverReadingLayout(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	baseline := strings.Split(ansi.Strip(m.View()), "\n")
	m.overlay = overlayPlugins
	m.pluginManager.mode = "view"
	m.pluginManager.items = []db.PluginInstallation{{ID: "dev.example.dashboard", Enabled: true}}
	m.pluginManager.info = map[string]pluginDisplayInfo{"dev.example.dashboard": {Name: "Daily Briefing"}}
	m.pluginManager.frame = plugins.ViewFrame{Mode: "declarative", Document: plugins.Document{Version: 1, Root: plugins.Component{Type: "heading", Text: "Plugin workspace"}}}
	view := m.View()
	plain := ansi.Strip(view)
	lines := strings.Split(plain, "\n")
	if !strings.Contains(plain, "Plugin workspace") || !strings.Contains(plain, "tide · Daily Briefing") {
		t.Fatal("plugin workspace did not use the titled Tide modal")
	}
	if lipgloss.Width(view) != 120 || lipgloss.Height(view) != 40 || lines[0] != baseline[0] || lines[len(lines)-1] != baseline[len(baseline)-1] {
		t.Fatal("plugin modal replaced or resized the reading layout")
	}
	next, _ = m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.pluginManager.mode != "list" || !strings.Contains(ansi.Strip(m.View()), "tide · plugins") {
		t.Fatal("leaving plugin workspace did not restore modal manager")
	}
}

func TestPluginSettingsViewCapability(t *testing.T) {
	dir := t.TempDir()
	manifest := plugins.Manifest{ID: "dev.example.settings", Name: "Settings", Description: "test", Author: "Example", License: "MIT", Version: "1.0.0", APIRange: "1.x", TideRange: ">=0.1.0", Entrypoints: map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "run"}, Capabilities: []string{"view", "settings.view"}}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, plugins.ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if !pluginHasCapability(db.PluginInstallation{ID: manifest.ID, Path: dir}, "settings.view") {
		t.Fatal("declared plugin settings view was not detected")
	}
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.width, m.height = 100, 32
	m.overlay = overlayPlugins
	m.pluginManager.mode = "list"
	m.pluginManager.items = []db.PluginInstallation{{ID: manifest.ID, Path: dir, Enabled: true}}
	next, cmd := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	m = next.(Model)
	if m.pluginManager.mode != "view" || !m.pluginManager.busy || cmd == nil {
		t.Fatal("plugin-list s did not route into the plugin-owned settings view")
	}
}

func TestHostCredentialPromptMasksAndRestoresWorkspace(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.width = 100
	m.height = 32
	m.overlay = overlayPlugins
	m.pluginManager.mode = "view"
	m.pluginManager.items = []db.PluginInstallation{{ID: "dev.example.demo", Enabled: true}}
	next, _ := m.Update(plugins.UIAction{PluginID: "dev.example.demo", Credential: &plugins.CredentialPrompt{RequestID: "request", Namespace: "calendar", Key: "work", Title: "Work calendar"}})
	m = next.(Model)
	if m.pluginManager.mode != "credential" {
		t.Fatal("credential did not open host modal")
	}
	m.pluginManager.input.SetValue("https://private.invalid/calendar-secret")
	if strings.Contains(m.View(), "calendar-secret") {
		t.Fatal("credential visible in prompt")
	}
	next, cmd := m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.pluginManager.input.Value() != "" || cmd == nil {
		t.Fatal("cancel retained credential")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.pluginManager.mode != "view" || m.pluginManager.credential != nil {
		t.Fatal("cancel failed to restore workspace")
	}
}
func TestViewInvalidationCoalescesWhileBusy(t *testing.T) {
	m := NewModel(nil, config.DefaultConfig(), "v1.0.0", false)
	m.overlay = overlayPlugins
	m.pluginManager.mode = "view"
	m.pluginManager.busy = true
	m.pluginManager.items = []db.PluginInstallation{{ID: "dev.example.demo", Enabled: true}}
	next, _ := m.Update(plugins.UIAction{PluginID: "dev.example.demo", Invalidate: true})
	m = next.(Model)
	if !m.pluginManager.invalidatePending {
		t.Fatal("busy invalidation lost")
	}
	next, cmd := m.handlePluginManagerMsg(pluginManagerMsg{op: "view", seq: 0, frame: plugins.ViewFrame{Mode: "declarative", Document: plugins.Document{Version: 1, Root: plugins.Component{Type: "text", Text: "Updated"}}}})
	m = next.(Model)
	if m.pluginManager.invalidatePending || !m.pluginManager.busy || cmd == nil || m.pluginManager.seq != 1 {
		t.Fatal("pending invalidation did not trigger fresh frame")
	}
}
