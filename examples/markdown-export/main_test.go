package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderNoteAndPortableMode(t *testing.T) {
	a := article{ID: 1, Title: "A story", Link: "https://example.com/story", Content: "Body text", Summary: "Short summary", Author: "Ada", FeedTitle: "Daily", Categories: []string{"News"}, PublishedAt: time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)}
	config := options{Folder: "Tide", Filename: "{date}-{title}.md", IncludeSummary: true, Tags: []string{"Reading"}}
	note := renderNote(a, "selected line", config)
	for _, fragment := range []string{"title: \"A story\"", "feed: \"Daily\"", "## Summary", "Short summary", "## Highlight", "selected line", "## Article", "#news"} {
		if !strings.Contains(note, fragment) {
			t.Fatalf("missing %q in %q", fragment, note)
		}
	}
	config.Portable = true
	note = renderNote(a, "", config)
	if strings.Contains(note, "#news") {
		t.Fatal("portable note included Obsidian tags")
	}
	path, err := notePath("/vault", a, config)
	if err != nil || filepath.Base(path) != "2026-11-07-a-story.md" {
		t.Fatalf("path %q %v", path, err)
	}
	config.Folder = "../escape"
	if _, err := notePath("/vault", a, config); err == nil {
		t.Fatal("unsafe folder accepted")
	}
	config.Folder = "Tide"
	config.Filename = "../escape.md"
	if _, err := notePath("/vault", a, config); err == nil {
		t.Fatal("unsafe filename accepted")
	}
}
