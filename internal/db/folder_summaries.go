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

type FolderSummary struct {
	Text, Fingerprint string
	SourceIDs         []int64
	ArticleCount      int
	GeneratedAt       time.Time
}

func (db *DB) SetFolderSummarySettings(id int64, enabled bool, coverage string) error {
	switch coverage {
	case CoverageAll, CoverageWeek, CoverageUnread:
	default:
		return fmt.Errorf("unknown summary coverage %q", coverage)
	}
	_, err := db.Exec(`INSERT INTO folder_summary_settings(folder_id,enabled,coverage) VALUES(?,?,?) ON CONFLICT(folder_id) DO UPDATE SET enabled=excluded.enabled, coverage=excluded.coverage`, id, enabled, coverage)
	return err
}

func (db *DB) FolderSummaryInputs(id int64, coverage string, now time.Time) ([]Article, string, error) {
	query := `SELECT ` + articleColumns + ` FROM articles WHERE feed_id IN (SELECT id FROM feeds WHERE folder_id=?)`
	args := []any{id}
	switch coverage {
	case CoverageAll:
	case CoverageWeek:
		query += " AND published_at BETWEEN ? AND ?"
		args = append(args, now.Add(-7*24*time.Hour).Unix(), now.Unix())
	case CoverageUnread:
		query += " AND read=0"
	default:
		return nil, "", fmt.Errorf("unknown summary coverage %q", coverage)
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

func (db *DB) LoadFolderSummary(id int64, coverage string) (*FolderSummary, error) {
	var s FolderSummary
	var ids string
	var generated int64
	err := db.QueryRow(`SELECT body,source_ids,fingerprint,article_count,generated_at FROM folder_summaries WHERE folder_id=? AND coverage=?`, id, coverage).Scan(&s.Text, &ids, &s.Fingerprint, &s.ArticleCount, &generated)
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

func (db *DB) SaveFolderSummary(id int64, coverage string, s FolderSummary) error {
	ids, err := json.Marshal(s.SourceIDs)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO folder_summaries(folder_id,coverage,body,source_ids,fingerprint,article_count,generated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(folder_id,coverage) DO UPDATE SET body=excluded.body, source_ids=excluded.source_ids, fingerprint=excluded.fingerprint, article_count=excluded.article_count, generated_at=excluded.generated_at`, id, coverage, s.Text, string(ids), s.Fingerprint, s.ArticleCount, s.GeneratedAt.Unix())
	return err
}
