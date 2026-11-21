package ui

import (
	"fmt"
	"strings"

	"github.com/allisonhere/tide/internal/config"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	maxInterests      = 8
	maxInterestLength = 80
	minInterestSlots  = 3
)

var interestPlaceholders = [maxInterests]string{"e.g. Linux", "e.g. privacy", "e.g. local news"}

// mkInterestInputs builds one entry field per slot, prefilled with the saved
// interests.
func mkInterestInputs(topics []string) []textinput.Model {
	inputs := make([]textinput.Model, maxInterests)
	for i := range inputs {
		t := textinput.New()
		t.Prompt = ""
		t.Placeholder = interestPlaceholders[i]
		t.CharLimit = maxInterestLength
		if i < len(topics) {
			t.SetValue(topics[i])
		}
		inputs[i] = t
	}
	return inputs
}

// interestTopics collects the filled entries. A stray comma still splits, and
// repeats are dropped.
func (s Settings) interestTopics() []string {
	var raw []string
	for _, in := range s.interestInputs {
		raw = append(raw, strings.Split(in.Value(), ",")...)
	}
	return config.NormalizeMuteKeywords(raw)
}

// visibleInterestSlots always leaves one spare blank entry after the last
// filled one, so there is somewhere to type from the start.
func (s Settings) visibleInterestSlots() int {
	last := -1
	for i, in := range s.interestInputs {
		if strings.TrimSpace(in.Value()) != "" {
			last = i
		}
	}
	return min(maxInterests, max(minInterestSlots, last+2))
}

func (s Settings) updateInterestField(key tea.KeyMsg, keys KeyMap) (Settings, tea.Cmd, bool) {
	if keyMatches(key, keys.Down) {
		s.setFocusedField(s.nextField())
		return s, nil, false
	}
	if keyMatches(key, keys.Up) {
		s.setFocusedField(s.prevField())
		return s, nil, false
	}
	if !keyMatches(key, keys.Enter, keys.Space) {
		return s, nil, false
	}
	switch s.focusedField {
	case sfLearningEnabled:
		s.learningEnabled = !s.learningEnabled
	case sfResetLearning:
		if s.learningDB == nil {
			return s, nil, false
		}
		if err := s.learningDB.ResetInterestLearning(); err != nil {
			s.interestStatus = err.Error()
		} else {
			s.interestStatus = "Learned interests and reading activity cleared"
		}
	}
	return s, nil, false
}

func (b *settingsFormBuilder) addInterestSettings() {
	s := b.s
	b.addGroup("Interests")
	b.addHint(fmt.Sprintf("Type topics you care about, one per field (up to %d). They guide emphasis in group summaries. Save Settings to apply.", maxInterests))
	for i := 0; i < s.visibleInterestSlots(); i++ {
		b.addBareInput(s.interestInputs[i], sfInterest1+settingsField(i))
	}
	b.addControl("Also learn from my reading", sfLearningEnabled, renderSoftToggle(s.learningEnabled, s.focusedField == sfLearningEnabled, b.chrome))
	b.addControl("Forget what Tide learned", sfResetLearning, s.renderBadge("ENTER", s.focusedField == sfResetLearning, b.chrome))
	if s.interestStatus != "" {
		b.addHint(s.interestStatus)
	}
}
