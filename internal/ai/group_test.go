package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/allisonhere/tide/internal/db"
)

type groupGeneratorFunc func(string) (string, error)

func (g groupGeneratorFunc) Generate(_ context.Context, s string) (string, error) { return g(s) }

func TestSummarizeGroupCoversEveryArticle(t *testing.T) {
	var articles []db.Article
	for i := int64(1); i <= 40; i++ {
		articles = append(articles, db.Article{ID: i, Content: strings.Repeat("a", 1800)})
	}
	seen := map[int64]bool{}
	calls := 0
	g := groupGeneratorFunc(func(prompt string) (string, error) {
		calls++
		var evidence []GroupTheme
		if err := json.Unmarshal([]byte(strings.TrimPrefix(prompt, groupPrompt)), &evidence); err != nil {
			t.Fatal(err)
		}
		for _, entry := range evidence {
			for _, id := range entry.SourceIDs {
				seen[id] = true
			}
		}
		if len(prompt) > 8000 {
			t.Fatalf("prompt too long: %d", len(prompt))
		}
		resp, err := json.Marshal([]GroupTheme{{Text: "A theme", SourceIDs: evidence[0].SourceIDs}})
		return string(resp), err
	})
	got, err := SummarizeGroup(context.Background(), g, articles)
	if err != nil || len(got) != 1 || calls < 3 || len(seen) != len(articles) {
		t.Fatalf("themes=%v err=%v calls=%d covered=%d", got, err, calls, len(seen))
	}
}

func TestSummarizeGroupValidatesSources(t *testing.T) {
	g := groupGeneratorFunc(func(string) (string, error) { return `[{"text":"Claim","source_ids":[17]}]`, nil })
	if _, err := SummarizeGroup(context.Background(), g, []db.Article{{ID: 1}}); err == nil {
		t.Fatal("accepted unknown source")
	}
}

func TestSummarizeGroupRepairsMissingReferences(t *testing.T) {
	calls := 0
	g := groupGeneratorFunc(func(string) (string, error) {
		calls++
		if calls == 1 {
			return `[{"text":"Claim","source_ids":[]}]`, nil
		}
		return `[{"text":"Claim","source_ids":[1,1,2,3,4]}]`, nil
	})
	themes, err := SummarizeGroup(context.Background(), g, []db.Article{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}})
	if err != nil || calls != 2 || len(themes[0].SourceIDs) != 3 {
		t.Fatalf("themes=%v calls=%d err=%v", themes, calls, err)
	}
}

func TestSummarizeGroupBoundsRepairAttempts(t *testing.T) {
	calls := 0
	g := groupGeneratorFunc(func(string) (string, error) {
		calls++
		return `[{"text":"","source_ids":[1]}]`, nil
	})
	_, err := SummarizeGroup(context.Background(), g, []db.Article{{ID: 1}})
	if err == nil || calls != 2 || !strings.Contains(err.Error(), "no text") {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestGroupFocusTopicsReachEveryBatch(t *testing.T) {
	var articles []db.Article
	for i := int64(1); i < 12; i++ {
		articles = append(articles, db.Article{ID: i, Content: strings.Repeat("a", 1600)})
	}
	calls := 0
	g := groupGeneratorFunc(func(prompt string) (string, error) {
		calls++
		if !strings.Contains(prompt, "Reader focus topics: [\"Linux\"]") || !strings.Contains(prompt, "retaining broader coverage") {
			t.Fatal("missing topic guidance")
		}
		_, body, ok := strings.Cut(prompt, groupPrompt)
		if !ok {
			t.Fatal("missing evidence")
		}
		var evidence []GroupTheme
		if err := json.Unmarshal([]byte(body), &evidence); err != nil {
			t.Fatal(err)
		}
		result, err := json.Marshal([]GroupTheme{{Text: "Finding", SourceIDs: evidence[0].SourceIDs}})
		return string(result), err
	})
	if _, err := SummarizeGroup(context.Background(), g, articles, "Linux"); err != nil {
		t.Fatal(err)
	}
	if calls < 3 {
		t.Fatal("did not exercise reduction")
	}
}

func TestGroupPromptSeparatesStatedAndLearnedTopics(t *testing.T) {
	g := groupGeneratorFunc(func(prompt string) (string, error) {
		if !strings.Contains(prompt, `Reader focus topics: ["Linux"]`) {
			t.Fatal("missing stated topics")
		}
		if !strings.Contains(prompt, `Inferred reader interests (weaker than the focus topics): ["Cooking"]`) {
			t.Fatal("missing learned topics")
		}
		return `[{"text":"Finding","source_ids":[1]}]`, nil
	})
	focus := GroupFocus{Stated: []string{"Linux"}, Learned: []string{"Cooking"}}
	if _, err := SummarizeGroupFocused(context.Background(), g, []db.Article{{ID: 1}}, focus); err != nil {
		t.Fatal(err)
	}
	plain := groupGeneratorFunc(func(prompt string) (string, error) {
		if strings.Contains(prompt, "Inferred reader interests") || strings.Contains(prompt, "Reader focus topics") {
			t.Fatal("topic text without topics")
		}
		return `[{"text":"Finding","source_ids":[1]}]`, nil
	})
	if _, err := SummarizeGroupFocused(context.Background(), plain, []db.Article{{ID: 1}}, GroupFocus{}); err != nil {
		t.Fatal(err)
	}
}
