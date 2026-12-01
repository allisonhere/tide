package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const (
	CoverageAll    = "all"
	CoverageWeek   = "week"
	CoverageUnread = "unread"
)

// Summary scope kinds: every local article, one folder, or one feed.
const (
	ScopeAll    = "all"
	ScopeFolder = "folder"
	ScopeFeed   = "feed"
)

// SummaryScope names the articles a group summary covers. ID is zero for
// ScopeAll, and folder zero is the uncategorized group.
type SummaryScope struct {
	Kind string
	ID   int64
}

// DefaultCoverage is the coverage a scope has until the reader changes it.
// Everything starts at a week because the whole library is expensive to send.
func (s SummaryScope) DefaultCoverage() string {
	if s.Kind == ScopeAll {
		return CoverageWeek
	}
	return CoverageAll
}

type GroupSummary struct {
	Text, Fingerprint string
	SourceIDs         []int64
	ArticleCount      int
	GeneratedAt       time.Time
}

func validCoverage(coverage string) error {
	switch coverage {
	case CoverageAll, CoverageWeek, CoverageUnread:
		return nil
	}
	return fmt.Errorf("unknown summary coverage %q", coverage)
}

func (db *DB) SetGroupCoverage(scope SummaryScope, coverage string) error {
	if err := validCoverage(coverage); err != nil {
		return err
	}
	_, err := db.Exec(`INSERT INTO group_summary_settings(scope,target_id,coverage) VALUES(?,?,?) ON CONFLICT(scope,target_id) DO UPDATE SET coverage=excluded.coverage`, scope.Kind, scope.ID, coverage)
	return err
}

// GroupCoverages returns the coverage choices that differ from never being set.
func (db *DB) GroupCoverages() (map[SummaryScope]string, error) {
	rows, err := db.Query(`SELECT scope,target_id,coverage FROM group_summary_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	coverages := map[SummaryScope]string{}
	for rows.Next() {
		var scope SummaryScope
		var coverage string
		if err := rows.Scan(&scope.Kind, &scope.ID, &coverage); err != nil {
			return nil, err
		}
		coverages[scope] = coverage
	}
	return coverages, rows.Err()
}

func (db *DB) GroupSummaryInputs(scope SummaryScope, coverage string, now time.Time) ([]Article, string, error) {
	if err := validCoverage(coverage); err != nil {
		return nil, "", err
	}
	query := `SELECT ` + articleColumns + ` FROM articles WHERE `
	var args []any
	switch {
	case scope.Kind == ScopeAll:
		query += "1=1"
	case scope.Kind == ScopeFolder && scope.ID == 0:
		query += "feed_id IN (SELECT id FROM feeds WHERE folder_id IS NULL OR folder_id=0)"
	case scope.Kind == ScopeFolder:
		query += "feed_id IN (SELECT id FROM feeds WHERE folder_id=?)"
		args = append(args, scope.ID)
	case scope.Kind == ScopeFeed:
		query += "feed_id=?"
		args = append(args, scope.ID)
	default:
		return nil, "", fmt.Errorf("unknown summary scope %q", scope.Kind)
	}
	switch coverage {
	case CoverageWeek:
		query += " AND published_at BETWEEN ? AND ?"
		args = append(args, now.Add(-7*24*time.Hour).Unix(), now.Unix())
	case CoverageUnread:
		query += " AND read=0"
	}
	rows, err := db.Query(query+" ORDER BY published_at DESC,id DESC", args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	var articles []Article
	for rows.Next() {
		a, err := scanArticle(rows)
		if err != nil {
			return nil, "", err
		}
		articles = append(articles, a)
		// Reading and starring do not change source material. Unread coverage
		// already incorporates read-state changes through membership in the query.
		a.Read = false
		a.Starred = false
		a.Summary = ""
		if err := enc.Encode(a); err != nil {
			return nil, "", err
		}
	}
	return articles, fmt.Sprintf("%x", hash.Sum(nil)), rows.Err()
}

func (db *DB) LoadGroupSummary(scope SummaryScope, coverage string) (*GroupSummary, error) {
	var s GroupSummary
	var ids string
	var generated int64
	err := db.QueryRow(`SELECT body,source_ids,fingerprint,article_count,generated_at FROM group_summaries WHERE scope=? AND target_id=? AND coverage=?`, scope.Kind, scope.ID, coverage).Scan(&s.Text, &ids, &s.Fingerprint, &s.ArticleCount, &generated)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(ids), &s.SourceIDs); err != nil {
		return nil, err
	}
	s.GeneratedAt = time.Unix(generated, 0)
	return &s, nil
}

func (db *DB) SaveGroupSummary(scope SummaryScope, coverage string, s GroupSummary) error {
	ids, err := json.Marshal(s.SourceIDs)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO group_summaries(scope,target_id,coverage,body,source_ids,fingerprint,article_count,generated_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(scope,target_id,coverage) DO UPDATE SET body=excluded.body, source_ids=excluded.source_ids, fingerprint=excluded.fingerprint, article_count=excluded.article_count, generated_at=excluded.generated_at`, scope.Kind, scope.ID, coverage, s.Text, string(ids), s.Fingerprint, s.ArticleCount, s.GeneratedAt.Unix())
	return err
}
