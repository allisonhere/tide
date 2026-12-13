package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/omarchy"
)

// hostilePalettes are deliberately bad desktop palettes: colours that, taken
// literally, would produce an unreadable Tide UI. contrastCorrectTheme must
// pull every one up to Tide's contrast floors.
var hostilePalettes = map[string]omarchy.Palette{
	"near-black accent on black": {
		Mode: "dark", Background: "#000000", Foreground: "#050505",
		Accent: "#0a0a0a", Selection: "#111111", Muted: "#0d0d0d",
		StatusBg: "#000000", Error: "#1a0000", Ok: "#001a00",
	},
	"grey on grey": {
		Mode: "dark", Background: "#4a4a4a", Foreground: "#525252",
		Accent: "#555555", Selection: "#4f4f4f", Muted: "#505050",
		StatusBg: "#4b4b4b", Error: "#5a4a4a", Ok: "#4a5a4a",
	},
	"washed-out light": {
		Mode: "light", Background: "#fdfdfd", Foreground: "#efefef",
		Accent: "#f2f2f2", Selection: "#f5f5f5", Muted: "#f0f0f0",
		StatusBg: "#fcfcfc", Error: "#ffecec", Ok: "#ecffec",
	},
	"retro-82 (real, dark)": {
		Mode: "dark", Background: "#05182e", Foreground: "#f6dcac",
		Accent: "#faa968", Selection: "#134e5a", Muted: "#2a6b78",
		StatusBg: "#0a2540", Error: "#f85525", Ok: "#028391",
	},
	"catppuccin-latte (real, light)": {
		Mode: "light", Background: "#eff1f5", Foreground: "#4c4f69",
		Accent: "#1e66f5", Selection: "#bcc0cc", Muted: "#8c8fa1",
		StatusBg: "#e6e9ef", Error: "#d20f39", Ok: "#40a02b",
	},
}

func TestOmarchyThemePassesContrastChecks(t *testing.T) {
	for name, p := range hostilePalettes {
		p := p
		t.Run(name, func(t *testing.T) {
			theme := contrastCorrectTheme(omarchyTheme(p))
			if theme.Name != ThemeNameMatchOmarchy {
				t.Fatalf("name = %q", theme.Name)
			}
			styles := BuildStyles(theme, "comfortable", "square")
			for _, check := range contrastChecks {
				fg := check.fg(styles)
				bg := check.bg(styles)
				if fg == "" || bg == "" {
					t.Errorf("%s: fg=%q bg=%q — one or both colors are unset", check.name, fg, bg)
					continue
				}
				if ratio := contrastRatio(fg, bg); ratio < check.minRatio {
					t.Errorf("%s: contrast %.2f:1 < %.1f:1 (fg=%s bg=%s)",
						check.name, ratio, check.minRatio, fg, bg)
				}
			}
		})
	}
}

func TestResolveOmarchyThemeFallsBackWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("PATH", filepath.Join(dir, "no-bin"))

	if _, ok := resolveOmarchyTheme(); ok {
		t.Fatal("resolveOmarchyTheme should return ok=false with no Omarchy present")
	}

	merged, idx := MergedThemeFromConfig(config.Config{Theme: ThemeNameMatchOmarchy})
	if idx != omarchyIndex {
		t.Errorf("index = %d, want omarchyIndex %d", idx, omarchyIndex)
	}
	def, _ := ThemeByName(config.DefaultConfig().Theme)
	if merged.Bg != def.Bg || merged.Fg != def.Fg {
		t.Errorf("fallback theme = %+v, want default %q colours", merged, def.Name)
	}
}

