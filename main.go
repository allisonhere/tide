package main

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/feed"
	"github.com/allisonhere/tide/internal/image"
	"github.com/allisonhere/tide/internal/plugins"
	"github.com/allisonhere/tide/internal/ui"
)

var version = "dev"

// changelog is shown in Settings → Changelog, so it always matches this build.
//
//go:embed CHANGELOG.md
var changelog string

func main() {
	code, restartExec := run()
	if restartExec != "" {
		argv := append([]string{restartExec}, os.Args[1:]...)
		if err := syscall.Exec(restartExec, argv, os.Environ()); err != nil {
			fmt.Fprintln(os.Stderr, "restart failed:", err)
			os.Exit(1)
		}
	}
	os.Exit(code)
}

// run owns resources that must be released before an in-app update restart.
// main re-execs only after this function returns, once Bubble Tea has restored
// the terminal and Tide has closed its database and reset terminal colors.
func run() (code int, restartExec string) {
	previewManualUpdate := false
	safeMode := false
	splash := false
	for _, a := range os.Args[1:] {
		switch strings.TrimSpace(a) {
		case "--version", "-version", "-v":
			fmt.Printf("tide %s\n", resolvedVersion())
			return 0, ""
		case "--preview-manual-update":
			previewManualUpdate = true
		case "--safe-mode":
			safeMode = true
		case "-splash", "--splash":
			splash = true // hidden: deliberately absent from --help
		}
	}
	if code, handled := runCommand(os.Args[1:], os.Stdout, os.Stderr); handled {
		return code, ""
	}

	database, err := db.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error opening database:", err)
		return 1, ""
	}
	defer database.Close()
	pluginRoot, pluginRootErr := plugins.DefaultRoot()
	if sourceRoot, development := plugins.SourceCheckoutRoot(); development {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		err := plugins.BuildDevelopmentBundles(ctx, sourceRoot)
		cancel()
		if err != nil {
			fmt.Fprintln(os.Stderr, "error building development plugins:", err)
			return 1, ""
		}
		if pluginRootErr == nil {
			installer := plugins.Installer{Root: pluginRoot, Store: database, TideVersion: version}
			if err := plugins.RefreshInstalledDevelopmentBundles(database, installer); err != nil {
				fmt.Fprintln(os.Stderr, "error refreshing development plugins:", err)
				return 1, ""
			}
		}
	}
	pluginSupervisor := plugins.NewSupervisor(database, 5*time.Second)
	defer pluginSupervisor.Close()
	if !safeMode {
		if err := pluginSupervisor.StartEnabled(); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not start plugins:", err)
		}
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not load config:", err)
		cfg = config.DefaultConfig()
	}

	if setBG, resetBG := ui.TerminalBackgroundSequences(cfg.Theme, cfg.Display.Transparent); setBG != "" {
		fmt.Print(setBG)
		defer fmt.Print(resetBG)
	}
	feed.SetMaxFeedBodyBytes(cfg.Feed.MaxBodyMiB << 20)
	ui.SetChangelog(changelog)

	// --preview-manual-update: open Settings on Updates with a demo manual-install command (dev UI).
	model := ui.NewModel(database, cfg, resolvedVersion(), previewManualUpdate)
	if pluginRootErr == nil {
		model.SetPluginRuntime(pluginSupervisor, plugins.Installer{Root: pluginRoot, Store: database, TideVersion: version})
	}

	if splash {
		model.ShowSplash()
	}

	// Article images: detect terminal graphics support once, before Bubble Tea
	// takes over the terminal. The active probe only runs when the feature is
	// enabled, so an unrelated startup pays nothing. The renderer emits escape
	// sequences into the Bubble Tea frame, so it needs no side channel.
	imgCap := image.Detect(os.Getenv, cfg.Display.ArticleImages)
	if cfg.Display.ArticleImages && imgCap.Supported {
		model.EnableImages(imgCap, image.NewKittyRenderer())
	} else {
		model.EnableImages(imgCap, nil)
	}
	// Belt-and-suspenders cleanup: after Bubble Tea releases the terminal, purge
	// any lingering images. Leaving the alt-screen clears them on most terminals.
	cleanupImages := func() { _, _ = io.WriteString(os.Stdout, image.DeleteAllSequence()) }
	defer cleanupImages()

	p := tea.NewProgram(model,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)

	defer func() {
		if r := recover(); r != nil {
			p.Kill()
			cleanupImages()
			fmt.Fprintln(os.Stderr, "panic:", r)
			code = 1
		}
	}()

	finalModel, err := p.Run()
	if err != nil {
		cleanupImages()
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1, ""
	}
	if model, ok := finalModel.(ui.Model); ok {
		restartExec = model.RestartExecPath()
	}
	return 0, restartExec
}

func resolvedVersion() string {
	if version != "" && version != "dev" {
		return version
	}

	info, ok := debug.ReadBuildInfo()
	if ok {
		if resolved := resolvedVersionFromBuildInfo(info); resolved != "" {
			return resolved
		}
	}
	if desc := gitDescribeVersion(); desc != "" {
		return desc
	}

	return version
}

func resolvedVersionFromBuildInfo(info *debug.BuildInfo) string {
	if info == nil {
		return ""
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimSpace(info.Main.Version)
	}

	revision := ""
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if revision == "" {
		return ""
	}
	if len(revision) > 7 {
		revision = revision[:7]
	}
	if modified {
		revision += "-dirty"
	}
	return revision
}

func gitDescribeVersion() string {
	out, err := exec.Command("git", "describe", "--tags", "--dirty", "--always").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
