package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/allisonhere/tide/sdk/go/pluginapi"
	"github.com/mattn/go-runewidth"
)

type article struct {
	ID          int64     `json:"ID"`
	Title       string    `json:"Title"`
	Link        string    `json:"Link"`
	Content     string    `json:"Content"`
	Summary     string    `json:"Summary"`
	Author      string    `json:"Author"`
	Categories  []string  `json:"Categories"`
	PublishedAt time.Time `json:"PublishedAt"`
	Starred     bool      `json:"Starred"`
	FeedTitle   string    `json:"FeedTitle"`
}
type options struct {
	Folder         string   `json:"folder"`
	Filename       string   `json:"filename"`
	Portable       bool     `json:"portable"`
	IncludeSummary bool     `json:"include_summary"`
	Conflict       string   `json:"conflict"`
	Tags           []string `json:"tags"`
}
type exportPlugin struct {
	mu          sync.Mutex
	peer        *pluginapi.Peer
	roots       []string
	current     article
	selected    string
	batch       []article
	mode        string
	input       string
	config      options
	status      string
	busy        bool
	lastPreview string
}
type run struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Text string `json:"text"`
	FG   string `json:"fg,omitempty"`
	Bold bool   `json:"bold,omitempty"`
}
type canvas struct {
	Width  int   `json:"width"`
	Height int   `json:"height"`
	Runs   []run `json:"runs"`
}

