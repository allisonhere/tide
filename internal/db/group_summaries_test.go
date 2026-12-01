package db

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestGroupSummaryCoverageAndPersistence(t *testing.T) {
	d := openTestDB(t)
	folder, err := d.AddFolder("Research", "")
	if err != nil {
		t.Fatal(err)
	}
	scope := SummaryScope{ScopeFolder, folder}
	if scope.DefaultCoverage() != CoverageAll || (SummaryScope{Kind: ScopeAll}).DefaultCoverage() != CoverageWeek {
		t.Fatal("unexpected default coverage")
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
		rows, fp, err := d.GroupSummaryInputs(scope, coverage, now)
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
	_, fp, err := d.GroupSummaryInputs(scope, CoverageAll, now)
	if err != nil || fp != fingerprint {
		t.Fatalf("read state changed all fingerprint: %v", err)
	}
	if err = d.UpdateArticleContent(id, "revised"); err != nil {
		t.Fatal(err)
	}
	_, fp, err = d.GroupSummaryInputs(scope, CoverageAll, now)
	if err != nil || fp == fingerprint {
		t.Fatalf("content edit missed: %v", err)
	}
	if err = d.SetGroupCoverage(scope, CoverageWeek); err != nil {
		t.Fatal(err)
	}
	s := GroupSummary{Text: "overview", SourceIDs: []int64{id}, ArticleCount: 220, Fingerprint: fp, GeneratedAt: now}
	if err = d.SaveGroupSummary(scope, CoverageWeek, s); err != nil {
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
	coverages, err := other.GroupCoverages()
	if err != nil || coverages[scope] != CoverageWeek {
		t.Fatalf("settings: %+v %v", coverages, err)
	}
	cached, err := other.LoadGroupSummary(scope, CoverageWeek)
	if err != nil || !reflect.DeepEqual(cached, &s) {
		t.Fatalf("cache: %+v %v", cached, err)
	}
	absent, err := other.LoadGroupSummary(scope, CoverageAll)
	if err != nil || absent != nil {
		t.Fatalf("wrong coverage cache: %+v %v", absent, err)
	}
	if err = d.DeleteFolder(folder); err != nil {
		t.Fatal(err)
	}
	cached, err = other.LoadGroupSummary(scope, CoverageWeek)
	if err != nil || cached != nil {
		t.Fatalf("cache survived deletion: %+v %v", cached, err)
	}
}

func TestGroupSummaryScopes(t *testing.T) {
	d := openTestDB(t)
	folder, err := d.AddFolder("Research", "")
	if err != nil {
		t.Fatal(err)
	}
	var feeds []int64
	for i := 0; i < 2; i++ {
		feed, err := d.AddFeed(fmt.Sprintf("https://example.org/%d", i), "Feed", "")
		if err != nil {
			t.Fatal(err)
		}
		feeds = append(feeds, feed)
		for j := 0; j <= i; j++ {
			if err = d.UpsertArticle(Article{FeedID: feed, GUID: fmt.Sprint(j), PublishedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = d.SetFeedFolder(feeds[0], folder); err != nil {
		t.Fatal(err)
	}
	for scope, want := range map[SummaryScope]int{
		{Kind: ScopeAll}:      3,
		{ScopeFolder, folder}: 1,
		{Kind: ScopeFolder}:   2, // uncategorized
		{ScopeFeed, feeds[1]}: 2,
	} {
		rows, _, err := d.GroupSummaryInputs(scope, CoverageAll, time.Now())
		if err != nil || len(rows) != want {
			t.Fatalf("%+v: got %d, %v", scope, len(rows), err)
		}
	}
	feed := SummaryScope{ScopeFeed, feeds[1]}
	if err = d.SetGroupCoverage(feed, CoverageUnread); err != nil {
		t.Fatal(err)
	}
	if err = d.SaveGroupSummary(feed, CoverageUnread, GroupSummary{Text: "feed", GeneratedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err = d.DeleteFeed(feeds[1]); err != nil {
		t.Fatal(err)
	}
	cached, err := d.LoadGroupSummary(feed, CoverageUnread)
	if err != nil || cached != nil {
		t.Fatalf("cache survived feed deletion: %+v %v", cached, err)
	}
	coverages, err := d.GroupCoverages()
	if err != nil || len(coverages) != 0 {
		t.Fatalf("settings survived feed deletion: %+v %v", coverages, err)
	}
}

func TestGroupSummaryMigrationKeepsFolderSummaries(t *testing.T) {
	d := openTestDB(t)
	folder, err := d.AddFolder("Research", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO folder_summary_settings VALUES(?,1,'unread')`,
		`INSERT INTO folder_summaries VALUES(?,'unread','kept','[7]','print',1,1800000000)`,
	} {
		if _, err := d.Exec(statement, folder); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(`PRAGMA user_version = 17`); err != nil {
		t.Fatal(err)
	}
	if err := d.migrateSchema(); err != nil {
		t.Fatal(err)
	}
	scope := SummaryScope{ScopeFolder, folder}
	coverages, err := d.GroupCoverages()
	if err != nil || coverages[scope] != CoverageUnread {
		t.Fatalf("settings: %+v %v", coverages, err)
	}
	cached, err := d.LoadGroupSummary(scope, CoverageUnread)
	if err != nil || cached == nil || cached.Text != "kept" || len(cached.SourceIDs) != 1 {
		t.Fatalf("cache: %+v %v", cached, err)
	}
}
