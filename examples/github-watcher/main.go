package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/allisonhere/tide/sdk/go/pluginapi"
	"github.com/mattn/go-runewidth"
)

type item struct {
	Kind  string
	Title string
	URL   string
	State string
	When  time.Time
	Repo  string
}
type repoInfo struct {
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	Stars       int    `json:"stargazers_count"`
	Forks       int    `json:"forks_count"`
	Issues      int    `json:"open_issues_count"`
}
type githubItem struct {
	Name        string          `json:"name"`
	TagName     string          `json:"tag_name"`
	Title       string          `json:"title"`
	HTMLURL     string          `json:"html_url"`
	State       string          `json:"state"`
	Number      int             `json:"number"`
	PublishedAt time.Time       `json:"published_at"`
	CreatedAt   time.Time       `json:"created_at"`
	PullRequest json.RawMessage `json:"pull_request"`
	Type        string          `json:"type"`
	Actor       struct {
		Login string `json:"login"`
	} `json:"actor"`
	ID string `json:"id"`
}
type run struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Text string `json:"text"`
	FG   string `json:"fg,omitempty"`
	BG   string `json:"bg,omitempty"`
	Bold bool   `json:"bold,omitempty"`
}
type canvas struct {
	Width  int   `json:"width"`
	Height int   `json:"height"`
	Runs   []run `json:"runs"`
}
type watcher struct {
	mu            sync.Mutex
	token         string
	pollMinutes   int
	peer          *pluginapi.Peer
	client        *http.Client
	repos         []string
	info          map[string]repoInfo
	items         []item
	read          map[string]bool
	saved         map[string]bool
	tab           int
	cursor        int
	adding        bool
	input         string
	loading       bool
	status        string
	rateReset     time.Time
	rateRemaining int
	lastRefresh   time.Time
}

