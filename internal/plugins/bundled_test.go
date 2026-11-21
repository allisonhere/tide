package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

func TestBuildDevelopmentBundlesBuildsManifestExamples(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "examples", "demo"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/tide\n\ngo 1.26.1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "examples", "demo", "main.go"), []byte("package main\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := validManifest()
	manifest.ID = "dev.example.autobuild"
	manifest.Name = "Autobuild"
	manifest.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "bin/demo"}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(root, "examples", "demo", ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := BuildDevelopmentBundles(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	packageRoot := filepath.Join(root, "dist", "plugins", runtime.GOOS+"-"+runtime.GOARCH, "demo")
	if _, err := ReadManifest(packageRoot); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(packageRoot, "bin", "demo"))
	if err != nil || runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		t.Fatal("development plugin binary was not built as runnable")
	}
}

func bundledFixture(t *testing.T, root, name, id string, executable bool) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	m := validManifest()
	m.ID = id
	m.Name = name
	m.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "plugin"}
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if executable {
		if err := os.WriteFile(filepath.Join(dir, "plugin"), []byte("fixture"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
func TestDiscoverBundledRequiresRunnablePackageAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	bundledFixture(t, root, "Zebra", "dev.example.zebra", true)
	bundledFixture(t, root, "Alpha", "dev.example.alpha", true)
	bundledFixture(t, other, "Duplicate", "dev.example.alpha", true)
	bundledFixture(t, root, "Unbuilt", "dev.example.unbuilt", false)
	unsafe := bundledFixture(t, root, "Unsafe", "dev.example.unsafe", false)
	if runtime.GOOS != "windows" {
		outside := filepath.Join(t.TempDir(), "binary")
		os.WriteFile(outside, []byte("fixture"), 0700)
		if err := os.Symlink(outside, filepath.Join(unsafe, "plugin")); err != nil {
			t.Fatal(err)
		}
	}
	found := DiscoverBundled([]string{filepath.Join(root, "missing"), root, other})
	if len(found) != 2 || found[0].Manifest.Name != "Alpha" || found[1].Manifest.Name != "Zebra" {
		t.Fatalf("discovery: %+v", found)
	}
}

// Opt-in native integration test: ./build-plugins.sh, then
// TIDE_TEST_BUNDLED=1 go test ./internal/plugins -run TestBundledPackagesRun.
func TestBundledPackagesRun(t *testing.T) {
	if os.Getenv("TIDE_TEST_BUNDLED") != "1" {
		t.Skip("build repository plugins and set TIDE_TEST_BUNDLED=1")
	}
	packages := DiscoverBundled(BundledRoots())
	if len(packages) != 4 {
		t.Fatalf("expected four native packages; found %d", len(packages))
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	feedID, err := database.AddFeed("https://example.com/daily-briefing", "Briefing Feed", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpsertArticle(db.Article{FeedID: feedID, GUID: "briefing-native", Title: "Briefing integration story", PublishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	installer := Installer{Root: t.TempDir(), Store: database}
	for _, pkg := range packages {
		t.Run(pkg.Manifest.Name, func(t *testing.T) {
			installed, err := installer.InstallDirectory(pkg.Path, Approval{Confirmed: true, Permissions: pkg.Manifest.Permissions})
			if err != nil {
				t.Fatal(err)
			}
			opened := make(chan int64, 1)
			host := Host{DB: database, PluginID: installed.ID, Secrets: OSSecrets{}, OpenArticle: func(_ context.Context, id int64) error { opened <- id; return nil }}
			process, err := StartWithHandler(t.Context(), installed.Path, pkg.Manifest, 5*time.Second, host.Handler)
			if err != nil {
				t.Fatal(err)
			}
			defer process.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var frame ViewFrame
			if err := process.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24, "theme": "default"}, &frame); err != nil {
				t.Fatal(err)
			}
			if pkg.Manifest.ID == "dev.tide.daily-briefing" {
				callEvent := func(key string) {
					t.Helper()
					if err := process.Call(ctx, "view/event", map[string]string{"key": key}, nil); err != nil {
						t.Fatal(err)
					}
				}
				// The first open presents setup. Publication must not happen before
				// the user accepts the explicit save/publishing consent screen.
				for attempts := 0; attempts < 20; attempts++ {
					data, _ := json.Marshal(frame)
					if strings.Contains(string(data), "Set up my briefing") {
						break
					}
					time.Sleep(50 * time.Millisecond)
					if err := process.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24, "theme": "default"}, &frame); err != nil {
						t.Fatal(err)
					}
				}
				callEvent("enter")
				callEvent("s")
				if feeds, err := database.ListFeeds(); err != nil {
					t.Fatal(err)
				} else {
					for _, f := range feeds {
						if f.Kind == "plugin" && f.PluginID == installed.ID {
							t.Fatal("first-run setup created a reader source before publishing consent")
						}
					}
				}
				callEvent("y")
				pluginArticles := func() []db.Article {
					t.Helper()
					feeds, err := database.ListFeeds()
					if err != nil {
						t.Fatal(err)
					}
					var result []db.Article
					for _, f := range feeds {
						if f.Kind == "plugin" && f.PluginID == installed.ID {
							articles, err := database.ListArticles(f.ID)
							if err != nil {
								t.Fatal(err)
							}
							result = append(result, articles...)
						}
					}
					return result
				}
				var editions []db.Article
				for attempts := 0; attempts < 100; attempts++ {
					if editions = pluginArticles(); len(editions) > 0 {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				if len(editions) != 1 || !strings.Contains(editions[0].Content, "Briefing integration story") {
					t.Fatal("accepted first-run setup did not publish a readable daily article")
				}
				firstEdition := editions[0]
				if err := process.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24, "theme": "default"}, &frame); err != nil {
					t.Fatal(err)
				}
				data, _ := json.Marshal(frame)
				if !strings.Contains(string(data), "Briefing integration story") {
					t.Fatal("native briefing dashboard did not show the selected story")
				}
				callEvent("g")
				callEvent("y")
				for attempts := 0; attempts < 100; attempts++ {
					if editions = pluginArticles(); len(editions) >= 2 {
						break
					}
					time.Sleep(50 * time.Millisecond)
				}
				if len(editions) != 2 {
					t.Fatalf("confirmed manual update should create a separate edition; found %d", len(editions))
				}
				if unchanged, err := database.GetArticleByID(firstEdition.ID); err != nil || unchanged.Content != firstEdition.Content {
					t.Fatal("manual update changed the original published snapshot")
				}
				callEvent("b")
				callEvent("enter") // reopening today's briefing must reuse the base edition
				time.Sleep(250 * time.Millisecond)
				if editions = pluginArticles(); len(editions) != 2 {
					t.Fatalf("reopening today's briefing created another edition; found %d", len(editions))
				}
				callEvent("enter")
				select {
				case id := <-opened:
					if id <= 0 {
						t.Fatal("invalid opened article")
					}
				case <-ctx.Done():
					t.Fatal("native briefing did not navigate to article")
				}
				callEvent("settings")
				if err := process.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24, "theme": "default"}, &frame); err != nil {
					t.Fatal(err)
				}
				data, _ = json.Marshal(frame)
				// The host settings route opens on the Output section of the grouped sections list.
				for _, want := range []string{"Briefing settings", "OUTPUT", "NEWS"} {
					if !strings.Contains(string(data), want) {
						t.Fatalf("host settings route did not open the plugin's grouped settings view (missing %q)", want)
					}
				}
			}
			switch frame.Mode {
			case "canvas":
				if err := frame.Canvas.Validate(80, 24); err != nil {
					t.Fatal(err)
				}
			case "declarative":
				if err := frame.Document.Validate(); err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatalf("invalid frame mode %q", frame.Mode)
			}
		})
	}
}
