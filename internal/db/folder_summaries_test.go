package db

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestFolderSummaryCoverageAndPersistence(t *testing.T) {
	d := openTestDB(t)
	folder, err := d.AddFolder("Research", "")
	if err != nil {
		t.Fatal(err)
	}
	folders, err := d.ListFolders()
	if err != nil || len(folders) != 1 || folders[0].SummaryEnabled || folders[0].SummaryCoverage != CoverageAll {
		t.Fatalf("defaults: %+v %v", folders, err)
	}
	now := time.Unix(1800000000, 0)
	cutoff := now.Add(-7 * 24 * time.Hour)
	// More than the merged article list's 200-row display limit.
	for i := 0; i < 3; i++ {
		feed, err := d.AddFeed(fmt.Sprintf("https://example.org/%d", i), "Feed", "")
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if err = d.SetFeedFolder(feed, folder); err != nil {
				t.Fatal(err)
			}
		}
		var batch []Article
		for j := 0; j < 111; j++ {
			date := cutoff
			if j == 0 {
				date = cutoff.Add(-time.Second)
			}
			batch = append(batch, Article{FeedID: feed, GUID: fmt.Sprint(j), Title: "Article", PublishedAt: date, Read: j == 1})
		}
		if _, err = d.UpsertArticles(batch); err != nil {
			t.Fatal(err)
		}
	}
	var fingerprint string
	var id int64
	for coverage, want := range map[string]int{CoverageAll: 222, CoverageWeek: 220, CoverageUnread: 220} {
		rows, fp, err := d.FolderSummaryInputs(folder, coverage, now)
		if err != nil || len(rows) != want {
			t.Fatalf("%s: got %d, %v", coverage, len(rows), err)
		}
		if coverage == CoverageAll {
			fingerprint = fp
			id = rows[0].ID
		}
	}
	if err = d.MarkRead(id, true); err != nil {
		t.Fatal(err)
	}
	_, fp, err := d.FolderSummaryInputs(folder, CoverageAll, now)
	if err != nil || fp != fingerprint {
		t.Fatalf("read state changed all fingerprint: %v", err)
	}
	if err = d.UpdateArticleContent(id, "revised"); err != nil {
		t.Fatal(err)
	}
	_, fp, err = d.FolderSummaryInputs(folder, CoverageAll, now)
	if err != nil || fp == fingerprint {
		t.Fatalf("content edit missed: %v", err)
	}
	if err = d.SetFolderSummarySettings(folder, true, CoverageWeek); err != nil {
		t.Fatal(err)
	}
	s := FolderSummary{Text: "overview", SourceIDs: []int64{id}, ArticleCount: 220, Fingerprint: fp, GeneratedAt: now}
	if err = d.SaveFolderSummary(folder, CoverageWeek, s); err != nil {
		t.Fatal(err)
	}
	if err = d.RenameFolder(folder, "Renamed"); err != nil {
		t.Fatal(err)
	}
	other, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	folders, err = other.ListFolders()
	if err != nil || !folders[0].SummaryEnabled || folders[0].SummaryCoverage != CoverageWeek {
		t.Fatalf("settings: %+v %v", folders, err)
	}
	cached, err := other.LoadFolderSummary(folder, CoverageWeek)
	if err != nil || !reflect.DeepEqual(cached, &s) {
		t.Fatalf("cache: %+v %v", cached, err)
	}
	absent, err := other.LoadFolderSummary(folder, CoverageAll)
	if err != nil || absent != nil {
		t.Fatalf("wrong coverage cache: %+v %v", absent, err)
	}
	if err = d.DeleteFolder(folder); err != nil {
		t.Fatal(err)
	}
	cached, err = other.LoadFolderSummary(folder, CoverageWeek)
	if err != nil || cached != nil {
		t.Fatalf("cache survived deletion: %+v %v", cached, err)
	}
}
