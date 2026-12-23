# Tide

![Tide demo](tide.gif)

A terminal RSS reader built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lipgloss](https://github.com/charmbracelet/lipgloss).

The reusable themed UI toolkit derived from Tide is available as
[`tideui`](https://github.com/allisonhere/tideui).

## What’s new

**OPML import that keeps your folders (v1.4.1).** Importing an export from
Liferea, or any reader that groups feeds in folders, now brings in every feed
and recreates the folders. The new feeds are fetched straight away, and export
writes folders too. On an [Omarchy](https://omarchy.org) desktop, Tide follows
your desktop theme until you pick one.

### In v1.4.0

**Group summaries: catch up on many articles at once.** Press `s` on **All
Unread**, a folder or a feed and Tide boils its articles down to a few themes,
each linked to the articles behind it. All Unread starts with the past seven
days; `Shift+C` switches between all articles, the past week and unread only.
Large runs show the estimated number of AI calls and ask first, progress is
visible while they work, and `Esc` cancels. Tell Tide what you care about in
**Settings → AI → Interests**, or let it learn from what you star and open. See
[Group summaries](#group-summaries).

**Plugins.** Press `P` to add, review and run plugins. The repository includes
Daily Briefing, GitHub Watcher, Story Threads and Markdown Export, and there is
a Go SDK for writing your own. See [Plugins](#plugins).

**A new About screen.** **Settings → About** is now a night sky over a rolling
tide, with a **Buy me a coffee** button.

**Transparent background, if you want it.** Themes now stay solid when your
terminal has background opacity set. **Settings → Display → Transparent
background** lets the opacity through.

### In recent releases

**More themes (v1.3.4).** 51 built-in themes, and a theme picker grouped by
family with a `/` filter. **Title wrapping (v1.3.5)** is optional for the
article list and the article pane. **Miniflux (v1.3.3)** works better as a
Google Reader source.

### Earlier

**All Unread, and folders that open.** A new **All Unread** row sits under ★ Saved and lists every
unread article across your local feeds, newest first, with the total as its badge. Selecting a
**folder** now lists its feeds' articles together instead of emptying the pane, following the `u`
unread-only toggle, and each row in a merged list names its feed. `f` refreshes the feeds in view
and `R` marks them read; on All Unread, `R` asks for a second press first.

**Mute what you don't read.** **Settings → Feeds → Filtering → Mute titles containing**
(`feed.mute_keywords`): a newly fetched article whose title contains one of your comma-separated
keywords, in any case, arrives already read, so it never counts as unread. Articles you already
have are left alone.

**Tide without the reader, and in your bar.** `tide --refresh`, `tide --unread-count` and
`tide --bar` run without opening the UI, and are safe to run while it is open, so a cron job can
keep feeds fresh. `--bar` prints Waybar-style JSON; on Omarchy, **Settings → Feeds → Omarchy bar →
Show in Omarchy bar** puts your unread count in the bar with no config editing. See
[Command Line](#command-line).

**Settings, tidied.** Display is split into **Appearance**, **Panes**, **Reading** and
**Behavior**, Feeds into **Refresh**, **Library** and **Filtering**, the panel is wider so hints
fit on a line, and only the section you are on is capitalised in the sidebar. A new **Changelog**
section shows these release notes inside the app, bundled with the build so they work offline.

**Dialogs cast a shadow.** Settings, search, the theme picker and the other dialogs now float over
the panes with a drop shadow that adapts to the theme: it steps down further on a light theme than
on a near-black one, and stays off on the plain-ASCII VT52 theme. **Settings → Display → Panes →
Modal drop shadow** (`display.shadow`) turns it off.

**Windows builds.** Each release now includes `tide-windows-x86_64.zip` and
`tide-windows-aarch64.zip` with `tide.exe`, still marked experimental. In-app updates are not
available on Windows yet, so download new releases by hand. See [Installation](#installation).

**Fixed: read articles in local feeds.** The `u` toggle and `display.default_unread_only` could
never show read articles for local feeds, so a fully read feed looked empty (#11). They do now, and
`u` works while the feed list has focus.

**Feeds refresh on their own.** Every 30 minutes by default — **Settings → Feeds
→ Refresh every (minutes)**, or `feed.refresh_interval_minutes`; `0` turns it off
and goes back to `f` / `F` only. Fetches run through a queue capped at four at a
time, so a large library no longer opens a socket per feed the moment Tide
starts, and each feed's own last-fetched time decides when it is due — restarting
does not re-fetch what was just refreshed.

**Articles can expire.** **Settings → Feeds → Delete read after (days)**
(`feed.retention_days`) drops read articles once they pass that age, and the
Feeds section shows how much the database currently holds. It is **off by
default** — an upgrade will not quietly delete a library you already have — and
even when on it never touches starred articles, articles with a saved AI
summary, or anything still unread.

**Vim-style selection in the content pane.** `v` selects character-wise and `V`
line-wise, both anchored where the cursor is; `h`/`l` move by character, `j`/`k`
by line, the other visual key switches mode, and the same key again — or `esc` —
cancels. `c` / `y` copies the selection, or the whole article when nothing is
selected. `L` copies the article's link from either the list or the content pane.

**Panes have borders.** Each pane is drawn in its own frame, square or rounded,
and the frame follows focus. Turn it off in **Settings → Display**
(`display.show_pane_borders`) to go back to plain divider lines and hand every
pane two more rows of content; `display.pane_corners` picks `square` or `round`.

**The selected article is arrow-marked.** The article list marks its cursor with
`→` in place of the read/unread dot, the way the feeds pane already did, so the
selection stays readable in an unfocused pane.

**Settings keeps your place.** Saving settings used to drop the sidebar back on
`Saved` and the article list back at the top. It now returns to the feed, article
and scroll position you left, and no longer resets a live `u` unread-only toggle
unless you changed that setting yourself.

Earlier: pane header bars are toggleable in **Settings → Display**
(`display.show_pane_headers`); when hidden, the focused pane's title and
shortcuts move to the status bar. After a successful in-app update Tide keeps the
completion modal open and can restart cleanly into the installed binary — press
Enter to restart, Esc to restart later.

## Features

- Three-pane layout: feeds, articles, content, with optional per-pane borders (Settings → Display)
- Dialogs float over the panes with a drop shadow that adapts to the theme, light or dark (Settings → Display → Panes; `display.shadow`)
- Cursor markers in both list panes: the selected feed and the selected article are arrow-marked, so the cursor stays readable in an unfocused pane
- Status bar reminders: feed manager, settings, search, and help keys (`m` · `S` · `/` · `?`)
- Comfortable or compact list spacing (Settings → Display; configurable in `config.toml`)
- Live theme switching with full preview
- Theme-aware dialogs and overlays
- Feed manager: add, edit, delete, import/export OPML. Import reads feeds grouped in folders (Liferea, Thunderbird, FreshRSS and similar exports) and recreates the folders; feeds you already have are skipped, and the result or the reason for a failure is shown in the status line
- Google Reader-compatible source support, including FreshRSS
- Background refresh on a configurable interval, with fetches queued rather than fired all at once
- Pause a feed or a whole folder (`p` in the feed manager): bulk and background refreshes skip it, `f` on the feed still fetches it
- Optional retention: expire read articles after N days, never touching starred, summarized or unread ones
- Full-text search across stored local articles, including titles, content, and AI summaries
- Vim-style visual selection in the content pane (`v` character-wise, `V` line-wise) with copy to clipboard (`c` / `y`), plus `L` to copy an article's link
- Unread-only filtering and in-article find
- Mute keywords: new articles whose title matches arrive already read (Settings → Feeds → Filtering)
- **Settings → Changelog**: release notes inside the app, bundled with the build so they work offline
- **All Unread** and per-folder views that merge articles across your local feeds
- Headless `tide --refresh`, `--unread-count` and `--bar` (unread count for the Omarchy bar or Waybar)
- Mark read/unread, open in browser
- Optional actionable links in content pane (Settings → Display)
- **Optional article images in the content pane** (Kitty graphics; Settings → Display; off by default) — text wraps beside the image, `i` toggles per article, clean text-only fallback everywhere else
- AI summaries with copy and save-to-Markdown actions
- AI group summaries of All Unread, a folder or a feed, with links to the source articles and optional interests
- [Plugins](#plugins): external programs that add views and tools, installed after a permission review
- Optional title wrapping in the article list and article pane (Settings → Display; off by default)
- 51 built-in themes (Catppuccin, Tokyo Night, GitHub, Kanagawa, Nightfox, Ayu and more) in a grouped,
  searchable picker (`T`, then `/` to filter), including customizable VT52 and VT100 palettes, plus
  `match-omarchy` (shown only on an [Omarchy](https://omarchy.org) desktop) which
  follows your current desktop theme (contrast-corrected, updates live)
- Terminal background sync (OSC 11)

## Themes

- `catppuccin-mocha`, `catppuccin-macchiato`, `catppuccin-frappe`, `catppuccin-latte`
- `one-dark`, `one-dark-darker`
- `tokyo-night`, `tokyo-night-storm`, `tokyo-night-moon`, `tokyo-night-day`
- `dracula`, `dracula-alucard`
- `github-dark`, `github-dark-dimmed`, `github-light`
- `gruvbox-dark`, `gruvbox-light`
- `nord`
- `rose-pine`, `rose-pine-moon`, `rose-pine-dawn`
- `kanagawa-wave`, `kanagawa-dragon`, `kanagawa-lotus`
- `solarized-dark`, `solarized-light`
- `everforest-dark`, `everforest-light`
- `nightfox`, `dayfox`, `dawnfox`, `duskfox`, `nordfox`, `terafox`, `carbonfox`
- `ayu-dark`, `ayu-mirage`, `ayu-light`
- `palenight`
- `night-owl`, `night-owl-light`
- `synthwave-84`
- `oxocarbon-dark`, `oxocarbon-light`
- `cyberdream`, `cyberdream-light`
- `magenta-geode`
- `coral-sunset`
- `lavender-fields-forever`
- `vt100`
- `vt52`
- `match-omarchy` — follows the current [Omarchy](https://omarchy.org) desktop
  theme, remapped and contrast-corrected to the same readability bar as the
  built-ins. Works for light and dark Omarchy themes and repaints within a
  couple of seconds when you switch your desktop theme. It is only offered in
  the theme picker on an Omarchy desktop; a config that names it elsewhere
  quietly uses the first built-in theme.
  On an Omarchy desktop it is also what Tide uses until you save a theme of
  your own.

## Installation

### Arch Linux

Tide is on the AUR as [`tide-bin`](https://aur.archlinux.org/packages/tide-bin),
which packages the official release binary:

```bash
yay -S tide-bin
# or
paru -S tide-bin
```

Updates then arrive with `pacman -Syu` along with everything else.

### Everywhere else

```bash
curl -fsSL https://raw.githubusercontent.com/allisonhere/tide/main/install.sh | sh
```

Installs to `~/.local/bin` — no `sudo`, and in-app updates land there too, so you
never need a password again. Make sure `~/.local/bin` is on your `PATH`. To
install system-wide instead:

```bash
INSTALL_DIR=/usr/local/bin curl -fsSL https://raw.githubusercontent.com/allisonhere/tide/main/install.sh | sh
```

(with a system-wide install, in-app updates fall back to a manual `sudo` command.)

**Upgrading from an older install** that put `tide` in `/usr/local/bin`: re-run
the installer above (or take an in-app update). It installs to `~/.local/bin` and
prints a one-time `sudo rm -f /usr/local/bin/tide` to clear the old copy — after
that, no more prompts.

**Windows (experimental):** download `tide-windows-x86_64.zip` (or
`tide-windows-aarch64.zip` on ARM) from the
[latest release](https://github.com/allisonhere/tide/releases/latest), unzip
it, and run `tide.exe` from Windows Terminal or PowerShell. In-app updates are
not available on Windows, so download new releases by hand. To open links,
set a browser in Settings (for example the full path to `msedge.exe`). The
config lives in `%USERPROFILE%\.config\rss\config.toml` and the article database in
`%USERPROFILE%\.local\share\rss\rss.db`.

Or build from source:

```bash
git clone https://github.com/allisonhere/tide
cd tide
go build -o tide .
```

## Usage

```bash
tide
```

Settings are stored in `~/.config/rss/config.toml` and the article database in
`~/.local/share/rss/rss.db` (both follow `XDG_CONFIG_HOME` / `XDG_DATA_HOME`).

If you have **no feeds yet**, use **`a`** (add) or **`m`** (feed manager) to subscribe. **`Enter`** does not open the add dialog on an empty feed list.

The **bottom status line** always shows **`m` feed manager**, **`S` settings**, **`/` search**, and **`?` help** on the left (alongside feed status). That matches the shortcuts documented in **`?` help**.

## Command Line

Tide also runs without opening the reader:

| Flag | Does |
| --- | --- |
| `tide --refresh` | Refresh every local feed that is not [paused](#pausing-feeds), print `refreshed N feeds, M new, K failed`, exit |
| `tide --unread-count` | Print the number of unread articles |
| `tide --bar` | Print unread status as status-bar JSON (below) |
| `tide --safe-mode` | Open the reader without starting installed plugins |
| `tide --version` | Print the version |
| `tide --help` | List the flags |

`--refresh`, `--unread-count` and `--bar` cover local feeds only — not a Google Reader / FreshRSS source — and are
safe to run while the reader is open: SQLite waits for the reader's writes
rather than failing.

### Unread count in your bar

`tide --bar` prints one line of Waybar-style JSON, which the Omarchy bar reads too:

```json
{"text":" 12","tooltip":"Tide: 12 unread\nSome Feed  9\nAnother  3","class":"unread"}
```

When nothing is unread it prints an empty line instead, so the module hides
itself (the Omarchy bar would otherwise show the raw JSON). The icon is the Nerd Font RSS glyph.

**Omarchy bar** — turn on **Settings → Feeds → Show in Omarchy bar**
and save. Tide adds its module to the right of the bar (backing up
`~/.config/omarchy/shell.json` first) and removes it again when you turn the
setting off; clicking it opens Tide. The setting only appears on Omarchy. To do
it by hand instead, add a command module to a section of `bar.layout` in
`~/.config/omarchy/shell.json` (it reloads on save):

```json
{ "id": "tide", "type": "command", "exec": "tide --bar", "interval": 5, "tooltip": "Tide", "onClick": "omarchy-launch-or-focus-tui tide" }
```

**Waybar** — add `"custom/tide"` to a `modules-*` list and define it:

```jsonc
"custom/tide": {
  "exec": "tide --bar",
  "return-type": "json",
  "interval": 5,
  "on-click": "alacritty -e tide"
}
```

### Refreshing on a schedule

Keep feeds fresh while the reader is closed, e.g. from cron:

```cron
*/30 * * * * tide --refresh >/dev/null
```

or a systemd user timer running `tide --refresh`. Feed errors go to stderr.

## Feed Manager And Sources

Open the feed manager with `m`. Tide keeps one shared manager flow for local feeds and Google Reader-compatible sources.

- Press **`a`** to open the add dialog from the main screen
- Opening the manager with **`m`** starts on the left list/details pane
- From a text field, **`←`** moves back to the left pane once the cursor is already at the start of the field
- The **`Source`** toggle in the add form switches between **`Local`** and **`GReader`**

**Local** source:

- **Feed names** come from the feed metadata. Add/edit only asks for **`URL`**, folder, and optional new-folder color.

**GReader** source (FreshRSS, etc.):

- **Feed names** come from the server: the add form explains that the **name is taken from the feed** when you subscribe (no separate rename field). Article and feed titles are shown with **HTML entities decoded** (for example apostrophes), including in the sidebar.
- Fields: optional feed **`URL`**, **`API URL`**, **`Login`**, **`Password`**
- If **`URL`** is blank, Tide saves the connection and loads your existing remote subscriptions
- If **`URL`** is set, Tide **quick-adds** that subscription on the remote server
- Press **`e`** on a remote feed to edit **GReader connection** settings (credentials and read-only name/URL summary). Saving applies API credentials and keeps labels aligned with the remote feed
- Folder placement for remote feeds is **not** changed from that screen; existing folder prefs stay in Tide’s database
- Selecting a remote feed in the manager shows connection info on the right, with the password masked

FreshRSS works through its Google Reader-compatible endpoint. Use the full API URL, for example:

```text
https://example.com/FreshRSS/p/api/greader.php
```

Saved Google Reader credentials are stored in `~/.config/rss/config.toml` under `[source]`. Treat this file like a secret (it can contain passwords and API keys). Local folder assignments and remote-feed prefs are stored in Tide’s SQLite database.

### Pausing feeds

Select a local feed or a folder in the feed manager and press **`p`** to pause it; press **`p`** again to resume.

- Paused feeds are skipped by the background refresh, `F`, `f` on a folder or **All Unread**, and `tide --refresh`
- `f` on the paused feed itself still fetches it once, without resuming it
- Articles you already have stay readable
- Pausing a folder covers every feed in it, including feeds added later. Each feed keeps its own setting, so resuming the folder does not resume a feed you paused separately
- The feed list marks paused feeds and folders `paused`; a feed paused only by its folder shows that in the feed manager's details
- Google Reader feeds cannot be paused. Plugin feeds stop when you disable their plugin

## Settings

Open settings with `S`.

The settings overlay uses a category list on the left and a focused detail pane on the right. Current categories are `DISPLAY`, `FEEDS`, `PLUGINS`, `UPDATES`, `CHANGELOG`, `AI`, and `ABOUT`. Only the selected category is capitalised, and the `▌` marker shows whether the list or the detail pane has focus.

| Key | Action |
|-----|--------|
| `↑` / `↓` | Move between categories, or between fields in the detail pane |
| `→` / `Enter` / `Tab` | Move from the category list into the detail pane |
| `←` / `Esc` | Back to the category list |
| `Space` / `Enter` | Flip a toggle |
| `Ctrl+S` | Save and close from anywhere |
| `Esc` (on the category list) | Save and close |
| `q` (on the category list) | Close and discard changes |

Display options, grouped as **Appearance**, **Panes**, **Reading** and **Behavior**:
- Toggle Unicode icons for pane headers and item state markers
- Toggle pane header bars; when hidden, the focused pane's title and shortcuts move to the status line
- Toggle pane borders, and pick square or rounded corners for the frames
- Toggle the **modal drop shadow** behind dialogs (`display.shadow`, on by default; never drawn on VT52)
- Toggle a **transparent background** (`display.transparent`, off by default): every theme paints a solid background even when your terminal has background opacity set; turn this on to let that opacity show through the theme background, while selected rows and dialogs stay solid
- Switch between relative and absolute dates
- Wrap long titles in the article list and in the article pane, independently (`display.wrap_list_titles`, `display.wrap_article_title`; both off by default)
- Toggle mark-read-on-open
- Toggle mark-read-on-focus
- Toggle the content focus line
- Start feeds in unread-only mode
- Remember which folders are collapsed when Tide restarts (`display.remember_folders`, on by default); off starts with every folder expanded
- Select any built-in theme, with custom background, foreground, and accent colors for VT52/VT100
- Set the article reading width (`0` means no limit)
- Toggle actionable article links (shows a `LINKS` block in content pane)
- Filter links out of article body text
- Toggle article images (renders the lead image at the top of the content pane on Kitty-capable terminals; default off)
- **Layout density:** comfortable (extra vertical spacing in lists) or **compact** (default; more rows on small terminals)
- Set a custom browser command
- Toggle the quit confirmation

Feed options, grouped as **Omarchy bar**, **Refresh**, **Library** and **Filtering**:
- **Show in Omarchy bar** (only on Omarchy): adds or removes Tide's unread count in the
  bar when you save, backing up `~/.config/omarchy/shell.json` first
- **Refresh every (minutes):** how often feeds re-fetch in the background. `0`
  disables it, leaving the startup fetch and `f` / `F`. Fetching is queued at
  four feeds at a time, and each feed's stored last-fetched time decides when it
  is due, so feeds spread themselves across the interval instead of moving in
  lockstep. To stop only some feeds, [pause them](#pausing-feeds)
- **Delete read after (days):** retention. `0` keeps everything (the default).
  Starred articles, articles with a saved AI summary, and unread articles are
  never deleted at any age, and neither are articles a feed served without a
  publication date
- **Mute titles containing:** comma-separated keywords (`feed.mute_keywords`).
  A newly fetched article whose title contains one, ignoring case, is stored
  already read, so it never counts as unread. Articles already in the library
  are left alone
- Shows the current article count and database size, so the cost of keeping
  everything is visible next to the setting that changes it
- Set the maximum feed body size accepted during parsing

Plugins:
- Add, configure, update and remove [plugins](#plugins); `P` opens this section directly

Changelog:
- Read these release notes inside the app: `↑`/`↓` or `j`/`k` scroll, `Space` pages down,
  `Home`/`End` jump to the top or bottom, `Esc` goes back. The notes are bundled with the
  build, so they work offline and always match the installed version

Update options:
- Toggle startup update checks
- Check for the latest Tide release manually
- Install the latest release: in place when the binary's directory is writable,
  otherwise migrated to `~/.local/bin/tide`
- Shows download/install progress, then asks whether to restart Tide; Enter
  restarts cleanly, while Esc leaves the updated app ready to restart later
- After a migrating install, shows a one-time `sudo rm -f ...` for any older copy
  still earlier on `PATH`
- If neither location is writable, shows the exact `sudo install ...` command

AI summary options:
- Provider: `none`, `OpenAI`, `Claude`, `Gemini`, or `Ollama`
- API key for OpenAI, Claude, or Gemini
- Ollama URL and model for local summaries
- Test the configured provider connection
- Save path for exported Markdown summaries
- Optionally mark an article read after summarizing it
- **Interests:** up to eight topics that guide group summaries, optional learning
  from your reading, and a control to forget what Tide learned (see
  [Interests](#interests))

About:
- An animated night sky with the project tagline and version
- **Buy me a coffee** opens [GitHub Sponsors](https://github.com/sponsors/allisonhere);
  **Repository** and **Issues** open those pages
- Press `Enter` on the heart for a surprise
- Plain-text themes (VT52) show a simpler version with the same links

Settings are saved to `~/.config/rss/config.toml`.

## Article Images

Tide can render an article's lead image at the top of the Content pane. It is **off by
default** and text stays first-class:

- Enable it under `Settings → Display → Article images`, or set `article_images = true`
  in the `[display]` block of `config.toml`.
- It uses the **Kitty graphics protocol**. Supported terminals: Kitty, Ghostty, WezTerm,
  and Konsole 22.04+. On any other terminal the setting is inert — articles render exactly
  as before, with no error and no placeholder.
- The image is chosen from the feed metadata (Media RSS `media:content` / `media:thumbnail`,
  an image `enclosure`, the item `<image>`), falling back to the first meaningful `<img>` in
  the article HTML. Tracking pixels, spacers, avatars, icons and logos are skipped.
- It is fetched lazily the first time you open the article, cached on disk under
  `~/.cache/rss/images/`, and capped at roughly 8–12 rows.
- On a wide enough reading column the image floats at the top-left and the first lines of
  the article wrap to its right, magazine style. On a narrow column it falls back to a
  full-width image with the text below it.
- The image is part of the top of the article: scroll past it and it hides (the text
  reflows to full width); scroll back to the top and it returns. It is also cleared
  automatically on resize, overlays (Settings/help/search/feed manager), theme changes,
  article changes and quit.
- Press `i` (focus in the Content pane) to hide/show the image for the current article
  without changing the global setting.

Terminal detection runs once at startup. If you enable the setting while running in a
terminal that does not advertise Kitty support in its environment, restart Tide to
activate it.

**Troubleshooting.** Run `go run ./cmd/imgcheck [feed-url]` to exercise each stage
(terminal detection, image extraction, download, decode, resize, and a real draw) in
isolation. Set `TIDE_IMAGE_DEBUG=/path/to/log` before launching Tide to log the image
lifecycle (detection result, fetch outcome, and every placement).

## AI Summaries

Tide can summarize single articles and [groups of articles](#group-summaries). Both need a provider set in **Settings → AI**.

For a single article, put focus in the `Articles` or `Content` pane.

- Press `s` to open an AI summary for the selected article
- Press `c` in the summary dialog to copy the summary
- Press `M` in the summary dialog to save it as `.md`
- If AI is not configured, Tide shows a prompt to open Settings with `S`

### Group summaries

With AI configured, Tide can also summarize many articles at once, as a few themes with links to the source articles.

| Selected row | Summary covers | Default coverage |
|---|---|---|
| All Unread | Every local article | Past seven days |
| Folder | All feeds in that folder | All articles |
| Feed | That feed only | All articles |

- Press `s` in the `Feeds` pane to open the selected row's summary. It is generated if there is none or it is out of date
- The pinned `Group summary` row at the top of the article list opens it too; press `s` there to refresh
- Press `Shift+C` on that row to cycle coverage: all articles, past seven days, unread only. Press `Esc` to go back to the coverage you started on. The coverage name describes which articles are included, so "All articles" on the All Unread row includes read ones
- Above 60 articles, Tide shows the estimated number of AI calls and waits for a second `s`
- While it runs, the content pane shows the stage, calls completed, elapsed time and, after a few calls, time left. Elsewhere the status bar shows the percentage
- Press `Esc` on that row to cancel. Any earlier saved summary is kept
- Each coverage of each feed or folder is cached separately
- `Saved` has no group summary, and Google Reader feeds are not included because their articles are not stored locally

#### Interests

**Settings → AI → Interests** takes up to eight topics, one per field
(`ai.focus_topics`). Group summaries give matching stories more emphasis. Save
Settings to apply a change.

**Also learn from my reading** (`ai.learning_enabled`, off by default) lets
Tide add topics of its own:

- While it is on, Tide records the articles you star or open in the browser
- When you generate a group summary, Tide may first ask your AI provider to
  infer topics from the last 90 days of that activity. It sends article titles,
  categories, and whether each was starred or opened, for at most 100 articles
- It needs at least five such articles, and runs again only when there is new
  activity, at most once every three days
- **Forget what Tide learned** clears the learned topics and recorded activity

### Article summaries

Supported providers and current built-in models:
- OpenAI
  Uses `gpt-4o-mini`
- Claude
  Uses `claude-haiku-4-5-20251001`
- Gemini
  Uses `gemini-1.5-flash`
- Ollama
  Uses your configured local model, default `llama3.2`

Provider requirements:
- OpenAI: set an OpenAI API key
- Claude: set an Anthropic API key
- Gemini: set a Google AI Studio API key
- Ollama: run a local Ollama server and choose a model

Summary behavior:
- Tide sends the article title and up to the first 4000 characters of article content
- The app asks the provider for a concise 3-5 sentence summary
- Requests use a 30 second timeout
- Generated summaries are cached per article and can be reopened without regenerating them
- Saved summaries are written as Markdown files to your configured save path

Default Ollama settings:
- URL: `http://localhost:11434`
- Model: `llama3.2`

Example `config.toml`:

```toml
theme = "catppuccin-mocha" # when unset: match-omarchy on Omarchy, else catppuccin-mocha

[display]
icons = false
show_pane_headers = true
show_pane_borders = true
pane_corners = "square"   # or "round"
shadow = true             # drop shadow behind dialogs
transparent = false       # true lets the terminal's background opacity show through
wrap_list_titles = false
wrap_article_title = false
date_format = "relative"
mark_read_on_open = true
mark_read_on_focus = false
focus_line = true
default_unread_only = false
remember_folders = true   # keep folders collapsed across restarts
actionable_links = false
filter_links = false
article_images = false
reading_width = 0
feed_pane_width_percent = 28
article_pane_height_percent = 40
confirm_quit = true
browser = ""
density = "compact"

[feed]
max_body_mib = 10
refresh_interval_minutes = 30   # 0 disables the background refresh
retention_days = 0              # 0 keeps every article forever
mute_keywords = []              # e.g. ["sponsored", "giveaway"]

[ai]
provider = "ollama" # openai | claude | gemini | ollama | ""
openai_key = ""
claude_key = ""
gemini_key = ""
ollama_url = "http://localhost:11434"
ollama_model = "llama3.2"
save_path = "~/"
mark_read_on_summarize = false
focus_topics = []         # e.g. ["Linux", "privacy"]
learning_enabled = false  # also learn interests from starred and opened articles

[plugins]
registry_url = ""         # optional plugin catalog from a publisher

[source]
greader_url = ""
greader_login = ""
greader_password = ""
```

Feed fetch limits:
- `feed.max_body_mib` controls the maximum feed response size accepted for parsing
- Default is `10`
- If a feed exceeds this limit, Tide returns a clear “feed is too large to parse” error instead of a misleading XML syntax error

## Plugins

Plugins are separate programs that add views and tools to Tide. Press `P`, or
open **Settings → Plugins**. Press `a` to add one from a folder or ZIP file,
a GitHub release, or a plugin catalog. Tide shows the access it asks for and
installs it only after you press `y`.

Plugins run with your user account. Tide's permissions limit what it does on a
plugin's behalf; they are not an operating system sandbox, so install only
plugins you trust. If a plugin breaks startup, run `tide --safe-mode`.

This repository includes **Daily Briefing**, **GitHub Watcher**, **Story
Threads** and **Markdown Export**. Run Tide from a source checkout:

```sh
go run .
```

Startup rebuilds the included plugins and upgrades the ones you previously
installed to match the working tree. Choose one the first time with
**`P` → `a` → Included with Tide**. Plugins you never installed and external
packages keep the normal review.

- [Plugin Manager guide](docs/plugins/manager.md) and [troubleshooting](docs/plugins/troubleshooting.md)
- [Included plugins](examples/README.md)
- Writing your own: [tutorial](docs/plugins/tutorial.md), [manifest](docs/plugins/manifest.md), [protocol](docs/plugins/protocol.md)

## Self Updates

Tide can check GitHub releases for a newer version and install the matching binary for your platform.

- Startup checks are enabled by default and run at most once every 24 hours
- Manual checks and installs live in the `UPDATES` section of Settings (`S`)
- Tide never downloads or installs an update until you explicitly choose `Update now`
- Tide verifies the release SHA-256 checksum and rejects oversized archives before installation
- Pacman-managed installs use their AUR helper instead of creating a competing user-local copy
- While the download and install run, the update overlay shows a progress bar
- After a successful install, Tide keeps the update modal open and asks whether to restart now;
  Enter restarts after terminal cleanup, while Esc lets you restart later
- Updates replace the binary in place. If its directory is not writable, Tide
  migrates the install to `~/.local/bin/tide` instead — no `sudo`. When an older
  copy is still earlier on your `PATH`, Settings shows a one-time
  `sudo rm -f ...` to remove it
- Only if neither location is writable does Tide fall back to a manual
  `sudo install ...` command instead of failing silently

## Making A Release

Maintainers can prepare and publish a release with the deployment TUI:

```bash
./release.sh
```

The TUI:

- Detects the latest semantic-version tag and offers patch, minor, or major bumps
- Shows every worktree change before staging it
- Requires a second release confirmation before making remote changes
- Checks that Git author name and email are configured before doing any release work
- Runs the complete Go test suite and checks the patch for whitespace errors
- Fetches `origin/main`, refuses to release from another branch, and stops if local `main` is behind
- Stages all worktree changes, creates the chosen release commit when needed, and pushes `main`
- Creates and pushes an annotated version tag

Pushing the tag starts the GitHub Actions release workflow. CI tests again, builds Linux and macOS archives for x86-64 and ARM64, publishes SHA-256 checksums, generates release notes, and creates the GitHub release. The installer verifies those checksums when they are available. If the final tag push fails after the local tag was created, the TUI prints the exact command needed to resume safely.

## Keyboard Shortcuts

### Navigation
| Key | Action |
|-----|--------|
| `Tab` / `]`, `Shift-Tab` / `[` | Cycle panes forward or backward |
| `h/←` `l/→` | Move between panes |
| `j/↓` `k/↑` | Navigate within pane |
| `Shift+←` / `Shift+→` | Resize feed pane |
| `Shift+↑` / `Shift+↓` | Resize articles/content split |
| `Enter` | Open article |
| `Esc` | Back |

### Articles
| Key | Action |
|-----|--------|
| `r` | Toggle read/unread |
| `R` | Mark the selected feed or folder read; on All Unread, press twice to mark every local article read |
| `*` / `b` | Star article (save for later) |
| `u` | Toggle unread-only view; turning it off shows read articles too, from the feed list or the article list |
| `o` | Open selected content link (when enabled) or article URL |
| `Ctrl+N` / `Alt+N` | Next actionable link in content pane |
| `Ctrl+P` / `Alt+P` | Previous actionable link in content pane |
| `Ctrl+F` | Find text in the current article; `Enter`/`↓` selects the next match and `↑` the previous match |
| `i` | Show/hide the lead image for the current article (only when **Article images** is on and the focus is in the Content pane) |
| `/` | Search titles, content, and summaries across all stored local articles |
| `v` | Character-wise selection in the content pane |
| `V` | Line-wise selection in the content pane |
| `c` / `y` | Copy the selection, or the whole article when nothing is selected |
| `L` | Copy the article's link |

Search results are ranked by relevance and include their source feed and a matching excerpt. Press `Enter` to jump to a result. Google Reader-compatible articles are loaded from the remote service rather than stored locally, so they are not included in library search.

### Selecting And Copying

The content pane has vim-style visual selection. `v` starts a character-wise
selection and `V` a line-wise one, both anchored where the cursor is:

| Key | Action |
|-----|--------|
| `h` / `l` | Move the cursor by character |
| `j` / `k` | Move the cursor by line |
| `v` / `V` | Switch between character-wise and line-wise, keeping the anchor |
| `v` / `V` again, or `Esc` | Cancel the selection |
| `c` / `y` | Copy the selection |

The cursor only exists while a selection is open — at any other time `h`/`l` go
on switching panes. During a selection `j`/`k` move a line at a time rather than
hopping between readable lines, and the column is sticky in vim's sense: drop
onto a short line and back off it and the cursor returns to where `h`/`l` put it.

With nothing selected, `c` / `y` copies the whole article, so the common case
does not need visual mode. Line-wise copies arrive flush — the pane's left indent
is layout rather than article text, so it is stripped, while indentation the
article meant keeps its shape. Character-wise copies exactly the characters
covered.

`L` copies the current article's link, and works in the article list as well as
the content pane.

### Saved

Starring is separate from read state, so an article stays starred after you have
read it. Press `*` or `b` on any article to toggle it; starred articles show a `★`
in a dedicated column between the read marker and the title.

**★ Saved** is a virtual feed pinned to the top of the sidebar. It collects every
starred article across all feeds, newest first, with a badge showing the total.

In search, the `is:starred` filter limits results to starred articles:

| Query | Result |
|-------|--------|
| `is:starred` | Browse everything starred |
| `rust is:starred` | Starred articles matching "rust" |

`is:saved` and `is:star` are accepted as aliases. The filter can appear anywhere
in the query and combines with the unread-only toggle.

Note that "star" is the action and **Saved** is the place it puts things — "save"
on its own is reserved elsewhere in Tide for writing an edit (saving a feed, a
folder, or settings).

Starring requires a locally stored article. Google Reader feeds are fetched live
and never persisted, so starring a remote article is refused rather than silently
lost. Starred articles are never pruned, but deleting a feed removes its articles,
starred ones included.

### All Unread and folders

**All Unread** sits under Saved: every unread article across your local feeds,
newest first, with the total as its badge. Selecting a **folder** row lists its
feeds' articles merged the same way, following the `u` unread-only toggle. In
both, each row names its feed beside the date.

- `f` refreshes the folder's feeds, or every local feed from All Unread
- `R` marks a folder read; on All Unread it marks everything read, and asks for
  a second `R` first because that is hard to undo
- `Enter` / `Space` still collapse a folder, and keep its list showing; Tide
  remembers collapsed folders when it restarts

Both cover local feeds only; Google Reader / FreshRSS feeds are fetched live per
feed and appear only under their own rows.

When `Display → Focus line` is enabled, the content pane highlights the current readable line. `j/↓` and `k/↑` move the focus line and scroll only when needed.

When `Display → Actionable article links` is enabled, the content pane renders a `LINKS` block at the bottom. The currently selected link is highlighted and opened with `o`.

### AI Summary
| Key | Action |
|-----|--------|
| `s` | AI summary for selected article when focus is in Articles or Content |
| `s` | In Feeds, or on the Group summary row: summarize the selected group |
| `Shift+C` | On the Group summary row or in the feed manager: change coverage |
| `Esc` | On the Group summary row: undo a coverage change, or cancel a running summary |
| `c` | Copy summary in summary dialog |
| `M` | Save summary as `.md` in summary dialog |

### Feeds
| Key | Action |
|-----|--------|
| `f` | Refresh the selected feed, or a folder's feeds, or every local feed from All Unread |
| `F` / `I` | Refresh every feed that is not paused, due or not |
| `m` | Feed manager |
| `a` | Add a feed or GReader source from anywhere |

Feeds also refresh on their own; see **Settings → Feeds → Refresh every
(minutes)**. Manual and background fetches share one queue, capped at four at a
time, so pressing `F` during a background refresh cannot stack duplicate fetches
for the same feed.

Paused feeds are skipped by all of these except `f` on the feed itself; see
[Pausing feeds](#pausing-feeds).

### Feed Manager
| Key | Action |
|-----|--------|
| `a` | Add feed or GReader source |
| `n` | Add folder |
| `Enter` | Browse selected remote feed, edit selected local feed, or enter the form from the left pane |
| `e` | Edit selected local feed or GReader settings |
| `v` | Move the selected feed to a folder |
| `d` | Delete selected local feed |
| `i` | Import OPML |
| `x` | Export OPML |
| `p` | Pause or resume refreshing the selected local feed or folder |

### App
| Key | Action |
|-----|--------|
| `T` | Theme picker |
| `P` | Plugin manager |
| `S` | Settings |
| `/` | Search stored local articles across all feeds |
| `?` | Help |
| `q` | Quit |

The same **`m`**, **`S`**, **`/`**, and **`?`** shortcuts are repeated on the **status bar** (bottom line) whenever the main reader is visible.


![TIDE logo](images/TIDE-small.png)
