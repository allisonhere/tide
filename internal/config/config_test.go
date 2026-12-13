package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigDisplayDensityCompact(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Display.Density != "compact" {
		t.Fatalf("expected default display density compact, got %q", cfg.Display.Density)
	}
	if cfg.Display.FeedPaneWidthPercent != 28 {
		t.Fatalf("expected default feed pane width 28, got %d", cfg.Display.FeedPaneWidthPercent)
	}
	if cfg.Display.ArticlePaneHeightPercent != 40 {
		t.Fatalf("expected default article pane height 40, got %d", cfg.Display.ArticlePaneHeightPercent)
	}
	if cfg.Display.MarkReadOnFocus {
		t.Fatal("expected mark-read-on-focus to default off")
	}
	if !cfg.Display.FocusLine {
		t.Fatal("expected focus line to default on")
	}
	if !cfg.Display.ShowPaneHeaders {
		t.Fatal("expected pane header bars to default on")
	}
	if !cfg.Display.ShowPaneBorders {
		t.Fatal("expected pane borders to default on")
	}
	if cfg.Display.PaneCorners != "square" {
		t.Fatalf("expected default pane corners square, got %q", cfg.Display.PaneCorners)
	}
}

func TestDefaultConfigRefreshInterval(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Feed.RefreshIntervalMinutes != 30 {
		t.Fatalf("expected a 30 minute default refresh interval, got %d", cfg.Feed.RefreshIntervalMinutes)
	}
}

func TestNormalizePaneCorners(t *testing.T) {
	if got := NormalizePaneCorners(""); got != "square" {
		t.Fatalf("empty: got %q", got)
	}
	if got := NormalizePaneCorners("ROUND"); got != "round" {
		t.Fatalf("round: got %q", got)
	}
	if got := NormalizePaneCorners(" round "); got != "round" {
		t.Fatalf("padded round: got %q", got)
	}
	if got := NormalizePaneCorners("bevelled"); got != "square" {
		t.Fatalf("unknown: got %q", got)
	}
}

func TestNormalizeDisplayDensity(t *testing.T) {
	if got := NormalizeDisplayDensity(""); got != "compact" {
		t.Fatalf("empty: got %q", got)
	}
	if got := NormalizeDisplayDensity("COMPACT"); got != "compact" {
		t.Fatalf("compact: got %q", got)
	}
	if got := NormalizeDisplayDensity("comfortable"); got != "comfortable" {
		t.Fatalf("comfortable: got %q", got)
	}
	if got := NormalizeDisplayDensity("unknown"); got != "compact" {
		t.Fatalf("unknown: got %q", got)
	}
}

func TestDefaultConfigIncludesUpdateDefaults(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.Updates.CheckOnStartup {
		t.Fatal("expected update checks to be enabled by default")
	}
	if cfg.Updates.CheckIntervalHours != 24 {
		t.Fatalf("expected 24 hour update interval, got %d", cfg.Updates.CheckIntervalHours)
	}
	if cfg.Source != (SourceConfig{}) {
		t.Fatalf("expected default source config to be empty, got %#v", cfg.Source)
	}
}

func TestLoadPreservesUpdateConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	cfgPath := filepath.Join(dir, "rss", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	data := `
theme = "catppuccin-mocha"

[display]
icons = true
show_pane_headers = false
show_pane_borders = false
pane_corners = "ROUND"
date_format = "relative"
mark_read_on_open = true
mark_read_on_focus = true
focus_line = false
browser = ""
density = "compact"
feed_pane_width_percent = 35
article_pane_height_percent = 55

[feed]
max_body_mib = 10

[updates]
check_on_startup = false
check_interval_hours = 12
last_checked_unix = 1710000000
dismissed_version = "v1.2.3"
available_version = "v1.3.0"
available_summary = "New version available."
available_published_unix = 1710001234

[source]
greader_url = "https://rss.example.com/api/greader.php"
greader_login = "alice"
greader_password = "secret"
`
	if err := os.WriteFile(cfgPath, []byte(data), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.Updates.CheckOnStartup {
		t.Fatal("expected check_on_startup to be false")
	}
	if cfg.Updates.CheckIntervalHours != 12 {
		t.Fatalf("expected interval 12, got %d", cfg.Updates.CheckIntervalHours)
	}
	if cfg.Updates.LastCheckedUnix != 1710000000 {
		t.Fatalf("unexpected last_checked_unix: %d", cfg.Updates.LastCheckedUnix)
	}
	if cfg.Updates.DismissedVersion != "v1.2.3" {
		t.Fatalf("unexpected dismissed_version: %q", cfg.Updates.DismissedVersion)
	}
	if cfg.Updates.AvailableVersion != "v1.3.0" {
		t.Fatalf("unexpected available_version: %q", cfg.Updates.AvailableVersion)
	}
	if cfg.Updates.AvailableSummary != "New version available." {
		t.Fatalf("unexpected available_summary: %q", cfg.Updates.AvailableSummary)
	}
	if cfg.Updates.AvailablePublished != 1710001234 {
		t.Fatalf("unexpected available_published_unix: %d", cfg.Updates.AvailablePublished)
	}
	if cfg.Source.GReaderURL != "https://rss.example.com/api/greader.php" {
		t.Fatalf("unexpected greader_url: %q", cfg.Source.GReaderURL)
	}
	if cfg.Source.GReaderLogin != "alice" {
		t.Fatalf("unexpected greader_login: %q", cfg.Source.GReaderLogin)
	}
	if cfg.Source.GReaderPassword != "secret" {
		t.Fatalf("unexpected greader_password: %q", cfg.Source.GReaderPassword)
	}
	if cfg.Display.Density != "compact" {
		t.Fatalf("expected display density compact, got %q", cfg.Display.Density)
	}
	if !cfg.Display.MarkReadOnFocus {
		t.Fatal("expected mark_read_on_focus to load true")
	}
	if cfg.Display.FocusLine {
		t.Fatal("expected focus_line to load false")
	}
	if cfg.Display.ShowPaneHeaders {
		t.Fatal("expected show_pane_headers to load false")
	}
	if cfg.Display.ShowPaneBorders {
		t.Fatal("expected show_pane_borders to load false")
	}
	if cfg.Display.PaneCorners != "round" {
		t.Fatalf("expected pane_corners to load normalized to round, got %q", cfg.Display.PaneCorners)
	}
	if cfg.Display.FeedPaneWidthPercent != 35 {
		t.Fatalf("expected feed pane width 35, got %d", cfg.Display.FeedPaneWidthPercent)
	}
	if cfg.Display.ArticlePaneHeightPercent != 55 {
		t.Fatalf("expected article pane height 55, got %d", cfg.Display.ArticlePaneHeightPercent)
	}
}

func TestLoadUsesDefaultPanePercentsWhenMissingOrInvalid(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	cfgPath := filepath.Join(dir, "rss", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	data := `
[display]
feed_pane_width_percent = -10
article_pane_height_percent = 0
`
	if err := os.WriteFile(cfgPath, []byte(data), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.Display.FeedPaneWidthPercent != 28 {
		t.Fatalf("expected invalid feed pane width to default to 28, got %d", cfg.Display.FeedPaneWidthPercent)
	}
	if cfg.Display.ArticlePaneHeightPercent != 40 {
		t.Fatalf("expected invalid article pane height to default to 40, got %d", cfg.Display.ArticlePaneHeightPercent)
	}
}

func TestParseMuteKeywordsTrimsAndDedupes(t *testing.T) {
	got := ParseMuteKeywords(" Sponsored, ,giveaway,SPONSORED ,  ")
	if len(got) != 2 || got[0] != "Sponsored" || got[1] != "giveaway" {
		t.Fatalf("unexpected keywords %q", got)
	}
	if got := ParseMuteKeywords(""); got != nil {
		t.Fatalf("expected no keywords from an empty field, got %q", got)
	}
}

func TestMuteKeywordsRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := DefaultConfig()
	cfg.Feed.MuteKeywords = []string{"sponsored", "  ", "Giveaway"}
	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := loaded.Feed.MuteKeywords; len(got) != 2 || got[0] != "sponsored" || got[1] != "Giveaway" {
		t.Fatalf("unexpected keywords after round trip: %q", got)
	}
}

func TestLoadReportsWhetherAThemeWasChosen(t *testing.T) {
	for name, tc := range map[string]struct {
		file      string // empty means no config file
		wantUnset bool
		wantTheme string
	}{
		"no config file":     {file: "", wantUnset: true, wantTheme: "catppuccin-mocha"},
		"no theme key":       {file: "[display]\ndensity = \"compact\"\n", wantUnset: true, wantTheme: "catppuccin-mocha"},
		"explicit default":   {file: "theme = \"catppuccin-mocha\"\n", wantUnset: false, wantTheme: "catppuccin-mocha"},
		"explicit other one": {file: "theme = \"dracula\"\n", wantUnset: false, wantTheme: "dracula"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", dir)
			if tc.file != "" {
				if err := os.MkdirAll(filepath.Join(dir, "rss"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "rss", "config.toml"), []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ThemeUnset != tc.wantUnset || cfg.Theme != tc.wantTheme {
				t.Fatalf("ThemeUnset=%v Theme=%q, want %v %q", cfg.ThemeUnset, cfg.Theme, tc.wantUnset, tc.wantTheme)
			}
		})
	}
}

func TestSaveNeverWritesThemeUnset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg := DefaultConfig()
	cfg.ThemeUnset = true
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ThemeUnset {
		t.Fatal("saving settings must record the theme, so it counts as chosen from then on")
	}
}
