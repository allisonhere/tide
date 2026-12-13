package opml

import (
	"os"
	"path/filepath"
	"testing"
)

// lifereaExport is the shape Liferea writes: every feed sits inside a folder
// outline, folders can nest, and search folders and command sources carry no
// fetchable URL.
const lifereaExport = `<?xml version="1.0"?>
<opml version="1.0">
  <head>
    <title>Liferea Feed List Export</title>
  </head>
  <body>
    <outline title="Example Feeds" text="Example Feeds" description="Example Feeds" type="folder" id="abc" sortColumn="time" expanded="true">
      <outline title="Open Source" text="Open Source" type="folder" id="def">
        <outline title="LWN" text="LWN" description="LWN" type="rss" id="ghi" updateInterval="-1" htmlUrl="https://lwn.net" xmlUrl="https://lwn.net/headlines/rss"/>
      </outline>
      <outline title="Planet GNOME" text="Planet GNOME" type="atom" id="jkl" xmlUrl=" https://planet.gnome.org/atom.xml "/>
    </outline>
    <outline text="Top Level" type="rss" xmlUrl="http://example.com/feed.xml"/>
    <outline title="Unread" text="Unread" type="vfolder" id="mno"/>
    <outline title="Script" text="Script" type="rss" xmlUrl="|/usr/bin/make-feed"/>
  </body>
</opml>`

func writeOPML(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "feeds.opml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportReadsFeedsNestedInFolders(t *testing.T) {
	feeds, err := Import(writeOPML(t, lifereaExport))
	if err != nil {
		t.Fatal(err)
	}

	want := []struct{ url, name, folder string }{
		{"https://lwn.net/headlines/rss", "LWN", "Open Source"},
		{"https://planet.gnome.org/atom.xml", "Planet GNOME", "Example Feeds"},
		{"http://example.com/feed.xml", "Top Level", ""},
	}
	if len(feeds) != len(want) {
		t.Fatalf("got %d feeds, want %d: %+v", len(feeds), len(want), feeds)
	}
	for i, w := range want {
		got := feeds[i]
		if got.XMLURL != w.url || got.Name() != w.name || got.Folder != w.folder {
			t.Errorf("feed %d = {%q %q %q}, want {%q %q %q}",
				i, got.XMLURL, got.Name(), got.Folder, w.url, w.name, w.folder)
		}
	}
}

func TestImportDecodesNonUTF8Files(t *testing.T) {
	content := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n<opml version=\"1.0\"><body>" +
		"<outline text=\"Caf\xe9\" xmlUrl=\"https://example.com/rss\"/></body></opml>"
	feeds, err := Import(writeOPML(t, content))
	if err != nil {
		t.Fatal(err)
	}
	if len(feeds) != 1 || feeds[0].Name() != "Café" {
		t.Fatalf("got %+v, want one feed named Café", feeds)
	}
}

func TestExportKeepsFoldersThroughImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out", "feeds.opml")
	outlines := []Outline{
		{Text: "Loose", Title: "Loose", Type: "rss", XMLURL: "https://example.com/loose"},
		{Text: "News", Title: "News", Children: []Outline{
			{Text: "One", Title: "One", Type: "rss", XMLURL: "https://example.com/one"},
		}},
	}
	if err := Export(outlines, path); err != nil {
		t.Fatal(err)
	}
	feeds, err := Import(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(feeds) != 2 || feeds[0].Folder != "" || feeds[1].Folder != "News" || feeds[1].XMLURL != "https://example.com/one" {
		t.Fatalf("round trip lost folders: %+v", feeds)
	}
}
