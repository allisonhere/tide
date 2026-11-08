package main

import (
	"testing"
	"time"
)

func fixtures() []article {
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	return []article{
		{ID: 10, FeedID: 1, Title: "Orion rocket launches from Florida at dawn", Content: "Orion rocket lifted off from Kennedy Space Center in Florida", PublishedAt: now},
		{ID: 11, FeedID: 2, Title: "Orion rocket launches from Florida", Content: "The Orion rocket launched from the Kennedy Space Center", PublishedAt: now.Add(time.Hour)},
		{ID: 12, FeedID: 3, Title: "Florida lawmakers debate insurance reform", Content: "Lawmakers proposed a new insurance bill", PublishedAt: now.Add(2 * time.Hour)},
		{ID: 13, FeedID: 4, Title: "Orion rocket launches from Florida", Content: "Syndicated coverage", PublishedAt: now.Add(3 * time.Hour)},
		{ID: 14, FeedID: 5, Title: "Orion rocket launches from Florida", PublishedAt: now.Add(20 * 24 * time.Hour)},
	}
}
func TestClusteringKeepsRelatedStoriesAndRejectsKeywordCollision(t *testing.T) {
	threads := buildThreads(fixtures(), corrections{})
	if len(threads) != 3 {
		t.Fatalf("threads=%d: %+v", len(threads), threads)
	}
	var found bool
	for _, th := range threads {
		if len(th.Articles) == 3 {
			found = true
			if th.Sources != 3 || th.ID != stableID(10) {
				t.Fatalf("group: %+v", th)
			}
		}
	}
	if !found {
		t.Fatal("related coverage not grouped")
	}
}
func TestManualCorrectionsSurviveRebuild(t *testing.T) {
	articles := fixtures()
	manual := corrections{Separate: map[int64]bool{11: true}, Together: map[int64]string{12: "manual", 14: "manual"}}
	first := buildThreads(articles, manual)
	second := buildThreads(articles, manual)
	if len(first) != len(second) {
		t.Fatal("non-deterministic rebuild")
	}
	var separate, merged bool
	for _, th := range first {
		if len(th.Articles) == 1 && th.Articles[0].ID == 11 {
			separate = true
		}
		if len(th.Articles) == 2 && (th.Articles[0].ID == 12 || th.Articles[1].ID == 12) {
			merged = true
		}
	}
	if !separate || !merged {
		t.Fatalf("manual corrections lost: %+v", first)
	}
}