func main() {
	p := &exportPlugin{config: options{Folder: "Tide", Filename: "{date}-{title}.md", IncludeSummary: true, Conflict: "unique"}}
	p.peer = pluginapi.NewPeer(os.Stdin, os.Stdout, p.handle)
	_ = p.peer.Serve(context.Background())
}
func (p *exportPlugin) call(method string, params any, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return p.peer.Call(ctx, method, params, out)
}
func (p *exportPlugin) handle(_ context.Context, method string, raw json.RawMessage) (any, *pluginapi.RPCError) {
	switch method {
	case "tide/initialize":
		go p.load()
		return map[string]string{"api": "1"}, nil
	case "view/render":
		var input struct {
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			ArticleID int64  `json:"article_id"`
			Selection string `json:"selection"`
		}
		_ = json.Unmarshal(raw, &input)
		if input.ArticleID > 0 {
			p.mu.Lock()
			stale := p.current.ID != input.ArticleID
			p.mu.Unlock()
			if stale {
				var a article
				if err := p.call("host/articles.get", map[string]any{"id": input.ArticleID}, &a); err == nil {
					p.mu.Lock()
					p.current = a
					p.mu.Unlock()
				}
			}
		}
		p.mu.Lock()
		p.selected = input.Selection
		frame := p.render(input.Width, input.Height)
		p.mu.Unlock()
		return map[string]any{"mode": "canvas", "canvas": frame}, nil
	case "view/event":
		var input struct {
			Key string `json:"key"`
		}
		_ = json.Unmarshal(raw, &input)
		p.event(input.Key)
		return nil, nil
	}
	return nil, &pluginapi.RPCError{Code: -32601, Message: "unknown method"}
}
func (p *exportPlugin) load() {
	var roots []string
	if err := p.call("host/export.roots", map[string]any{}, &roots); err == nil {
		p.mu.Lock()
		p.roots = roots
		p.mu.Unlock()
	}
	var stored struct {
		Found bool   `json:"found"`
		Value []byte `json:"value"`
	}
	if p.call("host/storage.get", map[string]string{"key": "options"}, &stored) == nil && stored.Found {
		var config options
		if json.Unmarshal(stored.Value, &config) == nil {
			p.mu.Lock()
			p.config = config
			p.mu.Unlock()
		}
	}
}
func (p *exportPlugin) saveOptions() {
	p.mu.Lock()
	data, _ := json.Marshal(p.config)
	p.mu.Unlock()
	_ = p.call("host/storage.put", map[string]any{"key": "options", "value": data}, nil)
}
func (p *exportPlugin) event(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode == "folder" || p.mode == "filename" || p.mode == "tags" {
		switch key {
		case "enter":
			switch p.mode {
			case "folder":
				p.config.Folder = p.input
			case "filename":
				p.config.Filename = p.input
			case "tags":
				p.config.Tags = splitTags(p.input)
			}
			p.mode = ""
			p.lastPreview = ""
			go p.saveOptions()
		case "backspace":
			if len(p.input) > 0 {
				p.input = p.input[:len(p.input)-1]
			}
		default:
			if len(key) == 1 && len(p.input) < 120 {
				p.input += key
			}
		}
		return
	}
	switch key {
	case "f":
		p.mode = "folder"
		p.input = p.config.Folder
	case "n":
		p.mode = "filename"
		p.input = p.config.Filename
	case "g":
		p.mode = "tags"
		p.input = strings.Join(p.config.Tags, ", ")
	case "p":
		p.config.Portable = !p.config.Portable
		p.lastPreview = ""
		go p.saveOptions()
	case "s":
		p.config.IncludeSummary = !p.config.IncludeSummary
		p.lastPreview = ""
		go p.saveOptions()
	case "d":
		if p.config.Conflict == "unique" {
			p.config.Conflict = "skip"
		} else {
			p.config.Conflict = "unique"
		}
		go p.saveOptions()
	case "b":
		p.busy = true
		p.status = "Loading saved articles…"
		go p.loadBatch()
	case "a":
		p.batch = nil
		p.lastPreview = ""
		p.status = "Current article selected"
	case "e":
		p.lastPreview = p.preview()
		if p.lastPreview == "" {
			p.status = "Choose an article or batch first"
		} else {
			p.status = "Preview ready. Press w to export."
		}
	case "w":
		if p.busy {
			return
		}
		if p.lastPreview == "" {
			p.status = "Preview first with e"
			return
		}
		p.busy = true
		go p.write()
	case "r":
		go p.load()
	}
}
func (p *exportPlugin) loadBatch() {
	var articles []article
	err := p.call("host/articles.search", map[string]any{"query": "is:starred", "limit": 100}, &articles)
	p.mu.Lock()
	if err != nil {
		p.status = err.Error()
	} else {
		p.batch = articles
		p.status = fmt.Sprintf("%d saved articles selected", len(articles))
		p.lastPreview = ""
	}
	p.busy = false
	p.mu.Unlock()
}
func (p *exportPlugin) preview() string {
	a := p.current
	if len(p.batch) > 0 {
		a = p.batch[0]
	}
	if a.ID == 0 {
		return ""
	}
	return renderNote(a, p.selected, p.config)
}
func (p *exportPlugin) write() {
	p.mu.Lock()
	roots := append([]string(nil), p.roots...)
	config := p.config
	selected := p.selected
	articles := append([]article(nil), p.batch...)
	if len(articles) == 0 && p.current.ID > 0 {
		articles = []article{p.current}
	}
	p.mu.Unlock()
	if len(roots) == 0 {
		p.finish("Approve an export directory in Plugin Manager with g")
		return
	}
	if len(articles) == 0 {
		p.finish("No article selected")
		return
	}
	count := 0
	for _, a := range articles {
		path, err := notePath(roots[0], a, config)
		if err != nil {
			p.finish(err.Error())
			return
		}
		var result struct {
			Path    string `json:"path"`
			Skipped bool   `json:"skipped"`
		}
		err = p.call("host/export.write", map[string]any{"path": path, "content": renderNote(a, selected, config), "mode": config.Conflict}, &result)
		if err != nil {
			p.finish(err.Error())
			return
		}
		if !result.Skipped {
			count++
		}
	}
	p.finish(fmt.Sprintf("Exported %d note(s) to %s", count, roots[0]))
}
func (p *exportPlugin) finish(message string) {
	p.mu.Lock()
	p.status = message
	p.busy = false
	p.mu.Unlock()
}
func splitTags(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
func slug(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
func yamlString(text string) string { data, _ := json.Marshal(text); return string(data) }
func renderNote(a article, selected string, c options) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: " + yamlString(a.Title) + "\n")
	b.WriteString("source_url: " + yamlString(a.Link) + "\n")
	if a.Author != "" {
		b.WriteString("author: " + yamlString(a.Author) + "\n")
	}
	if a.FeedTitle != "" {
		b.WriteString("feed: " + yamlString(a.FeedTitle) + "\n")
	}
	if !a.PublishedAt.IsZero() {
		b.WriteString("published: " + a.PublishedAt.UTC().Format("2006-01-02") + "\n")
	}
	tags := append(append([]string(nil), a.Categories...), c.Tags...)
	if len(tags) > 0 {
		b.WriteString("tags:\n")
		for _, tag := range tags {
			b.WriteString("  - " + yamlString(tag) + "\n")
		}
	}
	b.WriteString("---\n\n# " + a.Title + "\n\n")
	if a.Link != "" {
		b.WriteString("[Original article](" + a.Link + ")\n\n")
	}
	if c.IncludeSummary && a.Summary != "" {
		b.WriteString("## Summary\n\n" + a.Summary + "\n\n")
	}
	if selected != "" {
		b.WriteString("## Highlight\n\n> " + strings.ReplaceAll(selected, "\n", "\n> ") + "\n\n")
	}
	if a.Content != "" {
		b.WriteString("## Article\n\n" + a.Content + "\n")
	}
	if !c.Portable && len(tags) > 0 {
		b.WriteString("\n")
		for _, tag := range tags {
			b.WriteString("#" + slug(tag) + " ")
		}
		b.WriteString("\n")
	}
	return b.String()
}

var tokenPattern = regexp.MustCompile(`\{(date|title|id)\}`)

func notePath(root string, a article, c options) (string, error) {
	folder := filepath.Clean(c.Folder)
	if folder == ".." || filepath.IsAbs(folder) || strings.HasPrefix(folder, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe folder template")
	}
	name := c.Filename
	if name == "" {
		name = "{date}-{title}.md"
	}
	name = tokenPattern.ReplaceAllStringFunc(name, func(token string) string {
		switch token {
		case "{date}":
			if a.PublishedAt.IsZero() {
				return "undated"
			}
			return a.PublishedAt.UTC().Format("2006-01-02")
		case "{title}":
			return slug(a.Title)
		default:
			return fmt.Sprint(a.ID)
		}
	})
	if filepath.Base(name) != name || name == "." || name == ".." {
		return "", fmt.Errorf("unsafe filename template")
	}
	if !strings.HasSuffix(name, ".md") {
		name += ".md"
	}
	return filepath.Join(root, folder, name), nil
}
func (p *exportPlugin) render(width, height int) canvas {
	width = max(1, min(width, 200))
	height = max(1, min(height, 100))
	frame := canvas{Width: width, Height: height}
	add := func(y int, text, color string, bold bool) {
		if y >= height {
			return
		}
		frame.Runs = append(frame.Runs, run{X: 0, Y: y, Text: runewidth.Truncate(text, width, ""), FG: color, Bold: bold})
	}
	add(0, "◈  MARKDOWN EXPORT  /  preview before writing", "#9ece6a", true)
	add(1, "a article  ·  b saved batch  ·  e preview  ·  w write  ·  f folder  ·  n filename  ·  g tags", "#9aa5ce", false)
	add(2, "p portable  ·  s summary  ·  d collision mode  ·  Esc back", "#9aa5ce", false)
	root := "none approved"
	if len(p.roots) > 0 {
		root = p.roots[0]
	}
	add(4, "Vault: "+root, "#7dcfff", false)
	add(5, "Folder: "+p.config.Folder+"  ·  Filename: "+p.config.Filename, "#7dcfff", false)
	add(6, fmt.Sprintf("Portable: %t  ·  Summary: %t  ·  Collision: %s", p.config.Portable, p.config.IncludeSummary, p.config.Conflict), "#7dcfff", false)
	if p.mode != "" {
		add(8, "EDIT "+strings.ToUpper(p.mode)+": "+p.input+"▌", "#e0af68", true)
	} else {
		add(8, p.status, "#e0af68", false)
	}
	if p.current.ID > 0 {
		add(10, "Current: "+p.current.Title, "#bb9af7", true)
	}
	if len(p.batch) > 0 {
		add(11, fmt.Sprintf("Batch: %d saved articles", len(p.batch)), "#bb9af7", false)
	}
	if p.lastPreview != "" {
		add(13, "PREVIEW", "#9ece6a", true)
		for i, line := range strings.Split(p.lastPreview, "\n") {
			if 14+i >= height {
				break
			}
			add(14+i, line, "#c0caf5", false)
		}
	}
	return frame
}
