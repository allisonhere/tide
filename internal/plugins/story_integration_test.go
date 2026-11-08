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

func TestStoryThreadsEndToEnd(t *testing.T) {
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
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	manifest, err := os.ReadFile(filepath.Join(root, "examples", "story-threads", ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	name := "story-threads"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", name), "./examples/story-threads")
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
	now := time.Now()
	for i, title := range []string{"Orion rocket launches from Florida", "Orion rocket launches from Florida"} {
		feedID, err := database.AddFeed("https://example.com/"+string(rune('a'+i)), "Source", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := database.UpsertArticle(db.Article{FeedID: feedID, GUID: title + string(rune('a'+i)), Title: title, PublishedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := StartWithHandler(context.Background(), dir, m, 2*time.Second, (Host{DB: database, PluginID: m.ID}).Handler)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		var frame ViewFrame
		err := p.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24}, &frame)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range frame.Canvas.Runs {
			if strings.Contains(run.Text, "2 sources") {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("story plugin never rendered grouped sources")
}
