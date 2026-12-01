package ui

import (
	"strings"
	"testing"

	"github.com/allisonhere/tide/internal/config"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestAboutOceanFillsPaneAtEveryFrame(t *testing.T) {
	chrome := newManagerChrome(100, CatppuccinMocha, false)
	for _, size := range [][2]int{{40, 18}, {60, 22}, {80, 28}, {120, 40}} {
		for frame := 0; frame <= settingsAboutWaveSettleFrame; frame += 9 {
			s := newSettings(config.DefaultConfig(), settingsUpdateState{})
			s.setActiveSection(ssAbout)
			s.detailHeight, s.aboutWaveFrame = size[1], frame
			body := s.renderAboutOceanSection(size[0], chrome)
			for i, line := range body.lines {
				if got := lipgloss.Width(line); got != size[0] {
					t.Fatalf("size %v frame %d line %d: width %d", size, frame, i, got)
				}
			}
		}
	}
}

func TestAboutHeartSpellsLoveIsLove(t *testing.T) {
	s := newSettings(config.DefaultConfig(), settingsUpdateState{})
	s.setActiveSection(ssAbout)
	s.setFocusedPane(settingsPaneDetail)
	s.setFocusedField(sfAboutHeart)
	s, _, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter}, DefaultKeys)
	for range settingsAboutRevealStart {
		s, _, _ = s.Update(settingsAboutPulseMsg{}, DefaultKeys)
	}
	s.detailHeight = 30
	text := ansi.Strip(strings.Join(s.renderAboutOceanSection(90, newManagerChrome(90, CatppuccinMocha, false)).lines, "\n"))
	if !strings.Contains(text, "LOVE IS LOVE") {
		t.Fatal(text)
	}
}

func TestAboutPlainThemeKeepsOriginalScreenWithSponsor(t *testing.T) {
	s := newSettings(config.DefaultConfig(), settingsUpdateState{})
	s.setActiveSection(ssAbout)
	body := s.viewSectionBody(60, newManagerChrome(84, CatppuccinMocha, true))
	text := ansi.Strip(strings.Join(body.lines, "\n"))
	for _, want := range []string{"SPONSOR", "REPOSITORY", "ISSUES", tideSponsorURL} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in %s", want, text)
		}
	}
	lines := ansi.Strip(body.lines[body.anchors[sfAboutRepo]+1])
	if !strings.Contains(lines, "REPOSITORY") {
		t.Fatalf("repository anchor points at %q", lines)
	}
}
