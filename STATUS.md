# Status — 2026-12-15

## Current branch: feed-pause

Latest release: v1.4.4. Remembered collapsed folders (#21) are not yet released.

## What's working

### Unreleased
- **Remembered collapsed folders** (#21; `Model.saveCollapsedFolders`, `db.SaveCollapsedFolders`):
  every collapse or expand is written to `collapsed_folders` (database schema 20; id 0 is
  Uncategorized) and read back in `NewModel`. `display.remember_folders` turns it off.

### v1.4.4
- **Feed pausing** (#18; `db.SetFeedPaused` / `SetFolderPaused`, `FeedManager.pauseFeedCmd` /
  `pauseFolderCmd`): `p` in the feed manager. Database schema 19 adds `paused` to `feeds` and
  `folders`; `Feed.RefreshPaused` combines a feed's own flag with its folder's. Bulk refreshes skip
  paused feeds in `Model.enqueueRefresh` and `refresh.All`; `f` on a single feed bypasses the queue
  and still fetches it.

### v1.4.3
- **List scrolling** (#17; `scrollWindow` in `internal/ui/model.go`): the feeds pane and the feed
  manager list draw only the rows that fit and follow the cursor.

### v1.4.1
- **OPML** (`internal/opml`, `FeedManager.importCmd` / `exportCmd`): import walks nested outlines
  and recreates folders (#16, Liferea exports), reports added and already-subscribed counts, keeps
  a failure on the import screen, and fetches the new feeds on the next feed load
  (`Model.fetchImportedFeeds`). Export writes folders as group outlines.
- **match-omarchy** (`internal/omarchy.Available`, `internal/ui/theme_omarchy.go`): offered and
  followed only on an Omarchy desktop; a config with no saved theme (`config.ThemeUnset`) follows
  the desktop theme there (`ui.WithSystemTheme`).

### v1.4.0
- **Group summaries** (`internal/ui/group_summary.go`, `group_progress.go`, `internal/ai/group.go`):
  All Unread, folders and feeds, cached per scope and coverage in `group_summaries`; database schema
  18. Local articles only. Not yet confirmed with a real AI provider, nor is interest learning.
- **Interests** (`internal/ui/settings_interests.go`, `internal/ai/interests.go`,
  `internal/db/interests.go`): stated topics plus opt-in learning from starred and browser-opened
  articles.
- **Plugins** (`internal/plugins`, `internal/ui/plugin_manager*.go`, `sdk/go/pluginapi`): see
  `docs/plugins/`. The release workflow does not package the repository plugins.
- **About** (`internal/ui/settings_about_ocean.go`, `settings_scene.go`): ocean scene ported from
  TideMail; plain themes use the older `renderAboutSection`.

### Released since v1.3.1
- Update hardening (v1.3.2), Miniflux fixes (v1.3.3), shared `tideui` themes and grouped picker
  (v1.3.4), title wrapping (v1.3.5, `display.wrap_list_titles` / `wrap_article_title`).

### v1.3.0
- **All Unread** virtual row under Saved (unread across local feeds), and folder rows that list
  their feeds' articles merged. Article loads carry the sidebar row kind they were made for
  (`ArticlesLoadedMsg.Kind`/`FolderID`), which replaced the old Saved sentinel feed id in the
  stale-load guard. Merged rows name their feed. `f` / `R` work on both; `R` on All Unread needs a
  second press.
- **Read articles in local feeds** (#11): the feed loader follows the unread-only setting, `u`
  reloads when it needs read rows and works from the sidebar.
- **Mute keywords** (`feed.mute_keywords`): applied in `refresh.Store` / `refresh.ApplyMutes`;
  new articles are stored already read. `db.UpsertArticles` takes `Read` on insert only.
- **`internal/refresh`**: one fetch-and-store path for the reader, the feed manager's add flow and
  the headless runner. `tide --refresh`, `--unread-count`, `--bar`, `--help` (`cli.go`); the
  database opens with a 5 s busy timeout so they can run beside the reader.
- **Omarchy bar** (`internal/omarchy/bar.go`): Settings → Feeds → Show in Omarchy bar adds or
  removes a `tide --bar` command module in `~/.config/omarchy/shell.json` (backed up first; starts
  from Omarchy's defaults when the user has no file, since the shell does not merge).
- **Settings**: Display and Feeds fields are grouped; a `CHANGELOG` section renders the embedded
  `CHANGELOG.md`; the panel is 84 columns; only the selected sidebar section is uppercase. Tab order
  (`sectionFields`) and drawn order (`viewSectionBody`) are separate lists, guarded by
  `TestSettingsTabOrderMatchesDrawnOrder`.
- **Modal drop shadow** (`internal/ui/shadow.go`, `display.shadow`): blended into the base behind
  the dialog, color derived from the theme background; off for the plain-ASCII VT52 theme.
- **Terminal background** (`internal/ui/terminal.go`, `display.transparent`): OSC 11 sets the
  terminal's default background one step off the theme's (`tideui.TerminalDefaultBg`) so terminals
  with background opacity keep every painted cell solid; transparent mode sets the exact color and
  rewrites theme-background cells to SGR 49 (`tideui.TransparentBackground`).

### Earlier
- Toggleable pane header bars (`Settings → Display → Pane header bars`, on by
  default): hiding them restores one row in each pane and moves the focused
  pane's title and shortcuts to the status bar.
- In-app updates show download/install progress and retain the completion modal
  after a successful install. Choosing restart records the installed binary,
  exits Tide cleanly, and re-execs only after Bubble Tea restores the terminal
  and Tide releases its database.
- Optional article images in the Content pane via the Kitty graphics protocol (`Settings → Display → Article images`, off by default): conservative terminal detection (Kitty/Ghostty/WezTerm/Konsole) with cell-pixel-size query, lazy fetch with disk cache under `~/.cache/rss/images/`, aspect-preserving resize capped at ~12 rows. Wide panes place the image top-left with the article metadata block (feed name, author, N min read, updated date, #tags, read/saved state) in the column to its right; the body always flows full-width below the image. Narrow panes / scrolled-away use a full-width band with the metadata stacked below it. The metadata block only appears alongside a lead image — the plain reading view keeps its compact header. The Kitty escape sequence rides the Bubble Tea `View()` frame (single writer, no side channel) so it cannot be chopped and never overwrites the image. `i` toggles per article; cleanup on scroll/resize/overlay/theme/article-change/quit. Clean text-only fallback on unsupported terminals. Isolated in `internal/image/`; `TIDE_IMAGE_DEBUG=<file>` logs the lifecycle and `go run ./cmd/imgcheck [feed-url]` tests each stage in isolation.
- Article metadata now parsed and persisted: author, categories/tags, and a distinct updated date (`gofeed` for local feeds, Google Reader `author`/`user/-/label/*` for remote). New `articles` columns `author`, `categories`, `updated_at` via schema migration v10; existing rows backfill on the next refresh.
- Feed manager overlay: add / edit / delete / import OPML / export OPML
- Blinking cursor in add/edit inputs via bubbles textinput
- Accent left-border focus indicator on inputs; title field focused first on new add
- Background bleed fully fixed in feed manager dialog (labels, inputs, spacers, wrappers)
- Robust feed fetching: up to 10 redirects, loop detection, 307/308 method preservation, bot-protection detection, full error classification (9 kinds), TUI error details overlay, permanent-redirect URL update suggestion
- Large-feed handling: explicit size limit with configurable `feed.max_body_mib` instead of truncated XML parse failures
- Settings modal polish: compact aligned rows, dedicated FEEDS section, shorter inputs, inline helper text
- 18 feed fetcher tests passing
- deploy.sh release tool, install.sh curl installer, GitHub Actions release CI
- Password-free install + self-update: `install.sh` defaults to `~/.local/bin`
  (no sudo), stages + `--version`-checks + atomically swaps, and de-shadows any
  earlier `tide` on `PATH` (`sudo rm -f` printed once for a non-writable dir).
  The in-app updater mirrors this: a non-writable binary dir migrates the update
  to `~/.local/bin/tide` and reports the shadowed old copy in Settings → UPDATES.
  One `sudo rm -f /usr/local/bin/tide` on upgrade, then never again.
  Pacman-owned installs remain package-managed and update through `yay` or `paru` rather than
  installing a second copy under `~/.local/bin`.

## Known issues / next up
- When cutting a release: `deploy.conf` sets `RELEASE_NOTES="generated"`, so neither `./deploy.sh`
  nor `./release.sh` rolls the changelog heading: move entries from **Unreleased** to a version
  heading by hand (v1.4.0, v1.4.2 and v1.4.3 shipped without this;
  their notes were added afterwards)
- `tide-bin` on the AUR is published separately with `./deploy.sh` → **AUR → Publish tide-bin**
- Merged views (All Unread, folders) and mute keywords cover local feeds only. Google Reader /
  FreshRSS feeds are fetched live per feed and never stored, so they appear only under their own
  rows
- `PLAN.md` and `folders.md` are the original implementation briefs, kept for history; they do not
  describe the current code
- Feed manager stability pass landed: shared detail-pane geometry, explicit background coverage, and regression tests for narrow widths and cancel/focus transitions
- Keep monitoring screenshots for theme-specific Lip Gloss edge cases, but there is no current known reproducible background-bleed case in the feed manager

## Key bg-bleed patterns (summary)
1. bubbles pads input.View() with plain spaces → TrimRight + re-pad with fieldBg
2. lipgloss doesn't re-emit bg after ANSI resets → sub-styles need Background(fieldBg)
3. JoinVertical pads with plain spaces → all elements must be same width (contentW)
4. PaddingLeft without Background → always add Background to padding styles

## Repo
github.com/allisonhere/tide
