package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Theme string `toml:"theme"`
	// ThemeUnset is true when Load found no saved theme choice: no config file,
	// or no theme key in it. It is never written, and lets the host pick a
	// system-appropriate default without overriding anyone's explicit choice.
	ThemeUnset bool          `toml:"-"`
	Display    DisplayConfig `toml:"display"`
	Feed       FeedConfig    `toml:"feed"`
	Updates    UpdatesConfig `toml:"updates"`
	AI         AIConfig      `toml:"ai"`
	Source     SourceConfig  `toml:"source"`
	Plugins    PluginsConfig `toml:"plugins"`
}
type PluginsConfig struct {
	RegistryURL string `toml:"registry_url"`
}

// RetroTerminalTweak holds optional #rrggbb overrides for vt52 / vt100 built-in themes (empty = default palette).
type RetroTerminalTweak struct {
	Bg     string `toml:"bg"`
	Fg     string `toml:"fg"`
	Accent string `toml:"accent"`
}

type DisplayConfig struct {
	WrapListTitles           bool               `toml:"wrap_list_titles"`
	WrapArticleTitle         bool               `toml:"wrap_article_title"`
	Icons                    bool               `toml:"icons"`
	ShowPaneHeaders          bool               `toml:"show_pane_headers"`
	ShowPaneBorders          bool               `toml:"show_pane_borders"`
	PaneCorners              string             `toml:"pane_corners"` // "square" | "round"
	Shadow                   bool               `toml:"shadow"`       // drop shadow behind modal overlays
	Transparent              bool               `toml:"transparent"`  // let the terminal's background opacity show through
	DateFormat               string             `toml:"date_format"`  // "relative" | "absolute"
	MarkReadOnOpen           bool               `toml:"mark_read_on_open"`
	MarkReadOnFocus          bool               `toml:"mark_read_on_focus"`
	FocusLine                bool               `toml:"focus_line"`
	DefaultUnreadOnly        bool               `toml:"default_unread_only"`
	RememberFolders          bool               `toml:"remember_folders"` // keep folders collapsed across restarts
	ActionableLinks          bool               `toml:"actionable_links"`
	FilterLinks              bool               `toml:"filter_links"`
	ArticleImages            bool               `toml:"article_images"`
	ReadingWidth             int                `toml:"reading_width"` // 0 = no limit
	FeedPaneWidthPercent     int                `toml:"feed_pane_width_percent"`
	ArticlePaneHeightPercent int                `toml:"article_pane_height_percent"`
	ConfirmQuit              bool               `toml:"confirm_quit"`
	Browser                  string             `toml:"browser"`
	Density                  string             `toml:"density"` // "comfortable" | "compact"
	VT52                     RetroTerminalTweak `toml:"vt52"`
	VT100                    RetroTerminalTweak `toml:"vt100"`
}

type FeedConfig struct {
	MaxBodyMiB int `toml:"max_body_mib"`
	// RefreshIntervalMinutes is how often feeds are re-fetched in the
	// background. 0 disables the background refresh, leaving f / F.
	RefreshIntervalMinutes int `toml:"refresh_interval_minutes"`
	// RetentionDays is how long a read article is kept before it is deleted.
	// 0 keeps everything forever, which is the default: an upgrade should not
	// quietly delete a library someone already has. Starred articles, articles
	// with a saved AI summary, and unread articles are never pruned.
	RetentionDays int `toml:"retention_days"`
	// MuteKeywords mutes new articles whose title contains any of these,
	// ignoring case: they are stored already read.
	MuteKeywords []string `toml:"mute_keywords"`
}

type UpdatesConfig struct {
	CheckOnStartup     bool   `toml:"check_on_startup"`
	CheckIntervalHours int    `toml:"check_interval_hours"`
	LastCheckedUnix    int64  `toml:"last_checked_unix"`
	DismissedVersion   string `toml:"dismissed_version"`
	AvailableVersion   string `toml:"available_version"`
	AvailableSummary   string `toml:"available_summary"`
	AvailablePublished int64  `toml:"available_published_unix"`
}

type AIConfig struct {
	LearningEnabled     bool     `toml:"learning_enabled"`
	FocusTopics         []string `toml:"focus_topics"`
	Provider            string   `toml:"provider"` // "openai" | "claude" | "gemini" | "ollama" | ""
	OpenAIKey           string   `toml:"openai_key"`
	ClaudeKey           string   `toml:"claude_key"`
	GeminiKey           string   `toml:"gemini_key"`
	OllamaURL           string   `toml:"ollama_url"`
	OllamaModel         string   `toml:"ollama_model"`
	SavePath            string   `toml:"save_path"`
	MarkReadOnSummarize bool     `toml:"mark_read_on_summarize"`
}

