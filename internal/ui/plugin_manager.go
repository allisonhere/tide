package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/plugins"
)

type pluginManagerState struct {
	items            []db.PluginInstallation
	grants           map[string][]string
	diagnosticLines  []string
	diagnosticOffset int
	cursor           int
	mode             string // list, path, review, remove
	input            textinput.Model
	path             string
	archiveSHA       string
	exportPath       string
	pending          plugins.Manifest
	status           string
	busy             bool
	frame            plugins.ViewFrame
	focusID          string
	seq              int
	catalog          plugins.Registry
	catalogCursor    int
	query            string
	updatesOnly      bool
	selectedRelease  plugins.CatalogRelease
	selectedArtifact plugins.Artifact
	selectedCatalog  plugins.CatalogPlugin
	rollbackTarget   string
	rollbackManifest plugins.Manifest
}
type pluginManagerMsg struct {
	op       string
	items    []db.PluginInstallation
	grants   map[string][]string
	manifest plugins.Manifest
	path     string
	checksum string
	err      error
	frame    plugins.ViewFrame
	seq      int
	catalog  plugins.Registry
}

func (m *Model) SetPluginRuntime(s *plugins.Supervisor, i plugins.Installer) {
	m.pluginSupervisor = s
	m.pluginInstaller = i
}
func (m Model) nextPluginActionCmd() tea.Cmd {
	if m.pluginSupervisor == nil {
		return nil
	}
	actions := m.pluginSupervisor.Actions()
	return func() tea.Msg { return <-actions }
}

