package ai

import (
	"context"
	"github.com/allisonhere/tide/internal/db"
	"strings"
	"testing"
)

func TestSuggestInterestsValidatesEvidence(t *testing.T) {
	evidence := []db.InterestActivity{{URL: "https://example.org/1", Title: "Linux news", Starred: true}}
	g := groupGeneratorFunc(func(prompt string) (string, error) {
		if !strings.Contains(prompt, "Linux news") || strings.Contains(prompt, evidence[0].URL) {
			t.Fatal("unexpected provider evidence")
		}
		return `[{"topic":"Linux","source_ids":[1,1]}]`, nil
	})
	got, err := SuggestInterests(context.Background(), g, evidence)
	if err != nil || len(got) != 1 || len(got[0].SourceURLs) != 1 || got[0].SourceTitles[0] != "Linux news" {
		t.Fatalf("%+v %v", got, err)
	}
	g = groupGeneratorFunc(func(string) (string, error) { return `[{"topic":"Linux","source_ids":[99]}]`, nil })
	if _, err := SuggestInterests(context.Background(), g, evidence); err == nil {
		t.Fatal("accepted unknown evidence")
	}
}
