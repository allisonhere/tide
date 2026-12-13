package opml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/html/charset"
)

type OPML struct {
	XMLName xml.Name `xml:"opml"`
	Version string   `xml:"version,attr"`
	Head    Head     `xml:"head"`
	Body    Body     `xml:"body"`
}

type Head struct {
	Title       string `xml:"title"`
	DateCreated string `xml:"dateCreated,omitempty"`
}

type Body struct {
	Outlines []Outline `xml:"outline"`
}

type Outline struct {
	Text    string `xml:"text,attr"`
	Title   string `xml:"title,attr,omitempty"`
	Type    string `xml:"type,attr,omitempty"`
	XMLURL  string `xml:"xmlUrl,attr,omitempty"`
	HTMLURL string `xml:"htmlUrl,attr,omitempty"`

	// Children are the outlines nested under this one. A reader that groups
	// feeds (Liferea, Thunderbird, FreshRSS, ...) writes each group as an
	// outline with no xmlUrl and puts its feeds inside.
	Children []Outline `xml:"outline"`

	// Folder is the name of the group a feed was found in. Import sets it;
	// it is not part of the file.
	Folder string `xml:"-"`
}

// Name is the outline's label: its title, or its text when it has no title.
func (o Outline) Name() string {
	if name := strings.TrimSpace(o.Title); name != "" {
		return name
	}
	return strings.TrimSpace(o.Text)
}

// Import reads the feeds in an OPML file. Feeds nested under group outlines
// are returned too, each with Folder set to the name of the group it sits in.
func Import(path string) ([]Outline, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read opml: %w", err)
	}

	var o OPML
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = charset.NewReaderLabel
	if err := dec.Decode(&o); err != nil {
		return nil, fmt.Errorf("parse opml: %w", err)
	}

	return collectFeeds(o.Body.Outlines, "", nil), nil
}

// collectFeeds flattens a tree of outlines into its feeds. Tide's folders do
// not nest, so a feed takes the name of the nearest group that has one.
func collectFeeds(outlines []Outline, folder string, feeds []Outline) []Outline {
	for _, outline := range outlines {
		if url := strings.TrimSpace(outline.XMLURL); isFeedURL(url) {
			feed := outline
			feed.XMLURL = url
			feed.Folder = folder
			feed.Children = nil
			feeds = append(feeds, feed)
		}
		if len(outline.Children) == 0 {
			continue
		}
		inner := folder
		if outline.XMLURL == "" {
			if name := outline.Name(); name != "" {
				inner = name
			}
		}
		feeds = collectFeeds(outline.Children, inner, feeds)
	}
	return feeds
}

// isFeedURL reports whether an xmlUrl is one Tide can fetch. Some readers
// also store commands ("|script") and local files there.
func isFeedURL(url string) bool {
	lower := strings.ToLower(url)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

type Feed interface {
	GetID() int64
	GetURL() string
	GetTitle() string
}

func Export(feeds []Outline, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	o := OPML{
		Version: "2.0",
		Head: Head{
			Title:       "RSS Reader Feeds",
			DateCreated: time.Now().Format(time.RFC1123),
		},
		Body: Body{Outlines: feeds},
	}

	data, err := xml.MarshalIndent(o, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal opml: %w", err)
	}

	content := append([]byte(xml.Header), data...)
	return os.WriteFile(path, content, 0o644)
}

func ExportPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	return filepath.Join(xdg, "rss", "feeds.opml"), nil
}
