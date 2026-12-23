# Changelog

All notable changes to Tide are documented in this file. The same notes are
bundled into the app: Settings → Changelog.

## Unreleased

### Added

- Folders stay collapsed or expanded across restarts, including Uncategorized. To start with every
  folder expanded, turn off **Settings → Display → Remember collapsed folders**
  (`display.remember_folders`). Suggested by @deutschem1 (#21).

### Fixed

- Opening a search result whose feed is in a collapsed Uncategorized group now expands the group
  instead of saying the feed is no longer available.

## v1.4.4

### Added

- Pause a feed or a whole folder with `p` in the feed manager (#18). The background refresh, `F`,
  `f` on a folder and `tide --refresh` skip it; `f` on the feed itself still fetches it. Paused
  feeds and folders are marked `paused` in the feed list. A folder's pause covers feeds added to it
  later, and resuming the folder leaves each feed's own setting as it was.

### Fixed

- **Security updates.** Tide is now built with Go 1.26.12, which fixes known vulnerabilities in
  Go's standard library. The HTML parser (`golang.org/x/net`, used to read articles), the
  gzip and brotli decompressors (`klauspost/compress`, `andybalholm/brotli`) and the SSH/crypto
  libraries are updated for the same reason.

## v1.4.3

### Fixed

- Feed lists taller than the window now scroll with the cursor, in the feeds pane and in the feed
  manager. Before, they pushed the pane border and status bar off screen and the cursor moved out
  of view (#17).

## v1.4.2

- A rebuild of v1.4.1 with no other changes.

## v1.4.1

### Added

- OPML import recreates folders: feeds grouped in the file are placed in folders of the same name.
  OPML export writes your folders the same way, so an export imports back with them.
- On an [Omarchy](https://omarchy.org) desktop, Tide follows the desktop theme (`match-omarchy`)
  until you choose a theme of your own.

### Changed

- `match-omarchy` is offered in the theme picker only on an Omarchy desktop. A config that names it
  on another system uses the first built-in theme.
- Imported feeds are fetched as soon as the import finishes.

### Fixed

- Importing an OPML file exported from Liferea, or from any reader that groups feeds in folders,
  imported nothing (#16).
- A failed import now stays on the import screen with the reason, and a successful one reports how
  many feeds were added and how many you already had. Before, the result was easy to miss.
- The import path accepts quoted paths and `file://` URLs, as pasted from a file manager, and OPML
  files that are not UTF-8 are read correctly.

## v1.4.0

### Added

- **Group summaries.** Press `s` on All Unread, a folder or a feed for an AI summary of its
  articles as a few themes, each linked to its sources. `Shift+C` changes the coverage (all
  articles, past seven days, unread only). Large runs ask first and show the estimated number of AI
  calls, progress is shown while they work, and `Esc` cancels. Summaries are saved per feed or
  folder and coverage.
- **Interests** (**Settings → AI**): up to eight topics that guide group summaries, and an optional
  **Also learn from my reading** setting, off by default, that infers more from the articles you
  star or open in the browser. **Forget what Tide learned** clears it.
- **Plugins.** Press `P`, or open **Settings → Plugins**, to add plugins from a folder, ZIP file,
  GitHub release or catalog after reviewing the access they ask for, then configure, update, roll
  back or remove them. The repository includes Daily Briefing, GitHub Watcher, Story Threads and
  Markdown Export, plus a Go SDK for new ones. `tide --safe-mode` starts without them.
- **Settings → Display → Appearance → Transparent background** (`transparent = true` under
  `[display]`) lets your terminal's background opacity show through the theme background. Selected
  rows, dialogs and the other surfaces stay solid.

### Changed

- **Settings → About** is a new animated night sky with a **Buy me a coffee** button that opens
  GitHub Sponsors. Plain-text themes keep the earlier layout, with a sponsor card.

### Fixed

- With background opacity set in the terminal (kitty, Ghostty and others), the whole of Tide looked
  see-through: those terminals make every cell whose color matches their default background
  transparent, and Tide set that default to the theme background it paints everywhere. Every theme
  now has a solid background, the same color the theme picker shows.

## v1.3.6

No changes to the app since v1.3.5.

## v1.3.5

### Added

- Optional title wrapping for the headings list and article pane, controlled independently in
  Display settings (#14).

## v1.3.4

### Added

- 32 new built-in themes, bringing the total to 51 across 23 families: One Dark Darker, Tokyo Night
  Storm and Moon, Dracula Alucard, GitHub, Kanagawa, Solarized, Everforest, Nightfox, Ayu, Palenight,
  Night Owl, SynthWave '84, Oxocarbon and Cyberdream. Existing theme names and
  saved settings are unchanged, and a few palettes (for example Catppuccin's muted text) are
  refreshed from their upstream sources.

### Changed

- The theme picker (`T`) now matches TideMail's: themes are grouped under their family, `/` filters by
  name, family, variant or light/dark, each variant has a palette swatch, and a sample of the highlighted
  theme shows the text, link, quote, status and tag colors. The Settings theme selector shows the same
  readable names ("Tokyo Night Storm"). Config files still use the original theme names.
- Themes now come from the shared `tideui` library, so Tide and the other Tide apps stay in step.

## v1.3.3

### Fixed

- Miniflux as a Google Reader source: All Unread lists its unread articles, and Tide copes with
  its missing or empty unread counts and article streams, and with refused read tags.

## v1.3.2

### Fixed

- Settings now has an opaque, full-height divider between its category list and detail form.
- In-app updates now verify release checksums, cap download and extraction sizes, replace the
  executable atomically, clean temporary files, and safely quote manual-install paths. Pacman-owned
  installs now direct updates through `yay` or `paru` instead of creating a shadowed user-local copy.

## v1.3.1

### Fixed

- The Omarchy bar showed the raw `{"text":"",...}` JSON when nothing was unread, because the bar
  falls back to the command's output when `text` is empty. `tide --bar` now prints an empty line in
  that case, which hides the module.
- The Omarchy bar followed new feeds slowly. It re-runs `tide --bar` every 5 seconds instead of 60,
  so an added or fetched feed shows up within moments. Turning *Show in Omarchy bar* on again, or
  saving Settings with it on, updates the interval in an existing install.
## v1.3.0

### Added

- **All Unread** row under Saved: unread articles from every local feed, newest first, with the
  total as its badge. Selecting a **folder** now lists its feeds' articles merged the same way
  (following the `u` unread-only toggle) instead of clearing the pane, and each row in a merged
  list names its feed. `f` refreshes the feeds in view; `R` on All Unread marks everything read
  after a second press.
- **Mute keywords**: Settings → Feeds → *Mute titles containing* (`feed.mute_keywords`). A newly
  fetched article whose title contains one of the comma-separated keywords, ignoring case, is
  stored already read. Articles already in your library are left alone.
- **Command line**: `tide --refresh`, `--unread-count`, `--bar` and `--help` run without opening
  the reader, and are safe to run while it is open. `--bar` prints Waybar-style JSON for a status
  bar.
- **Omarchy bar**: on Omarchy, Settings → Feeds → *Show in Omarchy bar* adds or removes Tide's
  unread count in the bar. Your `shell.json` is backed up first.
- **Settings → Changelog**: read these release notes inside the app. They are bundled with the
  build, so they work offline and always match the installed version.
- **Experimental Windows builds** (x86_64 and ARM64) are attached to each release as zip files
  holding `tide.exe`, and the release workflow now vets the code for Windows. In-app updates are not
  available on Windows yet, so download new releases by hand.
- **Drop shadow** behind dialogs (Settings, search, the theme picker and the rest): a darkened sliver
  blended into whatever is behind it, so it works over any theme. It steps down further on a light
  theme than on a near-black one, and stays off on the plain-ASCII VT52 theme. On by default;
  Settings → Display → Panes → *Modal drop shadow* (`display.shadow`) turns it off.

### Changed

- Settings groups its fields: Display is now Appearance, Panes, Reading and Behavior, and Feeds is
  Omarchy bar, Refresh, Library and Filtering. The panel is wider so hints fit on one line.
- In the Settings sidebar only the selected section is capitalised, as in tidemail; the others are
  title case.
- The in-app help (`?`) and the README now cover All Unread, folder views, mute keywords, the
  command line, the Omarchy bar, the Changelog and the drop shadow.
- The README said the article database lives in `~/.config/rss/`; it is in
  `~/.local/share/rss/` (`XDG_DATA_HOME`), with only the config in `~/.config/rss/`.

### Fixed

- Read articles were never loaded for local feeds, so the `u` toggle and
  `display.default_unread_only` could not show them and a fully read feed looked empty (#11). `u`
  also now works while the feed list has focus.
- Two Tide processes can share the database, for example `tide --refresh` from cron alongside the
  reader, instead of failing with a locked-database error.

## v1.2.1

### Added

- A release console (`deploy.sh`) and AUR packaging, so Tide installs on Arch Linux as
  [`tide-bin`](https://aur.archlinux.org/packages/tide-bin).

## v1.2.0

### Added

- **Background refresh**: feeds refresh on their own every 30 minutes by default
  (`feed.refresh_interval_minutes`; `0` turns it off). Fetches run through a queue capped at four
  at a time, and each feed's own last-fetched time decides when it is due.
- **Article expiry**: Settings → Feeds → *Delete read after (days)* (`feed.retention_days`) drops
  read articles past that age. Off by default, and it never touches starred, summarized or unread
  articles.
- **Vim-style selection** in the content pane: `v` selects by character, `V` by line, `c` / `y`
  copies the selection or the whole article, and `L` copies the article's link.
- **Pane borders**: each pane is drawn in its own square or rounded frame that follows focus
  (Settings → Display).
- The selected article row is marked with an arrow, as the feeds pane already did.

### Fixed

- Saving settings no longer drops the sidebar back on Saved and the article list back at the top;
  it returns to the feed, article and scroll position you left.

## Earlier releases

### Notes

- Notes for versions before v1.2.0 are on the GitHub releases page.
