package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/allisonhere/tide/sdk/go/pluginapi"
	"github.com/mattn/go-runewidth"
)

type canvasRun struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Text string `json:"text"`
	FG   string `json:"fg,omitempty"`
	Bold bool   `json:"bold,omitempty"`
}
type canvasFrame struct {
	Width  int         `json:"width"`
	Height int         `json:"height"`
	Runs   []canvasRun `json:"runs"`
}
type threadsPlugin struct {
	mu        sync.Mutex
	peer      *pluginapi.Peer
	threads   []thread
	articles  []article
	manual    corrections
	expanded  map[string]bool
	cursor    int
	busy      bool
	status    string
	lastBuild time.Time
}

func main() {
	p := &threadsPlugin{manual: corrections{Together: map[int64]string{}, Separate: map[int64]bool{}, Hidden: map[string]bool{}}, expanded: map[string]bool{}}
	p.peer = pluginapi.NewPeer(os.Stdin, os.Stdout, p.handle)
	_ = p.peer.Serve(context.Background())
}
func (p *threadsPlugin) call(method string, params any, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return p.peer.Call(ctx, method, params, out)
}
func (p *threadsPlugin) handle(_ context.Context, method string, params json.RawMessage) (any, *pluginapi.RPCError) {
	switch method {
	case "tide/initialize":
		go p.load()
		return map[string]string{"api": "1"}, nil
	case "event/notify":
		var e struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(params, &e)
		if e.Type == "feed.refreshed" {
			go p.rebuild()
		}
		return nil, nil
	case "view/render":
		var size struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		_ = json.Unmarshal(params, &size)
		return map[string]any{"mode": "canvas", "canvas": p.render(size.Width, size.Height)}, nil
	case "view/event":
		var input struct {
			Key string `json:"key"`
		}
		_ = json.Unmarshal(params, &input)
		p.event(input.Key)
		return nil, nil
	}
	return nil, &pluginapi.RPCError{Code: -32601, Message: "unknown method"}
}
func (p *threadsPlugin) load() {
	var stored struct {
		Found bool   `json:"found"`
		Value []byte `json:"value"`
	}
	if p.call("host/storage.get", map[string]string{"key": "corrections"}, &stored) == nil && stored.Found {
		p.mu.Lock()
		_ = json.Unmarshal(stored.Value, &p.manual)
		if p.manual.Together == nil {
			p.manual.Together = map[int64]string{}
		}
		if p.manual.Separate == nil {
			p.manual.Separate = map[int64]bool{}
		}
		if p.manual.Hidden == nil {
			p.manual.Hidden = map[string]bool{}
		}
		p.mu.Unlock()
	}
	p.rebuild()
}
func (p *threadsPlugin) rebuild() {
	p.mu.Lock()
	if p.busy {
		p.mu.Unlock()
		return
	}
	p.busy = true
	manual := cloneCorrections(p.manual)
	p.mu.Unlock()
	var articles []article
	err := p.call("host/articles.list", map[string]int{"limit": 500}, &articles)
	var threads []thread
	if err == nil {
		threads = buildThreads(articles, manual)
	}
	p.mu.Lock()
	if err != nil {
		p.status = err.Error()
	} else {
		p.articles = articles
		p.threads = threads
		p.lastBuild = time.Now()
		p.status = fmt.Sprintf("%d stories from %d articles", len(threads), len(articles))
		if p.cursor >= len(threads) {
			p.cursor = max(0, len(threads)-1)
		}
	}
	p.busy = false
	p.mu.Unlock()
}
func (p *threadsPlugin) persist() {
	p.mu.Lock()
	data, _ := json.Marshal(p.manual)
	p.mu.Unlock()
	_ = p.call("host/storage.put", map[string]any{"key": "corrections", "value": data}, nil)
}
func (p *threadsPlugin) event(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch key {
	case "j", "down":
		if p.cursor < len(p.threads)-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "enter", " ":
		if p.cursor < len(p.threads) {
			id := p.threads[p.cursor].ID
			p.expanded[id] = !p.expanded[id]
		}
	case "r":
		go p.rebuild()
	case "o":
		if p.cursor < len(p.threads) && len(p.threads[p.cursor].Articles) > 0 {
			a := p.threads[p.cursor].Articles[0]
			if a.Link != "" {
				go p.call("host/browser.open", map[string]string{"url": a.Link}, nil)
			}
		}
	case "h":
		if p.cursor < len(p.threads) {
			p.manual.Hidden[p.threads[p.cursor].ID] = true
			p.threads = buildThreads(p.articles, p.manual)
			go p.persist()
		}
	case "U":
		p.manual.Hidden = map[string]bool{}
		p.threads = buildThreads(p.articles, p.manual)
		go p.persist()
	case "s":
		if p.cursor < len(p.threads) && len(p.threads[p.cursor].Articles) > 1 {
			list := p.threads[p.cursor].Articles
			p.manual.Separate[list[len(list)-1].ID] = true
			p.threads = buildThreads(p.articles, p.manual)
			go p.persist()
		}
	case "m":
		if p.cursor+1 < len(p.threads) {
			left, right := p.threads[p.cursor], p.threads[p.cursor+1]
			group := "merge-" + strconv.FormatInt(left.Articles[0].ID, 10)
			for _, a := range append(left.Articles, right.Articles...) {
				p.manual.Together[a.ID] = group
			}
			p.threads = buildThreads(p.articles, p.manual)
			go p.persist()
		}
	}
}
func (p *threadsPlugin) render(width, height int) canvasFrame {
	p.mu.Lock()
	defer p.mu.Unlock()
	width = max(1, min(width, 200))
	height = max(1, min(height, 100))
	frame := canvasFrame{Width: width, Height: height}
	add := func(y int, text, color string, bold bool) {
		if y < 0 || y >= height {
			return
		}
		frame.Runs = append(frame.Runs, canvasRun{X: 0, Y: y, Text: runewidth.Truncate(text, width, ""), FG: color, Bold: bold})
	}
	add(0, "◈  STORY THREADS  /  evolving stories", "#bb9af7", true)
	add(1, "j/k navigate · Enter expand · m merge next · s split · h hide · U restore · r rebuild · o open URL", "#9aa5ce", false)
	if p.busy {
		add(3, "Clustering articles…", "#e0af68", true)
	} else {
		add(3, p.status, "#9ece6a", false)
	}
	y := 5
	for index, t := range p.threads {
		if y >= height {
			break
		}
		marker := " "
		color := "#c0caf5"
		if index == p.cursor {
			marker = "❯"
			color = "#e0af68"
		}
		expanded := "▸"
		if p.expanded[t.ID] {
			expanded = "▾"
		}
		date := t.Latest.Format("Jan 02")
		add(y, fmt.Sprintf("%s %s %s  %s  ·  %d sources  ·  %d new", marker, expanded, date, t.Title, t.Sources, t.New), color, index == p.cursor)
		y++
		if p.expanded[t.ID] {
			for idx, a := range t.Articles {
				if y >= height {
					break
				}
				branch := "├"
				if idx == len(t.Articles)-1 {
					branch = "└"
				}
				when := a.PublishedAt.Format("Jan 02 15:04")
				add(y, fmt.Sprintf("    %s─ %s  feed %d  %s", branch, when, a.FeedID, a.Title), "#7dcfff", false)
				y++
			}
		}
	}
	if len(p.threads) == 0 && !p.busy {
		add(6, "No stories yet. Refresh feeds, then press r.", "#9aa5ce", false)
	}
	return frame
}
