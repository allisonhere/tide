package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/plugins"
)

type pluginDisplayInfo struct{ Name, Description string }
type pluginMenuChoice struct{ title, description, key, next string }

func (m Model) pluginName(id string) string {
	if info := m.pluginManager.info[id]; info.Name != "" {
		return info.Name
	}
	return id
}

func pluginHasCapability(p db.PluginInstallation, want string) bool {
	manifest, err := plugins.ReadManifest(p.Path)
	return err == nil && manifest.ID == p.ID && slices.Contains(manifest.Capabilities, want)
}
func (m Model) pluginMenuChoices(mode string) []pluginMenuChoice {
	if mode == "add_menu" {
		choices := []pluginMenuChoice{
			{title: "From a folder or ZIP file", description: "Choose a plugin you have already downloaded or built.", key: "i"},
			{title: "From GitHub", description: "Paste a repository link. It must publish a ready-to-run Tide plugin.", key: "h"},
			{title: "Browse a plugin catalog", description: "Find plugins in a catalog you have connected.", key: "c"},
		}
		if m.cfg.Plugins.RegistryURL == "" {
			choices[2] = pluginMenuChoice{title: "Connect a plugin catalog", description: "Optional. Paste a catalog address supplied by a plugin publisher.", key: "u"}
		}
		if len(m.pluginManager.bundled) > 0 {
			choices = append([]pluginMenuChoice{{title: "Included with Tide", description: "Choose from the plugins included in this repository or app package.", next: "bundled"}}, choices...)
		}
		return choices
	}
	if mode == "advanced" {
		choices := []pluginMenuChoice{
			{title: "Check for updates", description: "Look for newer versions in your connected plugin catalog.", key: "U"},
			{title: "Set catalog address", description: "Connect a plugin list supplied by a publisher. Optional.", key: "u"},
			{title: "Refresh installed list", description: "Reload the plugins installed on this computer.", key: "r"},
		}
		if m.cfg.Plugins.RegistryURL == "" {
			choices[0], choices[1] = choices[1], choices[0]
		}
		return choices
	}
	s := m.pluginManager
	if s.cursor >= len(s.items) {
		return nil
	}
	p := s.items[s.cursor]
	toggle, explain := "Turn off", "Stop this plugin and keep its settings for later."
	if !p.Enabled {
		toggle, explain = "Turn on", "Start this plugin so you can open it."
	}
	choices := []pluginMenuChoice{
		{title: toggle, description: explain, key: "e"},
	}
	if pluginHasCapability(p, "settings.view") {
		choices = append(choices, pluginMenuChoice{title: "New briefing defaults", description: "Choose starting values used when this plugin creates a new briefing.", key: "D"})
	} else {
		choices = append(choices, pluginMenuChoice{title: "Settings", description: "Change this plugin's options and saved credentials.", key: "s"})
	}
	if hasPluginGrant(s.grants[p.ID], "export.write") {
		choices = append(choices, pluginMenuChoice{title: "Choose export folder", description: "Choose where this plugin may save files.", key: "g"})
	}
	return append(choices,
		pluginMenuChoice{title: "View error log", description: "Check diagnostic messages when something goes wrong.", key: "l"},
		pluginMenuChoice{title: "Restore previous version", description: "Go back to a previously installed version of this plugin.", key: "b"},
		pluginMenuChoice{title: "Technical details", description: "Version, permissions, and installation location.", next: "details"},
		pluginMenuChoice{title: "Remove plugin…", description: "Delete this plugin, its saved data, and its credentials.", key: "d"},
		pluginMenuChoice{title: "Catalog and updates", description: "Manage your plugin source and check for newer versions.", next: "advanced"},
	)
}
func hasPluginGrant(grants []string, want string) bool {
	for _, g := range grants {
		if g == want {
			return true
		}
	}
	return false
}