type SourceConfig struct {
	GReaderURL      string `toml:"greader_url"`
	GReaderLogin    string `toml:"greader_login"`
	GReaderPassword string `toml:"greader_password"`
}

func DefaultConfig() Config {
	return Config{
		Theme: "catppuccin-mocha",
		Display: DisplayConfig{
			Icons:                    false,
			ShowPaneHeaders:          true,
			ShowPaneBorders:          true,
			PaneCorners:              "square",
			Shadow:                   true,
			DateFormat:               "relative",
			MarkReadOnOpen:           true,
			FocusLine:                true,
			FeedPaneWidthPercent:     28,
			ArticlePaneHeightPercent: 40,
			Density:                  "compact",
			ConfirmQuit:              true,
			RememberFolders:          true,
		},
		Feed: FeedConfig{
			MaxBodyMiB:             10,
			RefreshIntervalMinutes: 30,
		},
		Updates: UpdatesConfig{
			CheckOnStartup:     true,
			CheckIntervalHours: 24,
		},
		AI: AIConfig{
			OllamaURL:   "http://localhost:11434",
			OllamaModel: "llama3.2",
			SavePath:    "~/",
		},
		Source: SourceConfig{},
	}
}

func Load() (Config, error) {
	path, err := configPath()
	if err != nil {
		return DefaultConfig(), nil
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := DefaultConfig()
		cfg.ThemeUnset = true
		return cfg, nil
	}
	if err != nil {
		return DefaultConfig(), err
	}

	// Start from defaults so missing keys keep their default values.
	cfg := DefaultConfig()
	meta, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return DefaultConfig(), err
	}
	cfg.ThemeUnset = !meta.IsDefined("theme")
	if cfg.Feed.MaxBodyMiB <= 0 {
		cfg.Feed.MaxBodyMiB = DefaultConfig().Feed.MaxBodyMiB
	}
	// 0 means "no background refresh"; anything below that is a typo, not an
	// instruction, so it folds into the same off state.
	if cfg.Feed.RefreshIntervalMinutes < 0 {
		cfg.Feed.RefreshIntervalMinutes = 0
	}
	if cfg.Feed.RetentionDays < 0 {
		cfg.Feed.RetentionDays = 0
	}
	cfg.Feed.MuteKeywords = NormalizeMuteKeywords(cfg.Feed.MuteKeywords)
	if cfg.Updates.CheckIntervalHours <= 0 {
		cfg.Updates.CheckIntervalHours = DefaultConfig().Updates.CheckIntervalHours
	}
	cfg.Display.Density = NormalizeDisplayDensity(cfg.Display.Density)
	cfg.Display.PaneCorners = NormalizePaneCorners(cfg.Display.PaneCorners)
	if cfg.Display.FeedPaneWidthPercent <= 0 {
		cfg.Display.FeedPaneWidthPercent = DefaultConfig().Display.FeedPaneWidthPercent
	}
	if cfg.Display.ArticlePaneHeightPercent <= 0 {
		cfg.Display.ArticlePaneHeightPercent = DefaultConfig().Display.ArticlePaneHeightPercent
	}
	return cfg, nil
}

// NormalizeMuteKeywords trims each keyword and drops blanks and
// case-insensitive repeats, keeping the first spelling.
func NormalizeMuteKeywords(keywords []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range keywords {
		k = strings.TrimSpace(k)
		if k == "" || seen[strings.ToLower(k)] {
			continue
		}
		seen[strings.ToLower(k)] = true
		out = append(out, k)
	}
	return out
}

// ParseMuteKeywords reads a comma-separated keyword list, as typed in
// Settings.
func ParseMuteKeywords(s string) []string {
	return NormalizeMuteKeywords(strings.Split(s, ","))
}

// NormalizeDisplayDensity returns "comfortable" or "compact".
// Empty or unrecognized values default to "compact".
// IsRetroTerminalTheme is true for vt52 / vt100 (optional palette overrides in display config).
func IsRetroTerminalTheme(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "vt52" || n == "vt100"
}

func NormalizeDisplayDensity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "comfortable":
		return "comfortable"
	default:
		return "compact"
	}
}

// NormalizePaneCorners returns "square" or "round" for the pane border glyph
// set. Empty or unrecognized values default to "square".
func NormalizePaneCorners(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "round":
		return "round"
	default:
		return "square"
	}
}

func Save(cfg Config) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := toml.NewEncoder(f).Encode(cfg); err != nil {
		_ = f.Close()
		return err
	}
	// A failed close can mean the write never reached disk, so report it.
	return f.Close()
}

func configPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	return filepath.Join(xdg, "rss", "config.toml"), nil
}
