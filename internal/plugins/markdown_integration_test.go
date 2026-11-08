package plugins

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

func TestMarkdownExportEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds example executable")
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	dir := t.TempDir()
	vault := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	manifest, err := os.ReadFile(filepath.Join(root, "examples", "markdown-export", ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	name := "markdown-export"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", name), "./examples/markdown-export")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	m, err := ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.InstallPlugin(db.PluginInstallation{ID: m.ID, Version: m.Version, Path: dir, Enabled: true}, m.Permissions); err != nil {
		t.Fatal(err)
	}
	if err := database.AddPluginExportRoot(m.ID, vault); err != nil {
		t.Fatal(err)
	}
	feedID, err := database.AddFeed("https://example.com/feed", "Daily", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpsertArticle(db.Article{FeedID: feedID, GUID: "one", Title: "Export test", Link: "https://example.com/one", Content: "An actual body", Summary: "A summary", PublishedAt: time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	articles, err := database.ListArticles(feedID)
	if err != nil || len(articles) != 1 {
		t.Fatalf("articles: %v %v", articles, err)
	}
	p, err := StartWithHandler(context.Background(), dir, m, 2*time.Second, (Host{DB: database, PluginID: m.ID}).Handler)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var frame ViewFrame
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if err := p.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24, "article_id": articles[0].ID, "selection": "highlight text"}, &frame); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, run := range frame.Canvas.Runs {
			if strings.Contains(run.Text, vault) {
				found = true
			}
		}
		if found {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := p.Call(ctx, "view/event", map[string]string{"key": "e"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := p.Call(ctx, "view/event", map[string]string{"key": "w"}, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(vault, "Tide", "2026-11-07-export-test.md")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			if !strings.Contains(string(data), "An actual body") || !strings.Contains(string(data), "highlight text") {
				t.Fatalf("note: %s", data)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := p.Call(ctx, "view/render", map[string]any{"width": 100, "height": 24, "article_id": articles[0].ID, "selection": "highlight text"}, &frame); err == nil {
		t.Logf("export view: %+v", frame.Canvas.Runs)
	}
	t.Fatal("Markdown file was not written")
}
