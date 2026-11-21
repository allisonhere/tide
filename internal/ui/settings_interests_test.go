package ui

import (
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	tea "github.com/charmbracelet/bubbletea"
)

func typeInto(t *testing.T, s Settings, text string) Settings {
	t.Helper()
	for _, r := range text {
		s, _, _ = s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}, DefaultKeys)
	}
	return s
}

func TestSettingsInterestEntryFields(t *testing.T) {
	s := newSettings(config.DefaultConfig(), settingsUpdateState{})
	s.setActiveSection(ssAI)
	s.setFocusedPane(settingsPaneDetail)
	if n := s.visibleInterestSlots(); n != minInterestSlots {
		t.Fatalf("fresh settings show %d entry fields", n)
	}
	s.setFocusedField(sfInterest1)
	s = typeInto(t, s, "Linux")
	// Enter moves to the next entry instead of swallowing the text.
	s, _, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter}, DefaultKeys)
	if s.focusedField != sfInterest2 {
		t.Fatalf("focus=%v", s.focusedField)
	}
	s = typeInto(t, s, "Privacy")
	s, _, _ = s.Update(tea.KeyMsg{Type: tea.KeyEnter}, DefaultKeys)
	s = typeInto(t, s, "Local news")
	if n := s.visibleInterestSlots(); n != minInterestSlots+1 {
		t.Fatalf("no spare entry after filling three: %d", n)
	}
	got := s.ApplyTo(config.DefaultConfig()).AI.FocusTopics
	want := []string{"Linux", "Privacy", "Local news"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v", got)
		}
	}
	// Clearing an entry removes the interest.
	s.setFocusedField(sfInterest2)
	s.interestInputs[1].SetValue("")
	if got := s.ApplyTo(config.DefaultConfig()).AI.FocusTopics; len(got) != 2 || got[1] != "Local news" {
		t.Fatalf("after clear: %v", got)
	}
}

func TestSettingsInterestsPrefilledAndCapped(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AI.FocusTopics = []string{"A", "B", "C", "D"}
	s := newSettings(cfg, settingsUpdateState{})
	if s.visibleInterestSlots() != 5 {
		t.Fatalf("slots=%d", s.visibleInterestSlots())
	}
	for i := range s.interestInputs {
		s.interestInputs[i].SetValue(string(rune('a'+i)) + "topic")
	}
	if s.visibleInterestSlots() != maxInterests || len(s.interestTopics()) != maxInterests {
		t.Fatal("cap not respected")
	}
}

func TestSettingsForgetLearnedClearsActivity(t *testing.T) {
	_, database := newArticleFocusTestModel(t, config.DefaultConfig(), nil)
	defer database.Close()
	now := time.Now()
	if err := database.RecordInterestActivity(db.Article{Link: "https://example.org/story", Title: "Linux story"}, "browser", true, now); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveLearnedInterests([]db.InterestSuggestion{{Topic: "Linux"}}, now); err != nil {
		t.Fatal(err)
	}
	s := newSettings(config.DefaultConfig(), settingsUpdateState{})
	s.learningDB = database
	s.interestInputs[0].SetValue("Mine")
	s.focusedField = sfResetLearning
	s, _, _ = s.updateInterestField(tea.KeyMsg{Type: tea.KeyEnter}, DefaultKeys)
	if evidence, err := database.InterestEvidence(now); err != nil || len(evidence) != 0 {
		t.Fatalf("%v %v", evidence, err)
	}
	if topics, err := database.LearnedInterestTopics(); err != nil || len(topics) != 0 {
		t.Fatalf("%v %v", topics, err)
	}
	if len(s.interestTopics()) != 1 {
		t.Fatal("forgetting learning removed stated interests")
	}
}