// Keep action hints visible even when the terminal or a description is small.
func (m Model) pluginScreen(title, intro string, body []string, footer string, offset int) string {
	width := max(1, m.width-4)
	heading := lipgloss.NewStyle().Bold(true).Foreground(m.styles.Theme.BorderFocus)
	lines := []string{heading.Render(title)}
	if intro != "" {
		wrapped := strings.Split(ansi.Wrap(intro, width, ""), "\n")
		lines = append(lines, wrapped[:min(2, len(wrapped))]...)
	}
	lines = append(lines, "")
	tail := []string{""}
	tail = append(tail, strings.Split(ansi.Wrap(footer, width, ""), "\n")...)
	if m.pluginManager.status != "" {
		status := strings.Split(ansi.Wrap(m.pluginManager.status, width, ""), "\n")
		tail = append(tail, status[:min(2, len(status))]...)
	}
	if m.pluginManager.busy {
		tail = append(tail, "Working…")
	}
	space := max(1, m.height-2-len(lines)-len(tail))
	offset = min(max(0, offset), max(0, len(body)-space))
	lines = append(lines, body[offset:min(len(body), offset+space)]...)
	lines = append(lines, tail...)
	return m.renderPluginPage(strings.Join(lines, "\n"), m.styles.Theme.Bg, m.styles.Theme.Fg)
}
func (m Model) renderPluginHome() string {
	s := m.pluginManager
	if len(s.items) == 0 && len(s.bundled) > 0 {
		body := []string{"No plugins installed.", "", "Choose a plugin included with Tide:"}
		for i, p := range s.bundled {
			if i >= 3 {
				break
			}
			body = append(body, "• "+p.Manifest.Name)
		}
		return m.pluginScreen("Plugins", "Add tools and extra views to Tide.", body, "Enter Choose a plugin  ·  a Add from elsewhere  ·  Esc Back", 0)
	}
	if len(s.items) == 0 {
		return m.pluginScreen("Plugins", "Add tools and extra views to Tide.", []string{"No plugins installed.", "", "Press a to add your first plugin.", "You can install from a folder, a ZIP file, or a GitHub release."}, "a Add plugin  ·  Esc Back", 0)
	}
	var body []string
	capacity := max(1, m.height-13)
	start := max(0, s.cursor-capacity+1)
	end := min(len(s.items), start+capacity)
	for i := start; i < end; i++ {
		p := s.items[i]
		mark := "  "
		if i == s.cursor {
			mark = "› "
		}
		state := "Off"
		if p.Enabled {
			state = "On"
		}
		if p.LastError != "" {
			state = "Needs attention"
		}
		name := ansi.Truncate(m.pluginName(p.ID), max(1, m.width-9-len(state)), "…")
		row := mark + name + "  ·  " + state
		if i == s.cursor {
			row = lipgloss.NewStyle().Bold(true).Foreground(m.styles.Theme.BorderFocus).Render(row)
		}
		body = append(body, row)
	}
	if end < len(s.items) || start > 0 {
		body = append(body, fmt.Sprintf("%d–%d of %d plugins", start+1, end, len(s.items)))
	}
	if s.cursor < len(s.items) {
		p := s.items[s.cursor]
		body = append(body, "")
		if description := s.info[p.ID].Description; description != "" {
			wrapped := strings.Split(ansi.Wrap(description, max(1, m.width-4), ""), "\n")
			body = append(body, wrapped[:min(2, len(wrapped))]...)
		}
		if p.LastError != "" {
			body = append(body, "This plugin reported a problem. Choose More → View error log.")
		}
	}
	return m.pluginScreen("Plugins", "↑/↓ Choose a plugin", body, "Enter Open  ·  s Settings  ·  a Add plugin  ·  m More  ·  Esc Back", 0)
}
func (m Model) renderPluginMenu() string {
	s := m.pluginManager
	choices := m.pluginMenuChoices(s.mode)
	title, intro := "Add a plugin", "Where would you like to install it from?"
	if s.mode == "actions" {
		title = "Plugin actions"
		if s.cursor < len(s.items) {
			title = m.pluginName(s.items[s.cursor].ID)
		}
		intro = "Choose what you want to do."
	}
	if s.mode == "advanced" {
		title = "Catalog and updates"
		intro = "A catalog is a publisher's list of available plugins. Connecting one is optional."
	}
	var body []string
	for i, choice := range choices {
		prefix := "  "
		if i == s.menuCursor {
			prefix = "› "
		}
		body = append(body, prefix+choice.title)
	}
	if s.menuCursor < len(choices) {
		body = append(body, "")
		body = append(body, strings.Split(ansi.Wrap(choices[s.menuCursor].description, max(1, m.width-4), ""), "\n")...)
	}
	return m.pluginScreen(title, intro, body, "↑/↓ Choose  ·  Enter Continue  ·  Esc Back", max(0, s.menuCursor-max(1, m.height-12)+1))
}
func (m Model) renderPluginDetails() string {
	s := m.pluginManager
	if s.cursor >= len(s.items) {
		return m.pluginScreen("Technical details", "", nil, "Esc Back", 0)
	}
	p := s.items[s.cursor]
	body := []string{"ID  " + p.ID, "Version  " + p.Version, "Installed  " + p.InstalledAt.Format("2006-01-02"), "Folder  " + p.Path, "", "Approved access:"}
	if len(s.grants[p.ID]) == 0 {
		body = append(body, "None")
	}
	for _, grant := range s.grants[p.ID] {
		body = append(body, "• "+pluginPermissionLabel(grant)+" ("+grant+")")
	}
	if m.pluginSupervisor != nil {
		for _, state := range m.pluginSupervisor.States() {
			if state.ID == p.ID {
				body = append(body, "", fmt.Sprintf("Runtime  %s   Restarts  %d", state.Status, state.Restarts))
				break
			}
		}
	}
	if p.LastError != "" {
		body = append(body, "", "Last error  "+p.LastError)
	}
	var wrapped []string
	for _, line := range body {
		wrapped = append(wrapped, strings.Split(ansi.Wrap(line, max(1, m.width-4), ""), "\n")...)
	}
	return m.pluginScreen("Technical details", m.pluginName(p.ID), wrapped, "↑/↓ Scroll  ·  Esc Back", s.flowOffset)
}
func pluginPermissionLabel(p string) string {
	if label := map[string]string{
		"publications.write": "Publish articles into its own reader source", "credentials.read": "Use credentials saved for this plugin", "credentials.request": "Ask Tide to securely save a connection", "ai.generate": "Generate text using your configured AI provider", "view.invalidate": "Refresh its own dashboard",
		"storage": "Save its own data in Tide", "network": "Connect to the internet", "browser.open": "Open links in your browser",
		"settings.read": "Read the settings you choose", "settings.write": "Change its own settings", "secrets.read": "Read credentials you save for this plugin",
		"articles.metadata.read": "Read article titles and links", "articles.content.read": "Read article contents", "articles.state.write": "Mark articles read or saved",
		"articles.open": "Open articles in Tide", "articles.selection.read": "Read selected article text", "articles.annotations.write": "Add article annotations",
		"feeds.read": "Read your feed list", "feeds.write": "Change your feeds", "notifications.create": "Show notifications", "clipboard.write": "Copy text to your clipboard", "export.write": "Save files in a folder you approve",
	}[p]; label != "" {
		return label
	}
	return p
}
func pluginAccessLines(permissions []string) []string {
	if len(permissions) == 0 {
		return []string{"No access to Tide data requested."}
	}
	out := []string{"This plugin requests access to:"}
	for _, p := range permissions {
		out = append(out, "• "+pluginPermissionLabel(p))
	}
	return out
}
func (m Model) renderPluginFlow() string {
	s := m.pluginManager
	title, intro, footer := "Plugins", "", "Esc Back"
	var body []string
	switch s.mode {
	case "path":
		title = "Add from a folder or ZIP"
		intro = "Enter the full path to a plugin folder or a downloaded ZIP file."
		body = []string{s.input.View(), "", "Use the folder containing tide-plugin.json,", "or a ZIP file supplied by the plugin author."}
		footer = "Enter Review plugin  ·  Esc Cancel"
	case "github_url":
		title = "Add from GitHub"
		intro = "Paste the link to a repository that publishes a Tide plugin."
		body = []string{s.input.View(), "", "The repository needs a compiled plugin in its Releases.", "A source-code repository alone cannot be installed."}
		footer = "Enter Find plugin  ·  Esc Cancel"
	case "registry_url":
		title = "Connect a plugin catalog"
		intro = "Paste a catalog address provided by a plugin publisher."
		body = []string{s.input.View(), "", "This is optional. You can add plugins from files or GitHub without a catalog."}
		footer = "Enter Save and browse  ·  Esc Cancel"
	case "export_path":
		title = "Choose an export folder"
		intro = "Choose where this plugin may save files."
		body = []string{s.input.View()}
		footer = "Enter Review folder  ·  Esc Cancel"
	case "export_review":
		title = "Allow saving files here?"
		body = []string{s.exportPath, "", "The plugin can create Markdown files inside this folder and its subfolders."}
		footer = "y Allow  ·  n Cancel"
	case "review", "rollback_review":
		manifest := s.pending
		title = "Add " + manifest.Name + "?"
		footer = "y Add plugin  ·  n Cancel  ·  ↑/↓ Read access list"
		if s.mode == "rollback_review" {
			manifest = s.rollbackManifest
			title = "Restore " + manifest.Name + "?"
			footer = "y Restore version  ·  n Cancel  ·  ↑/↓ Scroll"
		}
		intro = manifest.Description
		body = []string{"Version " + manifest.Version + "  ·  By " + manifest.Author, ""}
		body = append(body, pluginAccessLines(manifest.Permissions)...)
		body = append(body, "", "Only install plugins from people you trust.", "Plugins run programs on your computer with your user account's access.")
	case "remove":
		name := "this plugin"
		if s.cursor < len(s.items) {
			name = m.pluginName(s.items[s.cursor].ID)
		}
		title = "Remove " + name + "?"
		body = []string{"This deletes the plugin and its saved data and credentials.", "You can install it again later, but its data will be gone."}
		footer = "y Remove plugin and data  ·  n Keep plugin"
	}
	var wrapped []string
	for _, line := range body {
		wrapped = append(wrapped, strings.Split(ansi.Wrap(line, max(1, m.width-4), ""), "\n")...)
	}
	return m.pluginScreen(title, intro, wrapped, footer, s.flowOffset)
}

