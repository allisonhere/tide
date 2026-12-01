package ui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The splash is the original About screen, kept out of the menus and opened
// only by `tide -splash`.

type splashTickMsg struct{}

func splashTickCmd() tea.Cmd {
	return tea.Tick(settingsAboutPulsePeriod, func(time.Time) tea.Msg {
		return splashTickMsg{}
	})
}

// ShowSplash opens Tide on the splash screen. Call it before the program runs.
func (m *Model) ShowSplash() {
	m.splash = newSettings(m.cfg, m.settingsUpdateState())
	m.splash.activeSection = ssAbout
	m.overlay = overlaySplash
}

func (m Model) handleSplashTick() (tea.Model, tea.Cmd) {
	if m.overlay != overlaySplash {
		return m, nil
	}
	m.splash.aboutGradientFrame = (m.splash.aboutGradientFrame + 1) % settingsAboutFrameReset
	return m, splashTickCmd()
}

// handleSplashKey moves between the two link cards. Enter opens the focused
// one; any other key, or Enter with neither focused, closes the splash.
func (m Model) handleSplashKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	order := []settingsField{sfBackToSections, sfAboutRepo, sfAboutIssues}
	at := 0
	for i, field := range order {
		if field == m.splash.focusedField {
			at = i
		}
	}
	switch {
	case msg.String() == "ctrl+c":
		return m, m.quitCmd()
	case keyMatches(msg, m.keys.Down, m.keys.Right, m.keys.Tab):
		m.splash.focusedField = order[(at+1)%len(order)]
		return m, nil
	case keyMatches(msg, m.keys.Up, m.keys.Left, m.keys.PrevPane):
		m.splash.focusedField = order[(at+len(order)-1)%len(order)]
		return m, nil
	case keyMatches(msg, m.keys.Enter) && at > 0:
		action := settingsActionOpenRepo
		if m.splash.focusedField == sfAboutIssues {
			action = settingsActionOpenIssues
		}
		return m, m.openBrowserCmd(settingsActionURL(action))
	}
	m.overlay = overlayNone
	return m, nil
}

func (m Model) renderSplash() string {
	width := max(1, min(m.width-4, settingsOverlayMaxW))
	chrome := newManagerChrome(width, m.styles.Theme, m.styles.PlainUI)
	body := m.splash.renderAboutSection(width, chrome)
	// The box borders and hint rows take six lines of the terminal.
	room := m.height - 6
	if len(body.lines) > room {
		body = squeezeBlankLines(body)
	}
	height := max(1, min(room, len(body.lines)))
	inner := m.splash.scrollSectionBody(body, width, height, chrome)
	inner = lipgloss.JoinVertical(lipgloss.Left, inner, renderSoftHints(width, chrome, "tab", "links", "enter", "open", "esc", "close"))
	inner = clampView(inner, width, strings.Count(inner, "\n")+1, chrome.baseBg)
	return renderSoftPanelBox(inner, width, "tide", "about", chrome)
}

// squeezeBlankLines collapses runs of empty rows so the screen's closing heart
// still fits on a short terminal.
func squeezeBlankLines(body settingsSectionBody) settingsSectionBody {
	out := settingsSectionBody{anchors: map[settingsField]int{}}
	moved := make([]int, len(body.lines))
	blank := false
	for i, line := range body.lines {
		empty := strings.TrimSpace(ansi.Strip(line)) == ""
		if !empty || !blank {
			out.lines = append(out.lines, line)
		}
		blank = empty
		moved[i] = len(out.lines) - 1
	}
	for field, i := range body.anchors {
		out.anchors[field] = moved[i]
	}
	return out
}
