package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type InterestActivity struct {
	URL        string    `json:"url"`
	Title      string    `json:"title"`
	Categories []string  `json:"categories"`
	Starred    bool      `json:"starred"`
	BrowserAt  time.Time `json:"browser_at"`
	StarredAt  time.Time `json:"starred_at"`
}

type InterestSuggestion struct {
	Topic        string   `json:"topic"`
	SourceURLs   []string `json:"source_urls"`
	SourceTitles []string `json:"source_titles"`
}

// RecordInterestActivity records deliberate actions. Callers enforce the opt-in.
func (db *DB) RecordInterestActivity(article Article, action string, active bool, now time.Time) error {
	if action != "star" && action != "browser" {
		return fmt.Errorf("unknown interest action %q", action)
	}
	url := strings.TrimSpace(article.Link)
	if url == "" {
		return nil
	}
	if action == "star" && !active {
		_, err := db.Exec("UPDATE interest_activity SET starred_at=0 WHERE url=?", url)
		return err
	}
	if !active {
		return nil
	}
	categories, err := json.Marshal(article.Categories)
	if err != nil {
		return err
	}
	column := "browser_at"
	if action == "star" {
		column = "starred_at"
	}
	_, err = db.Exec(`INSERT INTO interest_activity(url,title,categories,`+column+`) VALUES(?,?,?,?)
 ON CONFLICT(url) DO UPDATE SET title=excluded.title,categories=excluded.categories,`+column+`=excluded.`+column, url, article.Title, string(categories), now.Unix())
	return err
}

func (db *DB) InterestEvidence(now time.Time) ([]InterestActivity, error) {
	cutoff := now.Add(-90 * 24 * time.Hour).Unix()
	rows, err := db.Query(`SELECT url,title,categories,starred_at,browser_at FROM interest_activity
 WHERE (starred_at>=? OR browser_at>=?) AND MAX(starred_at,browser_at)<=?
 ORDER BY (starred_at>=?) DESC,MAX(starred_at,browser_at) DESC,url LIMIT 100`, cutoff, cutoff, now.Unix(), cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []InterestActivity
	for rows.Next() {
		var a InterestActivity
		var cats string
		var star, browser int64
		if err := rows.Scan(&a.URL, &a.Title, &cats, &star, &browser); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(cats), &a.Categories); err != nil {
			return nil, err
		}
		a.Starred = star >= cutoff
		if star > 0 {
			a.StarredAt = time.Unix(star, 0)
		}
		if browser > 0 {
			a.BrowserAt = time.Unix(browser, 0)
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

func (db *DB) ListInterestSuggestions() ([]InterestSuggestion, error) {
	rows, err := db.Query("SELECT topic,source_urls,source_titles FROM interest_suggestions ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []InterestSuggestion
	for rows.Next() {
		var s InterestSuggestion
		var urls, titles string
		if err := rows.Scan(&s.Topic, &urls, &titles); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(urls), &s.SourceURLs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(titles), &s.SourceTitles); err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, rows.Err()
}

func (db *DB) ReplaceInterestSuggestions(suggestions []InterestSuggestion) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM interest_suggestions"); err != nil {
		return err
	}
	for i, s := range suggestions {
		urls, err := json.Marshal(s.SourceURLs)
		if err != nil {
			return err
		}
		titles, err := json.Marshal(s.SourceTitles)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO interest_suggestions(topic,source_urls,source_titles,position) VALUES(?,?,?,?)", s.Topic, string(urls), string(titles), i); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (db *DB) DismissInterestSuggestion(topic string) error {
	_, err := db.Exec("DELETE FROM interest_suggestions WHERE topic=?", topic)
	return err
}

func (db *DB) ResetInterestLearning() error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"interest_activity", "interest_suggestions", "interest_learning"} {
		if _, err = tx.Exec("DELETE FROM " + table); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Learning is rerun at most this often, and only when there is newer activity.
const (
	interestLearningInterval = 3 * 24 * time.Hour
	interestLearningMinimum  = 5
)

// InterestLearningDue reports whether enough new deliberate activity has built
// up since the last inference to justify another provider request.
func (db *DB) InterestLearningDue(now time.Time) (bool, error) {
	evidence, err := db.InterestEvidence(now)
	if err != nil || len(evidence) < interestLearningMinimum {
		return false, err
	}
	var ranAt int64
	err = db.QueryRow("SELECT ran_at FROM interest_learning WHERE id=1").Scan(&ranAt)
	if err == sql.ErrNoRows {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if now.Unix()-ranAt < int64(interestLearningInterval/time.Second) {
		return false, nil
	}
	for _, a := range evidence {
		if a.StarredAt.Unix() > ranAt || a.BrowserAt.Unix() > ranAt {
			return true, nil
		}
	}
	return false, nil
}

// SaveLearnedInterests stores inferred topics and stamps the run in one step.
func (db *DB) SaveLearnedInterests(suggestions []InterestSuggestion, now time.Time) error {
	if err := db.ReplaceInterestSuggestions(suggestions); err != nil {
		return err
	}
	_, err := db.Exec("INSERT INTO interest_learning(id,ran_at) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET ran_at=excluded.ran_at", now.Unix())
	return err
}

// LearnedInterestTopics returns inferred topics in rank order.
func (db *DB) LearnedInterestTopics() ([]string, error) {
	rows, err := db.ListInterestSuggestions()
	if err != nil {
		return nil, err
	}
	topics := make([]string, 0, len(rows))
	for _, r := range rows {
		topics = append(topics, r.Topic)
	}
	return topics, nil
}
