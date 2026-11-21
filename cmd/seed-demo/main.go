// seed-demo adds fictional Daily Briefing fixtures to the current Tide database.
// Repeating it refreshes only demo publication dates, preserving read/saved state.
package main

import (
	"fmt"
	"html"
	"os"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

type demoFeed struct {
	slug, title string
	headlines   []string
}

var demoFeeds = []demoFeed{
	{"technology", "Demo · Technology", []string{
		"Local-first apps make room for slower, calmer workflows",
		"A tiny open-source tool turns RSS into a reading queue",
		"What changes when software works without an account",
		"Designing keyboard shortcuts people can remember",
		"Weekend build log: a distraction-free news reader",
		"Archive: choosing tools that keep your data portable",
	}},
	{"science", "Demo · Science", []string{
		"Researchers map how city trees cool a neighborhood",
		"A pocket-sized sensor makes air-quality patterns visible",
		"Why small changes in sleep routines can matter",
		"Field notes: listening to the sounds beneath a pond",
		"How to read a scientific claim without the hype",
		"Archive: a guide to spotting patterns in noisy data",
	}},
	{"design", "Demo · Design", []string{
		"An interface that explains itself before asking for input",
		"What a good empty state should help you do next",
		"Small typography changes that make dense screens easier to scan",
		"Building a color palette that survives light and dark themes",
		"Behind the scenes: turning a settings wall into a simple menu",
		"Archive: why familiar controls often beat clever ones",
	}},
}

func main() {
	database, err := db.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer database.Close()
	if err := seedDemo(database, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Demo data ready: 3 feeds and 18 fictional articles in Demo · Daily Briefing.")
	fmt.Println("New fixtures start with 12 recent unread, 3 recent read, 3 older, and 3 saved articles.")
	fmt.Println("Existing data and read/saved choices are preserved. Re-running refreshes demo dates.")
	fmt.Println("Restart Tide, open Daily Briefing, and press r. Use f to choose the Demo feeds.")
}
func seedDemo(database *db.DB, now time.Time) error {
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR IGNORE INTO folders(name) VALUES(?)`, "Demo · Daily Briefing"); err != nil {
		return err
	}
	var folderID int64
	if err := tx.QueryRow(`SELECT id FROM folders WHERE name=?`, "Demo · Daily Briefing").Scan(&folderID); err != nil {
		return err
	}
	ages := []time.Duration{15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 10 * time.Hour, 36 * time.Hour}
	for _, f := range demoFeeds {
		url := "https://demo.tide.invalid/" + f.slug + ".xml"
		if _, err := tx.Exec(`INSERT INTO feeds(url,title,description,folder_id,last_fetched) VALUES(?,?,?,?,?) ON CONFLICT(url) DO NOTHING`, url, f.title, "Fictional local demo content for Daily Briefing; this is not a live feed.", folderID, now.Unix()); err != nil {
			return err
		}
		var feedID int64
		if err := tx.QueryRow(`SELECT id FROM feeds WHERE url=?`, url).Scan(&feedID); err != nil {
			return err
		}
		for i, title := range f.headlines {
			guid := fmt.Sprintf("tide-daily-briefing-demo-v1:%s:%d", f.slug, i+1)
			summary := "Fictional demo story for Tide's Daily Briefing. Use it to explore headlines, feed selection, and reading directly in Tide."
			content := "<h1>" + html.EscapeString(title) + "</h1><p><strong>Demo article</strong> — this is fictional sample content, not a real news report.</p><p>" + html.EscapeString(summary) + "</p><h2>Try it in Tide</h2><ul><li>Open this headline from Daily Briefing.</li><li>Save it for later or mark it read.</li><li>Choose different demo feeds to change your digest.</li></ul><p>Your own feeds and articles stay separate from these fixtures.</p>"
			// Only the reserved demo GUID's date changes on repeat runs. Never reset
			// someone's reading progress, edits, saved flags, or existing real articles.
			if _, err := tx.Exec(`INSERT INTO articles(feed_id,guid,title,link,content,summary,published_at,read,starred,author) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(feed_id,guid) DO UPDATE SET published_at=excluded.published_at`, feedID, guid, title, fmt.Sprintf("https://demo.tide.invalid/%s/articles/%d", f.slug, i+1), content, summary, now.Add(-ages[i]).Unix(), i == 4, i == 2, "Tide Demo"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