func (m Model) loadPluginsCmd() tea.Cmd {
	database := m.db
	return func() tea.Msg {
		items, err := database.ListPlugins()
		if err != nil {
			return pluginManagerMsg{op: "list", err: err}
		}
		grants := make(map[string][]string, len(items))
		for _, item := range items {
			grants[item.ID], err = database.ListPluginPermissions(item.ID)
			if err != nil {
				return pluginManagerMsg{op: "list", err: err}
			}
		}
		return pluginManagerMsg{op: "list", items: items, grants: grants}
	}
}
func (m Model) fetchPluginCatalogCmd(rawURL string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		catalog, err := plugins.FetchRegistry(ctx, rawURL)
		return pluginManagerMsg{op: "catalog", catalog: catalog, err: err}
	}
}
func (m Model) fetchPluginUpdatesCmd(rawURL string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		catalog, err := plugins.FetchRegistry(ctx, rawURL)
		return pluginManagerMsg{op: "updates", catalog: catalog, err: err}
	}
}
func (s pluginManagerState) catalogMatches(tideVersion string) []plugins.CatalogPlugin {
	matches := plugins.SearchCatalog(s.catalog, s.query)
	if !s.updatesOnly {
		return matches
	}
	installed := map[string]string{}
	for _, item := range s.items {
		installed[item.ID] = item.Version
	}
	return plugins.AvailableUpdates(plugins.Registry{Version: 1, Plugins: matches}, installed, tideVersion)
}
func (m Model) inspectGitHubPluginCmd(rawURL string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		plugin, err := plugins.ResolveGitHubPlugin(ctx, rawURL)
		return pluginManagerMsg{op: "github", catalog: plugins.Registry{Version: 1, Plugins: []plugins.CatalogPlugin{plugin}}, err: err}
	}
}
func (m Model) saveRegistryAndFetchCmd() tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		if err := config.Save(cfg); err != nil {
			return pluginManagerMsg{op: "catalog", err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		catalog, err := plugins.FetchRegistry(ctx, cfg.Plugins.RegistryURL)
		return pluginManagerMsg{op: "catalog", catalog: catalog, err: err}
	}
}
func (m Model) installCatalogPluginCmd(selected plugins.CatalogPlugin, release plugins.CatalogRelease, artifact plugins.Artifact) tea.Cmd {
	installer := m.pluginInstaller
	database := m.db
	supervisor := m.pluginSupervisor
	return func() tea.Msg {
		var previous *db.PluginInstallation
		items, err := database.ListPlugins()
		if err != nil {
			return pluginManagerMsg{op: "install", err: err}
		}
		for _, item := range items {
			if item.ID == selected.ID {
				copy := item
				previous = &copy
				break
			}
		}
		if previous != nil && supervisor != nil {
			supervisor.Stop(previous.ID)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		installed, err := installer.InstallArtifact(ctx, artifact, selected.ID, release.Version, plugins.Approval{Confirmed: true, Permissions: selected.Permissions})
		if err != nil && previous != nil && previous.Enabled && supervisor != nil {
			supervisor.Start(*previous)
		}
		if err == nil && installed.Enabled && supervisor != nil {
			supervisor.Start(installed)
		}
		return pluginManagerMsg{op: "install", err: err}
	}
}
func (m Model) inspectPluginCmd(path string) tea.Cmd {
	return func() tea.Msg {
		if strings.EqualFold(filepath.Ext(path), ".zip") {
			manifest, checksum, err := plugins.InspectArchiveFile(path)
			return pluginManagerMsg{op: "inspect", manifest: manifest, path: path, checksum: checksum, err: err}
		}
		manifest, err := plugins.ReadManifest(path)
		return pluginManagerMsg{op: "inspect", manifest: manifest, path: path, err: err}
	}
}
func (m Model) inspectRollbackCmd(p db.PluginInstallation) tea.Cmd {
	root := m.pluginInstaller.Root
	return func() tea.Msg {
		entries, err := os.ReadDir(filepath.Join(root, p.ID))
		if err != nil {
			return pluginManagerMsg{op: "rollback_inspect", err: err}
		}
		var versions []string
		for _, entry := range entries {
			if entry.IsDir() && entry.Name() != p.Version && !strings.HasPrefix(entry.Name(), ".") {
				versions = append(versions, entry.Name())
			}
		}
		if len(versions) == 0 {
			return pluginManagerMsg{op: "rollback_inspect", err: fmt.Errorf("no previous package version available")}
		}
		sort.Slice(versions, func(i, j int) bool { return versions[i] > versions[j] })
		target := versions[0]
		manifest, err := plugins.ReadManifest(filepath.Join(root, p.ID, target))
		return pluginManagerMsg{op: "rollback_inspect", manifest: manifest, path: target, err: err}
	}
}
func (m Model) rollbackPluginCmd(p db.PluginInstallation, version string, manifest plugins.Manifest) tea.Cmd {
	installer := m.pluginInstaller
	supervisor := m.pluginSupervisor
	return func() tea.Msg {
		if supervisor != nil {
			supervisor.Stop(p.ID)
		}
		activated, err := installer.Rollback(p, version, plugins.Approval{Confirmed: true, Permissions: manifest.Permissions})
		if err != nil && p.Enabled && supervisor != nil {
			supervisor.Start(p)
		}
		if err == nil && activated.Enabled && supervisor != nil {
			supervisor.Start(activated)
		}
		return pluginManagerMsg{op: "rollback", err: err}
	}
}
func (m Model) inspectExportRootCmd(path string) tea.Cmd {
	return func() tea.Msg {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			var info os.FileInfo
			info, err = os.Stat(resolved)
			if err == nil && !info.IsDir() {
				err = fmt.Errorf("export root must be a directory")
			}
		}
		return pluginManagerMsg{op: "export_inspect", path: resolved, err: err}
	}
}
func (m Model) approveExportRootCmd(id, path string) tea.Cmd {
	database := m.db
	return func() tea.Msg {
		err := database.AddPluginExportRoot(id, path)
		return pluginManagerMsg{op: "export_approve", err: err}
	}
}
func (m Model) installPluginCmd(path string, manifest plugins.Manifest, archiveSHA string) tea.Cmd {
	installer := m.pluginInstaller
	database := m.db
	supervisor := m.pluginSupervisor
	return func() tea.Msg {
		var previous *db.PluginInstallation
		items, err := database.ListPlugins()
		if err != nil {
			return pluginManagerMsg{op: "install", err: err}
		}
		for _, item := range items {
			if item.ID == manifest.ID {
				copy := item
				previous = &copy
				break
			}
		}
		if previous != nil && supervisor != nil {
			supervisor.Stop(previous.ID)
		}
		approval := plugins.Approval{Confirmed: true, Permissions: manifest.Permissions}
		var installed db.PluginInstallation
		if archiveSHA != "" {
			installed, err = installer.InstallArchiveFile(path, archiveSHA, manifest.ID, manifest.Version, approval)
		} else {
			installed, err = installer.InstallDirectory(path, approval)
		}
		if err != nil && previous != nil && previous.Enabled && supervisor != nil {
			supervisor.Start(*previous)
		}
		if err == nil && installed.Enabled && supervisor != nil {
			supervisor.Start(installed)
		}
		return pluginManagerMsg{op: "install", err: err}
	}
}
func (m Model) togglePluginCmd(p db.PluginInstallation) tea.Cmd {
	database := m.db
	supervisor := m.pluginSupervisor
	return func() tea.Msg {
		enable := !p.Enabled
		if err := database.SetPluginEnabled(p.ID, enable); err != nil {
			return pluginManagerMsg{op: "toggle", err: err}
		}
		if supervisor != nil {
			if enable {
				p.Enabled = true
				supervisor.Start(p)
			} else {
				supervisor.Stop(p.ID)
			}
		}
		return pluginManagerMsg{op: "toggle"}
	}
}
func (m Model) removePluginCmd(p db.PluginInstallation) tea.Cmd {
	database := m.db
	supervisor := m.pluginSupervisor
	root := m.pluginInstaller.Root
	return func() tea.Msg {
		if root == "" {
			return pluginManagerMsg{op: "remove", err: fmt.Errorf("plugin root unavailable")}
		}
		rel, err := filepath.Rel(root, p.Path)
		parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
		if err != nil || len(parts) != 2 || parts[0] != p.ID || parts[1] != p.Version {
			return pluginManagerMsg{op: "remove", err: fmt.Errorf("installed path outside plugin root")}
		}
		packageRoot := filepath.Join(root, p.ID)
		stage, err := os.MkdirTemp(root, ".removing-")
		if err != nil {
			return pluginManagerMsg{op: "remove", err: err}
		}
		stagedPackage := filepath.Join(stage, "package")
		if supervisor != nil {
			supervisor.Stop(p.ID)
		}
		if err := os.Rename(packageRoot, stagedPackage); err != nil {
			_ = os.RemoveAll(stage)
			if supervisor != nil && p.Enabled {
				supervisor.Start(p)
			}
			return pluginManagerMsg{op: "remove", err: err}
		}
		if err := database.RemovePlugin(p.ID); err != nil {
			_ = os.Rename(stagedPackage, packageRoot)
			_ = os.RemoveAll(stage)
			if supervisor != nil && p.Enabled {
				supervisor.Start(p)
			}
			return pluginManagerMsg{op: "remove", err: err}
		}
		if err := os.RemoveAll(stage); err != nil {
			return pluginManagerMsg{op: "remove", err: err}
		}
		return pluginManagerMsg{op: "remove"}
	}
}
func (m Model) renderPluginViewCmd(id string, seq int, event string) tea.Cmd {
	supervisor := m.pluginSupervisor
	database := m.db
	width, height := max(1, m.width-4), max(1, m.height-4)
	theme := m.styles.Theme.Name
	articleID := m.contentArticleID
	if articleID == 0 && len(m.filteredArticles) > 0 && m.articleCursor < len(m.filteredArticles) {
		articleID = m.filteredArticles[m.articleCursor].ID
	}
	selectedText := ""
	focusID := m.pluginManager.focusID
	if m.selectionActive() {
		selectedText = m.contentSelectionText()
		runes := []rune(selectedText)
		if len(runes) > 16384 {
			selectedText = string(runes[:16384])
		}
	}
	return func() tea.Msg {
		if supervisor == nil {
			return pluginManagerMsg{op: "view", seq: seq, err: fmt.Errorf("plugin runtime unavailable")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if event != "" {
			if err := supervisor.Call(ctx, id, "view/event", map[string]any{"key": event, "focused_id": focusID, "width": width, "height": height, "theme": theme}, nil); err != nil {
				return pluginManagerMsg{op: "view", seq: seq, err: err}
			}
		}
		if selectedText != "" {
			grants, err := database.ListPluginPermissions(id)
			if err != nil || !slices.Contains(grants, "articles.selection.read") {
				selectedText = ""
			}
		}
		var frame plugins.ViewFrame
		err := supervisor.Call(ctx, id, "view/render", map[string]any{"width": width, "height": height, "theme": theme, "article_id": articleID, "selection": selectedText}, &frame)
		return pluginManagerMsg{op: "view", seq: seq, frame: frame, err: err}
	}
}
func (m Model) handlePluginManagerMsg(msg pluginManagerMsg) (tea.Model, tea.Cmd) {
	m.pluginManager.busy = false
	if msg.err != nil {
		m.pluginManager.status = msg.err.Error()
		return m, nil
	}
	switch msg.op {
	case "catalog":
		m.pluginManager.catalog = msg.catalog
		m.pluginManager.catalogCursor = 0
		m.pluginManager.updatesOnly = false
		m.pluginManager.mode = "catalog"
		m.pluginManager.status = fmt.Sprintf("%d plugins in registry", len(msg.catalog.Plugins))
	case "updates":
		m.pluginManager.catalog = msg.catalog
		m.pluginManager.catalogCursor = 0
		m.pluginManager.updatesOnly = true
		m.pluginManager.mode = "catalog"
		m.pluginManager.status = fmt.Sprintf("%d compatible updates", len(m.pluginManager.catalogMatches(m.currentVersion)))
	case "github":
		p := msg.catalog.Plugins[0]
		release, artifact, ok := p.CompatibleArtifact(m.currentVersion)
		if !ok {
			m.pluginManager.status = "No compatible GitHub release artifact"
			return m, nil
		}
		m.pluginManager.catalog = msg.catalog
		m.pluginManager.selectedCatalog = p
		m.pluginManager.selectedRelease = release
		m.pluginManager.selectedArtifact = artifact
		m.pluginManager.mode = "catalog_review"
		m.pluginManager.status = "Review this GitHub release before installation"
	case "rollback_inspect":
		m.pluginManager.rollbackTarget = msg.path
		m.pluginManager.rollbackManifest = msg.manifest
		m.pluginManager.mode = "rollback_review"
		m.pluginManager.status = "Review previous package permissions before rollback"
	case "view":
		if msg.seq != m.pluginManager.seq {
			return m, nil
		}
		if msg.err == nil {
			if msg.frame.Mode == "declarative" {
				if err := msg.frame.Document.Validate(); err != nil {
					m.pluginManager.status = err.Error()
					return m, nil
				}
				ids := msg.frame.Document.FocusableIDs()
				if !slices.Contains(ids, m.pluginManager.focusID) {
					m.pluginManager.focusID = ""
					if len(ids) > 0 {
						m.pluginManager.focusID = ids[0]
					}
				}
			} else {
				m.pluginManager.focusID = ""
			}
			m.pluginManager.frame = msg.frame
			m.pluginManager.status = ""
		} else {
			m.pluginManager.status = msg.err.Error()
		}
		return m, nil
	case "list":
		m.pluginManager.items = msg.items
		m.pluginManager.grants = msg.grants
		if m.pluginManager.cursor >= len(msg.items) {
			m.pluginManager.cursor = max(0, len(msg.items)-1)
		}
	case "inspect":
		m.pluginManager.pending = msg.manifest
		m.pluginManager.path = msg.path
		m.pluginManager.archiveSHA = msg.checksum
		m.pluginManager.mode = "review"
		m.pluginManager.status = "Review permissions before installing"
	case "export_inspect":
		m.pluginManager.exportPath = msg.path
		m.pluginManager.mode = "export_review"
		m.pluginManager.status = "Review the directory before granting write access"
	case "export_approve":
		m.pluginManager.mode = "list"
		m.pluginManager.status = "Export directory approved"
	case "install", "toggle", "remove", "rollback":
		m.pluginManager.mode = "list"
		m.pluginManager.status = msg.op + " complete"
		return m, m.loadPluginsCmd()
	}
	return m, nil
}
func (m Model) handlePluginManagerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := &m.pluginManager
	if s.busy {
		if msg.String() == "esc" {
			m.overlay = overlayNone
		}
		return m, nil
	}
	switch s.mode {
	case "view":
		switch msg.String() {
		case "esc", "P":
			s.mode = "list"
			s.status = ""
			return m, nil
		case "ctrl+c":
			return m, tea.Quit
		case "S":
			m.settings = newSettings(m.cfg, m.settingsUpdateState())
			m.overlay = overlaySettings
			return m, nil
		}
		if s.frame.Mode == "declarative" && (msg.String() == "tab" || msg.String() == "shift+tab") {
			ids := s.frame.Document.FocusableIDs()
			if len(ids) > 0 {
				idx := slices.Index(ids, s.focusID)
				if idx < 0 {
					idx = 0
				}
				if msg.String() == "tab" {
					idx = (idx + 1) % len(ids)
				} else {
					idx = (idx - 1 + len(ids)) % len(ids)
				}
				s.focusID = ids[idx]
			}
		}
		if s.cursor >= len(s.items) {
			s.mode = "list"
			return m, nil
		}
		s.seq++
		s.busy = true
		return m, m.renderPluginViewCmd(s.items[s.cursor].ID, s.seq, msg.String())
	case "path":
		if msg.String() == "esc" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "enter" {
			path := strings.TrimSpace(s.input.Value())
			if path == "" {
				s.status = "Enter a local plugin directory"
				return m, nil
			}
			s.busy = true
			return m, m.inspectPluginCmd(path)
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "diagnostics":
		switch msg.String() {
		case "esc":
			s.mode = "list"
		case "j", "down":
			s.diagnosticOffset = min(max(0, len(s.diagnosticLines)-1), s.diagnosticOffset+1)
		case "k", "up":
			s.diagnosticOffset = max(0, s.diagnosticOffset-1)
		case "r":
			if m.pluginSupervisor != nil && s.cursor < len(s.items) {
				s.diagnosticLines = strings.Split(m.pluginSupervisor.Diagnostics(s.items[s.cursor].ID), "\n")
				s.diagnosticOffset = 0
			}
		}
		return m, nil
	case "registry_url":
		if msg.String() == "esc" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "enter" {
			rawURL := strings.TrimSpace(s.input.Value())
			if rawURL == "" {
				s.status = "Enter a registry URL"
				return m, nil
			}
			m.cfg.Plugins.RegistryURL = rawURL
			s.busy = true
			return m, m.saveRegistryAndFetchCmd()
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "github_url":
		if msg.String() == "esc" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "enter" {
			s.busy = true
			return m, m.inspectGitHubPluginCmd(strings.TrimSpace(s.input.Value()))
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "rollback_review":
		if msg.String() == "esc" || msg.String() == "n" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "y" && s.cursor < len(s.items) {
			s.busy = true
			return m, m.rollbackPluginCmd(s.items[s.cursor], s.rollbackTarget, s.rollbackManifest)
		}
		return m, nil
	case "catalog_search":
		if msg.String() == "esc" {
			s.mode = "catalog"
			return m, nil
		}
		if msg.String() == "enter" {
			s.query = strings.TrimSpace(s.input.Value())
			s.catalogCursor = 0
			s.mode = "catalog"
			return m, nil
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "catalog_review":
		if msg.String() == "esc" || msg.String() == "n" {
			s.mode = "catalog"
			return m, nil
		}
		if msg.String() == "y" {
			s.busy = true
			return m, m.installCatalogPluginCmd(s.selectedCatalog, s.selectedRelease, s.selectedArtifact)
		}
		return m, nil
	case "catalog":
		matches := s.catalogMatches(m.currentVersion)
		switch msg.String() {
		case "esc":
			s.mode = "list"
		case "j", "down":
			if s.catalogCursor < len(matches)-1 {
				s.catalogCursor++
			}
		case "k", "up":
			if s.catalogCursor > 0 {
				s.catalogCursor--
			}
		case "/":
			s.input = textinput.New()
			s.input.Placeholder = "Search plugins"
			s.input.SetValue(s.query)
			s.input.Focus()
			s.mode = "catalog_search"
		case "enter":
			if s.catalogCursor < len(matches) {
				selected := matches[s.catalogCursor]
				release, artifact, ok := selected.CompatibleArtifact(m.currentVersion)
				if !ok {
					s.status = "No compatible artifact for this platform/API"
				} else {
					s.selectedCatalog = selected
					s.selectedRelease = release
					s.selectedArtifact = artifact
					s.mode = "catalog_review"
				}
			}
		}
		return m, nil
	case "export_path":
		if msg.String() == "esc" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "enter" {
			path := strings.TrimSpace(s.input.Value())
			if path == "" {
				s.status = "Enter an existing directory"
				return m, nil
			}
			s.busy = true
			return m, m.inspectExportRootCmd(path)
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "export_review":
		if msg.String() == "esc" || msg.String() == "n" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "y" && s.cursor < len(s.items) {
			s.busy = true
			return m, m.approveExportRootCmd(s.items[s.cursor].ID, s.exportPath)
		}
		return m, nil
	case "review":
		if msg.String() == "esc" || msg.String() == "n" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "y" {
			s.busy = true
			return m, m.installPluginCmd(s.path, s.pending, s.archiveSHA)
		}
		return m, nil
	case "remove":
		if msg.String() == "esc" || msg.String() == "n" {
			s.mode = "list"
			return m, nil
		}
		if msg.String() == "y" && s.cursor < len(s.items) {
			s.busy = true
			return m, m.removePluginCmd(s.items[s.cursor])
		}
		return m, nil
	}
	switch msg.String() {
	case "esc", "P":
		m.overlay = overlayNone
	case "j", "down":
		if s.cursor < len(s.items)-1 {
			s.cursor++
		}
	case "k", "up":
		if s.cursor > 0 {
			s.cursor--
		}
	case "l":
		if s.cursor < len(s.items) {
			text := ""
			if m.pluginSupervisor != nil {
				text = m.pluginSupervisor.Diagnostics(s.items[s.cursor].ID)
			}
			s.diagnosticLines = strings.Split(text, "\n")
			s.diagnosticOffset = 0
			s.mode = "diagnostics"
		}
	case "i":
		s.input = textinput.New()
		s.input.Placeholder = "/path/to/plugin"
		s.input.Width = max(20, min(60, m.width-8))
		s.input.Focus()
		s.mode = "path"
		s.status = "Install from a local plugin directory or ZIP"
	case "c":
		if m.cfg.Plugins.RegistryURL == "" {
			s.status = "Set a registry URL with u"
			return m, nil
		}
		s.busy = true
		return m, m.fetchPluginCatalogCmd(m.cfg.Plugins.RegistryURL)
	case "U":
		if m.cfg.Plugins.RegistryURL == "" {
			s.status = "Set a registry URL with u"
			return m, nil
		}
		s.busy = true
		return m, m.fetchPluginUpdatesCmd(m.cfg.Plugins.RegistryURL)
	case "u":
		s.input = textinput.New()
		s.input.Placeholder = "https://registry.example/plugins.json"
		s.input.SetValue(m.cfg.Plugins.RegistryURL)
		s.input.Focus()
		s.mode = "registry_url"
		s.status = "Registry URL"
	case "h":
		s.input = textinput.New()
		s.input.Placeholder = "https://github.com/owner/repository"
		s.input.Focus()
		s.mode = "github_url"
		s.status = "Inspect a published GitHub plugin release"
	case "b":
		if s.cursor < len(s.items) {
			s.busy = true
			return m, m.inspectRollbackCmd(s.items[s.cursor])
		}
	case "g":
		if s.cursor < len(s.items) {
			s.input = textinput.New()
			s.input.Placeholder = "/path/to/vault"
			s.input.Width = max(20, min(60, m.width-8))
			s.input.Focus()
			s.mode = "export_path"
			s.status = "Approve an export directory for " + s.items[s.cursor].ID
		}
	case "e", " ":
		if s.cursor < len(s.items) {
			s.busy = true
			return m, m.togglePluginCmd(s.items[s.cursor])
		}
	case "d":
		if s.cursor < len(s.items) {
			s.mode = "remove"
		}
	case "r":
		s.busy = true
		return m, m.loadPluginsCmd()
	case "enter":
		if s.cursor < len(s.items) && s.items[s.cursor].Enabled {
			s.mode = "view"
			s.focusID = ""
			s.seq++
			s.busy = true
			return m, m.renderPluginViewCmd(s.items[s.cursor].ID, s.seq, "")
		}
	}
	return m, nil
}
func (m Model) renderPluginManager() string {
	s := m.pluginManager
	if s.mode == "diagnostics" {
		lines := []string{"TIDE  /  PLUGIN DIAGNOSTICS", "j/k scroll  ·  r refresh  ·  Esc back", ""}
		if len(s.diagnosticLines) == 0 || (len(s.diagnosticLines) == 1 && s.diagnosticLines[0] == "") {
			lines = append(lines, "No diagnostics captured.")
		} else {
			offset := min(s.diagnosticOffset, len(s.diagnosticLines)-1)
			lines = append(lines, s.diagnosticLines[offset:]...)
		}
		return clampView(strings.Join(lines, "\n"), max(1, m.width-4), max(1, m.height-2), m.styles.Theme.Bg)
	}
	if s.mode == "view" {
		return m.renderPluginView()
	}
	if strings.HasPrefix(s.mode, "catalog") {
		return m.renderPluginCatalog()
	}
	bg, fg, accent := m.styles.Theme.Bg, m.styles.Theme.Fg, m.styles.Theme.BorderFocus
	if accent == "" {
		accent = fg
	}
	heading := lipgloss.NewStyle().Foreground(accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(m.styles.Theme.Dimmed)
	var lines []string
	lines = append(lines, heading.Render("TIDE  /  PLUGINS"), dim.Render("Installed   ·   c discover  ·   U updates  ·   h GitHub  ·   u registry URL"), "")
	if len(s.items) == 0 {
		lines = append(lines, "No plugins installed.", "")
	}
	for idx, p := range s.items {
		mark := "  "
		if idx == s.cursor {
			mark = "› "
		}
		state := "disabled"
		if p.Enabled {
			state = "enabled"
		}
		row := fmt.Sprintf("%s%-38s  %-12s  %s", mark, p.ID, p.Version, state)
		if idx == s.cursor {
			row = heading.Render(row)
		}
		lines = append(lines, row)
	}
	if len(s.items) > 0 && s.cursor < len(s.items) {
		p := s.items[s.cursor]
		lines = append(lines, "", heading.Render("DETAILS"), "Package  "+p.Path, "Installed  "+p.InstalledAt.Format("2006-01-02"))
		permissions := strings.Join(s.grants[p.ID], ", ")
		if permissions == "" {
			permissions = "none"
		}
		lines = append(lines, "Permissions  "+permissions)
		if m.pluginSupervisor != nil {
			for _, state := range m.pluginSupervisor.States() {
				if state.ID == p.ID {
					lines = append(lines, fmt.Sprintf("Runtime  %s   Restarts  %d", state.Status, state.Restarts))
					if !state.LastStarted.IsZero() {
						lines = append(lines, "Last started  "+state.LastStarted.Format("2006-01-02 15:04:05"))
					}
					break
				}
			}
		}
		if p.LastError != "" {
			lines = append(lines, "Error  "+p.LastError)
		}
	}
	lines = append(lines, "")
	switch s.mode {
	case "path":
		lines = append(lines, heading.Render("LOCAL DIRECTORY OR ZIP"), s.input.View(), "Enter inspect  ·  Esc cancel")
	case "registry_url":
		lines = append(lines, heading.Render("REGISTRY URL"), s.input.View(), "Enter save and browse  ·  Esc cancel")
	case "github_url":
		lines = append(lines, heading.Render("GITHUB REPOSITORY"), s.input.View(), "Enter inspect published release  ·  Esc cancel")
	case "rollback_review":
		lines = append(lines, heading.Render("ROLL BACK TO "+s.rollbackTarget+"?"), "Plugin  "+s.rollbackManifest.Name, "Permissions  "+strings.Join(s.rollbackManifest.Permissions, ", "), "y activate previous package  ·  n cancel")
	case "export_path":
		lines = append(lines, heading.Render("EXPORT DIRECTORY"), s.input.View(), "Enter inspect  ·  Esc cancel")
	case "export_review":
		lines = append(lines, heading.Render("APPROVE EXPORT DIRECTORY?"), s.exportPath, "This plugin can create Markdown files anywhere beneath this directory.", "y approve  ·  n cancel")
	case "review":
		lines = append(lines, heading.Render("INSTALL "+s.pending.Name+"  "+s.pending.Version), s.pending.Description, "Author  "+s.pending.Author, "License  "+s.pending.License, "Permissions  "+strings.Join(s.pending.Permissions, ", "), "Native plugins run as your user; permissions only limit Tide API access.", "y approve and install  ·  n cancel")
		if s.archiveSHA != "" {
			lines = append(lines, "ZIP SHA-256  "+s.archiveSHA)
		}
	case "remove":
		lines = append(lines, heading.Render("REMOVE PLUGIN AND DATA?"), "y remove  ·  n cancel")
	default:
		lines = append(lines, dim.Render("c discover  ·  U updates  ·  h GitHub  ·  u registry  ·  i local  ·  b rollback  ·  g export path  ·  e enable/disable  ·  d remove  ·  l logs  ·  r reload  ·  Esc close"))
	}
	if s.status != "" {
		lines = append(lines, "", s.status)
	}
	if s.busy {
		lines = append(lines, "Working…")
	}
	content := strings.Join(lines, "\n")
	content = clampView(content, max(1, m.width-4), max(1, m.height-2), bg)
	return lipgloss.NewStyle().Width(max(1, m.width-4)).Height(max(1, m.height-2)).Background(bg).Foreground(fg).Padding(1, 2).Render(content)
}
func (m Model) renderPluginCatalog() string {
	s := m.pluginManager
	bg, fg, accent := m.styles.Theme.Bg, m.styles.Theme.Fg, m.styles.Theme.BorderFocus
	if accent == "" {
		accent = fg
	}
	heading := lipgloss.NewStyle().Foreground(accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(m.styles.Theme.Dimmed)
	title := "TIDE  /  DISCOVER"
	if s.updatesOnly {
		title = "TIDE  /  UPDATES"
	}
	lines := []string{heading.Render(title), dim.Render("Registry  " + m.cfg.Plugins.RegistryURL), ""}
	if s.mode == "catalog_search" {
		lines = append(lines, "Search: "+s.input.View(), "")
	} else {
		lines = append(lines, "Search: "+s.query, "")
	}
	matches := s.catalogMatches(m.currentVersion)
	if len(matches) == 0 {
		lines = append(lines, "No matching plugins")
	}
	for idx, p := range matches {
		prefix := "  "
		if idx == s.catalogCursor {
			prefix = "› "
		}
		trust := "community"
		if p.Official {
			trust = "official (registry)"
		}
		release, _, compatible := p.CompatibleArtifact(m.currentVersion)
		version := "—"
		if compatible {
			version = release.Version
		}
		row := fmt.Sprintf("%s%-28s  %-10s  %-20s  %s", prefix, p.Name, version, p.Category, trust)
		if idx == s.catalogCursor {
			row = heading.Render(row)
		}
		lines = append(lines, row)
	}
	if s.catalogCursor < len(matches) {
		p := matches[s.catalogCursor]
		lines = append(lines, "", heading.Render(p.Name), p.Description, "Author  "+p.Author+"   License  "+p.License, "Permissions  "+strings.Join(p.Permissions, ", "))
	}
	if s.mode == "catalog_review" {
		p := s.selectedCatalog
		lines = append(lines, "", heading.Render("INSTALL "+p.Name+"  "+s.selectedRelease.Version), "Artifact  "+s.selectedArtifact.URL, "SHA-256  "+s.selectedArtifact.SHA256, "Changelog  "+strings.ReplaceAll(s.selectedRelease.Changelog, "\n", "  ↵  "), "Requested permissions  "+strings.Join(p.Permissions, ", "), "Native plugins run as your user; API grants are not an OS sandbox.", "y approve and install  ·  n cancel")
	} else {
		lines = append(lines, "", dim.Render("/ search  ·  Enter inspect/install  ·  j/k navigate  ·  Esc installed"))
	}
	if s.status != "" {
		lines = append(lines, "", s.status)
	}
	if s.busy {
		lines = append(lines, "Working…")
	}
	content := clampView(strings.Join(lines, "\n"), max(1, m.width-4), max(1, m.height-2), bg)
	return lipgloss.NewStyle().Width(max(1, m.width-4)).Height(max(1, m.height-2)).Background(bg).Foreground(fg).Padding(1, 2).Render(content)
}
func (m Model) renderPluginView() string {
	s := m.pluginManager
	bg, fg, accent := m.styles.Theme.Bg, m.styles.Theme.Fg, m.styles.Theme.BorderFocus
	width, height := max(1, m.width-4), max(1, m.height-4)
	var body string
	var err error
	switch s.frame.Mode {
	case "declarative":
		body, err = plugins.RenderDocumentFocused(s.frame.Document, width, fg, bg, accent, s.focusID)
	case "canvas":
		body, err = plugins.RenderCanvas(s.frame.Canvas, width, height, fg, bg)
	default:
		err = fmt.Errorf("plugin has not rendered a supported view")
	}
	if err != nil {
		body = err.Error()
	}
	if s.status != "" {
		body = s.status + "\n" + body
	}
	footer := "Esc exit view  ·  S settings  ·  Ctrl+C quit"
	if s.cursor < len(s.items) {
		footer = s.items[s.cursor].ID + "  ·  " + footer
	}
	frame := body + "\n" + footer
	frame = clampView(frame, m.width, m.height, bg)
	return lipgloss.NewStyle().Width(m.width).Height(m.height).Background(bg).Foreground(fg).Render(frame)
}