func TestResolveOmarchyThemeReadsStagedPalette(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("PATH", filepath.Join(dir, "no-bin"))

	themeDir := filepath.Join(dir, "omarchy", "current", "theme")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	colors := "mode = \"dark\"\nbackground = \"#05182e\"\nforeground = \"#f6dcac\"\naccent = \"#faa968\"\nred = \"#f85525\"\ngreen = \"#028391\"\nmuted = \"#2a6b78\"\n"
	if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte(colors), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "omarchy", "current", "theme.name"), []byte("retro-82\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	theme, ok := resolveOmarchyTheme()
	if !ok {
		t.Fatal("expected ok=true when a staged colors.toml exists")
	}
	if theme.Name != ThemeNameMatchOmarchy {
		t.Errorf("name = %q", theme.Name)
	}
	if got := contrastRatio(theme.Fg, theme.Bg); got < 4.5 {
		t.Errorf("fg/bg contrast %.2f:1 < 4.5:1", got)
	}
	if currentOmarchyThemeName() != "retro-82" {
		t.Errorf("currentOmarchyThemeName = %q, want retro-82", currentOmarchyThemeName())
	}
}

func TestPickableThemesHasMatchOmarchyLast(t *testing.T) {
	pt := PickableThemes()
	if len(pt) != len(BuiltinThemes)+1 {
		t.Fatalf("PickableThemes len = %d, want %d", len(pt), len(BuiltinThemes)+1)
	}
	if pt[omarchyIndex].Name != ThemeNameMatchOmarchy {
		t.Errorf("PickableThemes[%d].Name = %q, want %q", omarchyIndex, pt[omarchyIndex].Name, ThemeNameMatchOmarchy)
	}
	if _, idx := ThemeByName(ThemeNameMatchOmarchy); idx != omarchyIndex {
		t.Errorf("ThemeByName(%q) index = %d, want %d", ThemeNameMatchOmarchy, idx, omarchyIndex)
	}
}

func TestMatchOmarchyIsNeverOfferedOffOmarchy(t *testing.T) {
	previous := omarchyAvailable
	omarchyAvailable = func() bool { return false }
	t.Cleanup(func() { omarchyAvailable = previous })

	for _, th := range PickableThemes() {
		if isMatchOmarchy(th.Name) {
			t.Fatal("match-omarchy offered on a non-Omarchy system")
		}
	}
	if len(PickableThemes()) != len(BuiltinThemes) {
		t.Fatalf("picker has %d themes, want %d", len(PickableThemes()), len(BuiltinThemes))
	}
	// A config copied from an Omarchy desktop quietly uses the default theme.
	merged, idx := MergedThemeFromConfig(config.Config{Theme: ThemeNameMatchOmarchy})
	if idx != 0 || isMatchOmarchy(merged.Name) {
		t.Fatalf("off Omarchy resolved to %q at %d, want the default theme at 0", merged.Name, idx)
	}
	if _, idx := ThemeByName(ThemeNameMatchOmarchy); idx != 0 {
		t.Fatalf("ThemeByName index = %d, want 0", idx)
	}
	m := Model{cfg: config.Config{Theme: ThemeNameMatchOmarchy}}
	if m.startOmarchyWatchIfNeeded() != nil {
		t.Fatal("watching Omarchy for changes on a non-Omarchy system")
	}
}

func TestSystemThemeDefaultIsSilentAndNeverOverridesAChoice(t *testing.T) {
	unset := config.DefaultConfig()
	unset.ThemeUnset = true
	if got := WithSystemTheme(unset).Theme; got != ThemeNameMatchOmarchy {
		t.Fatalf("no saved choice on Omarchy: theme = %q, want %q", got, ThemeNameMatchOmarchy)
	}
	chosen := config.DefaultConfig() // theme explicitly set, even to the stock default
	if got := WithSystemTheme(chosen).Theme; got != chosen.Theme {
		t.Fatalf("explicit theme replaced: %q", got)
	}
	previous := omarchyAvailable
	omarchyAvailable = func() bool { return false }
	t.Cleanup(func() { omarchyAvailable = previous })
	if got := WithSystemTheme(unset).Theme; got != unset.Theme {
		t.Fatalf("off Omarchy changed the theme to %q", got)
	}
}
