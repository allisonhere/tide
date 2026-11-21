package db

import (
	"fmt"
	"testing"
	"time"
)

func TestInterestActivityAndReview(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Now().Truncate(time.Second)
	a := Article{Link: "https://example.org/1", Title: "Linux", Categories: []string{"Computers"}}
	for _, action := range []string{"star", "browser", "browser"} {
		if err := d.RecordInterestActivity(a, action, true, now); err != nil {
			t.Fatal(err)
		}
	}
	evidence, err := d.InterestEvidence(now)
	if err != nil || len(evidence) != 1 || !evidence[0].Starred || evidence[0].BrowserAt.IsZero() {
		t.Fatalf("%+v %v", evidence, err)
	}
	if err := d.RecordInterestActivity(a, "star", false, now); err != nil {
		t.Fatal(err)
	}
	evidence, err = d.InterestEvidence(now)
	if err != nil || len(evidence) != 1 || evidence[0].Starred {
		t.Fatalf("%+v %v", evidence, err)
	}
	s := []InterestSuggestion{{Topic: "Linux", SourceURLs: []string{a.Link}, SourceTitles: []string{a.Title}}}
	if err := d.ReplaceInterestSuggestions(s); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	suggestions, err := d.ListInterestSuggestions()
	if err != nil || len(suggestions) != 1 || suggestions[0].SourceTitles[0] != "Linux" {
		t.Fatalf("%+v %v", suggestions, err)
	}
	if err := d.DismissInterestSuggestion("Linux"); err != nil {
		t.Fatal(err)
	}
	if err := d.ResetInterestLearning(); err != nil {
		t.Fatal(err)
	}
	evidence, err = d.InterestEvidence(now)
	if err != nil || len(evidence) != 0 {
		t.Fatalf("%+v %v", evidence, err)
	}
}

func TestInterestEvidenceWindowAndLimit(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	now := time.Now().Truncate(time.Second)
	for i := 0; i < 105; i++ {
		a := Article{Link: fmt.Sprintf("https://example.org/%d", i), Title: "Article"}
		if err := d.RecordInterestActivity(a, "browser", true, now); err != nil {
			t.Fatal(err)
		}
	}
	star := Article{Link: "https://example.org/star", Title: "Star"}
	d.RecordInterestActivity(star, "star", true, now.Add(-24*time.Hour))
	old := Article{Link: "https://example.org/old"}
	d.RecordInterestActivity(old, "star", true, now.Add(-91*24*time.Hour))
	evidence, err := d.InterestEvidence(now)
	if err != nil || len(evidence) != 100 || evidence[0].URL != star.Link {
		t.Fatalf("len=%d err=%v", len(evidence), err)
	}
}

func TestInterestLearningDue(t *testing.T) {
	d := openTestDB(t)
	now := time.Now()
	record := func(n int, at time.Time) {
		for i := 0; i < n; i++ {
			a := Article{Link: fmt.Sprintf("https://example.org/%d-%d", at.Unix(), i), Title: "T", Categories: []string{"c"}}
			if err := d.RecordInterestActivity(a, "browser", true, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	due := func(at time.Time) bool {
		ok, err := d.InterestLearningDue(at)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	record(interestLearningMinimum-1, now.Add(-time.Hour))
	if due(now) {
		t.Fatal("due below the minimum evidence")
	}
	record(1, now.Add(-time.Hour+time.Second))
	if !due(now) {
		t.Fatal("not due on first run")
	}
	if err := d.SaveLearnedInterests([]InterestSuggestion{{Topic: "Linux"}}, now); err != nil {
		t.Fatal(err)
	}
	record(1, now.Add(time.Minute))
	if due(now.Add(2 * time.Minute)) {
		t.Fatal("due inside the interval")
	}
	later := now.Add(interestLearningInterval + time.Hour)
	record(1, later.Add(-time.Minute))
	if !due(later) {
		t.Fatal("not due with new activity after the interval")
	}
	if err := d.SaveLearnedInterests(nil, later); err != nil {
		t.Fatal(err)
	}
	if due(later.Add(interestLearningInterval + time.Hour)) {
		t.Fatal("due without new activity")
	}
	if err := d.ResetInterestLearning(); err != nil {
		t.Fatal(err)
	}
	if due(later) {
		t.Fatal("due after reset removed evidence")
	}
}
