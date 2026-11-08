package main

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type article struct {
	ID          int64     `json:"ID"`
	FeedID      int64     `json:"FeedID"`
	Title       string    `json:"Title"`
	Link        string    `json:"Link"`
	Content     string    `json:"Content"`
	Summary     string    `json:"Summary"`
	PublishedAt time.Time `json:"PublishedAt"`
	Read        bool      `json:"Read"`
}
type thread struct {
	ID       string
	Articles []article
	Title    string
	Latest   time.Time
	Sources  int
	New      int
}
type corrections struct {
	Together map[int64]string `json:"together"`
	Separate map[int64]bool   `json:"separate"`
	Hidden   map[string]bool  `json:"hidden"`
}

func cloneCorrections(c corrections) corrections {
	out := corrections{Together: map[int64]string{}, Separate: map[int64]bool{}, Hidden: map[string]bool{}}
	for k, v := range c.Together {
		out.Together[k] = v
	}
	for k, v := range c.Separate {
		out.Separate[k] = v
	}
	for k, v := range c.Hidden {
		out.Hidden[k] = v
	}
	return out
}

var stopWords = map[string]bool{"the": true, "and": true, "for": true, "with": true, "from": true, "this": true, "that": true, "after": true, "before": true, "about": true, "into": true, "over": true, "under": true, "says": true, "said": true, "report": true, "reports": true, "update": true, "updates": true, "latest": true, "new": true, "how": true, "why": true, "what": true, "when": true, "where": true, "are": true, "was": true, "were": true, "has": true, "have": true, "its": true, "their": true, "more": true}

func words(text string) map[string]bool {
	out := map[string]bool{}
	var b strings.Builder
	flush := func() {
		word := strings.ToLower(b.String())
		b.Reset()
		if len(word) >= 4 && !stopWords[word] {
			out[word] = true
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}
func titleKey(title string) string {
	tokens := words(title)
	keys := make([]string, 0, len(tokens))
	for token := range tokens {
		keys = append(keys, token)
	}
	sort.Strings(keys)
	return strings.Join(keys, " ")
}
func overlap(a, b map[string]bool, df map[string]int, total int) (float64, int) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0
	}
	var shared, union float64
	rare := 0
	seen := map[string]bool{}
	for term := range a {
		seen[term] = true
	}
	for term := range b {
		seen[term] = true
	}
	for term := range seen {
		weight := 1.0 + float64(total)/(1+float64(df[term]))
		if a[term] && b[term] {
			shared += weight
			if df[term] <= max(4, total/3) {
				rare++
			}
		}
		union += weight
	}
	return shared / union, rare
}
func stableID(id int64) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(id, 10)))
	return "story-" + hex.EncodeToString(sum[:6])
}
func buildThreads(articles []article, manual corrections) []thread {
	if len(articles) > 500 {
		articles = articles[:500]
	}
	n := len(articles)
	parent := make([]int, n)
	titleTokens := make([]map[string]bool, n)
	contentTokens := make([]map[string]bool, n)
	df := map[string]int{}
	for i, a := range articles {
		parent[i] = i
		titleTokens[i] = words(a.Title)
		body := a.Summary
		if body == "" {
			body = a.Content
		}
		if len(body) > 1200 {
			body = body[:1200]
		}
		contentTokens[i] = words(body)
		for term := range titleTokens[i] {
			df[term]++
		}
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	join := func(i, j int) {
		pi, pj := find(i), find(j)
		if pi != pj {
			if articles[pi].ID < articles[pj].ID {
				parent[pj] = pi
			} else {
				parent[pi] = pj
			}
		}
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			a, b := articles[i], articles[j]
			if manual.Separate[a.ID] || manual.Separate[b.ID] {
				continue
			}
			if group := manual.Together[a.ID]; group != "" && group == manual.Together[b.ID] {
				join(i, j)
				continue
			}
			if group := manual.Together[a.ID]; group != "" && manual.Together[b.ID] != "" && group != manual.Together[b.ID] {
				continue
			}
			delta := a.PublishedAt.Sub(b.PublishedAt)
			if delta < 0 {
				delta = -delta
			}
			if delta > 96*time.Hour {
				continue
			}
			if titleKey(a.Title) == titleKey(b.Title) && titleKey(a.Title) != "" {
				join(i, j)
				continue
			}
			score, rare := overlap(titleTokens[i], titleTokens[j], df, n)
			contentScore, _ := overlap(contentTokens[i], contentTokens[j], df, n)
			if rare >= 2 && (score >= 0.60 || (score >= 0.44 && contentScore >= 0.40)) {
				join(i, j)
			}
		}
	}
	groups := map[int][]article{}
	for i, a := range articles {
		root := find(i)
		groups[root] = append(groups[root], a)
	}
	var out []thread
	for _, list := range groups {
		sort.Slice(list, func(i, j int) bool { return list[i].PublishedAt.Before(list[j].PublishedAt) })
		minID := list[0].ID
		sources := map[int64]bool{}
		newest := time.Time{}
		title := list[0].Title
		unread := 0
		for _, a := range list {
			if a.ID < minID {
				minID = a.ID
			}
			sources[a.FeedID] = true
			if a.PublishedAt.After(newest) {
				newest = a.PublishedAt
				title = a.Title
			}
			if !a.Read {
				unread++
			}
		}
		id := stableID(minID)
		if manual.Hidden[id] {
			continue
		}
		out = append(out, thread{ID: id, Articles: list, Title: title, Latest: newest, Sources: len(sources), New: unread})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Latest.Equal(out[j].Latest) {
			return out[i].ID < out[j].ID
		}
		return out[i].Latest.After(out[j].Latest)
	})
	return out
}