func (m Model) renderBundledPlugins() string {
	s := m.pluginManager
	var body []string
	capacity := max(1, m.height-13)
	start := max(0, s.bundledCursor-capacity+1)
	end := min(len(s.bundled), start+capacity)
	for i := start; i < end; i++ {
		p := s.bundled[i]
		prefix := "  "
		if i == s.bundledCursor {
			prefix = "› "
		}
		label := p.Manifest.Name
		for _, installed := range s.items {
			if installed.ID == p.Manifest.ID {
				label += "  ·  Installed"
				break
			}
		}
		body = append(body, prefix+label)
	}
	if len(s.bundled) == 0 {
		body = append(body, "This build has no included plugin packages.", "You can add plugins from a file or GitHub.")
	}
	if s.bundledCursor < len(s.bundled) {
		p := s.bundled[s.bundledCursor]
		body = append(body, "")
		body = append(body, strings.Split(ansi.Wrap(p.Manifest.Description, max(1, m.width-4), ""), "\n")...)
	}
	return m.pluginScreen("Included with Tide", "Choose a plugin. You'll review its access before adding it.", body, "↑/↓ Choose  ·  Enter Review plugin  ·  Esc Back", 0)
}

// Match TideMail's centered soft-panel management surfaces. The caller retains
// the full terminal dimensions for compositing; only this render copy is sized
// to the panel, so navigation and the reading layout are never resized.
func pluginManagementSize(width, height int) (int, int) {
	if width < 18 || height < 10 {
		return max(1, width), max(1, height)
	}
	return max(1, min(width-6, 96)), max(1, min(height-4, 32))
}
func (m Model) renderPluginManagementModal() string {
	width, height := pluginManagementSize(m.width, m.height)
	if m.width < 18 || m.height < 10 {
		return m.renderPluginManager()
	}
	chrome := newManagerChrome(width, m.styles.Theme, m.styles.PlainUI)
	panel := m
	panel.width = width
	panel.height = height
	panel.styles.Theme.Bg = chrome.baseBg
	panel.styles.Theme.Fg = chrome.text
	panel.styles.Theme.Dimmed = chrome.muted
	panel.styles.Theme.BorderFocus = chrome.accent
	panel.pluginManager.input.Width = max(1, width-8)
	inner := panel.renderPluginManager()
	inner = clampView(inner, width, height, chrome.baseBg)
	title := "plugins"
	if m.pluginManager.mode == "view" && m.pluginManager.cursor < len(m.pluginManager.items) {
		title = m.pluginName(m.pluginManager.items[m.pluginManager.cursor].ID)
	}
	return renderSoftPanelBox(inner, width, "tide", title, chrome)
}