func newWatcher() *watcher {
	return &watcher{client: &http.Client{Timeout: 8 * time.Second}, info: map[string]repoInfo{}, read: map[string]bool{}, saved: map[string]bool{}, rateRemaining: 60, pollMinutes: 30}
}
func main() {
	w := newWatcher()
	w.peer = pluginapi.NewPeer(os.Stdin, os.Stdout, w.handle)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				w.refreshIfDue()
			case <-ctx.Done():
				return
			}
		}
	}()
	_ = w.peer.Serve(ctx)
}
func (w *watcher) handle(_ context.Context, method string, raw json.RawMessage) (any, *pluginapi.RPCError) {
	switch method {
	case "tide/initialize":
		go w.load()
		return map[string]string{"api": "1"}, nil
	case "view/render":
		var p struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		_ = json.Unmarshal(raw, &p)
		return map[string]any{"mode": "canvas", "canvas": w.render(p.Width, p.Height)}, nil
	case "view/event":
		var p struct {
			Key string `json:"key"`
		}
		_ = json.Unmarshal(raw, &p)
		w.event(p.Key)
		return nil, nil
	}
	return nil, &pluginapi.RPCError{Code: -32601, Message: "unknown method"}
}
func (w *watcher) call(method string, params any, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return w.peer.Call(ctx, method, params, out)
}
func (w *watcher) load() {
	var stored struct {
		Found bool   `json:"found"`
		Value []byte `json:"value"`
	}
	if w.call("host/storage.get", map[string]string{"key": "state"}, &stored) == nil && stored.Found {
		var state struct {
			Repos []string        `json:"repos"`
			Read  map[string]bool `json:"read"`
			Saved map[string]bool `json:"saved"`
		}
		if json.Unmarshal(stored.Value, &state) == nil {
			w.mu.Lock()
			w.repos = state.Repos
			if state.Read != nil {
				w.read = state.Read
			}
			if state.Saved != nil {
				w.saved = state.Saved
			}
			w.mu.Unlock()
		}
	}
	w.refresh()
}
func (w *watcher) persist() {
	w.mu.Lock()
	state := struct {
		Repos []string        `json:"repos"`
		Read  map[string]bool `json:"read"`
		Saved map[string]bool `json:"saved"`
	}{append([]string(nil), w.repos...), map[string]bool{}, map[string]bool{}}
	for k, v := range w.read {
		state.Read[k] = v
	}
	for k, v := range w.saved {
		state.Saved[k] = v
	}
	w.mu.Unlock()
	data, _ := json.Marshal(state)
	_ = w.call("host/storage.put", map[string]any{"key": "state", "value": data}, nil)
}
func parseRepo(input string) (string, error) {
	input = strings.TrimSpace(input)
	if strings.HasPrefix(input, "https://") {
		u, err := url.Parse(input)
		if err != nil || !strings.EqualFold(u.Host, "github.com") {
			return "", errors.New("expected a github.com URL")
		}
		input = strings.Trim(u.Path, "/")
	}
	input = strings.TrimSuffix(input, ".git")
	parts := strings.Split(input, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("enter owner/repo")
	}
	for _, part := range parts {
		for _, r := range part {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' {
				return "", errors.New("invalid repository name")
			}
		}
	}
	return parts[0] + "/" + parts[1], nil
}
func (w *watcher) event(key string) {
	w.mu.Lock()
	if w.adding {
		switch key {
		case "enter":
			repo, err := parseRepo(w.input)
			if err != nil {
				w.status = err.Error()
			} else {
				found := false
				for _, r := range w.repos {
					if strings.EqualFold(r, repo) {
						found = true
					}
				}
				if !found {
					w.repos = append(w.repos, repo)
				}
				w.adding = false
				w.input = ""
				w.status = "Following " + repo
				go w.persist()
				go w.refresh()
			}
		case "backspace":
			if len(w.input) > 0 {
				w.input = w.input[:len(w.input)-1]
			}
		default:
			if len(key) == 1 && len(w.input) < 120 {
				w.input += key
			}
		}
		w.mu.Unlock()
		return
	}
	switch key {
	case "a":
		w.adding = true
		w.input = ""
		w.status = "Enter owner/repo or GitHub URL"
	case "r":
		go w.refresh()
	case "1", "2", "3", "4", "5":
		n, _ := strconv.Atoi(key)
		w.tab = n - 1
		w.cursor = 0
	case "j", "down":
		w.cursor++
	case "k", "up":
		if w.cursor > 0 {
			w.cursor--
		}
	case "o":
		if selected := w.selected(); selected.URL != "" {
			go func() { _ = w.call("host/browser.open", map[string]string{"url": selected.URL}, nil) }()
		}
	case "x":
		if selected := w.selected(); selected.URL != "" {
			w.read[selected.URL] = !w.read[selected.URL]
			go w.persist()
		}
	case "s":
		if selected := w.selected(); selected.URL != "" {
			w.saved[selected.URL] = !w.saved[selected.URL]
			go w.persist()
		}
	}
	w.mu.Unlock()
}
func (w *watcher) selected() item {
	items := w.filtered()
	if w.cursor >= 0 && w.cursor < len(items) {
		return items[w.cursor]
	}
	return item{}
}
func (w *watcher) filtered() []item {
	var out []item
	for _, it := range w.items {
		if w.tab == 0 || (w.tab == 1 && it.Kind == "release") || (w.tab == 2 && it.Kind == "issue") || (w.tab == 3 && it.Kind == "pull") || (w.tab == 4 && it.Kind == "activity") {
			out = append(out, it)
		}
	}
	return out
}
func (w *watcher) refreshIfDue() {
	w.mu.Lock()
	due := time.Since(w.lastRefresh) >= time.Duration(w.pollMinutes)*time.Minute
	w.mu.Unlock()
	if due {
		w.refresh()
	}
}
func (w *watcher) loadSettings() error {
	if w.peer == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	value, _, err := w.peer.GetSetting(ctx, "refresh_minutes")
	if err != nil {
		return errors.New("Settings unavailable")
	}
	minutes, err := strconv.Atoi(value)
	if err != nil || minutes < 1 || minutes > 1440 {
		return errors.New("Refresh interval must be 1–1440 minutes")
	}
	token, _, err := w.peer.GetSecret(ctx, "github_token")
	if err != nil {
		return errors.New("Credential unavailable; check Plugin Manager settings")
	}
	for _, r := range token {
		if r < 33 || r > 126 {
			return errors.New("Invalid GitHub token")
		}
	}
	w.mu.Lock()
	w.token = token
	w.pollMinutes = minutes
	w.mu.Unlock()
	return nil
}
func (w *watcher) refresh() {
	w.mu.Lock()
	if w.loading || (!w.rateReset.IsZero() && time.Now().Before(w.rateReset)) {
		w.mu.Unlock()
		return
	}
	w.loading = true
	repos := append([]string(nil), w.repos...)
	w.mu.Unlock()
	if err := w.loadSettings(); err != nil {
		w.mu.Lock()
		w.token = ""
		w.status = err.Error()
		w.loading = false
		w.lastRefresh = time.Now()
		w.mu.Unlock()
		return
	}
	var all []item
	infos := map[string]repoInfo{}
	status := "Ready"
	for _, repo := range repos {
		info, items, err := w.fetchRepo(repo)
		if err != nil {
			status = repo + ": " + err.Error()
			continue
		}
		infos[repo] = info
		all = append(all, items...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].When.After(all[j].When) })
	w.mu.Lock()
	w.items = all
	w.info = infos
	w.loading = false
	w.status = status
	w.lastRefresh = time.Now()
	w.mu.Unlock()
}
func (w *watcher) get(path string, out any) error {
	w.mu.Lock()
	reset := w.rateReset
	token := w.token
	w.mu.Unlock()
	if !reset.IsZero() && time.Now().Before(reset) {
		return fmt.Errorf("rate limited until %s", reset.Format("15:04"))
	}
	if !strings.HasPrefix(path, "/repos/") || strings.ContainsAny(path, "\r\n") {
		return errors.New("Invalid API path")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Tide-GitHub-Watcher")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := *w.client
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("GitHub request failed")
	}
	defer resp.Body.Close()
	remaining, _ := strconv.Atoi(resp.Header.Get("X-Ratelimit-Remaining"))
	resetUnix, _ := strconv.ParseInt(resp.Header.Get("X-Ratelimit-Reset"), 10, 64)
	w.mu.Lock()
	if resp.Header.Get("X-Ratelimit-Remaining") != "" {
		w.rateRemaining = remaining
	}
	if remaining == 0 && resetUnix > 0 {
		w.rateReset = time.Unix(resetUnix, 0)
	}
	w.mu.Unlock()
	if resp.StatusCode == 401 {
		return errors.New("GitHub authentication failed; update the access token in Plugin Manager settings")
	}
	if resp.StatusCode == 403 && resp.Header.Get("X-Ratelimit-Remaining") != "0" && resp.Header.Get("Retry-After") == "" {
		return errors.New("GitHub access denied; check token permissions")
	}
	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		w.mu.Lock()
		if w.rateReset.IsZero() || time.Now().After(w.rateReset) {
			pause := time.Minute
			if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
				pause = time.Duration(seconds) * time.Second
			}
			w.rateReset = time.Now().Add(pause)
		}
		w.mu.Unlock()
		return fmt.Errorf("GitHub rate limit (%d)", resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out); err != nil {
		return errors.New("Invalid GitHub response")
	}
	return nil
}
func (w *watcher) fetchRepo(repo string) (repoInfo, []item, error) {
	parts := strings.Split(repo, "/")
	base := "/repos/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
	var info repoInfo
	if err := w.get(base, &info); err != nil {
		return info, nil, err
	}
	var out []item
	for _, spec := range []struct{ kind, path string }{{"release", "/releases?per_page=10"}, {"issue", "/issues?state=all&per_page=10"}, {"pull", "/pulls?state=all&per_page=10"}, {"activity", "/events?per_page=10"}} {
		var values []githubItem
		if err := w.get(base+spec.path, &values); err != nil {
			return info, out, err
		}
		for _, v := range values {
			if spec.kind == "issue" && len(v.PullRequest) > 0 {
				continue
			}
			title := v.Title
			if title == "" {
				title = v.Name
			}
			if title == "" {
				title = v.Type + " by " + v.Actor.Login
			}
			if spec.kind == "release" && v.TagName != "" {
				title = v.TagName + "  " + title
			}
			when := v.CreatedAt
			if !v.PublishedAt.IsZero() {
				when = v.PublishedAt
			}
			link := v.HTMLURL
			if link == "" {
				link = "https://github.com/" + repo
			}
			out = append(out, item{Kind: spec.kind, Title: title, URL: link, State: v.State, When: when, Repo: repo})
		}
	}
	return info, out, nil
}
func (w *watcher) render(width, height int) canvas {
	w.mu.Lock()
	defer w.mu.Unlock()
	width = max(1, min(width, 200))
	height = max(1, min(height, 100))
	c := canvas{Width: width, Height: height}
	add := func(y int, text, color string, bold bool) {
		if y < 0 || y >= height {
			return
		}
		text = runewidth.Truncate(text, width, "")
		c.Runs = append(c.Runs, run{X: 0, Y: y, Text: text, FG: color, Bold: bold})
	}
	add(0, "◈  GITHUB WATCHER  /  "+strconv.Itoa(len(w.repos))+" repositories", "#7aa2f7", true)
	tabs := []string{"1 Overview", "2 Releases", "3 Issues", "4 Pull Requests", "5 Activity"}
	for i := range tabs {
		if i == w.tab {
			tabs[i] = "[" + tabs[i] + "]"
		}
	}
	add(1, strings.Join(tabs, "   "), "#bb9af7", false)
	if w.adding {
		add(3, "ADD REPOSITORY  "+w.input+"▌", "#e0af68", true)
	} else {
		add(3, "a follow  ·  r refresh  ·  j/k move  ·  x read  ·  s save  ·  o open  ·  Esc back", "#9aa5ce", false)
	}
	if w.loading {
		add(4, "Refreshing GitHub…", "#e0af68", false)
	} else {
		add(4, w.status+"  ·  API remaining "+strconv.Itoa(w.rateRemaining), "#9ece6a", false)
	}
	y := 6
	if w.tab == 0 {
		for _, repo := range w.repos {
			info := w.info[repo]
			add(y, fmt.Sprintf("▸ %-28s  ★ %d  ⑂ %d  issues %d", repo, info.Stars, info.Forks, info.Issues), "#7dcfff", true)
			y++
			if info.Description != "" {
				add(y, "  "+info.Description, "#9aa5ce", false)
				y++
			}
		}
	}
	items := w.filtered()
	start := 0
	if w.cursor >= height-y {
		start = w.cursor - (height - y) + 1
	}
	for idx := start; idx < len(items) && y < height; idx++ {
		it := items[idx]
		marker := " "
		if idx == w.cursor {
			marker = "❯"
		}
		flags := " "
		if w.saved[it.URL] {
			flags = "★"
		} else if !w.read[it.URL] {
			flags = "●"
		}
		date := ""
		if !it.When.IsZero() {
			date = it.When.Format("Jan 02")
		}
		line := fmt.Sprintf("%s %s %-8s %-7s %s  %s", marker, flags, it.Kind, date, it.Repo, it.Title)
		color := "#c0caf5"
		if idx == w.cursor {
			color = "#e0af68"
		}
		add(y, line, color, idx == w.cursor)
		y++
	}
	return c
}
