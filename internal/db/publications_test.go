package db

import (
	"sync"
	"testing"
	"time"
)

func TestPluginPublicationOwnershipSnapshotsAndArchive(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, id := range []string{"dev.test.one", "dev.test.two"} {
		if err := d.SavePlugin(PluginInstallation{ID: id, Version: "1.0.0", Path: t.TempDir(), Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	source, err := d.EnsurePluginSource("dev.test.one", "morning", "Morning briefing", "")
	if err != nil || source.Kind != "plugin" || !source.Active {
		t.Fatalf("source %+v %v", source, err)
	}
	renamed, err := d.EnsurePluginSource("dev.test.one", "morning", "My weekday briefing", "News and weather")
	if err != nil || renamed.ID != source.ID || renamed.Title != "My weekday briefing" || renamed.Description != "News and weather" {
		t.Fatalf("source rename was not applied in place: %+v %v", renamed, err)
	}
	now := time.Now()
	a, err := d.PublishEdition("dev.test.one", "morning", "today", "First", "Original", now)
	if err != nil {
		t.Fatal(err)
	}
	d.MarkRead(a.ID, true)
	d.SetStarred(a.ID, true)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := d.PublishEdition("dev.test.one", "morning", "today", "Changed", "Changed", now)
			if err != nil || got.ID != a.ID || got.Content != "Original" || !got.Read || !got.Starred {
				t.Errorf("retry mutated snapshot: %+v %v", got, err)
			}
		}()
	}
	wg.Wait()
	if _, err := d.GetPublication("dev.test.two", "morning", "today"); err == nil {
		t.Fatal("cross-plugin read")
	}
	if _, err := d.PublishEdition("dev.test.two", "morning", "today", "Other", "", now); err == nil {
		t.Fatal("cross-plugin write")
	}
	history, err := d.PublishEdition("dev.test.one", "morning", "plain-history", "Plain history", "Archive", now.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.MarkRead(history.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := d.SetPluginEnabled("dev.test.one", false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PublishEdition("dev.test.one", "morning", "later", "Later", "", now); err == nil {
		t.Fatal("disabled write")
	}
	if err := d.RemovePlugin("dev.test.one"); err != nil {
		t.Fatal(err)
	}
	archived, err := d.GetFeed(source.ID)
	if err != nil || archived.Active || archived.PluginID != "dev.test.one" {
		t.Fatal("archive provenance lost")
	}
	if _, err := d.PruneReadArticles(now.Add(24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetArticleByID(history.ID); err != nil {
		t.Fatal("retention removed generated historical edition")
	}
	got, err := d.GetArticleByID(a.ID)
	if err != nil || got.Content != "Original" || !got.Starred {
		t.Fatal("archived edition lost")
	}
}
