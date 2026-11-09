package ui

import (
	"archive/zip"
	"encoding/json"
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
	if !strings.Contains(m.View(), "No matching plugins") {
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
	if !m.pluginManager.updatesOnly || !strings.Contains(m.View(), "UPDATES") || !strings.Contains(m.View(), "1.2.0") {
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
	if m.overlay != overlayPlugins || cmd == nil {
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
	if m.pluginManager.mode != "review" || !strings.Contains(m.View(), "storage") {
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
	if !strings.Contains(m.View(), "Permissions  storage") {
		t.Fatal("installed permission list missing")
	}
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
	if m.overlay != overlayNone {
		t.Fatal("escape did not restore reader")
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
