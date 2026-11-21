package main

import (
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

func TestSeedDemoPreservesExistingDataAndReadingProgress(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	realFeed, err := database.AddFeed("https://example.com/real.xml", "Real feed", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpsertArticle(db.Article{FeedID: realFeed, GUID: "real", Title: "Real article", Content: "Original content", Read: true, Starred: true}); err != nil {
		t.Fatal(err)
	}
	existing, err := database.ListArticles(realFeed)
	if err != nil || len(existing) != 1 {
		t.Fatal("real fixture missing")
	}
	if err := database.SetStarred(existing[0].ID, true); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	if err := seedDemo(database, now); err != nil {
		t.Fatal(err)
	}
	var count, recentUnread, recentRead, older, saved int
	database.QueryRow(`SELECT count(*) FROM articles WHERE guid LIKE 'tide-daily-briefing-demo-v1:%'`).Scan(&count)
	if count != 18 {
		t.Fatalf("demo article count %d", count)
	}
	database.QueryRow(`SELECT count(*) FROM articles WHERE guid LIKE 'tide-daily-briefing-demo-v1:%' AND published_at>=? AND read=0`, now.Add(-24*time.Hour).Unix()).Scan(&recentUnread)
	database.QueryRow(`SELECT count(*) FROM articles WHERE guid LIKE 'tide-daily-briefing-demo-v1:%' AND published_at>=? AND read=1`, now.Add(-24*time.Hour).Unix()).Scan(&recentRead)
	database.QueryRow(`SELECT count(*) FROM articles WHERE guid LIKE 'tide-daily-briefing-demo-v1:%' AND published_at<?`, now.Add(-24*time.Hour).Unix()).Scan(&older)
	database.QueryRow(`SELECT count(*) FROM articles WHERE guid LIKE 'tide-daily-briefing-demo-v1:%' AND starred=1`).Scan(&saved)
	if recentUnread != 12 || recentRead != 3 || older != 3 || saved != 3 {
		t.Fatalf("fixture states %d/%d/%d/%d", recentUnread, recentRead, older, saved)
	}
	var demoID int64
	if err := database.QueryRow(`SELECT id FROM articles WHERE guid='tide-daily-briefing-demo-v1:technology:1'`).Scan(&demoID); err != nil {
		t.Fatal(err)
	}
	database.MarkRead(demoID, true)
	database.SetStarred(demoID, true)
	later := now.Add(48 * time.Hour)
	if err := seedDemo(database, later); err != nil {
		t.Fatal(err)
	}
	database.QueryRow(`SELECT count(*) FROM articles`).Scan(&count)
	if count != 19 {
		t.Fatal("repeat run duplicated data")
	}
	demo, err := database.GetArticleByID(demoID)
	if err != nil || !demo.Read || !demo.Starred || demo.PublishedAt.Unix() != later.Add(-15*time.Minute).Unix() {
		t.Fatal("repeat run reset reading state or failed to refresh date")
	}
	real, err := database.ListArticles(realFeed)
	if err != nil || len(real) != 1 || real[0].Title != "Real article" || real[0].Content != "Original content" || !real[0].Read || !real[0].Starred {
		t.Fatal("existing real data changed")
	}
}
