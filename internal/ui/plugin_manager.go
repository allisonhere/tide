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
	credential        *plugins.CredentialPrompt
	credentialPlugin  string
	credentialReturn  string
	invalidatePending bool

	bundled       []plugins.BundledPlugin
	bundledCursor int

	info       map[string]pluginDisplayInfo
	menuCursor int
	flowOffset int

	settings      []plugins.SettingValue
	settingCursor int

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
	bundled []plugins.BundledPlugin

	info map[string]pluginDisplayInfo

	settings []plugins.SettingValue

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
		info := make(map[string]pluginDisplayInfo, len(items))
		for _, item := range items {
			if manifest, readErr := plugins.ReadManifest(item.Path); readErr == nil && manifest.ID == item.ID {
				info[item.ID] = pluginDisplayInfo{Name: manifest.Name, Description: manifest.Description}
			}
			grants[item.ID], err = database.ListPluginPermissions(item.ID)
			if err != nil {
				return pluginManagerMsg{op: "list", err: err}
			}
		}
		return pluginManagerMsg{op: "list", items: items, grants: grants, info: info, bundled: plugins.DiscoverBundled(plugins.BundledRoots())}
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
			return pluginManagerMsg{op: "rollback_inspect", err: fmt.Errorf("there is no previous version saved on this computer")}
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
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		clearErr := (plugins.SettingsStore{DB: database, PluginID: p.ID, Secrets: plugins.OSSecrets{}}).ClearSecrets(ctx)
		cancel()
		if clearErr != nil {
			_ = os.Rename(stagedPackage, packageRoot)
			_ = os.RemoveAll(stage)
			if supervisor != nil && p.Enabled {
				supervisor.Start(p)
			}
			return pluginManagerMsg{op: "remove", err: clearErr}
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
	panelWidth, panelHeight := pluginManagementSize(m.width, m.height)
	width, height := max(1, panelWidth), max(1, panelHeight-2)
	theme := m.styles.Theme.Name
	articleID := m.contentArticleID
	if articleID == 0 && !m.groupSelected() && len(m.filteredArticles) > 0 && m.articleCursor < len(m.filteredArticles) {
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
	case "credential_complete":
		m.pluginManager.mode = m.pluginManager.credentialReturn
		m.pluginManager.credential = nil
		if m.pluginManager.mode == "view" && m.pluginManager.cursor < len(m.pluginManager.items) {
			m.pluginManager.seq++
			return m, m.renderPluginViewCmd(m.pluginManager.items[m.pluginManager.cursor].ID, m.pluginManager.seq, "")
		}
		return m, nil

	case "settings":
		m.pluginManager.settings = msg.settings
		m.pluginManager.settingCursor = min(m.pluginManager.settingCursor, max(0, len(msg.settings)-1))
		m.pluginManager.mode = "settings"
		m.pluginManager.status = ""

	case "catalog":
		m.pluginManager.catalog = msg.catalog
		m.pluginManager.catalogCursor = 0
		m.pluginManager.updatesOnly = false
		m.pluginManager.mode = "catalog"
		m.pluginManager.status = ""
	case "updates":
		m.pluginManager.catalog = msg.catalog
		m.pluginManager.catalogCursor = 0
		m.pluginManager.updatesOnly = true
		m.pluginManager.mode = "catalog"
		m.pluginManager.status = fmt.Sprintf("%d updates available", len(m.pluginManager.catalogMatches(m.currentVersion)))
	case "github":
		m.pluginManager.flowOffset = 0
		p := msg.catalog.Plugins[0]
		release, artifact, ok := p.CompatibleArtifact(m.currentVersion)
		if !ok {
			m.pluginManager.status = "This release has no plugin download for your computer and Tide version."
			return m, nil
		}
		m.pluginManager.catalog = msg.catalog
		m.pluginManager.selectedCatalog = p
		m.pluginManager.selectedRelease = release
		m.pluginManager.selectedArtifact = artifact
		m.pluginManager.mode = "catalog_review"
		m.pluginManager.status = ""
	case "rollback_inspect":
		m.pluginManager.flowOffset = 0
		m.pluginManager.rollbackTarget = msg.path
		m.pluginManager.rollbackManifest = msg.manifest
		m.pluginManager.mode = "rollback_review"
		m.pluginManager.status = ""
	case "view":
		if m.pluginManager.mode != "view" {
			return m, m.pluginVisibilityCmd(false)
		}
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
		if m.pluginManager.invalidatePending && m.pluginManager.mode == "view" && m.pluginManager.cursor < len(m.pluginManager.items) {
			m.pluginManager.invalidatePending = false
			m.pluginManager.seq++
			m.pluginManager.busy = true
			return m, m.renderPluginViewCmd(m.pluginManager.items[m.pluginManager.cursor].ID, m.pluginManager.seq, "")
		}
		return m, nil
	case "list":
		m.pluginManager.items = msg.items
		m.pluginManager.grants = msg.grants
		m.pluginManager.info = msg.info
		m.pluginManager.bundled = msg.bundled
		m.pluginManager.bundledCursor = min(m.pluginManager.bundledCursor, max(0, len(msg.bundled)-1))
		if m.pluginManager.cursor >= len(msg.items) {
			m.pluginManager.cursor = max(0, len(msg.items)-1)
		}
	case "inspect":
		m.pluginManager.flowOffset = 0
		m.pluginManager.pending = msg.manifest
		m.pluginManager.path = msg.path
		m.pluginManager.archiveSHA = msg.checksum
		m.pluginManager.mode = "review"
		m.pluginManager.status = ""
	case "export_inspect":
		m.pluginManager.flowOffset = 0
		m.pluginManager.exportPath = msg.path
		m.pluginManager.mode = "export_review"
		m.pluginManager.status = "Review the directory before granting write access"
	case "export_approve":
		m.pluginManager.mode = "list"
		m.pluginManager.status = "Export directory approved"
	case "install", "toggle", "remove", "rollback":
		m.pluginManager.mode = "list"
		m.pluginManager.status = map[string]string{"install": "Plugin added. Select it and press Enter to open it.", "toggle": "Plugin updated.", "remove": "Plugin removed.", "rollback": "Previous version restored."}[msg.op]
		return m, m.loadPluginsCmd()
	}
	return m, nil
}
func (m Model) handlePluginManagerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := &m.pluginManager
	if s.mode != "view" {
		width, _ := pluginManagementSize(m.width, m.height)
		s.input.Width = max(1, width-8)
	}
	if s.busy {
		if msg.String() == "esc" {
			m.overlay = overlayNone
			return m, m.pluginVisibilityCmd(false)
		}
		return m, nil
	}
	if s.mode == "add_menu" || s.mode == "actions" || s.mode == "advanced" {
		choices := m.pluginMenuChoices(s.mode)
		if len(choices) == 0 {
			s.mode = "list"
			return m, nil
		}
		switch msg.String() {
		case "esc":
			s.mode = "list"
			s.status = ""
		case "j", "down":
			s.menuCursor = min(len(choices)-1, s.menuCursor+1)
		case "k", "up":
			s.menuCursor = max(0, s.menuCursor-1)
		case "enter":
			if s.menuCursor < len(choices) {
				choice := choices[s.menuCursor]
				s.menuCursor = 0
				s.status = ""
				s.flowOffset = 0
				if choice.next != "" {
					s.mode = choice.next
					return m, nil
				}
				s.mode = "list"
				return m.handlePluginManagerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(choice.key)})
			}
		}
		return m, nil
	}
	if s.mode == "details" {
		switch msg.String() {
		case "esc":
			s.mode = "actions"
			s.menuCursor = 0
		case "j", "down":
			s.flowOffset++
		case "k", "up":
			s.flowOffset = max(0, s.flowOffset-1)
		}
		return m, nil
	}
	if s.mode == "catalog_review" || s.mode == "review" || s.mode == "rollback_review" || s.mode == "export_review" || s.mode == "remove" {
		switch msg.String() {
		case "j", "down":
			s.flowOffset++
			return m, nil
		case "k", "up":
			s.flowOffset = max(0, s.flowOffset-1)
			return m, nil
		}
	}
	switch s.mode {
	case "credential":
		if msg.String() == "esc" {
			s.input.SetValue("")
			s.busy = true
			return m, m.completePluginCredentialCmd("", true)
		}
		if msg.String() == "enter" {
			value := s.input.Value()
			s.input.SetValue("")
			s.busy = true
			return m, m.completePluginCredentialCmd(value, false)
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "bundled":
		switch msg.String() {
		case "esc":
			s.mode = "list"
		case "j", "down":
			s.bundledCursor = min(max(0, len(s.bundled)-1), s.bundledCursor+1)
		case "k", "up":
			s.bundledCursor = max(0, s.bundledCursor-1)
		case "enter":
			if s.bundledCursor < len(s.bundled) {
				p := s.bundled[s.bundledCursor]
				s.busy = true
				return m, m.inspectPluginCmd(p.Path)
			}
		}
		return m, nil
	case "settings":
		switch msg.String() {
		case "esc":
			s.mode = "list"
		case "j", "down":
			s.settingCursor = min(max(0, len(s.settings)-1), s.settingCursor+1)
		case "k", "up":
			s.settingCursor = max(0, s.settingCursor-1)
		case "enter":
			if s.settingCursor < len(s.settings) {
				v := s.settings[s.settingCursor]
				s.input = textinput.New()
				s.input.CharLimit = 4096
				s.input.Width = max(10, min(60, m.width-8))
				s.input.Focus()
				if v.Field.Secret {
					s.input.EchoMode = textinput.EchoPassword
					s.input.EchoCharacter = '•'
					s.input.Placeholder = "New secret (empty clears)"
				} else {
					s.input.SetValue(v.Value)
				}
				s.mode = "setting_edit"
			}
		}
		return m, nil
	case "setting_edit":
		if msg.String() == "esc" {
			s.input.SetValue("")
			s.mode = "settings"
			return m, nil
		}
		if msg.String() == "enter" && s.settingCursor < len(s.settings) && s.cursor < len(s.items) {
			field := s.settings[s.settingCursor].Field
			s.mode = "settings"
			value := s.input.Value()
			s.input.SetValue("")
			s.busy = true
			return m, m.savePluginSettingCmd(s.items[s.cursor].ID, field, value)
		}
		var cmd tea.Cmd
		s.input, cmd = s.input.Update(msg)
		return m, cmd
	case "view":
		switch msg.String() {
		case "esc", "P":
			s.mode = "list"
			s.status = ""
			return m, m.pluginVisibilityCmd(false)
		case "ctrl+c":
			return m, tea.Batch(m.pluginVisibilityCmd(false), tea.Quit)
		case "S":
			m.settings = newSettings(m.cfg, m.settingsUpdateState())
			m.overlay = overlaySettings
			return m, m.pluginVisibilityCmd(false)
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
					s.flowOffset = 0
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
	case "a":
		s.mode = "add_menu"
		s.menuCursor = 0
		s.status = ""
	case "m":
		s.mode = "actions"
		if len(s.items) == 0 {
			s.mode = "advanced"
		}
		s.menuCursor = 0
		s.status = ""
	case "t":
		s.mode = "details"
		s.flowOffset = 0
	case "s":
		if s.cursor < len(s.items) {
			if pluginHasCapability(s.items[s.cursor], "settings.view") {
				if !s.items[s.cursor].Enabled {
					s.mode = "actions"
					s.menuCursor = 0
					s.status = "This plugin is turned off. Turn it on before changing its settings."
					return m, nil
				}
				s.mode = "view"
				s.focusID = ""
				s.seq++
				s.busy = true
				return m, m.renderPluginViewCmd(s.items[s.cursor].ID, s.seq, "settings")
			}
			s.busy = true
			return m, m.loadPluginSettingsCmd(s.items[s.cursor].ID)
		}
	case "D":
		if s.cursor < len(s.items) {
			s.busy = true
			return m, m.loadPluginSettingsCmd(s.items[s.cursor].ID)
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
		s.status = ""
	case "c":
		if m.cfg.Plugins.RegistryURL == "" {
			s.mode = "advanced"
			s.menuCursor = 0
			s.status = "No plugin catalog is connected. Choose Set catalog address to connect one."
			return m, nil
		}
		s.busy = true
		return m, m.fetchPluginCatalogCmd(m.cfg.Plugins.RegistryURL)
	case "U":
		if m.cfg.Plugins.RegistryURL == "" {
			s.mode = "advanced"
			s.menuCursor = 0
			s.status = "No plugin catalog is connected. Choose Set catalog address to connect one."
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
		s.status = ""
	case "h":
		s.input = textinput.New()
		s.input.Placeholder = "https://github.com/owner/repository"
		s.input.Focus()
		s.mode = "github_url"
		s.status = ""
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
			s.status = ""
		}
	case "e", " ":
		if s.cursor < len(s.items) {
			s.busy = true
			return m, m.togglePluginCmd(s.items[s.cursor])
		}
	case "d":
		if s.cursor < len(s.items) {
			s.flowOffset = 0
			s.mode = "remove"
		}
	case "r":
		s.busy = true
		return m, m.loadPluginsCmd()
	case "enter":
		if len(s.items) == 0 && len(s.bundled) > 0 {
			s.mode = "bundled"
			s.bundledCursor = 0
			return m, nil
		}
		if s.cursor < len(s.items) && !s.items[s.cursor].Enabled {
			s.mode = "actions"
			s.menuCursor = 0
			s.status = "This plugin is turned off. Choose Turn on to use it."
			return m, nil
		}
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
func (m Model) loadPluginSettingsCmd(id string) tea.Cmd {
	database := m.db
	return func() tea.Msg {
		values, err := (plugins.SettingsStore{DB: database, PluginID: id}).List()
		return pluginManagerMsg{op: "settings", settings: values, err: err}
	}
}
func (m Model) savePluginSettingCmd(id string, field plugins.SettingField, value string) tea.Cmd {
	database := m.db
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		store := plugins.SettingsStore{DB: database, PluginID: id, Secrets: plugins.OSSecrets{}}
		if err := store.Set(ctx, field.Key, value, field.Secret); err != nil {
			return pluginManagerMsg{op: "settings", err: err}
		}
		values, err := store.List()
		return pluginManagerMsg{op: "settings", settings: values, err: err}
	}
}
func (m Model) renderPluginSettings() string {
	s := m.pluginManager
	title := "TIDE  /  PLUGIN SETTINGS"
	if s.cursor < len(s.items) {
		title = "Settings  /  " + m.pluginName(s.items[s.cursor].ID)
	}
	lines := []string{title, "↑/↓ Choose a setting  ·  Enter Edit  ·  Esc Back", ""}
	if len(s.settings) == 0 {
		lines = append(lines, "There are no settings to change for this plugin.")
	}
	start := max(0, s.settingCursor-max(1, m.height-10)+1)
	end := min(len(s.settings), start+max(1, m.height-10))
	for i := start; i < end; i++ {
		v := s.settings[i]
		marker := "  "
		if i == s.settingCursor {
			marker = "› "
		}
		value := v.Value
		if v.Field.Secret {
			value = "not set"
			if v.Configured {
				value = "configured"
			}
		}
		lines = append(lines, marker+v.Field.Title+"  "+value)
	}
	if s.mode == "setting_edit" {
		lines = append(lines, "", s.input.View(), "Enter save  ·  Esc cancel")
	}
	if s.status != "" {
		lines = append(lines, "", s.status)
	}
	if s.busy {
		lines = append(lines, "Working…")
	}
	return m.renderPluginPage(strings.Join(lines, "\n"), m.styles.Theme.Bg, m.styles.Theme.Fg)
}

// renderPluginPage budgets content separately from padding, then bounds the
// final frame. Bubble Tea clips oversized frames from the top.
func (m Model) renderPluginPage(content string, bg, fg lipgloss.Color) string {
	width, height := max(1, m.width), max(1, m.height)
	horizontal, vertical := min(2, max(0, (width-1)/2)), min(1, max(0, (height-1)/2))
	content = clampView(content, width-2*horizontal, height-2*vertical, bg)
	frame := lipgloss.NewStyle().Width(width).Height(height).Background(bg).Foreground(fg).Padding(vertical, horizontal).Render(content)
	return clampView(frame, width, height, bg)
}
func (m Model) renderPluginManager() string {
	s := m.pluginManager
	if s.mode == "credential" {
		title := "Credential"
		if s.credential != nil {
			title = s.credential.Title
		}
		lines := []string{title, "The value stays hidden after you save it.", "", s.input.View(), "", "Enter Save  ·  Esc Cancel"}
		if s.status != "" {
			lines = append(lines, s.status)
		}
		return m.renderPluginPage(strings.Join(lines, "\n"), m.styles.Theme.Bg, m.styles.Theme.Fg)
	}
	if s.mode == "bundled" {
		return m.renderBundledPlugins()
	}
	if s.mode == "settings" || s.mode == "setting_edit" {
		return m.renderPluginSettings()
	}
	if s.mode == "diagnostics" {
		lines := []string{"TIDE  /  PLUGIN DIAGNOSTICS", "j/k scroll  ·  r refresh  ·  Esc back", ""}
		if len(s.diagnosticLines) == 0 || (len(s.diagnosticLines) == 1 && s.diagnosticLines[0] == "") {
			lines = append(lines, "No diagnostics captured.")
		} else {
			offset := min(s.diagnosticOffset, len(s.diagnosticLines)-1)
			lines = append(lines, s.diagnosticLines[offset:]...)
		}
		return m.renderPluginPage(strings.Join(lines, "\n"), m.styles.Theme.Bg, m.styles.Theme.Fg)
	}
	if s.mode == "view" {
		return m.renderPluginView()
	}
	if strings.HasPrefix(s.mode, "catalog") {
		return m.renderPluginCatalog()
	}
	if s.mode == "add_menu" || s.mode == "actions" || s.mode == "advanced" {
		return m.renderPluginMenu()
	}
	if s.mode == "details" {
		return m.renderPluginDetails()
	}
	if s.mode == "" || s.mode == "list" {
		return m.renderPluginHome()
	}
	return m.renderPluginFlow()
}

func (m Model) renderPluginCatalog() string {
	s := m.pluginManager
	if s.mode == "catalog_review" {
		p := s.selectedCatalog
		body := []string{"Version " + s.selectedRelease.Version + "  ·  By " + p.Author, ""}
		body = append(body, pluginAccessLines(p.Permissions)...)
		body = append(body, "", "Only install plugins from people you trust.", "Plugins run programs on your computer with your user account's access.")
		return m.pluginScreen("Add "+p.Name+"?", p.Description, body, "y Add plugin  ·  n Cancel  ·  ↑/↓ Read access list", s.flowOffset)
	}
	title := "Browse plugins"
	if s.updatesOnly {
		title = "Plugin updates"
	}
	intro := "Choose a plugin to read about it before installing."
	if s.mode == "catalog_search" {
		intro = "Search: " + s.input.View()
	} else if s.query != "" {
		intro = "Search: " + s.query
	}
	matches := s.catalogMatches(m.currentVersion)
	var body []string
	if len(matches) == 0 {
		message := "No plugins match your search."
		if s.query == "" {
			message = "This catalog has no plugins available for your computer and Tide version."
			if s.updatesOnly {
				message = "Your installed plugins have no updates in this catalog."
			}
		}
		body = append(body, message)
	}
	capacity := max(1, m.height-13)
	start := max(0, s.catalogCursor-capacity+1)
	end := min(len(matches), start+capacity)
	for i := start; i < end; i++ {
		p := matches[i]
		prefix := "  "
		if i == s.catalogCursor {
			prefix = "› "
		}
		body = append(body, prefix+p.Name)
	}
	if s.catalogCursor < len(matches) {
		p := matches[s.catalogCursor]
		body = append(body, "", p.Description)
		if release, _, ok := p.CompatibleArtifact(m.currentVersion); ok {
			label := "Version "
			if s.updatesOnly {
				label = "New version "
			}
			body = append(body, label+release.Version)
		}
	}
	footer := "↑/↓ Choose  ·  Enter Review plugin  ·  / Search  ·  Esc Back"
	if s.mode == "catalog_search" {
		footer = "Enter Search  ·  Esc Cancel"
	}
	return m.pluginScreen(title, intro, body, footer, 0)
}
func (m Model) renderPluginView() string {
	s := m.pluginManager
	bg, fg, accent := m.styles.Theme.Bg, m.styles.Theme.Fg, m.styles.Theme.BorderFocus
	width, height := max(1, m.width), max(1, m.height-2)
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
	footer := "Esc plugins  ·  s settings  ·  Ctrl+C quit"
	if s.cursor < len(s.items) {
		footer = s.items[s.cursor].ID + "  ·  " + footer
	}
	frame := body + "\n" + footer
	frame = clampView(frame, width, height, bg)
	return lipgloss.NewStyle().Width(width).Height(height).Background(bg).Foreground(fg).Render(frame)
}

func (m Model) completePluginCredentialCmd(value string, cancelled bool) tea.Cmd {
	supervisor := m.pluginSupervisor
	id := m.pluginManager.credentialPlugin
	request := m.pluginManager.credential
	return func() tea.Msg {
		if supervisor == nil || request == nil {
			if cancelled {
				return pluginManagerMsg{op: "credential_complete"}
			}
			return pluginManagerMsg{op: "credential_complete", err: fmt.Errorf("credential request expired")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := supervisor.CompleteCredential(ctx, id, request.RequestID, value, cancelled)
		if cancelled {
			err = nil
		}
		return pluginManagerMsg{op: "credential_complete", err: err}
	}
}

func (m Model) pluginVisibilityCmd(visible bool) tea.Cmd {
	supervisor := m.pluginSupervisor
	if supervisor == nil || m.pluginManager.cursor >= len(m.pluginManager.items) {
		return nil
	}
	id := m.pluginManager.items[m.pluginManager.cursor].ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_ = supervisor.Call(ctx, id, "view/visibility", map[string]bool{"visible": visible}, nil)
		return nil
	}
}