// pluginPanelSize is the area the plugin manager draws in: the Settings detail
// pane when hosted there, otherwise the standalone overlay.
func (m Model) pluginPanelSize() (int, int) {
	if m.overlay == overlaySettings {
		return settingsDetailSize(min(m.width-4, settingsOverlayMaxW), min(m.height-4, 36))
	}
	return pluginManagementSize(m.width, m.height)
}

// closePluginManager leaves the manager: back to the Settings sections list
// when hosted there, or closing the standalone overlay.
func (m Model) closePluginManager() (tea.Model, tea.Cmd) {
	cmd := m.pluginVisibilityCmd(false)
	if m.overlay == overlaySettings {
		m.settings.setFocusedPane(settingsPaneSidebar)
		return m, cmd
	}
	m.overlay = overlayNone
	return m, cmd
}

// renderEmbeddedPlugins draws the plugin manager inside the Settings pane.
func (m Model) renderEmbeddedPlugins(width, height int) string {
	chrome := newManagerChrome(width, m.styles.Theme, m.styles.PlainUI)
	panel := m
	panel.width = width
	panel.height = height
	panel.styles.Theme.Bg = chrome.baseBg
	panel.styles.Theme.Fg = chrome.text
	panel.styles.Theme.Dimmed = chrome.muted
	panel.styles.Theme.BorderFocus = chrome.accent
	panel.pluginManager.input.Width = max(1, width-8)
	return clampView(panel.renderPluginManager(), width, height, chrome.baseBg)
}
