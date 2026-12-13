package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allisonhere/tide/internal/db"
)

func TestOPMLImportBringsInNestedFeedsWithFolders(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.AddFeed("https://example.com/known", "Known", ""); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "liferea export.opml")
	content := `<?xml version="1.0"?>
<opml version="1.0"><head><title>Liferea Feed List Export</title></head><body>
  <outline title="Tech" text="Tech" type="folder">
    <outline title="One" text="One" type="rss" xmlUrl="https://example.com/one"/>
    <outline title="Known" text="Known" type="rss" xmlUrl="https://example.com/known"/>
  </outline>
  <outline title="Loose" text="Loose" type="rss" xmlUrl="https://example.com/loose"/>
</body></opml>`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	fm := FeedManager{db: database}
	// Pasted from a file manager: quoted, with a space in the name.
	msg, ok := fm.importCmd(`'` + path + `'`)().(OPMLImportedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("import failed: %+v", msg)
	}
	if msg.Count != 2 || msg.Skipped != 1 {
		t.Fatalf("got %d imported, %d skipped; want 2 and 1", msg.Count, msg.Skipped)
	}
	if got := importSummary(msg); got != "imported 2 feeds, 1 already subscribed" {
		t.Fatalf("summary = %q", got)
	}

	folders, err := database.ListFolders()
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 1 || folders[0].Name != "Tech" {
		t.Fatalf("folders = %+v, want one named Tech", folders)
	}
	feeds, err := database.ListFeeds()
	if err != nil {
		t.Fatal(err)
	}
	folderOf := map[string]int64{}
	for _, f := range feeds {
		folderOf[f.URL] = f.FolderID
	}
	if folderOf["https://example.com/one"] != folders[0].ID {
		t.Errorf("nested feed was not put in its folder: %+v", folderOf)
	}
	if id, found := folderOf["https://example.com/loose"]; !found || id != 0 {
		t.Errorf("top-level feed should be imported without a folder: %+v", folderOf)
	}
}

func TestOPMLImportReportsWhyNothingWasImported(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	fm := FeedManager{db: database}

	empty := filepath.Join(t.TempDir(), "empty.opml")
	if err := os.WriteFile(empty, []byte(`<opml version="2.0"><body><outline text="Folder"/></body></opml>`), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"":                               "enter the path",
		empty:                            "no feeds found in empty.opml",
		filepath.Join(t.TempDir(), "no"): "no such file",
	}
	for path, want := range cases {
		msg := fm.importCmd(path)().(OPMLImportedMsg)
		if msg.Err == nil || !strings.Contains(msg.Err.Error(), want) {
			t.Errorf("import %q: err = %v, want it to mention %q", path, msg.Err, want)
		}
	}
}

func TestExpandImportPath(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	cases := map[string]string{
		"  ~/feeds.opml ":             "/home/someone/feeds.opml",
		`"/tmp/my feeds.opml"`:        "/tmp/my feeds.opml",
		"file:///tmp/my%20feeds.opml": "/tmp/my feeds.opml",
		"relative/feeds.opml":         "relative/feeds.opml",
		"":                            "",
	}
	for in, want := range cases {
		if got := expandImportPath(in); got != want {
			t.Errorf("expandImportPath(%q) = %q, want %q", in, got, want)
		}
	}
}
