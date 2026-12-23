package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/allisonhere/tide/internal/ai"
	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/feed"
	"github.com/allisonhere/tide/internal/greader"
	"github.com/allisonhere/tide/internal/plugins"
	"github.com/allisonhere/tide/internal/refresh"
	"github.com/allisonhere/tide/internal/update"
	"github.com/allisonhere/tideui"
)

// ── Enums ────────────────────────────────────────────────────────────────────

type pane int

const (
	paneFeeds pane = iota
	paneArticles
	paneContent
)

type sidebarRowKind int

const (
	// rowKindFeed is the zero value so an ArticlesLoadedMsg that names only a
	// FeedID is a single-feed load.
	rowKindFeed sidebarRowKind = iota
	// rowKindFolder rows list their local feeds' articles merged.
	rowKindFolder
	// rowKindSaved is the "Saved" virtual feed pinned above the real tree. It
	// has no db.Feed behind it, so every path that reaches for selectedFeed()
	// must treat it as "no feed selected" and consult savedSelected() instead.
	rowKindSaved
	// rowKindAllUnread is the "All Unread" virtual feed under Saved: unread
	// articles across every local feed.
	rowKindAllUnread
)

type sidebarRow struct {
	kind     sidebarRowKind
	folderID int64
	feedID   int64
}

type overlayMode int

const (
	overlayNone overlayMode = iota
	overlayQuitConfirm
	overlaySearch
	overlayThemePicker
	overlayFeedManager
	overlayHelp
	overlayFetchError // fetch-error details for a single feed
	overlaySettings
	overlayUpdateConfirm
	overlayContentSearch
	overlaySummary
	overlayPlugins
)

type updateState int

const (
	updateStateIdle updateState = iota
	updateStateChecking
	updateStateAvailable
	updateStateDownloading
	updateStateInstalling
	updateStateInstalled
	updateStateNeedsElevation
	updateStateError
)

// ── Model ────────────────────────────────────────────────────────────────────

type Model struct {
	db  *db.DB
	cfg config.Config

	// Runtime services are kept on the model so commands can snapshot what they need before running async. -allie
	currentVersion string
	updater        *update.Updater

	// Layout and focus are the root of every render decision; pane state should stay independent of overlays. -allie
	width, height int
	focused       pane

	// Feed pane state owns the sidebar projection, while feeds/folders remain the source data from DB + remote source. -allie
	// Feed pane
	feeds            []db.Feed
	folders          []db.Folder
	sidebarRows      []sidebarRow
	sidebarCursor    int
	sidebarOffset    int // first sidebar row on screen; see sidebarScrollOffset
	collapsedFolders map[int64]bool
	// savedCount backs the Saved row's badge. It is refreshed with the feed
	// list and adjusted in place on each star toggle so the badge does not
	// need a round trip to move.
	savedCount int64

	// Article pane keeps the unfiltered cache and current filtered projection so search/unread toggles do not re-query. -allie
	// Article pane
	articles         []db.Article
	filteredArticles []db.Article
	group            groupReader
	articleCursor    int
	listOffset       int
	searchQuery      string
	showUnreadOnly   bool
	// markAllUnreadArmed is set by a first R on All Unread; the next key either
	// confirms (R again) or disarms it.
	markAllUnreadArmed bool

	// Content pane
	viewport         viewport.Model
	contentLinks     []string
	contentLinkIdx   int
	contentArticleID int64
	contentFocusLine int
	contentLineCount int
	contentFocusable []bool
	// contentLines is the rendered article with its styling stripped, kept so a
	// selection can be turned back into plain text; see content_select.go.
	contentLines []string
	// Selection state; see content_select.go. The column cursor only exists
	// while a selection is open.
	contentSelectionMode       selectionMode
	contentSelectionAnchorLine int
	contentSelectionAnchorCol  int
	contentFocusCol            int
	contentDesiredCol          int
	contentSearchInput         textinput.Model
	contentSearchQuery         string
	contentSearchMatches       []int
	contentSearchIdx           int

	// Article images (see images.go). imgRenderer is always non-nil; it is a
	// no-op until EnableImages installs a real backend at startup.
	imgRenderer imageRenderer
	imgCap      imageCapability
	imgFetcher  *imageFetcher
	imgHidden   map[int64]bool // per-article "hide image" toggle bound to `i`
	imgGen      uint64         // bumped on any change that starts a new fetch
	imgDirty    bool           // article changed / `i` toggled: needs a fetch pass
	imgCancel   func()         // cancels the in-flight fetch
	image       imageState

	// Help overlay
	helpVP viewport.Model

	// Overlays / inputs
	overlay     overlayMode
	searchInput textinput.Model

	// Library search (overlaySearch). Results come from the FTS index and span
	// every local feed, so they are kept separate from the article pane's
	// filtered projection.
	searchResults      []db.SearchResult
	searchResultCursor int
	searchOffset       int
	searchErr          string
	// searchSeq tags each dispatched query so results from a stale keystroke
	// can be discarded when they land out of order.
	searchSeq int
	// pendingArticleID is the article to select once its feed finishes loading,
	// set when opening a search result from another feed.
	pendingArticleID int64
	// restoreArticleID is the article to put the cursor back on after a reload
	// that is not a navigation — returning from Settings, say. Unlike
	// pendingArticleID it never touches the unread filter: if the article is
	// filtered out, the cursor simply stays where clamping left it.
	restoreArticleID int64

	// Theme
	confirmedTheme int
	activeTheme    int
	styles         Styles
	themePicker    tideui.ThemePicker
	// omarchySig / omarchyWatching drive the "match-omarchy" theme's
	// live-follow poll (see theme_omarchy.go).
	omarchySig      string
	omarchyWatching bool

	// Feed manager (delegate)
	feedManager FeedManager

	// Status
	statusMsg string
	statusErr bool

	// Fetch error details overlay
	lastFetchError *feed.FetchResult

	// Async
	refreshing map[int64]bool
	// refreshQueue holds feeds waiting for a fetch slot; see refresh.go.
	refreshQueue []refreshTarget
	// lastSourceSync rate-limits the remote source's background sync, which has
	// no per-feed fetch time to key off.
	lastSourceSync time.Time
	// lastPrune is when retention last swept; see retention.go.
	lastPrune   time.Time
	spinner     spinner.Model
	mdConverter *md.Converter

	// Startup selection is deferred until FeedsLoadedMsg so feed-manager saves can select rows after reload. -allie
	firstLoad           bool  // true until the initial FeedsLoadedMsg is processed
	fetchImportedFeeds  bool  // set by an OPML import: fetch the new feeds on the next feed load
	pendingSelectFeedID int64 // select this feed when FeedsLoadedMsg arrives
	keys                KeyMap

	// Settings overlay
	settings         Settings
	pluginSupervisor *plugins.Supervisor
	pluginInstaller  plugins.Installer
	pluginManager    pluginManagerState

	// Optional Google Reader-compatible source
	greaderClient  *greader.Client
	greaderStreams map[int64]string

	// Update fields mirror Settings state so background checks, prompts, and modal actions share one lifecycle. -allie
	// Update flow
	updateState          updateState
	updateInfo           update.ReleaseInfo
	updateInfoFresh      bool
	downloadedUpdate     *update.DownloadedAsset
	updateInstall        update.InstallResult
	updateErr            string
	updateDismissed      bool
	pendingUpdateInstall bool
	// Fake progress bar shown in the update overlay while the download +
	// install run. updateInstallReady holds the real completion until the bar
	// has visibly filled; updateInstallErr carries a download/install failure
	// through the same finalize path.
	updateProgress     int
	updateInstallReady bool
	updateInstallErr   error
	// restartExecPath asks main to replace Tide only after Bubble Tea has
	// restored the terminal; spawning from the live TUI makes both processes
	// compete for the terminal.
	restartExecPath string

	// Dev-only: launch with Settings > Updates showing the manual-install preview; avoids persisting demo update state.
	previewManualUpdateUI bool

	// AI summary overlay
	summarizer ai.Summarizer // nil when not configured
	// summaryCoverages holds chosen group summary coverages; shared with the
	// feed manager, so writes show in both.
	summaryCoverages  map[db.SummaryScope]string
	summaryArticle    db.Article
	summaryGenerating bool
	summaryErr        string
}

// RestartExecPath returns the installed binary main should exec after Tide has
// shut down cleanly, or an empty string when no restart was requested.
func (m Model) RestartExecPath() string { return m.restartExecPath }

func NewModel(database *db.DB, cfg config.Config, currentVersion string, previewManualUpdate bool) Model {
	merged, themeIdx := MergedThemeFromConfig(cfg)

	si := textinput.New()
	si.Placeholder = "search all feeds…"
	si.CharLimit = 100

	csi := textinput.New()
	csi.Placeholder = "find in article..."
	csi.CharLimit = 100

	sp := spinner.New()
	if ThemeUsesASCII(merged.Name) {
		sp.Spinner = spinner.Line
	} else {
		sp.Spinner = spinner.Dot
	}
	// Leave Style empty so frames are plain text; foreground-only styling caused holes
	// when composed with StatusSpinner.Render on the status bar. Sidebar/summary wrap rows
	// with their own styles.
	sp.Style = lipgloss.NewStyle()

	summarizer, _ := ai.New(cfg.AI)
	coverages := map[db.SummaryScope]string{}
	if database != nil {
		// On failure every scope falls back to its default coverage.
		if stored, err := database.GroupCoverages(); err == nil {
			coverages = stored
		}
	}
	collapsed := map[int64]bool{}
	if database != nil && cfg.Display.RememberFolders {
		// On failure every folder starts expanded.
		if stored, err := database.CollapsedFolders(); err == nil {
			collapsed = stored
		}
	}

	m := Model{
		db:                    database,
		cfg:                   cfg,
		currentVersion:        currentVersion,
		previewManualUpdateUI: previewManualUpdate,
		updater:               update.New(),
		focused:               paneFeeds,
		confirmedTheme:        themeIdx,
		activeTheme:           themeIdx,
		omarchySig:            omarchySignature(),
		omarchyWatching:       usesOmarchyTheme(cfg.Theme),
		styles:                BuildStyles(merged, cfg.Display.Density, cfg.Display.PaneCorners),
		feedManager:           NewFeedManager(database),
		searchInput:           si,
		spinner:               sp,
		refreshing:            make(map[int64]bool),
		collapsedFolders:      collapsed,
		mdConverter:           md.NewConverter("", true, nil),
		greaderStreams:        map[int64]string{},
		firstLoad:             true,
		keys:                  DefaultKeys,
		summarizer:            summarizer,
		summaryCoverages:      coverages,
		showUnreadOnly:        cfg.Display.DefaultUnreadOnly,
		contentLinkIdx:        -1,
		contentSearchInput:    csi,
		contentSearchIdx:      -1,
		imgRenderer:           imageNoopRenderer(),
		imgFetcher:            newImageFetcher(),
		imgHidden:             map[int64]bool{},
	}
	m.resetSourceClient()
	m.restoreCachedUpdateState()
	if previewManualUpdate {
		m.applyManualUpdatePreview()
	}
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.loadFeedsCmd()}
	if cmd := m.nextPluginActionCmd(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if !m.previewManualUpdateUI {
		if cmd := m.maybeCheckForUpdatesCmd(false); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if usesOmarchyTheme(m.cfg.Theme) {
		cmds = append(cmds, omarchyWatchCmd())
	}
	// The heartbeat runs whether or not the background refresh is on, so
	// switching it on in Settings takes effect without a restart.
	cmds = append(cmds, autoRefreshTickCmd())
	return tea.Batch(cmds...)
}

// ── Update ───────────────────────────────────────────────────────────────────

// Update is a thin wrapper around update() that funnels every return path
// through the article-image lifecycle drain, so any state change that affects
// the lead image (article switch, scroll, resize, overlay, …) is reconciled in
// exactly one place instead of at ~40 call sites.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	mm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	if mm.group.active && mm.group.key != mm.groupKey() {
		key := mm.groupKey()
		if key.scope == mm.group.key.scope {
			mm.group.key = key
			mm.group.confirming, mm.group.autoGenerate = false, false
			mm.group.cached = nil
			mm.group.source, mm.group.offset = 0, 0
			mm.group.err = ""
			cmd = tea.Batch(cmd, mm.loadGroup())
		} else {
			mm.group.active = false
			if mm.summaryScope() == mm.group.key.scope && len(mm.filteredArticles) > 0 {
				mm.setViewportArticle(mm.filteredArticles[mm.articleCursor])
			}
		}
	}
	mm.sidebarOffset = mm.sidebarScrollOffset()
	if mm.overlay == overlayFeedManager {
		winW, winH := mm.feedManagerSize()
		mm.feedManager.listOffset = mm.feedManager.listScrollOffset(winW, winH, mm.styles)
	}
	mm.syncImageMetaLayout()
	return mm.drainImageCmd(cmd)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Update handles async results before key routing so completed commands cannot be swallowed by modal focus. -allie
	switch msg := msg.(type) {
	case groupLoadedMsg:
		return m.finishGroupLoad(msg)
	case groupGeneratedMsg:
		return m.finishGroupGeneration(msg)
	case pluginManagerMsg:
		return m.handlePluginManagerMsg(msg)
	case plugins.UIAction:
		next := m.nextPluginActionCmd()
		if msg.PublicationsChanged {
			return m, tea.Batch(next, m.loadFeedsCmd())
		}
		if msg.Credential != nil {
			if !m.pluginManagerOpen() || m.pluginManager.mode != "view" || m.pluginManager.credential != nil || m.pluginManager.cursor >= len(m.pluginManager.items) || m.pluginManager.items[m.pluginManager.cursor].ID != msg.PluginID {
				if m.pluginSupervisor != nil {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					_ = m.pluginSupervisor.CompleteCredential(ctx, msg.PluginID, msg.Credential.RequestID, "", true)
					cancel()
				}
				return m, next
			}
			m.pluginManager.credentialReturn = m.pluginManager.mode
			m.pluginManager.mode = "credential"
			m.pluginManager.credential = msg.Credential
			m.pluginManager.credentialPlugin = msg.PluginID
			m.pluginManager.busy = false
			m.pluginManager.status = ""
			m.pluginManager.input = textinput.New()
			m.pluginManager.input.EchoMode = textinput.EchoPassword
			m.pluginManager.input.EchoCharacter = '•'
			m.pluginManager.input.CharLimit = 4096
			m.pluginManager.input.Focus()
			return m, tea.Batch(next, m.pluginVisibilityCmd(false))
		}
		if msg.Invalidate {
			if m.pluginManagerOpen() && m.pluginManager.mode == "view" && m.pluginManager.cursor < len(m.pluginManager.items) && m.pluginManager.items[m.pluginManager.cursor].ID == msg.PluginID {
				if m.pluginManager.busy {
					m.pluginManager.invalidatePending = true
					return m, next
				}
				m.pluginManager.seq++
				m.pluginManager.busy = true
				return m, tea.Batch(next, m.renderPluginViewCmd(msg.PluginID, m.pluginManager.seq, ""))
			}
			return m, next
		}
		if msg.Notification != "" {
			m.setStatus(msg.Notification, false)
			return m, tea.Batch(next, m.clearStatusCmd())
		}
		if msg.CopyClipboard {
			return m, tea.Batch(next, copyToClipboardCmd(msg.Clipboard))
		}
		if msg.ArticleID <= 0 {
			return m, next
		}
		article, err := m.db.GetArticleByID(msg.ArticleID)
		if err != nil {
			m.setStatus("plugin article no longer exists", true)
			return m, next
		}
		m.focused = paneContent
		visibility := m.pluginVisibilityCmd(false)
		return m, tea.Batch(next, visibility, m.openSearchResult(db.SearchResult{Article: article}))

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if m.pluginSupervisor != nil {
			m.pluginSupervisor.Publish("terminal.resized", map[string]int{"width": msg.Width, "height": msg.Height}, "host")
		}
		m.refreshImageCellSize()
		m.ensureArticleCursorVisible()
		m.viewport = viewport.New(m.contentBodyWidth(), m.contentBodyHeight())
		m.viewport.Style = lipgloss.NewStyle()
		if len(m.filteredArticles) > 0 {
			m.setViewportArticle(m.filteredArticles[m.articleCursor])
			m.ensureContentFocusVisible()
		}
		if m.overlay == overlayHelp {
			m.resetHelpVP()
		}
		if m.overlay == overlayFeedManager {
			fm := m.feedManager
			fm.syncTextInputWidthsForRightPane(feedManagerRightPaneWidth(m.width))
			m.feedManager = fm
		}
		if m.pluginManagerOpen() && m.pluginManager.mode == "view" && m.pluginManager.cursor < len(m.pluginManager.items) {
			m.pluginManager.seq++
			return m, m.renderPluginViewCmd(m.pluginManager.items[m.pluginManager.cursor].ID, m.pluginManager.seq, "")
		}
		return m, nil

	case spinner.TickMsg:
		// Drop the tick chain while no spinner is on screen so an idle Tide
		// doesn't wake and re-render several times a second. Commands that
		// start async work re-issue m.spinner.Tick to resume the chain. -allie
		if !m.spinnerVisible() {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case omarchyThemeTickMsg:
		return m.handleOmarchyThemeTick()

	case StatusClearMsg:
		m.statusMsg = ""
		m.statusErr = false
		return m, nil

	case UpdateCheckedMsg:
		m.updateErr = ""
		m.cfg.Updates.LastCheckedUnix = time.Now().Unix()
		if msg.Err != nil {
			m.pendingUpdateInstall = false
			m.updateState = updateStateError
			m.updateErr = msg.Err.Error()
			m.syncSettingsUpdateState()
			config.Save(m.cfg) //nolint:errcheck
			if msg.Manual {
				m.setStatus("update check failed: "+msg.Err.Error(), true)
				return m, m.clearStatusCmd()
			}
			return m, nil
		}

		m.updateInfo = msg.Result.Latest
		m.updateInfoFresh = true
		m.updateDismissed = msg.Result.Latest.Version != "" && msg.Result.Latest.Version == m.cfg.Updates.DismissedVersion
		if msg.Result.Available {
			m.updateState = updateStateAvailable
			m.cfg.Updates.AvailableVersion = msg.Result.Latest.Version
			m.cfg.Updates.AvailableSummary = msg.Result.Latest.Summary
			m.cfg.Updates.AvailablePublished = msg.Result.Latest.PublishedAt.Unix()
			m.syncSettingsUpdateState()
			config.Save(m.cfg) //nolint:errcheck
			if m.pendingUpdateInstall {
				m.pendingUpdateInstall = false
				if !m.updateDismissed {
					return m, m.beginUpdateDownload()
				}
			}
			if !m.updateDismissed && (msg.Manual || update.IsStableVersion(m.currentVersion)) {
				return m, nil
			}
			return m, nil
		}

		m.updateState = updateStateIdle
		m.pendingUpdateInstall = false
		m.updateDismissed = false
		m.cfg.Updates.DismissedVersion = ""
		m.clearCachedAvailableUpdate()
		config.Save(m.cfg) //nolint:errcheck
		m.syncSettingsUpdateState()
		if msg.Manual {
			m.setStatus("Tide is up to date", false)
			return m, m.clearStatusCmd()
		}
		return m, nil

	case UpdateDownloadedMsg:
		if msg.Err != nil {
			m.updateInstallErr = fmt.Errorf("download failed: %w", msg.Err)
			m.updateInstallReady = true
			return m.finalizeUpdateInstall()
		}
		m.downloadedUpdate = &msg.Asset
		m.updateState = updateStateInstalling
		m.syncSettingsUpdateState()
		return m, m.installUpdateCmd(msg.Asset)

	case UpdateInstalledMsg:
		if msg.Err != nil {
			m.updateInstallErr = msg.Err
			m.updateInstallReady = true
			return m.finalizeUpdateInstall()
		}
		m.updateInstall = msg.Result
		m.updateInstallReady = true
		// Hold the result until the progress bar has visibly filled.
		if m.updateProgress >= 100 {
			return m.finalizeUpdateInstall()
		}
		m.syncSettingsUpdateState()
		return m, nil

	case UpdateProgressTickMsg:
		if !m.updateInProgress() {
			return m, nil
		}
		m.updateProgress = min(100, m.updateProgress+updateProgressStep)
		if m.updateProgress < 100 {
			return m, tickUpdateProgress()
		}
		if m.updateInstallReady {
			return m.finalizeUpdateInstall()
		}
		return m, nil

	case FeedsLoadedMsg:
		// Reloads preserve the user's sidebar intent, unless a save flow requested a specific feed selection. -allie
		if msg.Err != nil && len(msg.Feeds) == 0 && len(msg.Folders) == 0 && len(msg.RemoteStreams) == 0 {
			m.greaderStreams = map[int64]string{}
			m.feeds = nil
			m.folders = nil
			m.rebuildSidebar()
			m.clearArticles()
			m.setStatus(msg.Err.Error(), true)
			return m, m.clearStatusCmd()
		}
		prevKind, prevID := m.currentSidebarSelection()
		m.feeds = msg.Feeds
		m.folders = msg.Folders
		m.savedCount = msg.SavedCount
		m.greaderStreams = msg.RemoteStreams
		if m.greaderStreams == nil {
			m.greaderStreams = map[int64]string{}
		}
		statusCmd := tea.Cmd(nil)
		if msg.Err != nil {
			m.setStatus(msg.Err.Error(), true)
			statusCmd = m.clearStatusCmd()
		}
		m.rebuildSidebar()
		isFirstLoad := m.firstLoad
		m.firstLoad = false
		if m.pendingSelectFeedID != 0 {
			for i, row := range m.sidebarRows {
				if row.kind == rowKindFeed && row.feedID == m.pendingSelectFeedID {
					m.sidebarCursor = i
					break
				}
			}
			m.pendingSelectFeedID = 0
		} else if prevKind == rowKindSaved || prevKind == rowKindAllUnread {
			for i, row := range m.sidebarRows {
				if row.kind == prevKind {
					m.sidebarCursor = i
					break
				}
			}
		} else if prevID != 0 {
			for i, row := range m.sidebarRows {
				if row.kind == prevKind {
					if row.kind == rowKindFeed && row.feedID == prevID {
						m.sidebarCursor = i
						break
					}
					if row.kind == rowKindFolder && row.folderID == prevID {
						m.sidebarCursor = i
						break
					}
				}
			}
		} else {
			for i, row := range m.sidebarRows {
				if row.kind == rowKindFeed {
					m.sidebarCursor = i
					break
				}
			}
		}
		m.sidebarCursor = clamp(m.sidebarCursor, 0, max(0, len(m.sidebarRows)-1))
		if m.overlay == overlayFeedManager && m.feedManager.mode == fmList {
			m.feedManager.setData(m.feeds, m.folders)
			if feed := m.selectedFeed(); feed != nil {
				m.feedManager.selectFeed(feed.ID)
			} else if folderID, ok := m.selectedFolderID(); ok && folderID >= 0 {
				m.feedManager.selectFolder(folderID)
			}
		}
		cmds := []tea.Cmd{}
		if len(m.feeds) == 0 && !m.savedSelected() {
			m.clearArticles()
			return m, nil
		}
		if cmd := m.selectionArticlesCmd(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		// On startup, fetch whatever is due rather than the whole library at
		// once; the queue bounds how many run together. With the background
		// refresh off every feed is due, which is the behaviour this has always
		// had, minus the thundering herd.
		if isFirstLoad {
			if cmd := m.enqueueRefresh(m.dueFeeds(time.Now()), false); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		// An OPML import adds feeds without fetching them; fetch those now
		// rather than leaving them empty until the next refresh.
		if m.fetchImportedFeeds {
			m.fetchImportedFeeds = false
			var fresh []db.Feed
			for _, f := range m.feeds {
				if f.Kind != "plugin" && !m.isRemoteFeed(f.ID) && f.LastFetched.IsZero() {
					fresh = append(fresh, f)
				}
			}
			if cmd := m.enqueueRefresh(fresh, false); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		if statusCmd != nil {
			cmds = append(cmds, statusCmd)
		}
		return m, tea.Batch(cmds...)

	case OmarchyBarUpdatedMsg:
		switch {
		case msg.Err != nil:
			m.setStatus("Omarchy bar: "+msg.Err.Error(), true)
		case msg.Enabled:
			m.setStatus("unread count added to the Omarchy bar", false)
		default:
			m.setStatus("unread count removed from the Omarchy bar", false)
		}
		return m, m.clearStatusCmd()

	case ArticlesLoadedMsg:
		// Ignore stale article loads from a previously selected feed; async loads can race with sidebar movement. -allie
		if msg.Err != nil {
			if m.articlesLoadIsCurrent(msg) {
				m.clearArticles()
			}
			m.setStatus(msg.Err.Error(), true)
			return m, m.clearStatusCmd()
		}
		if m.articlesLoadIsCurrent(msg) {
			m.articles = msg.Articles
			m.applyFilter()
			m.articleCursor = clamp(m.articleCursor, 0, max(0, len(m.filteredArticles)-1))
			m.listOffset = 0
			// A search result queued an article to open once its feed loaded.
			m.selectPendingArticle()
			m.restoreArticleCursor()
			m.ensureArticleCursorVisible()
			var cmd tea.Cmd
			if m.groupSelected() {
				cmd = m.loadGroup()
				return m, cmd
			}
			if len(m.filteredArticles) > 0 {
				m.setViewportArticle(m.filteredArticles[m.articleCursor])
				cmd = m.maybeFetchArticleContentCmd(m.filteredArticles[m.articleCursor])
			}
			return m, cmd
		}
		return m, nil

	case SearchResultsMsg:
		// Drop results from a keystroke the user has already typed past.
		if msg.Seq != m.searchSeq {
			return m, nil
		}
		if msg.Err != nil {
			m.searchErr = msg.Err.Error()
			m.searchResults = nil
			return m, nil
		}
		m.searchErr = ""
		m.searchResults = msg.Results
		m.searchResultCursor = clamp(m.searchResultCursor, 0, max(0, len(msg.Results)-1))
		m.searchOffset = 0
		return m, nil

	case autoRefreshTickMsg:
		cmd := m.handleAutoRefreshTick()
		if m.groupSelected() && m.group.key.coverage == db.CoverageWeek && !m.group.loading {
			cmd = tea.Batch(cmd, m.loadGroup())
		}
		return m, cmd

	case ArticlesPrunedMsg:
		return m, m.handleArticlesPruned(msg)

	case FeedRefreshedMsg:
		delete(m.refreshing, msg.FeedID)
		// A slot just opened: let the next queued feed start.
		pump := m.pumpRefreshQueue()
		if msg.Err != nil {
			r := msg.Result
			if r != nil {
				friendly := r.FriendlyMessage()
				if r.HasDetails() && msg.Manual {
					// Show error details overlay for manually triggered single-feed refresh.
					m.lastFetchError = r
					m.overlay = overlayFetchError
					m.setStatus(fmt.Sprintf("refresh failed: %s", friendly), true)
				} else {
					m.setStatus(fmt.Sprintf("refresh failed: %s", friendly), true)
					return m, tea.Batch(pump, m.clearStatusCmd())
				}
			} else {
				m.setStatus(fmt.Sprintf("refresh failed: %v", msg.Err), true)
				return m, tea.Batch(pump, m.clearStatusCmd())
			}
			return m, pump
		}
		cmds := []tea.Cmd{pump}
		// Successful refreshes update storage first; the visible pane reloads from DB afterward to keep filters consistent. -allie
		stored, err := refresh.Store(m.db, refresh.Fetched{
			FeedID:      msg.FeedID,
			Title:       msg.Title,
			Description: msg.Description,
			FaviconURL:  msg.FaviconURL,
			Articles:    msg.Articles,
			Result:      msg.Result,
		}, m.cfg.Feed.MuteKeywords)
		if err != nil {
			m.setStatus(err.Error(), true)
		} else if stored.URLUpdatedTo != "" {
			m.setStatus(fmt.Sprintf("feed URL updated to %s", stored.URLUpdatedTo), false)
		}
		if err == nil && m.pluginSupervisor != nil {
			m.pluginSupervisor.Publish("feed.refreshed", map[string]any{"feed_id": msg.FeedID, "new": stored.New}, "host")
		}
		if m.selectionIncludesFeed(msg.FeedID) {
			// A merged list reloads under the reader as each of its feeds
			// refreshes, so keep the cursor on the article being read.
			m.keepCurrentArticleAcrossReload()
			cmds = append(cmds, m.selectionArticlesCmd())
		}
		cmds = append(cmds, m.loadFeedsCmd())
		cmds = append(cmds, m.clearStatusCmd())
		return m, tea.Batch(cmds...)

	case FeedSavedMsg:
		m.feedManager.busy = false
		m.feedManager.busyMsg = ""
		if msg.Err != nil {
			m.feedManager.statusMsg = fmt.Sprintf("SAVE FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("save failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		m.feedManager = m.newFeedManager()
		m.feedManager.mode = fmList
		m.feedManager.selectFeed(msg.Feed.ID)
		m.feedManager.statusMsg = fmt.Sprintf("SAVED: %s", strings.ToUpper(msg.Feed.Title))
		m.setStatus(fmt.Sprintf("saved: %s", msg.Feed.Title), false)
		m.pendingSelectFeedID = msg.Feed.ID
		return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())

	case RemoteFeedAddedMsg:
		m.feedManager.busy = false
		m.feedManager.busyMsg = ""
		if msg.Err != nil {
			m.feedManager.statusMsg = fmt.Sprintf("SAVE FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("save failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		m.cfg.Source.GReaderURL = msg.Source.GReaderURL
		m.cfg.Source.GReaderLogin = msg.Source.GReaderLogin
		m.cfg.Source.GReaderPassword = msg.Source.GReaderPassword
		saveErr := config.Save(m.cfg)
		m.resetSourceClient()
		m.feedManager = m.newFeedManager()
		m.feedManager.mode = fmList
		if saveErr != nil {
			m.feedManager.statusMsg = fmt.Sprintf("GREADER CONFIG SAVE FAILED: %v", saveErr)
			m.setStatus(fmt.Sprintf("greader config save failed: %v", saveErr), true)
			return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())
		}
		if msg.SettingsOnly {
			m.feedManager.statusMsg = "SAVED GREADER SETTINGS"
			m.setStatus("saved greader settings", false)
			return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())
		}
		if msg.StreamID == "" {
			m.feedManager.statusMsg = fmt.Sprintf("CONNECTED GREADER%s%d FEEDS", m.styles.InlineMidDot(), msg.FeedCount)
			m.setStatus(fmt.Sprintf("connected greader: %d feeds", msg.FeedCount), false)
			return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())
		}
		title := strings.TrimSpace(msg.Title)
		if title == "" {
			title = "Google Reader feed"
		}
		m.feedManager.statusMsg = fmt.Sprintf("ADDED: %s", strings.ToUpper(title))
		m.setStatus(fmt.Sprintf("added: %s", title), false)
		if msg.StreamID != "" {
			m.pendingSelectFeedID = remoteStableID("feed", msg.StreamID)
		}
		return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())

	case FeedDeletedMsg:
		m.feedManager.busy = false
		m.feedManager.busyMsg = ""
		if msg.Err != nil {
			m.feedManager.statusMsg = fmt.Sprintf("DELETE FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("delete failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		m.sidebarCursor = 0
		m.articleCursor = 0
		m.clearArticles()
		m.feedManager = m.newFeedManager()
		m.feedManager.mode = fmList
		m.feedManager.statusMsg = "DELETED FEED"
		return m, m.loadFeedsCmd()

	case FolderSavedMsg:
		m.feedManager.busy = false
		m.feedManager.busyMsg = ""
		if msg.Err != nil {
			m.feedManager.statusMsg = fmt.Sprintf("SAVE FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("save failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		m.setStatus(fmt.Sprintf("saved folder: %s", msg.Folder.Name), false)
		m.feedManager = m.newFeedManager()
		m.feedManager.mode = fmList
		m.feedManager.selectFolder(msg.Folder.ID)
		m.feedManager.statusMsg = fmt.Sprintf("SAVED FOLDER: %s", strings.ToUpper(msg.Folder.Name))
		return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())

	case FolderDeletedMsg:
		m.feedManager.busy = false
		m.feedManager.busyMsg = ""
		if msg.Err != nil {
			m.feedManager.statusMsg = fmt.Sprintf("DELETE FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("delete failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		m.feedManager = m.newFeedManager()
		m.feedManager.mode = fmList
		m.feedManager.statusMsg = "DELETED FOLDER"
		return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())

	case FeedPauseToggledMsg:
		if msg.Err != nil {
			m.feedManager.statusMsg = fmt.Sprintf("PAUSE FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("pause failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		verb := "resumed"
		if msg.Paused {
			verb = "paused"
		}
		// Patch the open list in place so the cursor and mode stay put; the
		// reload below brings the main sidebar up to date.
		for i := range m.feedManager.feeds {
			f := &m.feedManager.feeds[i]
			switch {
			case msg.FeedID != 0 && f.ID == msg.FeedID:
				f.Paused = msg.Paused
			case msg.FolderID != 0 && f.FolderID == msg.FolderID:
				f.FolderPaused = msg.Paused
			}
		}
		for i := range m.feedManager.folders {
			if msg.FolderID != 0 && m.feedManager.folders[i].ID == msg.FolderID {
				m.feedManager.folders[i].Paused = msg.Paused
			}
		}
		m.feedManager.statusMsg = strings.ToUpper(fmt.Sprintf("%s refresh: %s", verb, msg.Name))
		m.setStatus(fmt.Sprintf("%s refresh: %s", verb, msg.Name), false)
		return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())

	case OPMLImportedMsg:
		m.feedManager.busy = false
		m.feedManager.busyMsg = ""
		if msg.Err != nil {
			// Stay on the import screen so the reason stays next to the path.
			m.feedManager.statusMsg = fmt.Sprintf("IMPORT FAILED: %v", msg.Err)
			m.setStatus(fmt.Sprintf("import failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		m.feedManager = m.newFeedManager()
		m.feedManager.mode = fmList
		summary := importSummary(msg)
		m.setStatus(summary, false)
		m.feedManager.statusMsg = strings.ToUpper(summary)
		m.fetchImportedFeeds = msg.Count > 0
		return m, tea.Batch(m.loadFeedsCmd(), m.clearStatusCmd())

	case OPMLExportedMsg:
		if msg.Err != nil {
			m.setStatus(fmt.Sprintf("export failed: %v", msg.Err), true)
		} else {
			m.setStatus(fmt.Sprintf("exported to %s", msg.Path), false)
		}
		return m, m.clearStatusCmd()

	case ArticleReadUpdatedMsg:
		if msg.Err != nil {
			m.setStatus(fmt.Sprintf("mark read failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		if m.pluginSupervisor != nil {
			m.pluginSupervisor.Publish("article.read_changed", map[string]any{"article_id": msg.ArticleID, "read": msg.Read}, "host")
		}

		for i := range m.articles {
			if m.articles[i].ID == msg.ArticleID {
				m.articles[i].Read = msg.Read
				break
			}
		}
		if msg.FeedID != 0 && msg.WasRead != msg.Read {
			delta := int64(1)
			if msg.Read {
				delta = -1
			}
			m.adjustFeedUnreadCount(msg.FeedID, delta)
		}
		m.applyFilter()
		if m.groupSelected() {
			m.articleCursor = 0
			if m.group.key.coverage == db.CoverageUnread {
				cmd := m.loadGroup()
				return m, cmd
			}
			return m, nil
		}

		if len(m.filteredArticles) == 0 {
			m.articleCursor = 0
			m.listOffset = 0
			m.clearViewportArticle()
			return m, nil
		}

		if idx := m.indexOfFilteredArticle(msg.ArticleID); msg.Advance && idx >= 0 && idx == m.articleCursor && idx < len(m.filteredArticles)-1 {
			m.articleCursor = idx + 1
			m.ensureArticleCursorVisible()
		} else {
			m.articleCursor = clamp(m.articleCursor, 0, max(0, len(m.filteredArticles)-1))
			maxOffset := max(0, len(m.filteredArticles)-1)
			m.listOffset = clamp(m.listOffset, 0, maxOffset)
		}

		current := m.filteredArticles[m.articleCursor]
		m.setViewportArticle(current)

		if current.ID != msg.ArticleID || !msg.Read {
			return m, m.maybeFetchArticleContentCmd(current)
		}
		return m, nil

	case ArticleStarUpdatedMsg:
		if msg.Err != nil {
			// Deliberately not "save failed": that phrasing is already used by
			// the feed, folder, OPML and settings save paths, and a starring
			// failure must not be mistaken for one of those.
			m.setStatus(fmt.Sprintf("could not star article: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		if m.pluginSupervisor != nil {
			m.pluginSupervisor.Publish("article.star_changed", map[string]any{"article_id": msg.ArticleID, "starred": msg.Starred}, "host")
		}
		if msg.WasStarred != msg.Starred {
			if msg.Starred {
				m.savedCount++
			} else {
				m.savedCount = max(0, m.savedCount-1)
			}
		}

		if m.savedSelected() && !msg.Starred {
			// The Saved view is defined by the flag that was just cleared, so
			// the row no longer belongs in the list. Drop it rather than
			// leaving a phantom entry until the next reload.
			kept := make([]db.Article, 0, len(m.articles))
			for _, a := range m.articles {
				if a.ID != msg.ArticleID {
					kept = append(kept, a)
				}
			}
			m.articles = kept
		} else {
			for i := range m.articles {
				if m.articles[i].ID == msg.ArticleID {
					m.articles[i].Starred = msg.Starred
					break
				}
			}
		}
		m.applyFilter()
		m.articleCursor = clamp(m.articleCursor, 0, max(0, len(m.filteredArticles)-1))
		m.listOffset = clamp(m.listOffset, 0, max(0, len(m.filteredArticles)-1))
		if len(m.filteredArticles) == 0 {
			m.clearViewportArticle()
		} else {
			m.setViewportArticle(m.filteredArticles[m.articleCursor])
		}

		if msg.Starred {
			m.setStatus("starred", false)
		} else {
			m.setStatus("unstarred", false)
		}
		return m, m.clearStatusCmd()

	case FeedsReadUpdatedMsg:
		if len(msg.FeedIDs) > 0 {
			m.markFeedsReadInMemory(msg.FeedIDs)
		}
		if msg.Err != nil {
			m.setStatus(fmt.Sprintf("mark read failed: %v", msg.Err), true)
			return m, m.clearStatusCmd()
		}
		return m, nil

	case ArticleContentFetchedMsg:
		if msg.Err != nil {
			return m, nil
		}
		if !m.articleIsRemote(msg.ArticleID) {
			if err := m.db.UpdateArticleContent(msg.ArticleID, msg.Content); err != nil {
				return m, nil
			}
		}
		for i := range m.articles {
			if m.articles[i].ID == msg.ArticleID {
				m.articles[i].Content = msg.Content
			}
		}
		m.applyFilter()
		if m.groupSelected() {
			cmd := m.loadGroup()
			return m, cmd
		}
		for i := range m.filteredArticles {
			if m.filteredArticles[i].ID == msg.ArticleID && i == m.articleCursor {
				m.setViewportArticle(m.filteredArticles[i])
			}
		}
		return m, nil

	case articleImageReadyMsg:
		return m.handleArticleImageReady(msg)

	case AISummaryFetchedMsg:
		m.summaryGenerating = false
		if msg.Err != nil {
			m.summaryErr = msg.Err.Error()
			return m, nil
		}
		if !m.articleIsRemote(msg.ArticleID) {
			if err := m.db.SaveSummary(msg.ArticleID, msg.Summary); err != nil {
				fmt.Fprintf(os.Stderr, "save summary failed (article %d): %v\n", msg.ArticleID, err)
				m.setStatus(fmt.Sprintf("summary not saved: %v", err), true)
			}
		}
		if m.pluginSupervisor != nil {
			m.pluginSupervisor.Publish("article.summary_created", map[string]any{"article_id": msg.ArticleID}, "host")
		}
		var markReadArticle *db.Article
		for i := range m.articles {
			if m.articles[i].ID == msg.ArticleID {
				m.articles[i].Summary = msg.Summary
				if m.cfg.AI.MarkReadOnSummarize && !m.articles[i].Read {
					a := m.articles[i]
					markReadArticle = &a
				}
			}
		}
		m.applyFilter()
		if m.summaryArticle.ID == msg.ArticleID {
			m.summaryArticle.Summary = msg.Summary
		}
		if markReadArticle != nil {
			return m, m.setArticleReadCmd(*markReadArticle, true, false)
		}
		return m, nil

	case SummarySavedMsg:
		if msg.Err != nil {
			m.setStatus(fmt.Sprintf("save failed: %v", msg.Err), true)
		} else {
			m.setStatus("saved → "+msg.Path, false)
		}
		return m, m.clearStatusCmd()

	case ClipboardCopiedMsg:
		if msg.Err != nil {
			m.setStatus("copy failed: "+msg.Err.Error(), true)
		} else {
			m.setStatus("copied to clipboard", false)
		}
		return m, m.clearStatusCmd()

	case ErrMsg:
		m.setStatus(msg.Err.Error(), true)
		return m, m.clearStatusCmd()

	case tea.KeyMsg:
		if m.overlay == overlayPlugins {
			return m.handlePluginManagerKey(msg)
		}
		return m.handleKey(msg)

	default:
		if m.overlay == overlayFeedManager {
			return m.handleFeedManager(msg)
		}
		if m.overlay == overlaySettings {
			return m.handleSettings(msg)
		}
	}

	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Modal overlays get first claim on keys so main-pane shortcuts cannot leak through dialogs. -allie
	// Overlay / window takes priority
	if m.overlay != overlayNone {
		return m.handleOverlayKey(msg)
	}
	if m.groupSelected() && m.focused != paneFeeds {
		return m.groupKeypress(msg)
	}
	return m.handleMainKey(msg)
}

func (m Model) handleMainKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !keyMatches(msg, m.keys.MarkAllRead) {
		m.markAllUnreadArmed = false
	}
	switch {
	case msg.String() == "P":
		return m.openSettingsPlugins()
	case keyMatches(msg, m.keys.Quit):
		if !m.cfg.Display.ConfirmQuit {
			return m, m.quitCmd()
		}
		m.overlay = overlayQuitConfirm
		return m, nil

	case keyMatches(msg, m.keys.Help):
		m.overlay = overlayHelp
		m.resetHelpVP()
		return m, nil

	case keyMatches(msg, m.keys.FeedManager):
		m.overlay = overlayFeedManager
		m.feedManager = m.newFeedManager()
		return m, nil

	case keyMatches(msg, m.keys.Add):
		return m.openFeedAddDialog(), nil

	case keyMatches(msg, m.keys.ThemePicker):
		m.openThemePicker()
		return m, nil

	case keyMatches(msg, m.keys.Search):
		m.overlay = overlaySearch
		m.searchInput.Reset()
		m.searchInput.Focus()
		return m, nil

	case keyMatches(msg, m.keys.UnreadOnly):
		// Preserve the current article when the filter toggles, falling back only if that article disappears. -allie
		m.showUnreadOnly = !m.showUnreadOnly
		var currentID int64
		if len(m.filteredArticles) > 0 {
			currentID = m.filteredArticles[m.articleCursor].ID
		}
		m.applyFilter()
		if idx := m.indexOfFilteredArticle(currentID); idx >= 0 {
			m.articleCursor = idx
		} else {
			m.articleCursor = clamp(m.articleCursor, 0, max(0, len(m.filteredArticles)-1))
		}
		if m.showUnreadOnly {
			m.setStatus("showing unread only", false)
		} else {
			m.setStatus("showing all articles", false)
		}
		if len(m.filteredArticles) > 0 {
			m.setViewportArticle(m.filteredArticles[m.articleCursor])
		} else {
			m.clearViewportArticle()
		}
		// A feed or folder loaded in unread-only mode holds no read rows, so
		// showing all articles needs a reload; keep the cursor on the current
		// article across it. Saved holds every row already, and All Unread is
		// unread by definition.
		if kind, _ := m.currentSidebarSelection(); !m.showUnreadOnly && len(m.sidebarRows) > 0 &&
			(kind == rowKindFeed || kind == rowKindFolder) {
			m.keepCurrentArticleAcrossReload()
			if cmd := m.selectionArticlesCmd(); cmd != nil {
				return m, tea.Batch(cmd, m.clearStatusCmd())
			}
		}
		return m, m.clearStatusCmd()

	case keyMatches(msg, m.keys.NextPane):
		return m.focusPane(pane((int(m.focused) + 1) % 3))

	case keyMatches(msg, m.keys.PrevPane):
		return m.focusPane(pane((int(m.focused) + 2) % 3))

	case keyMatches(msg, m.keys.ResizeLeft):
		return m.resizeFeedPane(-layoutResizeStepPercent)

	case keyMatches(msg, m.keys.ResizeRight):
		return m.resizeFeedPane(layoutResizeStepPercent)

	case keyMatches(msg, m.keys.ResizeUp):
		return m.resizeArticlePane(-layoutResizeStepPercent)

	case keyMatches(msg, m.keys.ResizeDown):
		return m.resizeArticlePane(layoutResizeStepPercent)

	case keyMatches(msg, m.keys.Left):
		// While a selection is open, h/l are the character cursor; the pane
		// has no column cursor at any other time, so they keep switching panes.
		if m.focused == paneContent && m.selectionActive() {
			m.moveSelectionCursorCol(-1)
			return m, nil
		}
		if m.focused > paneFeeds {
			return m.focusPane(m.focused - 1)
		}
		return m, nil

	case keyMatches(msg, m.keys.Right):
		if m.focused == paneContent && m.selectionActive() {
			m.moveSelectionCursorCol(1)
			return m, nil
		}
		if m.focused < paneContent {
			return m.focusPane(m.focused + 1)
		}
		return m, nil

	case keyMatches(msg, m.keys.Up):
		return m.handleUp()

	case keyMatches(msg, m.keys.Down):
		return m.handleDown()

	case keyMatches(msg, m.keys.Enter):
		if m.focused == paneFeeds && m.toggleSelectedFolder() {
			cmd := m.saveCollapsedFolders()
			return m, cmd
		}
		if m.focused == paneArticles && len(m.filteredArticles) > 0 {
			m.focused = paneContent
			current := m.filteredArticles[m.articleCursor]
			if m.cfg.Display.MarkReadOnOpen && !current.Read {
				return m, m.setArticleReadCmd(current, true, false)
			}
		}
		return m, nil

	case keyMatches(msg, m.keys.Back):
		if m.focused == paneContent {
			// Esc backs out of a selection first; leaving the pane with lines
			// still highlighted would strand the selection out of sight.
			if m.selectionActive() {
				m.clearContentSelection()
				return m, nil
			}
			m.focused = paneArticles
		}
		return m, nil

	case keyMatches(msg, m.keys.Refresh):
		if selected := m.selectedFeed(); selected != nil {
			if m.isRemoteFeed(selected.ID) {
				return m, tea.Batch(m.loadFeedsCmd(), m.loadFeedArticlesCmd(selected.ID))
			}
			return m, m.refreshFeedCmd(selected.ID, selected.URL, true)
		}
		if feeds, ok := m.selectionLocalFeeds(); ok {
			return m, m.enqueueRefresh(feeds, false)
		}
		return m, nil

	case keyMatches(msg, m.keys.RefreshAll):
		// An explicit F refreshes everything, due or not.
		var cmds []tea.Cmd
		if cmd := m.enqueueRefresh(m.feeds, false); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if m.greaderClient != nil {
			m.lastSourceSync = time.Now()
			cmds = append(cmds, m.loadFeedsCmd())
		}
		return m, tea.Batch(cmds...)

	case keyMatches(msg, m.keys.MarkRead):
		if len(m.filteredArticles) > 0 {
			a := m.filteredArticles[m.articleCursor]
			read := !a.Read
			advance := !a.Read
			return m, m.setArticleReadCmd(a, read, advance)
		}
		return m, nil

	case keyMatches(msg, m.keys.ToggleStar):
		if len(m.filteredArticles) == 0 {
			return m, nil
		}
		a := m.filteredArticles[m.articleCursor]
		// Remote articles are never persisted locally, so there is no row to
		// set a flag on. Say so rather than appearing to save and losing it.
		if m.isRemoteFeed(a.FeedID) {
			m.setStatus("starring is not available for remote feeds", true)
			return m, m.clearStatusCmd()
		}
		return m, m.setArticleStarredCmd(a, !a.Starred)

	case keyMatches(msg, m.keys.MarkAllRead):
		if feed := m.selectedFeed(); feed != nil {
			return m, m.markAllReadCmd(feed.ID)
		}
		if folderID, ok := m.selectedFolderID(); ok {
			return m, m.markFolderReadCmd(folderID)
		}
		if kind, _ := m.currentSidebarSelection(); len(m.sidebarRows) > 0 && kind == rowKindAllUnread {
			// Everything at once is hard to undo, so it takes a second R.
			if !m.markAllUnreadArmed {
				m.markAllUnreadArmed = true
				m.setStatus(fmt.Sprintf("press %s again to mark every local article read", m.keys.MarkAllRead.Help().Key), false)
				return m, m.clearStatusCmd()
			}
			m.markAllUnreadArmed = false
			return m, m.markFeedsReadCmd(feedIDs(m.localFeeds(0, false)), nil)
		}
		return m, nil

	case keyMatches(msg, m.keys.OpenBrowser):
		if len(m.filteredArticles) > 0 {
			if m.focused == paneContent {
				if link, ok := m.currentContentLink(); ok {
					return m, m.openBrowserCmd(link)
				}
			}
			return m, m.openBrowserCmd(m.filteredArticles[m.articleCursor].Link)
		}
		return m, nil

	case keyMatches(msg, m.keys.NextLink):
		if m.focused == paneContent && m.actionableLinksEnabled() {
			m.stepContentLink(1)
			if len(m.filteredArticles) > 0 {
				m.setViewportArticle(m.filteredArticles[m.articleCursor])
				m.viewport.GotoBottom()
			}
		}
		return m, nil

	case keyMatches(msg, m.keys.PrevLink):
		if m.focused == paneContent && m.actionableLinksEnabled() {
			m.stepContentLink(-1)
			if len(m.filteredArticles) > 0 {
				m.setViewportArticle(m.filteredArticles[m.articleCursor])
				m.viewport.GotoBottom()
			}
		}
		return m, nil

	case keyMatches(msg, m.keys.Summary):
		if m.focused == paneFeeds {
			return m.summarizeSelection()
		}
		if len(m.filteredArticles) > 0 {
			return m.openSummary()
		}
		return m, nil

	case keyMatches(msg, m.keys.VisualSelect):
		if m.focused == paneContent && m.contentArticleID != 0 {
			m.startCharSelection()
		}
		return m, nil

	case keyMatches(msg, m.keys.VisualLine):
		if m.focused == paneContent && m.contentArticleID != 0 {
			m.startLineSelection()
		}
		return m, nil

	case keyMatches(msg, m.keys.CopyText):
		if m.focused != paneContent || m.contentArticleID == 0 {
			return m, nil
		}
		text := m.contentSelectionText()
		if text == "" {
			m.setStatus("nothing to copy", false)
			return m, m.clearStatusCmd()
		}
		label := m.contentCopyLabel()
		m.clearContentSelection()
		m.setStatus("copied "+label, false)
		return m, tea.Batch(copyToClipboardCmd(text), m.clearStatusCmd())

	case keyMatches(msg, m.keys.CopyLink):
		if m.focused == paneFeeds {
			return m, nil
		}
		_, link, ok := m.currentArticleLink()
		if !ok {
			m.setStatus("this article has no link", false)
			return m, m.clearStatusCmd()
		}
		m.setStatus("copied link", false)
		return m, tea.Batch(copyToClipboardCmd(link), m.clearStatusCmd())

	case keyMatches(msg, m.keys.ContentSearch):
		if m.focused == paneContent && m.contentArticleID != 0 {
			m.overlay = overlayContentSearch
			m.contentSearchInput.Reset()
			m.contentSearchInput.Focus()
		}
		return m, nil

	case keyMatches(msg, m.keys.Settings):
		m.settings = newSettings(m.cfg, m.settingsUpdateState())
		m.settings.learningDB = m.db
		m.settings.setStorageState(m.settingsStorageState())
		m.overlay = overlaySettings
		return m, nil

	case msg.String() == "U":
		if m.showAvailableUpdatePrompt() && strings.TrimSpace(m.effectiveManualCommand()) == "" {
			m.overlay = overlayUpdateConfirm
			return m, nil
		}
		return m, nil

	case msg.String() == "i":
		if m.showAvailableUpdatePrompt() {
			return m, m.dismissAvailableUpdate()
		}
		if m.focused == paneContent && m.imagesActive() && m.contentArticleID != 0 {
			m.toggleCurrentArticleImage()
			return m, nil // drainImageCmd (via the Update wrapper) does the fetch/redraw
		}
		return m, nil

	case keyMatches(msg, m.keys.Space):
		if m.focused == paneFeeds && m.toggleSelectedFolder() {
			cmd := m.saveCollapsedFolders()
			return m, cmd
		}
		return m, nil
	}

	// Forward scroll keys to viewport when content is focused
	if m.focused == paneContent {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m Model) focusPane(next pane) (tea.Model, tea.Cmd) {
	fromFeeds := m.focused == paneFeeds
	wasArticles := m.focused == paneArticles
	m.focused = next
	if next == paneFeeds && m.groupSelected() {
		m.group.active = false
		if len(m.filteredArticles) > 0 {
			m.setViewportArticle(m.filteredArticles[m.articleCursor])
		}
	}
	if next == paneArticles && fromFeeds && m.groupKey().available() {
		return m.selectGroup()
	}
	if m.groupSelected() {
		return m, nil
	}
	if !wasArticles && next == paneArticles && len(m.filteredArticles) > 0 {
		return m, m.focusedArticleChangedCmd(m.filteredArticles[m.articleCursor])
	}
	return m, nil
}

func (m Model) resizeFeedPane(delta int) (tea.Model, tea.Cmd) {
	m.cfg.Display.FeedPaneWidthPercent = m.clampedFeedPaneWidthPercent(m.feedPaneWidthPercent() + delta)
	return m.afterLayoutResize()
}

func (m Model) resizeArticlePane(delta int) (tea.Model, tea.Cmd) {
	m.cfg.Display.ArticlePaneHeightPercent = m.clampedArticlePaneHeightPercent(m.articlePaneHeightPercent() + delta)
	return m.afterLayoutResize()
}

func (m Model) afterLayoutResize() (tea.Model, tea.Cmd) {
	m.resetContentViewportForLayout()
	if err := config.Save(m.cfg); err != nil {
		m.setStatus("layout save failed: "+err.Error(), true)
		return m, m.clearStatusCmd()
	}
	return m, nil
}

func (m *Model) resetContentViewportForLayout() {
	m.ensureArticleCursorVisible()
	offset := m.viewport.YOffset
	m.viewport = viewport.New(m.contentBodyWidth(), m.contentBodyHeight())
	m.viewport.Style = lipgloss.NewStyle()
	if len(m.filteredArticles) > 0 {
		m.setViewportArticle(m.filteredArticles[m.articleCursor])
		m.viewport.YOffset = clamp(offset, 0, max(0, m.contentLineCount-m.viewport.Height))
		m.ensureContentFocusVisible()
	}
}

func (m Model) handleUp() (tea.Model, tea.Cmd) {
	switch m.focused {
	case paneFeeds:
		if m.sidebarCursor > 0 {
			m.sidebarCursor--
			return m.loadSidebarSelection()
		}
	case paneArticles:
		if m.articleCursor == 0 && m.groupKey().available() {
			return m.selectGroup()
		}
		if m.articleCursor > 0 {
			m.articleCursor--
			if m.articleCursor < m.listOffset {
				m.listOffset = m.articleCursor
			}
			if len(m.filteredArticles) > 0 {
				article := m.filteredArticles[m.articleCursor]
				m.setViewportArticle(article)
				return m, m.focusedArticleChangedCmd(article)
			}
		}
	case paneContent:
		// While a selection is open the cursor is the span's moving edge, so it
		// moves whether or not the focus-line highlight is switched on, and it
		// visits every line rather than hopping between readable ones.
		if m.selectionActive() {
			m.moveSelectionCursorLine(-1)
			return m, nil
		}
		if !m.cfg.Display.FocusLine {
			m.viewport.ScrollUp(1)
			return m, nil
		}
		m.moveContentFocusLine(-1)
	}
	return m, nil
}

func (m Model) handleDown() (tea.Model, tea.Cmd) {
	switch m.focused {
	case paneFeeds:
		if m.sidebarCursor < len(m.sidebarRows)-1 {
			m.sidebarCursor++
			return m.loadSidebarSelection()
		}
	case paneArticles:
		if m.articleCursor < len(m.filteredArticles)-1 {
			m.articleCursor++
			m.ensureArticleCursorVisible()
			if len(m.filteredArticles) > 0 {
				article := m.filteredArticles[m.articleCursor]
				m.setViewportArticle(article)
				return m, m.focusedArticleChangedCmd(article)
			}
		}
	case paneContent:
		if m.selectionActive() {
			m.moveSelectionCursorLine(1)
			return m, nil
		}
		if !m.cfg.Display.FocusLine {
			m.viewport.ScrollDown(1)
			return m, nil
		}
		m.moveContentFocusLine(1)
	}
	return m, nil
}

// loadSidebarSelection loads whatever the sidebar cursor now points at.
func (m Model) loadSidebarSelection() (tea.Model, tea.Cmd) {
	return m, m.selectionArticlesCmd()
}

func (m Model) handleOverlayKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.overlay {
	case overlayQuitConfirm:
		switch {
		case keyMatches(msg, m.keys.Yes), keyMatches(msg, m.keys.Confirm):
			return m, m.quitCmd()
		case keyMatches(msg, m.keys.No), keyMatches(msg, m.keys.Cancel):
			m.overlay = overlayNone
		}
		return m, nil

	case overlaySearch:
		switch {
		case keyMatches(msg, m.keys.Cancel):
			m.closeSearch()
		case keyMatches(msg, m.keys.Up):
			if m.searchResultCursor > 0 {
				m.searchResultCursor--
			}
		case keyMatches(msg, m.keys.Down):
			if m.searchResultCursor < len(m.searchResults)-1 {
				m.searchResultCursor++
			}
		case keyMatches(msg, m.keys.Confirm):
			if m.searchResultCursor >= 0 && m.searchResultCursor < len(m.searchResults) {
				result := m.searchResults[m.searchResultCursor]
				cmd := m.openSearchResult(result)
				m.closeSearch()
				return m, cmd
			}
			m.closeSearch()
		default:
			var cmd tea.Cmd
			m.searchInput, cmd = m.searchInput.Update(msg)
			return m, tea.Batch(cmd, m.startSearch())
		}
		return m, nil

	case overlayThemePicker:
		return m.handleThemePickerKey(msg)

	case overlayFeedManager:
		return m.handleFeedManager(msg)

	case overlayHelp:
		if keyMatches(msg, m.keys.Back, m.keys.Help, m.keys.Quit) {
			m.overlay = overlayNone
			return m, nil
		}
		var cmd tea.Cmd
		m.helpVP, cmd = m.helpVP.Update(msg)
		return m, cmd

	case overlayFetchError:
		switch {
		case keyMatches(msg, m.keys.Cancel), keyMatches(msg, m.keys.Quit), keyMatches(msg, m.keys.Confirm):
			m.overlay = overlayNone
			m.lastFetchError = nil
			return m, m.clearStatusCmd()
		}
		return m, nil

	case overlaySettings:
		return m.handleSettings(msg)

	case overlayUpdateConfirm:
		if m.updateState == updateStateInstalled {
			switch {
			case keyMatches(msg, m.keys.Confirm) && m.updateInstall.Restartable && m.updateInstall.ExecutablePath != "":
				m.restartExecPath = m.updateInstall.ExecutablePath
				return m, tea.Quit
			case keyMatches(msg, m.keys.Confirm), keyMatches(msg, m.keys.Cancel):
				m.overlay = overlayNone
			}
			return m, nil
		}
		if m.updateInProgress() {
			// No cancelling a download/install mid-flight; wait it out.
			return m, nil
		}
		switch {
		case keyMatches(msg, m.keys.Confirm):
			if m.updateInfo.DownloadURL == "" {
				m.overlay = overlayNone
				m.pendingUpdateInstall = true
				m.updateState = updateStateChecking
				m.syncSettingsUpdateState()
				return m, m.checkForUpdatesCmd(true)
			}
			return m, m.beginUpdateDownload()
		case keyMatches(msg, m.keys.Cancel):
			m.overlay = overlayNone
			return m, nil
		}
		return m, nil

	case overlaySummary:
		return m.handleSummaryKey(msg)

	case overlayContentSearch:
		switch {
		case keyMatches(msg, m.keys.Cancel):
			m.clearContentSearch()
			return m, nil
		case keyMatches(msg, m.keys.Confirm):
			m.cycleContentSearchMatch(1)
			return m, nil
		case keyMatches(msg, m.keys.Up):
			m.cycleContentSearchMatch(-1)
			return m, nil
		case keyMatches(msg, m.keys.Down):
			m.cycleContentSearchMatch(1)
			return m, nil
		default:
			var cmd tea.Cmd
			m.contentSearchInput, cmd = m.contentSearchInput.Update(msg)
			m.applyContentSearch()
			return m, cmd
		}
	}

	return m, nil
}

// openSettingsPlugins opens Settings on the Plugins section, which hosts the
// plugin manager inline.
func (m Model) openSettingsPlugins() (tea.Model, tea.Cmd) {
	m.settings = newSettings(m.cfg, m.settingsUpdateState())
	m.settings.learningDB = m.db
	m.settings.setStorageState(m.settingsStorageState())
	m.settings.setActiveSection(ssPlugins)
	m.settings.setFocusedPane(settingsPaneDetail)
	m.overlay = overlaySettings
	m.pluginManager = pluginManagerState{}
	return m, m.loadPluginsCmd()
}

// pluginManagerOpen reports whether the plugin manager is on screen and
// taking keys, either as its own overlay or inside Settings > Plugins.
func (m Model) pluginManagerOpen() bool {
	return m.overlay == overlayPlugins || (m.overlay == overlaySettings && m.settings.activeSection == ssPlugins && m.settings.focusedPane == settingsPaneDetail)
}

// handleSettings wraps the Settings screen with plugin manager hosting: keys
// go to the manager while the Plugins detail pane is focused, and entering or
// leaving the section loads or hides the plugin views.
func (m Model) handleSettings(msg tea.Msg) (tea.Model, tea.Cmd) {
	prevSection, prevPane := m.settings.activeSection, m.settings.focusedPane
	if key, ok := msg.(tea.KeyMsg); ok && prevSection == ssPlugins && prevPane == settingsPaneDetail {
		if m.pluginManager.mode == "list" && (key.String() == "left" || key.String() == "h") && !m.pluginManager.busy {
			m.settings.setFocusedPane(settingsPaneSidebar)
			return m, m.pluginVisibilityCmd(false)
		}
		return m.handlePluginManagerKey(key)
	}
	next, cmd := m.handleSettingsScreen(msg)
	nm := next.(Model)
	switch {
	case nm.overlay == overlaySettings && nm.settings.activeSection == ssPlugins && prevSection != ssPlugins:
		nm.pluginManager = pluginManagerState{}
		cmd = tea.Batch(cmd, nm.loadPluginsCmd())
	case prevSection == ssPlugins && (nm.overlay != overlaySettings || nm.settings.activeSection != ssPlugins):
		cmd = tea.Batch(cmd, m.pluginVisibilityCmd(false))
	}
	return nm, cmd
}

func (m Model) handleSettingsScreen(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Settings previews theme changes live, but only commits them to config when the overlay finishes with Save. -allie
	prevThemeIdx := m.settings.themeIdx
	newS, cmd, done := m.settings.Update(msg, m.keys)
	m.settings = newS
	tickChanged := m.settings.themeIdx != prevThemeIdx
	_, cfgThemeIdx := ThemeByName(m.cfg.Theme)
	previewingTheme := m.settings.themeIdx != cfgThemeIdx
	if tickChanged && !done {
		m.styles = BuildStyles(MergedBuiltinThemeAtIndex(m.cfg, m.settings.themeIdx), m.cfg.Display.Density, m.cfg.Display.PaneCorners)
		if m.pluginSupervisor != nil {
			m.pluginSupervisor.Publish("theme.changed", map[string]any{"name": m.styles.Theme.Name}, "host")
		}
		if len(m.filteredArticles) > 0 {
			m.setViewportArticle(m.filteredArticles[m.articleCursor])
		}
		cmd = tea.Batch(cmd, m.termBgCmd(m.styles.Theme.Bg))
	}
	action := m.settings.takeAction()
	switch action {
	case settingsActionCheckUpdates:
		if m.previewManualUpdateUI {
			m.setStatus("preview: check updates disabled", false)
			return m, m.clearStatusCmd()
		}
		m.pendingUpdateInstall = false
		m.updateState = updateStateChecking
		m.updateErr = ""
		m.syncSettingsUpdateState()
		return m, m.checkForUpdatesCmd(true)
	case settingsActionInstallUpdate:
		if m.previewManualUpdateUI {
			m.setStatus("preview: install disabled", false)
			return m, m.clearStatusCmd()
		}
		m.pendingUpdateInstall = true
		m.updateState = updateStateChecking
		m.updateErr = ""
		m.syncSettingsUpdateState()
		return m, m.checkForUpdatesCmd(true)
	case settingsActionDismissVersion:
		return m, m.dismissAvailableUpdate()
	case settingsActionRestartAfterUpdate:
		if m.updateInstall.Restartable && m.updateInstall.ExecutablePath != "" {
			m.restartExecPath = m.updateInstall.ExecutablePath
			return m, tea.Quit
		}
		return m, nil
	case settingsActionOpenSponsor, settingsActionOpenRepo, settingsActionOpenIssues:
		if url := settingsActionURL(action); url != "" {
			return m, m.openBrowserCmd(url)
		}
		return m, nil
	case settingsActionCopyManualInstall:
		cmd := strings.TrimSpace(m.settings.update.manualCommand)
		if cmd == "" {
			return m, nil
		}
		return m, copyToClipboardCmd(cmd)
	}
	if done {
		if m.settings.shouldSave {
			previousConfig := m.cfg
			previousUnreadOnly := m.showUnreadOnly
			prevUnreadOnlyDefault := m.cfg.Display.DefaultUnreadOnly
			m.cfg = m.settings.ApplyTo(m.cfg)
			if m.cfg.Display.DefaultUnreadOnly != prevUnreadOnlyDefault {
				// Only follow the default when it actually changed in this
				// visit; otherwise a save for some unrelated setting would
				// undo whatever the user toggled with u out in the list.
				m.showUnreadOnly = m.cfg.Display.DefaultUnreadOnly
				m.applyFilter()
				m.articleCursor = clamp(m.articleCursor, 0, max(0, len(m.filteredArticles)-1))
			}
			merged, _ := MergedThemeFromConfig(m.cfg)
			m.styles = BuildStyles(merged, m.cfg.Display.Density, m.cfg.Display.PaneCorners)
			if m.pluginSupervisor != nil {
				m.pluginSupervisor.Publish("theme.changed", map[string]any{"name": m.styles.Theme.Name}, "host")
			}
			if ThemeUsesASCII(merged.Name) {
				m.spinner.Spinner = spinner.Line
			} else {
				m.spinner.Spinner = spinner.Dot
			}
			feed.SetMaxFeedBodyBytes(m.cfg.Feed.MaxBodyMiB << 20)
			m.reconcileImagesAfterSettings()
			if err := config.Save(m.cfg); err != nil {
				m.cfg = previousConfig
				m.showUnreadOnly = previousUnreadOnly
				m.setStatus("could not save settings: "+err.Error(), true)
				return m, m.clearStatusCmd()
			}
			var foldersCmd tea.Cmd
			if m.cfg.Display.RememberFolders && !previousConfig.Display.RememberFolders {
				// Nothing was saved while this was off; start from what is on screen.
				foldersCmd = m.saveCollapsedFolders()
			}
			summarizer, _ := ai.New(m.cfg.AI)
			m.summarizer = summarizer
			m.resetSourceClient()
			// Pane borders, pane headers and reading width all move the
			// content viewport's own geometry, so rebuild it at the new size
			// rather than only re-rendering the article into the old one.
			if len(m.filteredArticles) > 0 {
				m.resetContentViewportForLayout()
			} else {
				m.clearViewportArticle()
			}
			m.overlay = overlayNone
			// The reload behind a settings save is a refresh, not a
			// navigation: leave sidebarCursor alone so FeedsLoadedMsg restores
			// the same row, and queue the current article so the list cursor
			// and content scroll land back where the user left them. -allie
			if len(m.filteredArticles) > 0 {
				m.restoreArticleID = m.filteredArticles[m.articleCursor].ID
			}
			bgCmd := m.termBgCmd(m.styles.Theme.Bg)
			if m.settings.omarchyBar != m.settings.omarchyBarWas {
				return m, tea.Batch(m.loadFeedsCmd(), omarchyBarCmd(m.settings.omarchyBar), bgCmd, foldersCmd)
			}
			return m, tea.Batch(m.loadFeedsCmd(), bgCmd, foldersCmd)
		}
		m.overlay = overlayNone
		if previewingTheme {
			merged, _ := MergedThemeFromConfig(m.cfg)
			m.styles = BuildStyles(merged, m.cfg.Display.Density, m.cfg.Display.PaneCorners)
			if m.pluginSupervisor != nil {
				m.pluginSupervisor.Publish("theme.changed", map[string]any{"name": m.styles.Theme.Name}, "host")
			}
			if len(m.filteredArticles) > 0 {
				m.setViewportArticle(m.filteredArticles[m.articleCursor])
			}
			return m, m.termBgCmd(m.styles.Theme.Bg)
		}
		return m, nil
	}
	if aiMsg, ok := msg.(AIValidateDoneMsg); ok && aiMsg.Err == nil {
		m.setStatus("AI provider connection OK", false)
		cmd = tea.Batch(cmd, m.clearStatusCmd())
	}
	return m, cmd
}

func (m Model) handleSummaryKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case keyMatches(msg, m.keys.Back), keyMatches(msg, m.keys.Summary):
		m.overlay = overlayNone
		return m, nil
	case keyMatches(msg, m.keys.CopyText):
		if !m.summaryGenerating && m.summaryErr == "" && m.summaryArticle.Summary != "" {
			return m, copyToClipboardCmd(m.summaryArticle.Summary)
		}
	case keyMatches(msg, m.keys.SaveMD):
		if !m.summaryGenerating && m.summaryErr == "" && m.summaryArticle.Summary != "" {
			return m, saveSummaryMDCmd(m.summaryArticle, m.summaryArticle.Summary, m.cfg.AI.SavePath)
		}
	}
	return m, nil
}

func (m Model) handleFeedManager(msg tea.Msg) (tea.Model, tea.Cmd) {
	// The manager owns edit-mode details; the root model only syncs source data and final selection on exit. -allie
	fm := m.feedManager
	fm.syncTextInputWidthsForRightPane(feedManagerRightPaneWidth(m.width))
	newFM, cmd, exit := fm.Update(msg, m.keys)
	m.feedManager = newFM
	if exit {
		browseFeedID := m.feedManager.browseFeedID
		editable := m.feedManager.editable()
		m.overlay = overlayNone
		if browseFeedID != 0 && m.selectSidebarFeed(browseFeedID) {
			m.clearArticles()
			return m, m.loadFeedArticlesCmd(browseFeedID)
		}
		if editable {
			return m, m.loadFeedsCmd()
		}
		return m, nil
	}
	return m, cmd
}

// ── View ─────────────────────────────────────────────────────────────────────

func (m Model) View() string {
	if m.width == 0 {
		return ""
	}
	right := lipgloss.JoinVertical(lipgloss.Left,
		m.renderArticlesPane(),
		m.renderContentPane(),
	)
	main := lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderFeedsPane(),
		right,
	)
	view := lipgloss.JoinVertical(lipgloss.Left, main, m.renderStatusBar())

	if m.overlay != overlayNone {
		view = m.renderOverlay(view)
	}
	view = clampView(view, m.width, m.height, m.styles.Theme.Bg)
	out := lipgloss.NewStyle().
		Width(m.width).
		Height(m.height).
		Background(m.styles.Theme.Bg).
		Render(view)
	if m.cfg.Display.Transparent {
		out = tideui.TransparentBackground(out, m.styles.Theme.Bg)
	}

	// Append the article-image escape sequence as a zero-width suffix so it
	// rides the Bubble Tea frame: one writer, and it lands after every text
	// cell is painted so nothing overwrites the image.
	return out + m.imageFrameSequence()
}

// ── Pane renderers ────────────────────────────────────────────────────────────

func (m Model) renderFeedsPane() string {
	innerW := m.feedsPaneContentWidth()
	focused := m.focused == paneFeeds
	rows := []string{}
	if m.cfg.Display.ShowPaneHeaders {
		rows = append(rows, m.renderPaneHeader(paneFeeds, "Feeds", focused, innerW))
	}

	offset := m.sidebarScrollOffset()
	end := min(len(m.sidebarRows), offset+m.sidebarRowsVisible())
	for i := offset; i < end; i++ {
		row := m.sidebarRows[i]
		selected := i == m.sidebarCursor
		switch row.kind {
		case rowKindSaved:
			rows = append(rows, m.renderSavedRow(selected, innerW))
		case rowKindAllUnread:
			rows = append(rows, m.renderAllUnreadRow(selected, innerW))
		case rowKindFolder:
			rows = append(rows, m.renderFolderHeader(row.folderID, selected, innerW))
		case rowKindFeed:
			if feed := m.feedByID(row.feedID); feed != nil {
				rows = append(rows, m.renderSidebarFeedRow(*feed, selected, innerW))
			}
		}
	}

	if len(m.sidebarRows) == 0 {
		rows = append(rows, m.styles.FeedItem.Foreground(
			lipgloss.Color(m.styles.Theme.Dimmed),
		).Render(m.emptyFeedsHint()))
	}
	footer := fmt.Sprintf("  %d feeds", len(m.feeds))
	if len(m.folders) > 0 {
		footer = fmt.Sprintf("  %d folders%s%d feeds", len(m.folders), m.styles.InlineMidDot(), len(m.feeds))
	}
	footer = m.styles.ArticleRead.Width(innerW).Render(footer)
	bodyHeight := max(0, m.feedsPaneContentHeight()-1) // the footer owns the last line
	for viewLineCount(rows) < bodyHeight {
		rows = append(rows, m.styles.FeedItem.Width(innerW).Render(""))
	}
	rows = append(rows, footer)

	content := strings.Join(rows, "\n")
	if m.cfg.Display.ShowPaneBorders {
		return m.styles.PaneFrame(focused).
			Width(innerW).
			Height(m.feedsPaneContentHeight()).
			Render(content)
	}

	border := m.styles.FeedsPane
	if focused {
		border = border.BorderForeground(m.styles.Theme.BorderFocus)
	}
	return border.Width(innerW).Height(m.feedsPaneContentHeight()).Render(content)
}

func (m Model) renderArticlesPane() string {
	m.ensureArticleCursorVisible()
	w := m.articlesPaneWidth()
	rowW := m.articlesPaneContentWidth()
	h := m.articlesPaneContentHeight()
	articleUnread, articleRead, articleSelected, headerActive, borderColor, borderFocus := m.articleRowStyles()

	rows := []string{}
	if m.groupKey().available() {
		prefix, style := "  ", articleRead
		if m.groupSelected() {
			prefix, style = m.articleRowCursorPrefix(), articleSelected
		}
		rows = append(rows, style.UnsetPadding().Width(rowW).Render(truncate(prefix+m.styles.GroupSummaryGlyph()+" Group summary", rowW)))
	}
	visible := m.filteredArticles
	end := min(m.listOffset+m.articleRowsVisible(), len(visible))
	// Merged lists name each row's feed, capped so the title keeps most of the row.
	multiFeed := m.multiFeedSelected()
	feedTagWidth := min(18, rowW/4)
	for i := m.listOffset; i < end; i++ {
		a := visible[i]
		age := m.formatTime(a.PublishedAt)
		if multiFeed {
			age = truncate(m.feedDisplayTitle(a.FeedID), feedTagWidth) + " · " + age
		}

		if m.cfg.Display.WrapListTitles {
			rows = append(rows, m.renderWrappedArticleRow(i))
			continue
		}
		dot := m.articleRowPrefix(a.Read)
		if i == m.articleCursor && !m.groupSelected() {
			dot = m.articleRowCursorPrefix()
		}
		style := articleRead
		if !a.Read {
			style = articleUnread
		}
		style = applyArticleRowState(style, articleSelected, a.Starred, i == m.articleCursor && !m.groupSelected(), m.styles.Theme)
		left, star, right := articleRowSegments(dot, m.articleRowStar(a.Starred), unescapeDisplayText(a.Title), age, rowW)

		// Style the star as its own segment so it can carry the accent without
		// its reset stripping the rest of the row (see articleRowSegments).
		// Every segment repeats the row style, so the resets are harmless.
		if accent := starColor(m.styles.Theme); a.Starred && accent != "" && !m.styles.PlainUI {
			rows = append(rows, renderStyledArticleRow(style, accent, left, star, right, rowW))
			continue
		}
		rows = append(rows, style.Width(rowW).Render(left+star+right))
	}

	if len(m.filteredArticles) == 0 && m.articleBodyLines() > 0 {
		rows = append(rows, articleRead.Render(m.emptyArticlesHint()))
	}

	focused := m.focused == paneArticles
	// A framed pane fills its box exactly; a borderless one keeps the header
	// spanning the full pane width above the inset rows.
	paneW := w
	if m.cfg.Display.ShowPaneBorders {
		paneW = rowW
	}
	contentRows := []string{}
	if m.cfg.Display.ShowPaneHeaders {
		contentRows = append(contentRows, m.renderPaneHeaderWithAccent(paneArticles, m.articlesPaneTitle(), focused, paneW, headerActive))
	}
	contentRows = append(contentRows, rows...)
	for viewLineCount(contentRows) < h {
		contentRows = append(contentRows, articleRead.Width(rowW).Render(""))
	}
	content := strings.Join(contentRows, "\n")

	if m.cfg.Display.ShowPaneBorders {
		return m.styles.PaneFrame(focused).Width(paneW).Height(h).Render(content)
	}

	bg := m.styles.Theme.Bg
	return lipgloss.NewStyle().
		Background(bg).
		Border(lipPaneBorder(m.styles.PlainUI), false, false, true, false).
		BorderForeground(lipgloss.Color(func() string {
			if focused {
				return string(borderFocus)
			}
			return string(borderColor)
		}())).
		BorderBackground(bg).
		Width(w).Height(h).
		Render(content)
}

func (m Model) renderContentPane() string {
	w := m.contentPaneContentWidth()
	paneH := m.contentPaneOuterHeight()
	innerH := max(1, paneH-2*m.paneBorderSize())
	bodyH := m.contentBodyHeight()
	bg := m.styles.Theme.Bg

	focused := m.focused == paneContent
	searching := m.overlay == overlayContentSearch

	vpH := bodyH
	if searching {
		vpH = max(1, bodyH-1)
	}

	vp := m.viewport
	vp.Width = w
	vp.Height = vpH
	vp.Style = lipgloss.NewStyle().Background(bg)
	body := m.renderContentFocusLine(vp.View(), w, vpH, focused)
	if m.groupSelected() {
		body = m.groupViewport(w, vpH).View()
	}
	body = clampView(body, w, vpH, bg)

	content := body
	if m.cfg.Display.ShowPaneHeaders {
		content = m.renderPaneHeader(paneContent, "Content", focused, w) + "\n" + body
	}

	if searching {
		matchInfo := ""
		if len(m.contentSearchMatches) > 0 {
			matchInfo = fmt.Sprintf("  [%d/%d]", m.contentSearchIdx+1, len(m.contentSearchMatches))
		} else if m.contentSearchQuery != "" {
			matchInfo = "  [no matches]"
		}
		searchBar := m.styles.ContentBody.Width(w).Render(m.contentSearchInput.View() + matchInfo)
		content = searchBar + "\n" + body
		if m.cfg.Display.ShowPaneHeaders {
			content = m.renderPaneHeader(paneContent, "Content", focused, w) + "\n" + content
		}
	}

	if m.cfg.Display.ShowPaneBorders {
		return m.styles.PaneFrame(focused).Width(w).Height(innerH).Render(content)
	}

	inner := m.styles.ContentPane.
		Width(w).
		Height(innerH).
		Render(content)

	return lipgloss.NewStyle().
		Background(bg).
		Width(w).Height(innerH).
		Render(inner)
}

func (m Model) articlesPaneTitle() string {
	title := "Articles"
	if len(m.sidebarRows) > 0 {
		switch kind, id := m.currentSidebarSelection(); kind {
		case rowKindSaved:
			title = savedRowLabel
		case rowKindAllUnread:
			// Always unread-only, so the suffix would only repeat the name.
			return allUnreadRowLabel
		case rowKindFolder:
			title = m.folderName(id)
		}
	}
	if m.showUnreadOnly {
		title += " (unread)"
	}
	return title
}

func (m Model) renderPaneHeader(p pane, label string, focused bool, width int) string {
	return m.renderPaneHeaderWithAccent(p, label, focused, width, m.styles.PaneHeaderActive)
}

func (m Model) renderPaneHeaderWithAccent(p pane, label string, focused bool, width int, activeStyle lipgloss.Style) string {
	style := m.styles.PaneHeaderInactive
	prefix := "    "
	title := m.headerLabel(label)
	if focused {
		style = activeStyle
		prefix = "> "
	}
	hint := m.renderPaneHint(p)
	return style.Width(width).Render(renderPaneHeaderRow(prefix, title, hint, width))
}

func (m Model) renderPaneHint(p pane) string {
	var hint string
	switch p {
	case paneFeeds:
		hint = m.keyHint(m.keys.Up) + "/" + m.keyHint(m.keys.Down) + " move  " +
			m.keyHint(m.keys.Enter) + " toggle  " + m.keyHint(m.keys.Refresh) + " refresh"
	case paneArticles:
		hint = m.keyHint(m.keys.Up) + "/" + m.keyHint(m.keys.Down) + " move  " +
			m.keyHint(m.keys.MarkRead) + " read  " + m.keyHint(m.keys.ToggleStar) + " star  " +
			m.keyHint(m.keys.Search) + " search"
	case paneContent:
		progress := ""
		if m.contentLineCount > 0 {
			pct := min(100, (m.viewport.YOffset+m.viewport.Height)*100/m.contentLineCount)
			progress = fmt.Sprintf("%d%%  ", pct)
		}
		if m.selectionActive() {
			// While selecting, the pane's own keys are the only ones that matter.
			hint = progress + m.keyHint(m.keys.Up) + "/" + m.keyHint(m.keys.Down) + " extend  " +
				m.keyHint(m.keys.CopyText) + " copy  " + m.keyHint(m.keys.Back) + " cancel"
			break
		}
		hint = progress + m.keyHint(m.keys.Up) + "/" + m.keyHint(m.keys.Down) + " line  " +
			m.keyHint(m.keys.OpenBrowser) + " open  " + m.keyHint(m.keys.VisualSelect) + " select  " +
			m.keyHint(m.keys.CopyText) + " copy  " + m.keyHint(m.keys.ContentSearch) + " find  " +
			m.keyHint(m.keys.Back) + " back"
		if m.actionableLinksEnabled() && len(m.contentLinks) > 0 {
			hint += "  " + m.keyHint(m.keys.PrevLink) + "/" + m.keyHint(m.keys.NextLink) + " links"
		}
	}
	if hint == "" {
		return ""
	}
	return hint
}

func (m Model) keyHint(binding key.Binding) string {
	k := strings.TrimSpace(binding.Help().Key)
	if k == "" {
		return "?"
	}
	return k
}

// statusBarJoin concatenates status bar segments with a styled separator so gaps
// keep the status bar background (raw spaces between lipgloss blocks would not).
func (m Model) statusBarJoin(parts ...string) string {
	sep := m.styles.StatusBarJoiner.Render(m.styles.StatusBarSepText())
	var nonEmpty []string
	for _, p := range parts {
		if p != "" {
			nonEmpty = append(nonEmpty, p)
		}
	}
	if len(nonEmpty) == 0 {
		return ""
	}
	return strings.Join(nonEmpty, sep)
}

// statusBarInlineText wraps plain segments with a status bar style (no padding) so they share
// the same background as lipgloss-rendered parts when joined; raw text would otherwise show gaps.
func (m Model) statusBarInlineText(style lipgloss.Style, s string) string {
	if s == "" {
		return ""
	}
	return style.UnsetPadding().Render(s)
}

// statusBarKeyHintStrip is the global shortcuts ending with ? help.
func (m Model) statusBarKeyHintStrip() string {
	k := m.keys
	seg := func(b key.Binding) string {
		help := b.Help()
		keyStr := strings.TrimSpace(help.Key)
		desc := strings.TrimSpace(help.Desc)
		if keyStr == "" {
			keyStr = "?"
		}
		return m.styles.StatusHint.Render(keyStr + " " + desc)
	}
	return m.statusBarJoin(
		seg(k.FeedManager),
		seg(k.Settings),
		seg(k.Search),
		seg(k.Help),
	)
}

func (m Model) statusBarContextHintStrip() string {
	if m.cfg.Display.ShowPaneHeaders {
		return m.statusBarKeyHintStrip()
	}
	if m.overlay == overlayContentSearch {
		return m.statusBarJoin(
			m.statusBarInlineText(m.styles.StatusBar, "Find"),
			m.styles.StatusHint.Render("type query  enter/down next  up previous  esc exit"),
		)
	}
	parts := []string{
		m.statusBarInlineText(m.styles.StatusBar, m.focusedPaneTitle()),
		m.styles.StatusHint.Render(m.renderPaneHint(m.focused)),
	}
	if m.focused == paneFeeds {
		parts = append(parts, m.statusBarKeyHintStrip())
	}
	return m.statusBarJoin(parts...)
}

func (m Model) focusedPaneTitle() string {
	switch m.focused {
	case paneFeeds:
		return "Feeds"
	case paneArticles:
		return m.articlesPaneTitle()
	case paneContent:
		return "Content"
	default:
		return ""
	}
}

func (m Model) renderArticleContent(a db.Article) string {
	contentWidth := m.contentBodyWidth()
	bodyWidth := m.contentBodyWidth()
	titleWidth := max(1, contentWidth-m.styles.ContentTitle.GetHorizontalFrameSize())
	metaWidth := max(1, contentWidth-m.styles.ContentMeta.GetHorizontalFrameSize())
	titleText := stripEmailInvisibles(unescapeDisplayText(a.Title))
	if m.cfg.Display.WrapArticleTitle {
		titleText = ansi.Wrap(normalizeInlineSpacing(titleText), max(1, titleWidth+2), "")
	} else {
		titleText = truncate(titleText, titleWidth+2)
	}
	title := m.styles.ContentTitle.Width(contentWidth + 2).Render(titleText)
	meta := " " + m.styles.ContentMeta.Width(contentWidth).Render(truncate(a.PublishedAt.Format("Mon, 02 Jan 2006 15:04")+"  "+a.Link, metaWidth))

	content := a.Content
	if content == "" {
		content = "No content available. Press o to open in browser."
	}
	if m.cfg.Display.FilterLinks {
		content = filterLinksFromContent(content)
	}
	body := indentBlock(m.styles.ContentBody.Width(bodyWidth).Render(formatArticleBody(content, bodyWidth, m.styles.PlainUI)), 1)

	if m.actionableLinksEnabled() && len(m.contentLinks) > 0 {
		body += "\n\n" + m.renderContentLinks(bodyWidth)
	}

	// Lay the metadata block and lead image out above the body: the metadata
	// column sits beside the image when the reading column is wide enough, else
	// it stacks full-width. The graphics backend paints the image pixels into
	// the reserved cells after Bubble Tea draws the frame; the region scrolls
	// with the article.
	region := m.applyLeadLayout(a, body)

	return fillViewWidth(title+"\n"+meta+"\n\n"+region, m.contentPaneContentWidth(), m.styles.Theme.Bg)
}

// imageBodyTopLine is the 0-based line index within the Content viewport where
// the reserved image region begins: title (0), meta (1), blank (2), then body.
const imageBodyTopLine = 3

// feedDisplayTitle returns the user-facing name for a feed id. db.Feed.Title is
// already COALESCE(custom_title, title), so this is a plain lookup; "" when the
// feed is not loaded (e.g. removed mid-session).
func (m Model) feedDisplayTitle(feedID int64) string {
	if f := m.feedByID(feedID); f != nil {
		return f.Title
	}
	return ""
}

// renderArticleMeta builds the compact metadata block shown beside the lead
// image, or stacked full-width above the body when no image is drawn. Lines are
// dropped when the underlying field is empty, so the block is as short as the
// article's metadata allows. Returns "" when there is nothing to show.
func (m Model) renderArticleMeta(a db.Article, width int) string {
	if width < 8 {
		return ""
	}

	var lines []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" {
			lines = append(lines, s)
		}
	}

	add(m.feedDisplayTitle(a.FeedID))
	if a.Author != "" {
		add("By " + unescapeDisplayText(a.Author))
	}
	if words, minutes := articleReadingStats(a.Content); words > 0 {
		add(fmt.Sprintf("%d min read · %s words", minutes, groupThousands(words)))
	}
	if metaShowsUpdated(a) {
		add("Updated " + a.UpdatedAt.Format("Jan 2, 2006"))
	}

	state := "○ unread"
	if m.styles.PlainUI {
		state = "unread"
	}
	if a.Read {
		state = "● read"
		if m.styles.PlainUI {
			state = "read"
		}
	}
	if a.Starred {
		state += " · " + m.styles.StarGlyph() + " saved"
	}
	add(state)

	if len(a.Categories) > 0 {
		tags := make([]string, 0, len(a.Categories))
		for _, c := range a.Categories {
			tags = append(tags, "#"+strings.ReplaceAll(c, " ", ""))
		}
		wrapped := strings.Split(wrapWords(strings.Join(tags, " "), width), "\n")
		if len(wrapped) > 2 {
			wrapped = wrapped[:2]
			wrapped[1] = truncate(wrapped[1]+" …", width)
		}
		for _, w := range wrapped {
			add(w)
		}
	}

	if len(lines) == 0 {
		return ""
	}
	for i, ln := range lines {
		lines[i] = m.styles.ContentMeta.Width(width).Render(truncate(ln, width))
	}
	return strings.Join(lines, "\n")
}

// metaShowsUpdated reports whether an "Updated" line is worth showing: the feed
// gave an updated time and it lands on a later calendar day than publication
// (many feeds bump <updated> on every republish or set it equal to <published>).
func metaShowsUpdated(a db.Article) bool {
	if a.UpdatedAt.IsZero() || !a.UpdatedAt.After(a.PublishedAt) {
		return false
	}
	uy, um, ud := a.UpdatedAt.Date()
	py, pm, pd := a.PublishedAt.Date()
	return uy != py || um != pm || ud != pd
}

// groupThousands formats n with thin comma grouping ("1234" -> "1,234").
func groupThousands(n int) string {
	s := fmt.Sprintf("%d", n)
	if n < 1000 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// applyLeadLayout places the article metadata block and the reserved rows for
// the lead image above the body. The block is tied to the image: it only
// appears when a lead image is shown, so the plain reading view (no image,
// image disabled, or an unsupported terminal) keeps its compact header.
//
//   - Wide reading column: metadata renders in the column to the right of the
//     image, top-aligned to the reserved image band.
//   - Narrow reading column, or scrolled off the top: a full-width blank band
//     reserves the image rows, then the metadata stacks below it so it scrolls
//     into view under the image.
func (m Model) applyLeadLayout(a db.Article, body string) string {
	imageOn := m.imagesActive() && m.image.status == imgReady &&
		!m.imgHidden[m.image.articleID] && m.image.rows > 0
	if !imageOn {
		return body
	}

	rows := m.image.rows

	if m.wantMetaBeside() {
		colW := m.metaColumnWidth()
		right := m.renderArticleMeta(a, colW)
		rightLines := strings.Split(right, "\n")
		if right == "" {
			rightLines = nil
		}
		gutter := strings.Repeat(" ", 1+m.image.cols+imageMetaGutter)
		out := make([]string, rows)
		for i := 0; i < rows; i++ {
			line := gutter
			if i < len(rightLines) {
				line += rightLines[i]
			}
			out[i] = line
		}
		// Metadata longer than the image band continues full-width below it.
		var tail string
		if len(rightLines) > rows {
			tail = "\n" + indentBlock(strings.Join(rightLines[rows:], "\n"), 1)
		}
		// One blank row between the image and the article body.
		return strings.Join(out, "\n") + tail + "\n\n" + body
	}

	band := strings.Repeat("\n", rows)
	meta := m.renderArticleMeta(a, m.contentBodyWidth())
	if strings.TrimSpace(meta) == "" {
		return band + "\n" + body
	}
	return band + indentBlock(meta, 1) + "\n\n" + body
}

func (m Model) renderContentLinks(width int) string {
	lines := make([]string, 0, len(m.contentLinks)+1)
	lines = append(lines, strings.ToUpper("Links"))
	activeStyle := lipgloss.NewStyle().
		Background(m.styles.Theme.BorderFocus).
		Foreground(contrastFg(m.styles.Theme.BorderFocus)).
		Bold(true)
	for i, link := range m.contentLinks {
		prefix := "  "
		if i == m.contentLinkIdx {
			prefix = "> "
		}
		line := truncate(prefix+link, max(8, width))
		if i == m.contentLinkIdx {
			line = activeStyle.Render(line)
		}
		lines = append(lines, line)
	}
	return indentBlock(m.styles.ContentBody.Width(width).Render(strings.Join(lines, "\n")), 1)
}

func (m Model) actionableLinksEnabled() bool {
	return m.cfg.Display.ActionableLinks
}

func (m *Model) setViewportArticle(a db.Article) {
	if m.groupSelected() {
		return
	}
	previousID := m.contentArticleID
	sameArticle := m.contentArticleID == a.ID && m.contentLineCount > 0
	m.noteContentArticleForImage(a)
	m.syncContentLinks(a)
	content := m.renderArticleContent(a)
	m.contentSearchMatches = collectSearchMatches(content, m.contentSearchQuery)
	m.viewport.SetContent(content)
	m.contentArticleID = a.ID
	if previousID != a.ID && m.pluginSupervisor != nil {
		m.pluginSupervisor.Publish("article.opened", map[string]any{"article_id": a.ID}, "host")
	}
	m.contentLines = strings.Split(ansi.Strip(content), "\n")
	m.contentLineCount = len(m.contentLines)
	m.contentFocusable = articleFocusableLines(content)
	m.contentFocusLine = clamp(m.contentFocusLine, 0, max(0, m.contentLineCount-1))
	if !sameArticle {
		m.contentFocusLine = firstFocusableLine(m.contentFocusable)
		m.viewport.GotoTop()
		// A selection belongs to the article it was made in.
		m.clearContentSelection()
	}
	m.ensureContentFocusVisible()
}

func (m *Model) clearViewportArticle() {
	m.viewport.SetContent("")
	m.contentLines = nil
	m.clearContentSelection()
	m.contentLinks = nil
	m.contentLinkIdx = -1
	m.contentArticleID = 0
	m.contentFocusLine = 0
	m.contentLineCount = 0
	m.contentFocusable = nil
	m.clearContentSearch()
	m.viewport.GotoTop()
}

func (m *Model) clearContentSearch() {
	m.overlay = overlayNone
	m.contentSearchQuery = ""
	m.contentSearchMatches = nil
	m.contentSearchIdx = -1
	m.contentSearchInput.Blur()
	if a := m.currentContentArticle(); a != nil {
		m.setViewportArticle(*a)
	}
}

func (m *Model) currentContentArticle() *db.Article {
	for i := range m.filteredArticles {
		if m.filteredArticles[i].ID == m.contentArticleID {
			return &m.filteredArticles[i]
		}
	}
	return nil
}

func (m *Model) applyContentSearch() {
	q := strings.ToLower(strings.TrimSpace(m.contentSearchInput.Value()))
	m.contentSearchQuery = q
	if a := m.currentContentArticle(); a != nil {
		m.setViewportArticle(*a)
	}
	if len(m.contentSearchMatches) > 0 {
		m.contentSearchIdx = 0
		m.scrollToContentMatch(0)
	} else {
		m.contentSearchIdx = -1
	}
}

func (m *Model) cycleContentSearchMatch(delta int) {
	if len(m.contentSearchMatches) == 0 {
		return
	}
	n := len(m.contentSearchMatches)
	m.contentSearchIdx = ((m.contentSearchIdx+delta)%n + n) % n
	m.scrollToContentMatch(m.contentSearchIdx)
}

func (m *Model) scrollToContentMatch(idx int) {
	if idx < 0 || idx >= len(m.contentSearchMatches) {
		return
	}
	line := m.contentSearchMatches[idx]
	m.viewport.SetYOffset(max(0, line-m.viewport.Height/2))
}

func (m *Model) moveContentFocusLine(delta int) {
	if m.contentLineCount <= 0 {
		return
	}
	m.contentFocusLine = nextContentFocusLine(m.contentFocusLine, delta, m.contentFocusable, m.contentLineCount)
	m.ensureContentFocusVisible()
}

func (m *Model) ensureContentFocusVisible() {
	if m.contentLineCount <= 0 {
		return
	}
	bodyH := max(1, m.contentBodyHeight())
	top := m.viewport.YOffset
	bottom := top + bodyH - 1
	switch {
	case m.contentFocusLine < top:
		m.viewport.SetYOffset(m.contentFocusLine)
	case m.contentFocusLine > bottom:
		m.viewport.SetYOffset(m.contentFocusLine - bodyH + 1)
	}
}

func (m Model) renderContentFocusLine(body string, width, height int, focused bool) string {
	hasSearch := len(m.contentSearchMatches) > 0
	hasFocus := m.cfg.Display.FocusLine && focused && m.contentLineCount > 0
	hasSelection := m.selectionActive() && m.contentLineCount > 0

	if !hasSearch && !hasFocus && !hasSelection {
		return body
	}
	if width <= 0 || height <= 0 {
		return body
	}

	lines := strings.Split(body, "\n")

	styleLine := func(lineIdx int, style lipgloss.Style) {
		viewIdx := lineIdx - m.viewport.YOffset
		if viewIdx < 0 || viewIdx >= height || viewIdx >= len(lines) {
			return
		}
		l := ansi.Truncate(ansi.Strip(lines[viewIdx]), width, "")
		if pad := width - lipgloss.Width(l); pad > 0 {
			l += strings.Repeat(" ", pad)
		}
		lines[viewIdx] = style.Width(width).Render(l)
	}

	// styleSpan paints part of a line, leaving the rest of its own styling
	// alone — a character-wise selection lives inside a line, not over it.
	styleSpan := func(lineIdx, startCol, endCol int, style lipgloss.Style) {
		viewIdx := lineIdx - m.viewport.YOffset
		if viewIdx < 0 || viewIdx >= height || viewIdx >= len(lines) {
			return
		}
		runes := m.lineRunes(lineIdx)
		if startCol <= 0 && endCol >= len(runes)-1 {
			styleLine(lineIdx, style) // whole line: keep the simple path
			return
		}
		lines[viewIdx] = renderSelectedSpan(lines[viewIdx], runes, startCol, endCol, style)
	}

	if hasSearch {
		for _, matchLine := range m.contentSearchMatches {
			styleLine(matchLine, m.styles.SearchMatch)
		}
		if m.contentSearchIdx >= 0 && m.contentSearchIdx < len(m.contentSearchMatches) {
			styleLine(m.contentSearchMatches[m.contentSearchIdx], m.styles.ContentFocusLine)
		}
	}

	// The selection paints after search so a highlighted match inside it does
	// not leave a hole in the block, and instead of the focus line, which is a
	// reading highlight and would swallow a character-wise span whole.
	if hasSelection {
		startLine, _, endLine, _, _ := m.selectionSpan()
		for line := startLine; line <= endLine; line++ {
			startCol, endCol, ok := m.selectedColumns(line)
			if !ok {
				continue
			}
			styleSpan(line, startCol, endCol, m.styles.ContentFocusLine)
		}
	} else if hasFocus {
		styleLine(m.contentFocusLine, m.styles.ContentFocusLine)
	}

	return strings.Join(lines, "\n")
}

func collectSearchMatches(content, query string) []int {
	if query == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	matches := make([]int, 0)
	for i, line := range lines {
		if strings.Contains(strings.ToLower(ansi.Strip(line)), query) {
			matches = append(matches, i)
		}
	}
	return matches
}

func articleFocusableLines(content string) []bool {
	lines := strings.Split(ansi.Strip(content), "\n")
	focusable := make([]bool, len(lines))
	nonEmpty := 0
	pastHeader := false
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			if nonEmpty >= 2 {
				pastHeader = true
			}
			continue
		}
		if pastHeader {
			focusable[i] = true
		}
		nonEmpty++
	}
	return focusable
}

func firstFocusableLine(focusable []bool) int {
	for i, ok := range focusable {
		if ok {
			return i
		}
	}
	return 0
}

func nextContentFocusLine(current, delta int, focusable []bool, lineCount int) int {
	if delta == 0 || lineCount <= 0 {
		return clamp(current, 0, max(0, lineCount-1))
	}
	current = clamp(current, 0, max(0, lineCount-1))
	for next := current + delta; next >= 0 && next < lineCount; next += delta {
		if next < len(focusable) && focusable[next] {
			return next
		}
	}
	return current
}

func (m *Model) syncContentLinks(a db.Article) {
	if !m.actionableLinksEnabled() {
		m.contentLinks = nil
		m.contentLinkIdx = -1
		return
	}

	links := extractActionableLinks(a.Content, a.Link)
	if len(links) == 0 {
		m.contentLinks = nil
		m.contentLinkIdx = -1
		return
	}

	if cur, ok := m.currentContentLink(); ok {
		for i, link := range links {
			if link == cur {
				m.contentLinks = links
				m.contentLinkIdx = i
				return
			}
		}
	}

	m.contentLinks = links
	m.contentLinkIdx = 0
}

func (m *Model) stepContentLink(delta int) {
	if len(m.contentLinks) == 0 {
		m.contentLinkIdx = -1
		return
	}
	if m.contentLinkIdx < 0 {
		m.contentLinkIdx = 0
	}
	m.contentLinkIdx = (m.contentLinkIdx + delta + len(m.contentLinks)) % len(m.contentLinks)
}

func (m Model) currentContentLink() (string, bool) {
	if len(m.contentLinks) == 0 || m.contentLinkIdx < 0 || m.contentLinkIdx >= len(m.contentLinks) {
		return "", false
	}
	return m.contentLinks[m.contentLinkIdx], true
}

func (m Model) renderStatusBar() string {
	w := m.width
	updateInfoPart := m.statusUpdateInfoPart()
	updateActionPart := m.statusUpdateActionPart()
	linkPart := ""
	if m.actionableLinksEnabled() && len(m.contentLinks) > 0 {
		idx := clamp(m.contentLinkIdx, 0, len(m.contentLinks)-1) + 1
		linkPart = m.statusBarInlineText(m.styles.StatusBar, fmt.Sprintf("link %d/%d", idx, len(m.contentLinks)))
	}

	if m.statusMsg != "" {
		style := m.styles.StatusBar
		if m.statusErr {
			style = m.styles.StatusError
		}
		parts := []string{m.statusBarInlineText(style, m.statusMsg)}
		if updateInfoPart != "" && !m.statusMsgCoversUpdateState() {
			parts = append(parts, updateInfoPart)
		}
		if linkPart != "" {
			parts = append(parts, linkPart)
		}
		parts = append(parts, m.statusBarContextHintStrip())
		return style.Width(w).Render(m.statusLine(m.statusBarJoin(parts...), updateActionPart))
	}

	// Build status from current state
	sb := m.styles.StatusBar
	parts := []string{}

	if updateInfoPart != "" {
		parts = append(parts, updateInfoPart)
	}
	if linkPart != "" {
		parts = append(parts, linkPart)
	}

	if m.cfg.Display.ShowPaneHeaders && len(m.feeds) > 0 {
		f := m.selectedFeed()
		if f != nil {
			parts = append(parts, m.statusBarInlineText(sb, unescapeDisplayText(f.Title)))
			if f.UnreadCount > 0 {
				parts = append(parts, m.statusBarInlineText(sb, fmt.Sprintf("%d unread", f.UnreadCount)))
			}
			if !f.LastFetched.IsZero() && f.LastFetched.Unix() > 0 {
				parts = append(parts, m.statusBarInlineText(sb, "fetched "+m.formatTime(f.LastFetched)))
			}
		} else if folderID, ok := m.selectedFolderID(); ok {
			parts = append(parts, m.statusBarInlineText(sb, m.folderName(folderID)))
			if unread := m.folderUnreadCount(folderID); unread > 0 {
				parts = append(parts, m.statusBarInlineText(sb, fmt.Sprintf("%d unread", unread)))
			}
		}
	}

	if len(m.refreshing) > 0 {
		parts = append(parts, m.styles.StatusSpinner.Render(
			m.spinner.View()+" refreshing..."),
		)
	}

	if summarizing := m.groupStatusPart(); summarizing != "" {
		parts = append(parts, m.styles.StatusSpinner.Render(m.spinner.View()+" "+summarizing))
	}

	parts = append(parts, m.statusBarContextHintStrip())

	return m.styles.StatusBar.Width(w).Render(m.statusLine(m.statusBarJoin(parts...), updateActionPart))
}

func (m Model) statusUpdateInfoPart() string {
	switch m.updateState {
	case updateStateChecking:
		return m.styles.StatusSpinner.Render(m.spinner.View() + " checking Tide updates...")
	case updateStateAvailable:
		return ""
	case updateStateInstalled:
		if m.updateInstall.Version != "" {
			msg := "restart to use Tide " + m.updateInstall.Version
			return m.statusBarInlineText(m.styles.StatusBar, msg)
		}
	}
	return ""
}

func (m Model) statusUpdateActionPart() string {
	if !m.showAvailableUpdatePrompt() {
		return ""
	}
	if strings.TrimSpace(m.effectiveManualCommand()) != "" {
		return m.styles.StatusNotice.Render("App update available  i ignore")
	}
	return m.styles.StatusNotice.Render("App update available  U install  i ignore")
}

func (m Model) statusMsgCoversUpdateState() bool {
	msg := strings.ToLower(m.statusMsg)
	switch m.updateState {
	case updateStateChecking:
		return strings.Contains(msg, "checking update")
	case updateStateAvailable:
		return strings.Contains(msg, "app update")
	case updateStateInstalled:
		return strings.Contains(msg, "restart") || strings.Contains(msg, "tide updated to")
	default:
		return false
	}
}

func (m Model) showAvailableUpdatePrompt() bool {
	return m.updateState == updateStateAvailable && m.updateInfo.Version != "" && !m.updateDismissed
}

func (m Model) renderOverlay(base string) string {
	var box string

	switch m.overlay {
	case overlayPlugins:
		box = m.renderPluginManagementModal()
	case overlayQuitConfirm:
		quitW := 40
		qt := m.styles.Theme
		chrome := newManagerChrome(quitW, qt, m.styles.PlainUI)
		body := lipgloss.NewStyle().
			Background(chrome.baseBg).
			Foreground(chrome.text).
			Width(quitW).
			Padding(1, 2).
			Render("Exit Tide now?")
		hints := renderSoftHints(quitW, chrome,
			"y", "quit",
			"esc", "cancel",
		)
		inner := lipgloss.JoinVertical(lipgloss.Left, body, hints)
		inner = clampView(inner, quitW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, quitW, "tide", "quit", chrome)

	case overlaySearch:
		winW := min(m.width-4, 52)
		chrome := newManagerChrome(winW, m.styles.Theme, m.styles.PlainUI)
		inner := m.renderSearchOverlay(winW, chrome)
		inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, winW, "tide", "search", chrome)

	case overlayThemePicker:
		winW, winH := themePickerSize(m.width, m.height)
		box = m.renderThemePicker(winW, winH)

	case overlayFeedManager:
		winW, winH := m.feedManagerSize()
		chrome := newManagerChrome(winW, m.styles.Theme, m.styles.PlainUI)
		m.feedManager.collapsedFolders = m.collapsedFolders
		inner := m.feedManager.View(winW, winH, m.styles, m.iconsEnabled())
		inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, winW, "tide", "feeds", chrome)

	case overlayHelp:
		winW := min(m.width-6, 90)
		chrome := newManagerChrome(winW, m.styles.Theme, m.styles.PlainUI)
		m.helpVP.Style = lipgloss.NewStyle().Background(chrome.baseBg)
		footer := renderSoftHints(winW, chrome,
			"esc/?/q", "close",
			"j/k", "scroll",
		)
		inner := m.helpVP.View() + "\n\n" + footer
		inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, winW, "tide", "help", chrome)

	case overlayFetchError:
		if m.lastFetchError != nil {
			winW := min(m.width-4, 70)
			et := m.styles.Theme
			chrome := newManagerChrome(winW, et, m.styles.PlainUI)
			inner := m.renderFetchErrorOverlay(winW, chrome)
			inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
			box = renderSoftPanelBox(inner, winW, "tide", "fetch error", chrome)
		}

	case overlaySettings:
		winW := min(m.width-4, settingsOverlayMaxW)
		winH := min(m.height-4, 36)
		chrome := newManagerChrome(winW, m.styles.Theme, m.styles.PlainUI)
		st := m.settings
		st.embeddedPlugins = m.renderEmbeddedPlugins
		inner := st.View(winW, winH, chrome)
		inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, winW, "tide", "settings", chrome)

	case overlayUpdateConfirm:
		winW := min(m.width-8, 72)
		chrome := newManagerChrome(winW, m.styles.Theme, m.styles.PlainUI)
		inner := m.renderUpdateConfirmOverlay(winW, chrome)
		inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, winW, "tide", "update", chrome)

	case overlaySummary:
		winW := min(m.width-8, 76)
		winH := min(m.height-6, 20)
		chrome := newManagerChrome(winW, m.styles.Theme, m.styles.PlainUI)
		inner := m.renderSummaryOverlay(winW, winH, chrome)
		inner = clampView(inner, winW, strings.Count(inner, "\n")+1, chrome.baseBg)
		box = renderSoftPanelBox(inner, winW, "tide", "summary", chrome)
	}

	// The VT52 theme is plain ASCII, where a blended-color shadow looks wrong.
	return overlayOnBase(base, box, m.width, m.height, m.styles.Theme.Bg, m.cfg.Display.Shadow && !m.styles.PlainUI)
}

// searchResultRows is how many result rows the overlay shows at once. Each
// result occupies two lines (title, then a dim meta/snippet line).
const searchResultRows = 8

func (m Model) renderSearchOverlay(width int, chrome managerChrome) string {
	// Use the shared soft input renderer rather than styling the textinput
	// inline: it supplies the field surface and focus bar every other input in
	// the app has, and it re-pads bubbles' unstyled trailing spaces, which
	// otherwise leak the terminal background across the row.
	blank := padStyled("", width, chrome.baseBg)
	field := renderInsetControl(
		renderTextInput(m.searchInput, max(1, width-4), true, false, chrome),
		width, 2, chrome,
	)

	sections := []string{
		blank,
		field,
		blank,
		m.renderSearchStatus(width, chrome),
	}
	if rows := m.renderSearchResultRows(width, chrome); rows != "" {
		sections = append(sections, rows)
	}
	sections = append(sections, renderSoftHints(width, chrome,
		"enter", "open",
		"↑↓", "move",
		"esc", "close",
	))
	return lipgloss.JoinVertical(lipgloss.Left, sections...)
}

// renderSearchStatus is the single line under the input: hit count, an error,
// or guidance before anything has been typed.
func (m Model) renderSearchStatus(width int, chrome managerChrome) string {
	msg := ""
	fg := chrome.muted
	switch {
	case m.searchErr != "":
		msg = truncate(m.searchErr, max(1, width-4))
		fg = chrome.errorFg
	case strings.TrimSpace(m.searchInput.Value()) == "":
		msg = "matches titles and article text · is:starred to limit to starred"
	case len(m.searchResults) == 0:
		msg = "no matches"
	case len(m.searchResults) == 1:
		msg = "1 match"
	default:
		msg = fmt.Sprintf("%d matches", len(m.searchResults))
	}
	line := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(fg).Render("  " + msg)
	return padStyled(line, width, chrome.baseBg)
}

// renderSearchResultRows renders the visible window of results, two lines each:
// the title on a focus rail, then feed · age · snippet.
func (m Model) renderSearchResultRows(width int, chrome managerChrome) string {
	if len(m.searchResults) == 0 {
		return ""
	}
	start := searchScrollOffset(len(m.searchResults), m.searchResultCursor, searchResultRows)
	end := min(len(m.searchResults), start+searchResultRows)

	textW := max(1, width-2)
	lines := make([]string, 0, (end-start)*2+1)
	lines = append(lines, padStyled("", width, chrome.baseBg))

	for i := start; i < end; i++ {
		r := m.searchResults[i]
		selected := i == m.searchResultCursor

		titleFg := chrome.text
		if r.Read {
			titleFg = chrome.muted
		}
		// Same fixed 2-cell column as the article list, so saved and unsaved
		// results stay left-aligned with each other. These rows sit on the
		// overlay surface, not the pane background, so the glyph carries
		// chrome.baseBg explicitly.
		star := m.searchResultStar(r.Starred, chrome)
		title := lipgloss.NewStyle().
			Background(chrome.baseBg).
			Foreground(titleFg).
			Bold(selected).
			Render(truncate(unescapeDisplayText(r.Title), max(1, textW-1-lipgloss.Width(star))))
		title = star + title
		lines = append(lines, softRail(chrome, selected, chrome.baseBg)+padStyled(title, textW, chrome.baseBg))

		meta := r.FeedTitle
		if age := m.formatTime(r.PublishedAt); age != "" {
			meta += " · " + age
		}
		metaLine := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.muted).Render("  " + truncate(meta, max(1, textW-4)))
		if snip := renderSnippet(r.Snippet, max(1, textW-lipgloss.Width(metaLine)-4), chrome); snip != "" {
			metaLine += lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.muted).Render(" · ") + snip
		}
		lines = append(lines, padStyled(metaLine, width, chrome.baseBg))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// searchResultStar is the search overlay's counterpart to articleRowStar: the
// same fixed 2-cell column, drawn on the overlay surface instead of the pane
// background.
func (m Model) searchResultStar(starred bool, chrome managerChrome) string {
	if !starred {
		return padStyled("", 2, chrome.baseBg)
	}
	if m.styles.PlainUI {
		return lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.text).Render("* ")
	}
	accent := starColor(m.styles.Theme)
	if accent == "" {
		accent = chrome.text
	}
	return lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(accent).
		Render(m.styles.StarGlyph() + " ")
}

var snippetDelimStripper = strings.NewReplacer(db.SnippetOpen, "", db.SnippetClose, "")

// renderSnippet styles an FTS snippet, accenting the matched terms that
// SearchArticles delimited with db.SnippetOpen/db.SnippetClose.
func renderSnippet(snippet string, width int, chrome managerChrome) string {
	if snippet == "" || width <= 0 {
		return ""
	}
	snippet = strings.ReplaceAll(snippet, "\n", " ")
	normal := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.muted)
	hit := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.accent).Bold(true)

	var b strings.Builder
	used := 0
	inHit := false
	for len(snippet) > 0 && used < width {
		var chunk string
		delim := db.SnippetOpen
		if inHit {
			delim = db.SnippetClose
		}
		if idx := strings.Index(snippet, delim); idx >= 0 {
			chunk, snippet = snippet[:idx], snippet[idx+len(delim):]
		} else {
			chunk, snippet = snippet, ""
		}
		if chunk != "" {
			// Strip any unpaired delimiters: SQLite emits balanced markers, but
			// article text containing a literal STX/ETX would otherwise leak a
			// control character onto the screen.
			chunk = snippetDelimStripper.Replace(chunk)
			chunk = truncate(chunk, width-used)
			used += lipgloss.Width(chunk)
			if inHit {
				b.WriteString(hit.Render(chunk))
			} else {
				b.WriteString(normal.Render(chunk))
			}
		}
		inHit = !inHit
	}
	return b.String()
}

// searchScrollOffset keeps the cursor inside the visible result window.
func searchScrollOffset(total, cursor, height int) int {
	if total <= height || height <= 0 {
		return 0
	}
	offset := cursor - height/2
	return clamp(offset, 0, total-height)
}

func (m Model) renderSummaryOverlay(width, height int, chrome managerChrome) string {
	var bodyText string
	switch {
	case m.summaryGenerating:
		bodyText = m.spinner.View() + " Generating summary…"
	case m.summaryErr != "":
		bodyText = "Error: " + m.summaryErr
	default:
		bodyText = formatSummaryBody(m.summaryArticle.Summary, width-4, m.styles.PlainUI)
	}

	body := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(chrome.text).
		Width(width).
		Padding(1, 2).
		Render(bodyText)

	var hints string
	if !m.summaryGenerating && m.summaryErr == "" {
		provider := ""
		if m.summarizer != nil {
			prefix := "  ·  "
			if m.styles.PlainUI {
				prefix = " | "
			}
			provider = prefix + m.summarizer.ProviderName()
		}
		providerLine := lipgloss.NewStyle().
			Background(chrome.baseBg).
			Foreground(chrome.muted).
			Width(width).
			Padding(0, 2).
			Render(provider)
		hints = lipgloss.JoinVertical(lipgloss.Left,
			providerLine,
			renderSoftHints(width, chrome, "c", "copy", "M", "save .md", "esc", "close"),
		)
	} else {
		hints = renderSoftHints(width, chrome, "esc", "close")
	}

	bodyH := max(1, height-lipgloss.Height(hints))
	body = clampView(body, width, bodyH, chrome.baseBg)
	return lipgloss.JoinVertical(lipgloss.Left, body, hints)
}

func (m Model) renderUpdateConfirmOverlay(width int, chrome managerChrome) string {
	if m.updateState == updateStateInstalled {
		bodyLines := []string{"Tide updated to " + m.updateInstall.Version + "."}
		canRestart := m.updateInstall.Restartable && m.updateInstall.ExecutablePath != ""
		if canRestart {
			bodyLines = append(bodyLines, "", "Restart Tide now?")
		} else {
			bodyLines = append(bodyLines, "", "Restart Tide when you're ready.")
		}
		if shadowed := strings.TrimSpace(m.updateInstall.ShadowedPath); shadowed != "" {
			bodyLines = append(bodyLines, "", shadowed+" is still earlier on PATH.", "Remove it so Tide starts this version; see Settings > Updates.")
		}
		body := lipgloss.NewStyle().
			Background(chrome.baseBg).
			Foreground(chrome.text).
			Width(width).
			Padding(1, 2, 0, 2).
			Render(strings.Join(bodyLines, "\n"))
		if canRestart {
			return lipgloss.JoinVertical(lipgloss.Left, body, renderSoftHints(width, chrome, "enter", "restart", "esc", "close"))
		}
		return lipgloss.JoinVertical(lipgloss.Left, body, renderSoftHints(width, chrome, "enter/esc", "close"))
	}
	if m.updateInProgress() {
		verb := "Downloading"
		if m.updateState == updateStateInstalling {
			verb = "Installing"
		}
		label := fmt.Sprintf("%s Tide %s... %d%%", verb, m.updateInfo.Version, m.updateProgress)
		return lipgloss.NewStyle().
			Background(chrome.baseBg).
			Foreground(chrome.text).
			Width(width).
			Padding(1, 2).
			Render(strings.Join([]string{
				label,
				"",
				updateProgressBar(m.updateProgress, max(1, width-4), chrome),
			}, "\n"))
	}

	target, _ := os.Executable()
	bodyLines := []string{
		"Install Tide " + m.updateInfo.Version + "?",
	}
	if summary := strings.TrimSpace(m.updateInfo.Summary); summary != "" {
		bodyLines = append(bodyLines, "", "What's new: "+summary)
	}
	bodyLines = append(bodyLines,
		"",
		"Asset: "+m.updateInfo.AssetName+".tar.gz",
		"Target: "+target,
		"",
		"The update will download first, then replace the current binary if the install path is writable.",
	)
	bodyText := strings.Join(bodyLines, "\n")

	body := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(chrome.text).
		Width(width).
		Padding(1, 2, 0, 2).
		Render(bodyText)

	note := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(chrome.muted).
		Width(width).
		Padding(0, 2, 1, 2).
		Render("Also available in Settings > Updates")

	hints := renderSoftHints(width, chrome, "enter", "install", "esc", "cancel")
	return lipgloss.JoinVertical(lipgloss.Left, body, note, hints)
}

// overlayOnBase centers box over base. With shadow set, a drop shadow is
// blended into the base behind the box first.
func overlayOnBase(base, box string, width, height int, bg lipgloss.Color, shadow bool) string {
	base = clampView(base, width, height, bg)

	boxLines := strings.Split(box, "\n")
	boxH := len(boxLines)
	boxW := 0
	for _, l := range boxLines {
		if w := lipgloss.Width(l); w > boxW {
			boxW = w
		}
	}

	// Center position — matches lipgloss.Center, lipgloss.Center
	overlayX := (width - boxW) / 2
	overlayY := (height - boxH) / 2
	if overlayX < 0 {
		overlayX = 0
	}
	if overlayY < 0 {
		overlayY = 0
	}
	rightStart := overlayX + boxW

	if shadow {
		base = blendShadowRect(base, overlayX+shadowOffsetX, overlayY+shadowOffsetY, boxW, boxH, width, height, bg, shadowColor(bg))
	}

	baseLines := strings.Split(base, "\n")
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}

	result := make([]string, height)
	for y := 0; y < height; y++ {
		baseLine := baseLines[y]
		boxRow := y - overlayY
		if boxRow < 0 || boxRow >= boxH {
			result[y] = baseLine
			continue
		}
		left := ansi.Cut(baseLine, 0, overlayX)
		right := ansi.Cut(baseLine, rightStart, width)
		result[y] = left + boxLines[boxRow] + right
	}
	return strings.Join(result, "\n")
}

// ── Commands ─────────────────────────────────────────────────────────────────

func (m *Model) loadFeedsCmd() tea.Cmd {
	db := m.db
	client := m.greaderClient
	return func() tea.Msg {
		feeds, err := db.ListFeeds()
		if err != nil {
			return FeedsLoadedMsg{Err: err}
		}
		folders, err := db.ListFolders()
		if err != nil {
			return FeedsLoadedMsg{Err: err}
		}
		// A failed count only costs the Saved badge its number, so it is not
		// worth failing the whole feed load over.
		savedCount, _ := db.CountStarred()
		streams := map[int64]string{}
		if client != nil {
			remoteFeeds, remoteStreams, remoteErr := m.loadGReaderFeeds(context.Background())
			feeds = append(feeds, remoteFeeds...)
			if remoteStreams != nil {
				streams = remoteStreams
			}
			return FeedsLoadedMsg{Feeds: feeds, Folders: folders, RemoteStreams: streams, SavedCount: savedCount, Err: remoteErr}
		}
		return FeedsLoadedMsg{Feeds: feeds, Folders: folders, RemoteStreams: streams, SavedCount: savedCount}
	}
}

// runSearchCmd dispatches a library-wide search off the update loop.
//
// This is async rather than inline because measured worst case on a real
// 2k-article library is ~60ms for a common prefix like "the" — enough to be
// felt on every keystroke if it blocked the UI.
func (m *Model) runSearchCmd(query string, seq int) tea.Cmd {
	database := m.db
	unreadOnly := m.showUnreadOnly
	return func() tea.Msg {
		if database == nil {
			return SearchResultsMsg{Seq: seq, Query: query}
		}
		results, err := database.SearchArticles(query, unreadOnly, 200)
		return SearchResultsMsg{Seq: seq, Query: query, Results: results, Err: err}
	}
}

// startSearch bumps the sequence and dispatches a query for the current input,
// clearing results when the query is empty.
func (m *Model) startSearch() tea.Cmd {
	query := strings.TrimSpace(m.searchInput.Value())
	m.searchQuery = m.searchInput.Value()
	m.searchResultCursor = 0
	m.searchOffset = 0
	m.searchErr = ""
	if query == "" {
		m.searchResults = nil
		return nil
	}
	m.searchSeq++
	return m.runSearchCmd(query, m.searchSeq)
}

// closeSearch dismisses the search overlay and drops its results. It leaves
// pendingArticleID alone so a result opened on the way out still lands.
func (m *Model) closeSearch() {
	m.overlay = overlayNone
	m.searchResults = nil
	m.searchResultCursor = 0
	m.searchOffset = 0
	m.searchErr = ""
	m.searchQuery = ""
	m.searchInput.SetValue("")
	// Invalidate any query still in flight.
	m.searchSeq++
}

// openSearchResult jumps to the article behind a result: reveal and select its
// feed, then load that feed's articles and select the article once they land.
func (m *Model) openSearchResult(r db.SearchResult) tea.Cmd {
	m.overlay = overlayNone

	// The feed's folder (or Uncategorized, folder 0) may be collapsed, in which
	// case it has no sidebar row.
	var saveCmd tea.Cmd
	if m.sidebarRowForFeed(r.FeedID) < 0 {
		if feed := m.feedByID(r.FeedID); feed != nil && m.collapsedFolders[feed.FolderID] {
			m.collapsedFolders[feed.FolderID] = false
			m.rebuildSidebar()
			saveCmd = m.saveCollapsedFolders()
		}
	}
	idx := m.sidebarRowForFeed(r.FeedID)
	if idx < 0 {
		m.setStatus("feed for that result is no longer available", true)
		return m.clearStatusCmd()
	}

	m.sidebarCursor = idx
	m.pendingArticleID = r.ID
	m.articleCursor = 0
	m.listOffset = 0
	return tea.Batch(m.loadArticlesCmd(r.FeedID), saveCmd)
}

// sidebarRowForFeed returns the sidebar index of a feed row, or -1.
func (m Model) sidebarRowForFeed(feedID int64) int {
	for i, row := range m.sidebarRows {
		if row.kind == rowKindFeed && row.feedID == feedID {
			return i
		}
	}
	return -1
}

// selectPendingArticle moves the cursor to the article queued by a search
// result. Unread-only is lifted when it would hide the very article the user
// asked to open.
func (m *Model) selectPendingArticle() {
	if m.pendingArticleID == 0 {
		return
	}
	id := m.pendingArticleID
	m.pendingArticleID = 0

	if m.indexOfFilteredArticle(id) < 0 && m.showUnreadOnly {
		m.showUnreadOnly = false
		m.applyFilter()
	}
	if idx := m.indexOfFilteredArticle(id); idx >= 0 {
		m.articleCursor = idx
	}
}

// restoreArticleCursor moves the cursor back to the article queued by a
// non-navigating reload, if it is still in the filtered list. Unlike
// selectPendingArticle it leaves the unread filter as it is — the reload may be
// the one that just applied a new filter setting.
// saveConfig writes the config file, and says so in the status line when it
// cannot: a settings or theme change that silently failed to persist would
// look saved until the next launch.
func (m *Model) saveConfig() {
	if err := config.Save(m.cfg); err != nil {
		m.setStatus("could not save settings: "+err.Error(), true)
	}
}

// keepCurrentArticleAcrossReload queues the article under the cursor so the
// next load of the list puts the cursor back on it.
func (m *Model) keepCurrentArticleAcrossReload() {
	if len(m.filteredArticles) > 0 && m.restoreArticleID == 0 {
		m.restoreArticleID = m.filteredArticles[m.articleCursor].ID
	}
}

func (m *Model) restoreArticleCursor() {
	if m.restoreArticleID == 0 {
		return
	}
	id := m.restoreArticleID
	m.restoreArticleID = 0
	if idx := m.indexOfFilteredArticle(id); idx >= 0 {
		m.articleCursor = idx
	}
}

// ensureArticleCursorVisible scrolls the article list just far enough that the
// cursor sits inside the rendered window.
func (m *Model) ensureArticleCursorVisible() {
	if m.cfg.Display.WrapListTitles {
		m.listOffset = clamp(m.listOffset, 0, max(0, len(m.filteredArticles)-1))
		if m.articleCursor < m.listOffset {
			m.listOffset = m.articleCursor
		}
		budget := max(1, m.articleBodyLines())
		used := 0
		for i := m.articleCursor; i >= m.listOffset && i >= 0 && i < len(m.filteredArticles); i-- {
			used += lipgloss.Height(m.renderWrappedArticleRow(i))
			if used > budget {
				m.listOffset = min(i+1, m.articleCursor)
				break
			}
		}
		return
	}

	visible := max(1, m.articleRowsVisible())
	if m.articleCursor < m.listOffset {
		m.listOffset = m.articleCursor
	} else if m.articleCursor >= m.listOffset+visible {
		m.listOffset = m.articleCursor - visible + 1
	}
	m.listOffset = clamp(m.listOffset, 0, max(0, len(m.filteredArticles)-1))
}

// articlesLoadIsCurrent reports whether an ArticlesLoadedMsg belongs to what
// the sidebar has selected right now. Loads are async, so a result can land
// after the cursor has already moved on.
func (m Model) articlesLoadIsCurrent(msg ArticlesLoadedMsg) bool {
	if len(m.sidebarRows) == 0 {
		return false
	}
	kind, id := m.currentSidebarSelection()
	if kind != msg.Kind {
		return false
	}
	switch kind {
	case rowKindFeed:
		selected := m.selectedFeed()
		return selected != nil && selected.ID == msg.FeedID
	case rowKindFolder:
		return id == msg.FolderID
	}
	return true
}

// loadSavedArticlesCmd loads the Saved virtual feed: every starred article
// across the library, newest first.
func (m *Model) loadSavedArticlesCmd() tea.Cmd {
	database := m.db
	return func() tea.Msg {
		if database == nil {
			return ArticlesLoadedMsg{Kind: rowKindSaved}
		}
		articles, err := database.ListStarredArticles(0)
		if err != nil {
			return ArticlesLoadedMsg{Kind: rowKindSaved, Err: err}
		}
		return ArticlesLoadedMsg{Kind: rowKindSaved, Articles: articles}
	}
}

// loadMergedArticlesCmd loads the newest articles across several local feeds
// for a virtual row: All Unread, or a folder (folderID names it).
func (m *Model) loadMergedArticlesCmd(kind sidebarRowKind, folderID int64, feedIDs []int64, unreadOnly bool) tea.Cmd {
	database := m.db
	return func() tea.Msg {
		msg := ArticlesLoadedMsg{Kind: kind, FolderID: folderID}
		if database == nil {
			return msg
		}
		// For All Unread the remote feeds' unread articles join the local
		// ones; ask for them while the local query runs. If they can't be had
		// the local ones still show, unless there are none.
		type remoteResult struct {
			articles []db.Article
			err      error
		}
		var remoteCh chan remoteResult
		if kind == rowKindAllUnread {
			remoteCh = make(chan remoteResult, 1)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				articles, err := m.loadGReaderUnreadArticles(ctx)
				remoteCh <- remoteResult{articles, err}
			}()
		}
		msg.Articles, msg.Err = database.ListArticlesForFeeds(feedIDs, unreadOnly)
		if remoteCh != nil {
			remote := <-remoteCh
			if msg.Err == nil {
				if remote.err != nil && len(msg.Articles) == 0 {
					msg.Err = remote.err
				}
				msg.Articles = mergeNewestFirst(msg.Articles, remote.articles)
			}
		}
		return msg
	}
}

// localFeeds lists local (non-remote) feeds, limited to one folder when
// inFolder is set; folder 0 is the uncategorized group.
func (m Model) localFeeds(folderID int64, inFolder bool) []db.Feed {
	var feeds []db.Feed
	for _, f := range m.feeds {
		if m.isRemoteFeed(f.ID) || (inFolder && f.FolderID != folderID) {
			continue
		}
		feeds = append(feeds, f)
	}
	return feeds
}

func feedIDs(feeds []db.Feed) []int64 {
	ids := make([]int64, len(feeds))
	for i, f := range feeds {
		ids[i] = f.ID
	}
	return ids
}

// selectionLocalFeeds is the local feeds behind a virtual row: every one for
// All Unread, a folder's for a folder row. ok is false on any other row.
func (m Model) selectionLocalFeeds() (feeds []db.Feed, ok bool) {
	if len(m.sidebarRows) == 0 {
		return nil, false
	}
	switch kind, id := m.currentSidebarSelection(); kind {
	case rowKindAllUnread:
		return m.localFeeds(0, false), true
	case rowKindFolder:
		return m.localFeeds(id, true), true
	}
	return nil, false
}

// selectionArticlesCmd loads the article list for whatever the sidebar cursor
// is on, or clears the pane and returns nil when the row has none.
func (m *Model) selectionArticlesCmd() tea.Cmd {
	if len(m.sidebarRows) > 0 {
		switch kind, id := m.currentSidebarSelection(); kind {
		case rowKindSaved:
			return m.loadSavedArticlesCmd()
		case rowKindAllUnread:
			return m.loadMergedArticlesCmd(rowKindAllUnread, 0, feedIDs(m.localFeeds(0, false)), true)
		case rowKindFolder:
			return m.loadMergedArticlesCmd(rowKindFolder, id, feedIDs(m.localFeeds(id, true)), m.showUnreadOnly)
		case rowKindFeed:
			if selected := m.selectedFeed(); selected != nil {
				return m.loadFeedArticlesCmd(selected.ID)
			}
		}
	}
	m.clearArticles()
	return nil
}

// selectionIncludesFeed reports whether the selected row's article list draws
// on feedID, so a refresh of that feed should reload it.
func (m Model) selectionIncludesFeed(feedID int64) bool {
	if len(m.sidebarRows) == 0 {
		return false
	}
	switch kind, id := m.currentSidebarSelection(); kind {
	case rowKindFeed:
		selected := m.selectedFeed()
		return selected != nil && selected.ID == feedID
	case rowKindAllUnread:
		return !m.isRemoteFeed(feedID)
	case rowKindFolder:
		f := m.feedByID(feedID)
		return f != nil && f.FolderID == id && !m.isRemoteFeed(feedID)
	}
	return false
}

// multiFeedSelected reports whether the article list mixes feeds, so each row
// should name its feed.
func (m Model) multiFeedSelected() bool {
	if len(m.sidebarRows) == 0 {
		return false
	}
	kind, _ := m.currentSidebarSelection()
	return kind != rowKindFeed
}

func (m *Model) loadArticlesCmd(feedID int64) tea.Cmd {
	if m.isRemoteFeed(feedID) {
		return func() tea.Msg {
			articles, err := m.loadGReaderArticles(context.Background(), feedID)
			return ArticlesLoadedMsg{FeedID: feedID, Articles: articles, Err: err}
		}
	}
	return func() tea.Msg {
		articles, err := m.db.ListArticles(feedID)
		if err != nil {
			return ArticlesLoadedMsg{FeedID: feedID, Err: err}
		}
		return ArticlesLoadedMsg{FeedID: feedID, Articles: articles}
	}
}

// loadFeedArticlesCmd loads a feed for the article pane. With unread-only on,
// local feeds fetch just their unread rows; otherwise the whole feed is loaded
// so read articles can be shown.
func (m *Model) loadFeedArticlesCmd(feedID int64) tea.Cmd {
	if !m.showUnreadOnly || m.isRemoteFeed(feedID) {
		return m.loadArticlesCmd(feedID)
	}
	return func() tea.Msg {
		articles, err := m.db.ListUnreadArticles(feedID)
		if err != nil {
			return ArticlesLoadedMsg{FeedID: feedID, Err: err}
		}
		return ArticlesLoadedMsg{FeedID: feedID, Articles: articles}
	}
}

func (m *Model) maybeCheckForUpdatesCmd(manual bool) tea.Cmd {
	if manual {
		return m.checkForUpdatesCmd(true)
	}
	if !m.cfg.Updates.CheckOnStartup {
		return nil
	}
	// Always run the startup check when enabled: the banner is check-first and
	// does not trust cached results, so skipping here would leave the user
	// without any update signal for up to CheckIntervalHours. -allie
	return m.checkForUpdatesCmd(false)
}

// spinnerVisible reports whether any view is currently rendering the spinner;
// the TickMsg handler stops the tick loop whenever this is false. -allie
func (m Model) spinnerVisible() bool {
	return len(m.refreshing) > 0 || m.summaryGenerating || len(m.group.busy) > 0 || m.updateState == updateStateChecking
}

func (m *Model) checkForUpdatesCmd(manual bool) tea.Cmd {
	m.updateState = updateStateChecking
	updater := m.updater
	currentVersion := m.currentVersion
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		result, err := updater.Check(currentVersion)
		return UpdateCheckedMsg{Result: result, Manual: manual, Err: err}
	})
}

func (m *Model) downloadUpdateCmd(info update.ReleaseInfo) tea.Cmd {
	updater := m.updater
	return func() tea.Msg {
		asset, err := updater.Download(info)
		return UpdateDownloadedMsg{Asset: asset, Err: err}
	}
}

func (m *Model) installUpdateCmd(asset update.DownloadedAsset) tea.Cmd {
	updater := m.updater
	currentExec, _ := os.Executable()
	return func() tea.Msg {
		result, err := updater.Install(asset, currentExec)
		return UpdateInstalledMsg{Result: result, Err: err}
	}
}

const (
	updateProgressStep     = 5
	updateProgressInterval = 120 * time.Millisecond
)

func tickUpdateProgress() tea.Cmd {
	return tea.Tick(updateProgressInterval, func(time.Time) tea.Msg { return UpdateProgressTickMsg{} })
}

// updateInProgress is true while the update overlay should show the progress bar
// rather than the install prompt or a terminal state.
func (m Model) updateInProgress() bool {
	return m.updateState == updateStateDownloading || m.updateState == updateStateInstalling
}

// beginUpdateDownload opens the update overlay on the progress bar and kicks off
// the download plus the time-driven progress tick.
func (m *Model) beginUpdateDownload() tea.Cmd {
	m.overlay = overlayUpdateConfirm
	m.updateState = updateStateDownloading
	m.updateErr = ""
	m.updateProgress = 0
	m.updateInstallReady = false
	m.updateInstallErr = nil
	m.updateInstall = update.InstallResult{}
	m.syncSettingsUpdateState()
	return tea.Batch(m.downloadUpdateCmd(m.updateInfo), tickUpdateProgress())
}

// finalizeUpdateInstall closes the progress overlay and applies the real
// download/install outcome. Called once the bar has filled and the install
// result (or an error) is in hand.
func (m Model) finalizeUpdateInstall() (Model, tea.Cmd) {
	m.updateInstallReady = false
	m.downloadedUpdate = nil
	err := m.updateInstallErr
	m.updateInstallErr = nil

	if err != nil {
		m.overlay = overlayNone
		m.updateState = updateStateError
		m.updateErr = err.Error()
		m.syncSettingsUpdateState()
		m.setStatus("update failed: "+err.Error(), true)
		return m, m.clearStatusCmd()
	}
	if m.updateInstall.RequiresManual {
		m.overlay = overlayNone
		m.updateState = updateStateNeedsElevation
		m.syncSettingsUpdateState()
		m.setStatus("update downloaded; admin permission required", true)
		return m, m.clearStatusCmd()
	}
	m.updateState = updateStateInstalled
	m.updateDismissed = false
	m.cfg.Updates.DismissedVersion = ""
	m.clearCachedAvailableUpdate()
	config.Save(m.cfg) //nolint:errcheck
	m.syncSettingsUpdateState()
	if m.updateInstall.ShadowedPath != "" {
		m.setStatus("Tide updated to "+m.updateInstall.Version+m.styles.InlineMidDot()+"restart when ready"+m.styles.InlineMidDot()+"remove "+m.updateInstall.ShadowedPath+" (see Settings)", true)
	} else {
		m.setStatus("Tide updated to "+m.updateInstall.Version+m.styles.InlineMidDot()+"restart when ready", false)
	}
	return m, m.clearStatusCmd()
}

// updateProgressBar renders a fixed-width block bar for the given percentage.
func updateProgressBar(pct, width int, chrome managerChrome) string {
	width = max(1, width)
	pct = clamp(pct, 0, 100)
	filled := clamp(width*pct/100, 0, width)
	full := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.accent).Render(strings.Repeat("█", filled))
	empty := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.muted).Render(strings.Repeat("░", width-filled))
	return full + empty
}

func (m *Model) refreshFeedCmd(feedID int64, feedURL string, manual bool) tea.Cmd {
	if strings.HasPrefix(feedURL, "tide-plugin://") {
		return nil
	}
	m.refreshing[feedID] = true
	fetch := func() tea.Msg {
		f := refresh.Fetch(feedID, feedURL)
		return FeedRefreshedMsg{
			FeedID:      feedID,
			Title:       f.Title,
			Description: f.Description,
			FaviconURL:  f.FaviconURL,
			Articles:    f.Articles,
			Err:         f.Result.Err,
			Result:      f.Result,
			Manual:      manual,
		}
	}
	return tea.Batch(m.spinner.Tick, fetch)
}

func (m *Model) setArticleReadCmd(article db.Article, read, advance bool) tea.Cmd {
	database := m.db
	client := m.greaderClient
	isRemote := m.isRemoteFeed(article.FeedID)
	return func() tea.Msg {
		if isRemote {
			if client == nil {
				return ArticleReadUpdatedMsg{
					ArticleID: article.ID,
					FeedID:    article.FeedID,
					WasRead:   article.Read,
					Read:      read,
					Advance:   advance,
					Err:       fmt.Errorf("google reader source not configured"),
				}
			}
			if err := client.MarkEntryRead(context.Background(), article.GUID, read); err != nil {
				return ArticleReadUpdatedMsg{
					ArticleID: article.ID,
					FeedID:    article.FeedID,
					WasRead:   article.Read,
					Read:      read,
					Advance:   advance,
					Err:       err,
				}
			}
		} else if err := database.MarkRead(article.ID, read); err != nil {
			return ArticleReadUpdatedMsg{
				ArticleID: article.ID,
				FeedID:    article.FeedID,
				WasRead:   article.Read,
				Read:      read,
				Advance:   advance,
				Err:       err,
			}
		}
		return ArticleReadUpdatedMsg{
			ArticleID: article.ID,
			FeedID:    article.FeedID,
			WasRead:   article.Read,
			Read:      read,
			Advance:   advance,
		}
	}
}

// setArticleStarredCmd persists a save/unsave off the update loop.
func (m *Model) setArticleStarredCmd(article db.Article, starred bool) tea.Cmd {
	database := m.db
	learning := m.cfg.AI.LearningEnabled
	return func() tea.Msg {
		msg := ArticleStarUpdatedMsg{
			ArticleID:  article.ID,
			WasStarred: article.Starred,
			Starred:    starred,
		}
		if database == nil {
			msg.Err = fmt.Errorf("no database")
			return msg
		}
		if err := database.SetStarred(article.ID, starred); err != nil {
			msg.Err = err
		} else if learning || !starred {
			if err := database.RecordInterestActivity(article, "star", starred, time.Now()); err != nil {
				return tea.Batch(func() tea.Msg { return msg }, func() tea.Msg {
					return ErrMsg{Err: fmt.Errorf("article saved, but interest recording failed: %w", err)}
				})()
			}
		}
		return msg
	}
}

func (m *Model) focusedArticleChangedCmd(article db.Article) tea.Cmd {
	fetchCmd := m.maybeFetchArticleContentCmd(article)
	if !m.cfg.Display.MarkReadOnFocus || article.Read {
		return fetchCmd
	}
	readCmd := m.setArticleReadCmd(article, true, false)
	if fetchCmd == nil {
		return readCmd
	}
	return tea.Batch(fetchCmd, readCmd)
}

func (m *Model) maybeFetchArticleContentCmd(a db.Article) tea.Cmd {
	if !shouldFetchArticleContent(a) {
		return nil
	}
	return func() tea.Msg {
		content, err := feed.FetchArticleText(a.Link)
		if err != nil {
			return ArticleContentFetchedMsg{ArticleID: a.ID, Err: err}
		}
		return ArticleContentFetchedMsg{ArticleID: a.ID, Content: content}
	}
}

func (m *Model) markAllReadCmd(feedID int64) tea.Cmd {
	database := m.db
	client := m.greaderClient
	streamID := strings.TrimSpace(m.greaderStreams[feedID])
	isRemote := m.isRemoteFeed(feedID)
	return func() tea.Msg {
		if isRemote {
			if client == nil {
				return FeedsReadUpdatedMsg{Err: fmt.Errorf("google reader source not configured")}
			}
			if err := client.MarkAllRead(context.Background(), streamID); err != nil {
				return FeedsReadUpdatedMsg{Err: err}
			}
		} else if err := database.MarkAllRead(feedID); err != nil {
			return FeedsReadUpdatedMsg{Err: err}
		}
		return FeedsReadUpdatedMsg{FeedIDs: []int64{feedID}}
	}
}

func (m *Model) markFolderReadCmd(folderID int64) tea.Cmd {
	ids := make([]int64, 0)
	streamIDs := make(map[int64]string)
	for _, feed := range m.feeds {
		if feed.FolderID == folderID {
			ids = append(ids, feed.ID)
			if streamID, ok := m.greaderStreams[feed.ID]; ok {
				streamIDs[feed.ID] = streamID
			}
		}
	}
	return m.markFeedsReadCmd(ids, streamIDs)
}

// markFeedsReadCmd marks every article in feedIDs read: through the Google
// Reader source for feeds in streamIDs, in the local database otherwise.
func (m *Model) markFeedsReadCmd(feedIDs []int64, streamIDs map[int64]string) tea.Cmd {
	database := m.db
	client := m.greaderClient
	return func() tea.Msg {
		applied := make([]int64, 0, len(feedIDs))
		for _, feedID := range feedIDs {
			if streamID, ok := streamIDs[feedID]; ok {
				if client == nil {
					return FeedsReadUpdatedMsg{FeedIDs: applied, Err: fmt.Errorf("google reader source not configured")}
				}
				if err := client.MarkAllRead(context.Background(), streamID); err != nil {
					return FeedsReadUpdatedMsg{FeedIDs: applied, Err: err}
				}
			} else if err := database.MarkAllRead(feedID); err != nil {
				return FeedsReadUpdatedMsg{FeedIDs: applied, Err: err}
			}
			applied = append(applied, feedID)
		}
		return FeedsReadUpdatedMsg{FeedIDs: applied}
	}
}

func (m *Model) clearStatusCmd() tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg {
		return StatusClearMsg{}
	})
}

func (m Model) openBrowserCmd(url string) tea.Cmd {
	browser := m.cfg.Display.Browser
	database := m.db
	learning := m.cfg.AI.LearningEnabled
	var article db.Article
	if !m.groupSelected() && len(m.filteredArticles) > 0 && m.articleCursor < len(m.filteredArticles) {
		candidate := m.filteredArticles[m.articleCursor]
		if candidate.Link == url {
			article = candidate
		}
	}
	return func() tea.Msg {
		var cmd *exec.Cmd
		if browser != "" {
			cmd = exec.Command(browser, url)
		} else {
			switch runtime.GOOS {
			case "darwin":
				cmd = exec.Command("open", url)
			default:
				cmd = exec.Command("xdg-open", url)
			}
		}
		if err := cmd.Run(); err != nil {
			return ErrMsg{Err: fmt.Errorf("open browser: %w", err)}
		}
		if learning && database != nil && article.Link != "" {
			if err := database.RecordInterestActivity(article, "browser", true, time.Now()); err != nil {
				return ErrMsg{Err: fmt.Errorf("record reading interest: %w", err)}
			}
		}
		return nil
	}
}

func (m Model) openSummary() (tea.Model, tea.Cmd) {
	if len(m.filteredArticles) == 0 {
		return m, nil
	}
	a := m.filteredArticles[m.articleCursor]

	// If we already have a cached summary, show it immediately.
	if a.Summary != "" {
		m.summaryArticle = a
		m.summaryGenerating = false
		m.summaryErr = ""
		m.overlay = overlaySummary
		return m, nil
	}

	// No AI provider configured — prompt the user to set one up.
	if m.summarizer == nil {
		m.setStatus("AI not configured — press S to open settings", false)
		return m, m.clearStatusCmd()
	}

	m.summaryArticle = a
	m.summaryGenerating = true
	m.summaryErr = ""
	m.overlay = overlaySummary
	return m, tea.Batch(m.spinner.Tick, m.aiSummarizeCmd(a))
}

func (m *Model) aiSummarizeCmd(a db.Article) tea.Cmd {
	summarizer := m.summarizer
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		summary, err := summarizer.Summarize(ctx, a.Title, a.Content)
		return AISummaryFetchedMsg{ArticleID: a.ID, Summary: summary, Err: err}
	}
}

func copyToClipboardCmd(text string) tea.Cmd {
	return func() tea.Msg {
		candidates := [][]string{
			{"wl-copy"},
			{"xclip", "-selection", "clipboard"},
			{"xsel", "--clipboard", "--input"},
			{"pbcopy"},
		}
		for _, args := range candidates {
			path, err := exec.LookPath(args[0])
			if err != nil {
				continue
			}
			cmd := exec.Command(path, args[1:]...)
			cmd.Stdin = strings.NewReader(text)
			if err := cmd.Run(); err == nil {
				return ClipboardCopiedMsg{}
			}
		}
		return ClipboardCopiedMsg{Err: fmt.Errorf("no clipboard tool found (wl-copy/xclip/xsel/pbcopy)")}
	}
}

func saveSummaryMDCmd(a db.Article, summary, savePath string) tea.Cmd {
	return func() tea.Msg {
		if savePath == "" {
			savePath = "~/"
		}
		if strings.HasPrefix(savePath, "~/") {
			home, _ := os.UserHomeDir()
			savePath = filepath.Join(home, savePath[2:])
		}
		if err := os.MkdirAll(savePath, 0o755); err != nil {
			return SummarySavedMsg{Err: err}
		}

		filename := summaryFilename(a.Title)
		fullPath := filepath.Join(savePath, filename)

		content := fmt.Sprintf("# %s\n\n**Source:** %s\n**Published:** %s\n\n---\n\n%s\n",
			a.Title,
			a.Link,
			a.PublishedAt.Format("Mon, 02 Jan 2006"),
			summary,
		)
		if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
			return SummarySavedMsg{Err: err}
		}
		return SummarySavedMsg{Path: fullPath}
	}
}

func summaryFilename(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case unicode.IsSpace(r) || r == '-':
			if b.Len() > 0 {
				s := b.String()
				if s[len(s)-1] != '-' {
					b.WriteByte('-')
				}
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "summary"
	}
	if len(s) > 50 {
		s = s[:50]
	}
	return s + ".md"
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// rebuildSidebar projects feeds and folders into rows, then pins the virtual
// rows on top. Virtual rows are added here rather than inside buildSidebarRows
// so that function stays a pure view of the real feed tree.
func (m *Model) rebuildSidebar() {
	rows := []sidebarRow{{kind: rowKindSaved}, {kind: rowKindAllUnread}}
	rows = append(rows, buildSidebarRows(m.feeds, m.folders, m.collapsedFolders, true)...)
	m.sidebarRows = rows
	m.sidebarCursor = clamp(m.sidebarCursor, 0, max(0, len(m.sidebarRows)-1))
}

// savedSelected reports whether the sidebar cursor is on the Saved virtual
// feed. Callers must check this wherever they would otherwise conclude from a
// nil selectedFeed() that nothing is selected.
func (m Model) savedSelected() bool {
	if m.sidebarCursor < 0 || m.sidebarCursor >= len(m.sidebarRows) {
		return false
	}
	return m.sidebarRows[m.sidebarCursor].kind == rowKindSaved
}

func buildSidebarRows(feeds []db.Feed, folders []db.Folder, collapsedFolders map[int64]bool, showUncategorized bool) []sidebarRow {
	if len(folders) == 0 {
		rows := make([]sidebarRow, 0, len(feeds))
		for _, feed := range feeds {
			rows = append(rows, sidebarRow{kind: rowKindFeed, feedID: feed.ID})
		}
		return rows
	}

	byFolder := make(map[int64][]int64)
	for _, feed := range feeds {
		byFolder[feed.FolderID] = append(byFolder[feed.FolderID], feed.ID)
	}

	rows := make([]sidebarRow, 0, len(feeds)+len(folders)+1)
	for _, folder := range folders {
		rows = append(rows, sidebarRow{kind: rowKindFolder, folderID: folder.ID})
		if collapsedFolders[folder.ID] {
			continue
		}
		for _, feedID := range byFolder[folder.ID] {
			rows = append(rows, sidebarRow{kind: rowKindFeed, feedID: feedID})
		}
	}
	if uncategorized := byFolder[0]; len(uncategorized) > 0 {
		if showUncategorized {
			rows = append(rows, sidebarRow{kind: rowKindFolder, folderID: 0})
			if collapsedFolders[0] {
				return rows
			}
		}
		for _, feedID := range uncategorized {
			rows = append(rows, sidebarRow{kind: rowKindFeed, feedID: feedID})
		}
	}
	return rows
}

func (m Model) newFeedManager() FeedManager {
	fm := NewFeedManagerWithSource(m.db, m.cfg.Source)
	fm.summaryAvailable = m.summarizer != nil
	fm.summaryCoverages = m.summaryCoverages
	fm.muteKeywords = m.cfg.Feed.MuteKeywords
	fm.setData(m.feeds, m.folders)
	if feed := m.selectedFeed(); feed != nil {
		fm.selectFeed(feed.ID)
	} else if folderID, ok := m.selectedFolderID(); ok {
		if folderID >= 0 {
			fm.selectFolder(folderID)
		}
	}
	fm.mode = fmList
	fm.paneFocus = fmPaneList
	fm.remoteSettingsEdit = false
	fm.blurEditInputs()
	return fm
}

func (m *Model) selectSidebarFeed(feedID int64) bool {
	for i, row := range m.sidebarRows {
		if row.kind == rowKindFeed && row.feedID == feedID {
			m.sidebarCursor = i
			return true
		}
	}
	return false
}

func (m *Model) clearArticles() {
	m.articles = nil
	m.filteredArticles = nil
	m.articleCursor = 0
	m.listOffset = 0
	m.clearViewportArticle()
}

// effectiveManualCommand is the command shown in Settings (real install result, or suggested script when an update is available but the install path is not writable).
func (m Model) effectiveManualCommand() string {
	if s := strings.TrimSpace(m.updateInstall.ManualCommand); s != "" {
		return s
	}
	if m.updateDismissed {
		return ""
	}
	v := strings.TrimSpace(m.updateInfo.Version)
	if v == "" {
		return ""
	}
	if !update.IsNewerVersion(v, m.currentVersion) {
		return ""
	}
	command, err := update.SuggestedInstallCommand()
	if err != nil || command == "" {
		return ""
	}
	return command
}

// settingsStorageState reads the database's current size for the Feeds section.
// It is sampled when Settings opens rather than watched: it is a display line,
// and a COUNT on every frame would not earn its keep.
func (m Model) settingsStorageState() settingsStorageState {
	if m.db == nil {
		return settingsStorageState{}
	}
	count, err := m.db.ArticleCount()
	if err != nil {
		return settingsStorageState{}
	}
	return settingsStorageState{articles: count, bytes: m.db.FileSize()}
}

func (m Model) settingsUpdateState() settingsUpdateState {
	lastChecked := time.Time{}
	if m.cfg.Updates.LastCheckedUnix > 0 {
		lastChecked = time.Unix(m.cfg.Updates.LastCheckedUnix, 0)
	}
	return settingsUpdateState{
		currentVersion:   m.currentVersion,
		state:            m.updateState,
		latestVersion:    m.updateInfo.Version,
		latestIsFresh:    m.updateInfoFresh,
		publishedAt:      m.updateInfo.PublishedAt,
		lastChecked:      lastChecked,
		err:              m.updateErr,
		dismissed:        m.updateDismissed,
		manualCommand:    m.effectiveManualCommand(),
		restartable:      m.updateInstall.Restartable,
		installedVersion: m.updateInstall.Version,
		shadowCommand:    m.updateInstall.ShadowedCommand,
		shadowPath:       m.updateInstall.ShadowedPath,
	}
}

func (m *Model) syncSettingsUpdateState() {
	m.settings.setUpdateState(m.settingsUpdateState())
}

func (m *Model) applyManualUpdatePreview() {
	pub := time.Date(2026, 4, 12, 0, 0, 0, 0, time.UTC)
	now := time.Now()
	m.currentVersion = "v0.0.38"
	m.updateState = updateStateNeedsElevation
	m.updateInfo = update.ReleaseInfo{
		Version:     "v0.0.39",
		PublishedAt: pub,
		Summary:     "## Tide v0.0.39",
	}
	m.updateInfoFresh = true
	m.updateErr = ""
	m.updateDismissed = false
	m.pendingUpdateInstall = false
	m.downloadedUpdate = nil
	m.updateInstall = update.InstallResult{
		RequiresManual: true,
		ManualCommand:  update.SuggestedManualInstallScript,
	}
	m.cfg.Updates.LastCheckedUnix = now.Unix()
	m.settings = newSettings(m.cfg, m.settingsUpdateState())
	m.settings.learningDB = m.db
	m.settings.setStorageState(m.settingsStorageState())
	m.settings.setFocusedPane(settingsPaneDetail)
	m.settings.setActiveSection(ssUpdates)
	m.settings.setFocusedField(sfUpdateManualCommand)
	m.overlay = overlaySettings
}

func (m *Model) dismissAvailableUpdate() tea.Cmd {
	if m.previewManualUpdateUI {
		m.setStatus("preview: dismiss ignored (not saved)", false)
		return m.clearStatusCmd()
	}
	if m.updateInfo.Version == "" {
		return nil
	}
	m.cfg.Updates.DismissedVersion = m.updateInfo.Version
	config.Save(m.cfg) //nolint:errcheck
	m.updateDismissed = true
	m.syncSettingsUpdateState()
	m.setStatus("Tide update "+m.updateInfo.Version+" dismissed", false)
	return m.clearStatusCmd()
}

func (m *Model) restoreCachedUpdateState() {
	// Banner is check-first: we never surface an update banner from cached config
	// alone, only after a live GitHub check in this session. Clear any stale
	// cached "available_*" values so they cannot resurface. -allie
	m.clearCachedAvailableUpdate()
}

func (m *Model) clearCachedAvailableUpdate() {
	m.cfg.Updates.AvailableVersion = ""
	m.cfg.Updates.AvailableSummary = ""
	m.cfg.Updates.AvailablePublished = 0
}

func (m Model) currentSidebarSelection() (sidebarRowKind, int64) {
	if m.sidebarCursor < 0 || m.sidebarCursor >= len(m.sidebarRows) {
		return rowKindFeed, 0
	}
	row := m.sidebarRows[m.sidebarCursor]
	switch row.kind {
	case rowKindFolder:
		return rowKindFolder, row.folderID
	case rowKindSaved, rowKindAllUnread:
		return row.kind, 0
	}
	return rowKindFeed, row.feedID
}

func (m Model) selectedFeed() *db.Feed {
	if m.sidebarCursor < 0 || m.sidebarCursor >= len(m.sidebarRows) {
		return nil
	}
	row := m.sidebarRows[m.sidebarCursor]
	if row.kind != rowKindFeed {
		return nil
	}
	return m.feedByID(row.feedID)
}

func (m Model) selectedFolderID() (int64, bool) {
	if m.sidebarCursor < 0 || m.sidebarCursor >= len(m.sidebarRows) {
		return 0, false
	}
	row := m.sidebarRows[m.sidebarCursor]
	if row.kind != rowKindFolder {
		return 0, false
	}
	return row.folderID, true
}

func (m Model) feedByID(feedID int64) *db.Feed {
	for i := range m.feeds {
		if m.feeds[i].ID == feedID {
			return &m.feeds[i]
		}
	}
	return nil
}

func (m *Model) adjustFeedUnreadCount(feedID int64, delta int64) {
	for i := range m.feeds {
		if m.feeds[i].ID == feedID {
			m.feeds[i].UnreadCount = max(0, m.feeds[i].UnreadCount+delta)
			return
		}
	}
}

func (m *Model) markFeedsReadInMemory(feedIDs []int64) {
	if len(feedIDs) == 0 {
		return
	}

	feedSet := make(map[int64]struct{}, len(feedIDs))
	for _, feedID := range feedIDs {
		feedSet[feedID] = struct{}{}
		for i := range m.feeds {
			if m.feeds[i].ID == feedID {
				m.feeds[i].UnreadCount = 0
				break
			}
		}
	}

	changedArticles := false
	for i := range m.articles {
		if _, ok := feedSet[m.articles[i].FeedID]; ok && !m.articles[i].Read {
			m.articles[i].Read = true
			changedArticles = true
		}
	}
	if !changedArticles {
		return
	}

	m.applyFilter()
	if len(m.filteredArticles) == 0 {
		m.articleCursor = 0
		m.listOffset = 0
		m.clearViewportArticle()
		return
	}
	m.articleCursor = clamp(m.articleCursor, 0, max(0, len(m.filteredArticles)-1))
	maxOffset := max(0, len(m.filteredArticles)-1)
	m.listOffset = clamp(m.listOffset, 0, maxOffset)
	m.setViewportArticle(m.filteredArticles[m.articleCursor])
}

func (m Model) folderName(folderID int64) string {
	if folderID == 0 {
		return "Uncategorized"
	}
	for _, folder := range m.folders {
		if folder.ID == folderID {
			return unescapeDisplayText(folder.Name)
		}
	}
	return "Folder"
}

func (m Model) folderColor(folderID int64) lipgloss.Color {
	if folderID == 0 {
		return ""
	}
	if config.IsRetroTerminalTheme(string(m.styles.Theme.Name)) {
		return ""
	}
	for _, folder := range m.folders {
		if folder.ID == folderID && folder.Color != "" {
			return lipgloss.Color(folder.Color)
		}
	}
	return ""
}

func (m Model) selectedFeedFolderColor() lipgloss.Color {
	if feed := m.selectedFeed(); feed != nil {
		return m.folderColor(feed.FolderID)
	}
	return ""
}

func (m Model) folderUnreadCount(folderID int64) int64 {
	var total int64
	for _, feed := range m.feeds {
		if feed.FolderID == folderID {
			total += feed.UnreadCount
		}
	}
	return total
}

func (m Model) folderHeaderStyle(folderID int64, selected bool) lipgloss.Style {
	accent := m.folderColor(folderID)
	// Saved is a top-level navigation item, so its folder glyph and label need
	// the normal readable sidebar text color rather than the low-contrast dimmed
	// folder-header color.
	style := m.styles.FeedItem.Foreground(
		readableText(m.styles.Theme.Fg, m.styles.Theme.Bg, 7),
	).Bold(true)
	if accent != "" {
		style = style.Foreground(accentReadableOn(accent, m.styles.Theme.Bg, 3))
	}
	if selected {
		style = m.sidebarSelectedStyle(accent).Bold(true)
	}
	return style
}

func (m Model) folderBadgeStyle(folderID int64, selected bool) lipgloss.Style {
	accent := m.folderColor(folderID)
	if selected {
		return m.sidebarSelectedBadgeStyle(accent)
	}
	if accent == "" {
		return m.styles.UnreadBadge
	}
	return m.styles.UnreadBadge.Foreground(accentReadableOn(accent, m.styles.Theme.Bg, 3))
}

func (m Model) feedAccentStyle(feed db.Feed, selected bool) lipgloss.Style {
	style := m.styles.FeedItem
	accent := m.folderColor(feed.FolderID)
	if accent != "" {
		style = style.Foreground(accentReadableOn(accent, m.styles.Theme.Bg, 3))
	}
	if selected {
		style = m.sidebarSelectedStyle(accent)
	}
	return style
}

func (m Model) feedBadgeStyle(feed db.Feed, selected bool) lipgloss.Style {
	accent := m.folderColor(feed.FolderID)
	if selected {
		return m.sidebarSelectedBadgeStyle(accent)
	}
	if accent == "" {
		return m.styles.UnreadBadge
	}
	return m.styles.UnreadBadge.Foreground(accentReadableOn(accent, m.styles.Theme.Bg, 3))
}

func (m Model) sidebarSelectedStyle(accent lipgloss.Color) lipgloss.Style {
	if m.focused == paneFeeds {
		if accent != "" {
			return m.styles.FeedItemSelectedFocused.
				Background(accent).
				Foreground(readableText(m.styles.Theme.Fg, accent, 4.5))
		}
		return m.styles.FeedItemSelectedFocused
	}

	style := m.styles.FeedItemSelectedUnfocused
	if accent != "" {
		bg := terminalColorAsColor(style.GetBackground())
		style = style.Foreground(accentReadableOn(accent, bg, 3))
	}
	return style
}

func (m Model) sidebarSelectedBadgeStyle(accent lipgloss.Color) lipgloss.Style {
	style := m.sidebarSelectedStyle(accent)
	return m.styles.UnreadBadge.Foreground(terminalColorAsColor(style.GetForeground()))
}

func terminalColorAsColor(c lipgloss.TerminalColor) lipgloss.Color {
	if c == nil {
		return ""
	}
	return lipgloss.Color(fmt.Sprint(c))
}

func (m Model) articleRowStyles() (lipgloss.Style, lipgloss.Style, lipgloss.Style, lipgloss.Style, lipgloss.Color, lipgloss.Color) {
	accent := m.selectedFeedFolderColor()
	unread := m.styles.ArticleUnread
	read := m.styles.ArticleRead
	selected := m.styles.ArticleSelected
	headerActive := m.styles.PaneHeaderActive
	border := m.styles.Theme.Border
	borderFocus := m.styles.Theme.BorderFocus
	if accent != "" {
		leg := accentReadableOn(accent, m.styles.Theme.Bg, 3)
		unread = unread.Foreground(leg)
		selected = selected.Foreground(leg)
		headerActive = headerActive.
			Background(accent).
			Foreground(readableText(m.styles.Theme.Fg, accent, 4.5))
		borderFocus = accent
	}
	return unread, read, selected, headerActive, border, borderFocus
}

func (m *Model) toggleSelectedFolder() bool {
	folderID, ok := m.selectedFolderID()
	if !ok {
		return false
	}
	m.collapsedFolders[folderID] = !m.collapsedFolders[folderID]
	m.rebuildSidebar()
	for i, row := range m.sidebarRows {
		if row.kind == rowKindFolder && row.folderID == folderID {
			m.sidebarCursor = i
			break
		}
	}
	return true
}

// saveCollapsedFolders stores which folders are collapsed, when Settings asks
// to remember them. Saving on each change, not on exit, survives a crash, and
// saving here rather than in a command keeps quick toggles in order.
func (m *Model) saveCollapsedFolders() tea.Cmd {
	if m.db == nil || !m.cfg.Display.RememberFolders {
		return nil
	}
	if err := m.db.SaveCollapsedFolders(m.collapsedFolders); err != nil {
		m.setStatus("could not save collapsed folders: "+err.Error(), true)
		return m.clearStatusCmd()
	}
	return nil
}

// applyFilter projects the loaded article slice for the article pane.
//
// Search is no longer part of this: it is a library-wide FTS query surfaced in
// its own results view (see startSearch/openSearchResult), not an in-place
// title filter over the current feed's loaded rows.
func (m *Model) applyFilter() {
	if !m.showUnreadOnly {
		m.filteredArticles = m.articles
		return
	}
	filtered := make([]db.Article, 0, len(m.articles))
	for _, a := range m.articles {
		if a.Read {
			continue
		}
		filtered = append(filtered, a)
	}
	m.filteredArticles = filtered
}

func (m Model) indexOfFilteredArticle(articleID int64) int {
	for i := range m.filteredArticles {
		if m.filteredArticles[i].ID == articleID {
			return i
		}
	}
	return -1
}

func (m *Model) setStatus(msg string, isErr bool) {
	m.statusMsg = msg
	m.statusErr = isErr
}

func (m Model) renderFetchErrorOverlay(w int, chrome managerChrome) string {
	r := m.lastFetchError
	if r == nil {
		return ""
	}

	textW := max(1, w-4)
	bg := chrome.baseBg
	surf := chrome.surfaceBg
	accent := chrome.accent
	muted := chrome.muted
	text := chrome.text

	label := func(s string) string {
		return lipgloss.NewStyle().Background(bg).Foreground(muted).Width(14).Render(s)
	}
	val := func(s string) string {
		return lipgloss.NewStyle().Background(bg).Foreground(text).Render(s)
	}
	accentLine := func(s string) string {
		return lipgloss.NewStyle().Background(bg).Foreground(accent).Bold(true).Render(s)
	}
	row := func(k, v string) string {
		return lipgloss.NewStyle().Background(bg).Width(textW).
			Render(label(k) + val(v))
	}

	// Title line
	title := accentLine(r.FriendlyMessage())

	// Detail rows
	rows := []string{""}
	if r.StatusCode != 0 {
		rows = append(rows, row("Status:", fmt.Sprintf("%d", r.StatusCode)))
	}
	if r.ContentType != "" {
		ct := r.ContentType
		if len(ct) > textW-16 {
			ct = ct[:textW-16]
		}
		rows = append(rows, row("Content-Type:", ct))
	}
	origURL := r.OriginalURL
	if len(origURL) > textW-16 {
		origURL = "…" + origURL[len(origURL)-(textW-17):]
	}
	rows = append(rows, row("Original URL:", origURL))
	if r.FinalURL != r.OriginalURL {
		finalURL := r.FinalURL
		if len(finalURL) > textW-16 {
			finalURL = "…" + finalURL[len(finalURL)-(textW-17):]
		}
		rows = append(rows, row("Final URL:", finalURL))
	}

	// Redirect chain
	if len(r.RedirectChain) > 1 {
		rows = append(rows, "")
		rows = append(rows, lipgloss.NewStyle().Background(bg).Foreground(muted).
			Render(fmt.Sprintf("Redirects (%d):", len(r.RedirectChain)-1)))
		for _, u := range r.RedirectChain {
			display := u
			if len(display) > textW-4 {
				display = "…" + display[len(display)-(textW-5):]
			}
			rows = append(rows, lipgloss.NewStyle().Background(bg).Foreground(text).
				Render("  → "+display))
		}
	}

	// Snippet
	if r.Snippet != "" {
		rows = append(rows, "")
		rows = append(rows, lipgloss.NewStyle().Background(bg).Foreground(muted).Render("Preview:"))
		snip := strings.ReplaceAll(r.Snippet, "\n", " ")
		snip = strings.Join(strings.Fields(snip), " ")
		if len(snip) > textW-2 {
			snip = snip[:textW-2] + "…"
		}
		rows = append(rows, lipgloss.NewStyle().Background(surf).Foreground(text).
			Width(textW).Padding(0, 1).Render(snip))
	}

	if r.SuggestURLUpdate {
		rows = append(rows, "")
		rows = append(rows, lipgloss.NewStyle().Background(bg).Foreground(accent).
			Render("↳ Feed permanently moved to new URL"))
	}
	hints := renderSoftHints(w, chrome, "esc", "dismiss")

	body := lipgloss.NewStyle().Background(bg).Width(w).Padding(0, 2).
		Render(lipgloss.JoinVertical(lipgloss.Left, title, strings.Join(rows, "\n")))

	return lipgloss.JoinVertical(lipgloss.Left, body, hints)
}

func shouldFetchArticleContent(a db.Article) bool {
	content := strings.TrimSpace(a.Content)
	if a.Link == "" {
		return false
	}
	if len(content) >= 500 && strings.Count(content, "\n") >= 3 {
		return false
	}
	return true
}

func keyMatches(msg tea.KeyMsg, bindings ...key.Binding) bool {
	for _, b := range bindings {
		if key.Matches(msg, b) {
			return true
		}
	}
	return false
}

func truncate(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	if maxW <= 1 {
		return ansi.Truncate(s, maxW, "")
	}
	return ansi.Truncate(s, maxW, "…")
}

func (m Model) formatTime(t time.Time) string {
	switch m.cfg.Display.DateFormat {
	case "absolute":
		return t.Format("Jan 2, 2006")
	case "none":
		return ""
	default:
		return relativeTime(t)
	}
}

func relativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d < 4*7*24*time.Hour:
		return fmt.Sprintf("%dw", int(d.Hours()/(24*7)))
	default:
		return t.Format("Jan 2")
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// statusBarSpaceFill renders spaces with the status bar background for pads and gaps
// (raw spaces would show the terminal default behind lipgloss segments).
func (m Model) statusBarSpaceFill(n int) string {
	if n <= 0 {
		return ""
	}
	return m.styles.StatusBarJoiner.Render(strings.Repeat(" ", n))
}

func (m Model) padRightWithStatusBarBG(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) >= width {
		return s
	}
	return s + m.statusBarSpaceFill(width-lipgloss.Width(s))
}

func (m Model) statusLine(left, right string) string {
	maxW := max(0, m.width-4) // leave room for status bar padding
	left = strings.ReplaceAll(left, "\n", " ")
	right = strings.ReplaceAll(right, "\n", " ")
	if right == "" {
		return truncate(left, maxW)
	}

	right = truncate(right, maxW)
	rightW := lipgloss.Width(right)
	if rightW >= maxW {
		return right
	}
	if left == "" {
		return m.statusBarSpaceFill(maxW-rightW) + right
	}

	const gap = 2
	leftW := maxW - rightW - gap
	if leftW <= 0 {
		return right
	}

	left = truncate(left, leftW)
	return m.padRightWithStatusBarBG(left, leftW) + m.statusBarSpaceFill(gap) + right
}

// pausedMarker tags a feed or folder whose background refresh is paused. It
// rides in the badge slot so a long title cannot truncate it away.
const pausedMarker = "paused"

func joinBadge(mark, badge string) string {
	if badge == "" {
		return mark
	}
	return mark + " " + badge
}

func (m Model) folderPaused(folderID int64) bool {
	for _, folder := range m.folders {
		if folder.ID == folderID {
			return folder.Paused
		}
	}
	return false
}

func renderFeedRow(prefix, title, badge string, width int) string {
	prefixW := lipgloss.Width(prefix)
	badgeW := lipgloss.Width(badge)
	gapW := 0
	if badge != "" {
		gapW = 1
	}
	title = stripEmailInvisibles(title)
	nameW := max(0, width-prefixW-badgeW-gapW)
	name := truncate(title, nameW)
	row := prefix + padRight(name, nameW)
	if badge != "" {
		row += " " + badge
	}
	return padRight(row, width)
}

func renderPaneHeaderRow(prefix, title, hint string, width int) string {
	base := prefix + title
	baseW := lipgloss.Width(base)
	if width <= 0 {
		return ""
	}
	if hint == "" || baseW >= width {
		return padRight(truncate(base, width), width)
	}

	hintMax := max(0, width-baseW-1)
	if hintMax == 0 {
		return padRight(truncate(base, width), width)
	}
	hint = truncate(hint, hintMax)
	spaceW := max(1, width-baseW-lipgloss.Width(hint))
	return base + strings.Repeat(" ", spaceW) + hint
}

func folderDisplayLabel(name string, collapsed, icons bool) string {
	if !icons {
		return name
	}
	if collapsed {
		return "󰉖 " + name
	}
	return "󰉋 " + name
}

func feedDisplayLabel(name string, icons bool) string {
	if !icons {
		return name
	}
	return "\U000f046b " + name
}

// savedRowLabel is the sidebar caption for the Saved virtual feed.
const savedRowLabel = "Saved"

const allUnreadRowLabel = "All Unread"

// renderSavedRow draws the Saved virtual feed. It sits at folder level rather
// than feed level — it is not inside any folder — so it borrows the folder
// header's shape, with no accent colour since it has no folder behind it.
// renderAllUnreadRow draws the All Unread virtual row in the Saved row's
// style, aligned under its label, with the local unread total as its badge.
func (m Model) renderAllUnreadRow(selected bool, width int) string {
	prefix := strings.Repeat(" ", lipgloss.Width(m.styles.StarGlyph())+1)
	label := folderDisplayLabel(allUnreadRowLabel, false, m.iconsEnabled())

	badge := ""
	badgeStyle := m.styles.UnreadBadge
	if selected {
		badgeStyle = m.sidebarSelectedBadgeStyle("")
	}
	if n := m.localUnreadCount(); n > 0 {
		badge = badgeStyle.Render(fmt.Sprintf("(%d)", n))
	}

	style := m.styles.FeedItem.Foreground(lipgloss.Color(m.styles.Theme.Dimmed)).Bold(true)
	if selected {
		style = m.sidebarSelectedStyle("").Bold(true)
	}
	rowBg := terminalColorAsColor(style.GetBackground())
	if rowBg == "" {
		rowBg = m.styles.Theme.Bg
	}
	style = style.Foreground(contrastFg(rowBg))
	return style.Width(width).Render(renderFeedRow(prefix, label, badge, width))
}

// localUnreadCount sums unread articles across local feeds: the All Unread badge.
func (m Model) localUnreadCount() int64 {
	var n int64
	for _, f := range m.feeds {
		if !m.isRemoteFeed(f.ID) {
			n += f.UnreadCount
		}
	}
	return n
}

func (m Model) renderSavedRow(selected bool, width int) string {
	star := m.styles.StarGlyph()
	prefix := star + " "
	label := folderDisplayLabel(savedRowLabel, false, m.iconsEnabled())

	badge := ""
	badgeStyle := m.styles.UnreadBadge
	if selected {
		badgeStyle = m.sidebarSelectedBadgeStyle("")
	}
	if m.savedCount > 0 {
		badge = badgeStyle.Render(fmt.Sprintf("(%d)", m.savedCount))
	}

	style := m.styles.FeedItem.Foreground(lipgloss.Color(m.styles.Theme.Dimmed)).Bold(true)
	if selected {
		style = m.sidebarSelectedStyle("").Bold(true)
	}

	// Capture the existing star color before changing the folder glyph and label.
	// This keeps the star exactly as rendered today, including selected rows.
	starFg := starColor(m.styles.Theme)
	if selected || starFg == "" {
		starFg = terminalColorAsColor(style.GetForeground())
	}

	// Selection styles carry their own foreground, so assign the Saved label's
	// high-contrast color only after the selected/unselected style is resolved.
	rowBg := terminalColorAsColor(style.GetBackground())
	if rowBg == "" {
		rowBg = m.styles.Theme.Bg
	}
	style = style.Foreground(contrastFg(rowBg))

	row := renderFeedRow(prefix, label, badge, width)
	if starFg != "" {
		// Keep the star separate from the folder glyph and label so each retains
		// its intended contrast.
		return renderStyledArticleRow(style, starFg, "", star, row[len(star):], width)
	}
	return style.Width(width).Render(row)
}

// starColor is the warm accent used for the saved glyph and to derive the
// subtle starred-row tint.
//
// It returns empty on the retro terminal themes, which are deliberately
// monochrome — the same guard folderColor applies to folder accents.
func starColor(t Theme) lipgloss.Color {
	if config.IsRetroTerminalTheme(string(t.Name)) {
		return ""
	}
	// The star is a small glyph, so use a stronger contrast target than normal
	// text; otherwise the warm accent can still look washed out on light themes.
	return accentReadableOn(lipgloss.Color("#f9c74f"), t.Bg, 7)
}

func starredRowBackground(t Theme) lipgloss.Color {
	accent := starColor(t)
	if accent == "" {
		return t.Bg
	}
	return mixColors(t.Bg, accent, 0.12)
}

// applyArticleRowState layers saved-row tinting under the cursor highlight. The
// cursor always wins: a selected row reads as selected first, saved second.
func applyArticleRowState(style, selected lipgloss.Style, starred, cursor bool, t Theme) lipgloss.Style {
	if starred {
		if bg := starredRowBackground(t); bg != t.Bg {
			style = style.Background(bg)
		}
	}
	if cursor {
		return selected
	}
	return style
}

// articleRowStar is the fixed-width star column that follows the read/unread
// dot. It always occupies 2 cells so rows stay aligned whether or not they are
// saved, and it is deliberately plain text — the caller colors it as one of the
// row's segments so the styling does not have to nest.
func (m Model) articleRowStar(starred bool) string {
	if !starred {
		return "  "
	}
	if m.styles.PlainUI {
		return "* " // vt52 ASCII fallback
	}
	return m.styles.StarGlyph() + " "
}

func (m Model) renderFolderHeader(folderID int64, selected bool, width int) string {
	icon := "v "
	label := m.folderName(folderID)
	if m.iconsEnabled() {
		icon = "▾ "
		label = folderDisplayLabel(label, false, true)
	}
	if m.collapsedFolders[folderID] {
		icon = "> "
		if m.iconsEnabled() {
			icon = "▸ "
			label = folderDisplayLabel(m.folderName(folderID), true, true)
		}
	}
	badge := ""
	if unread := m.folderUnreadCount(folderID); unread > 0 {
		badge = fmt.Sprintf("(%d)", unread)
	}
	if m.folderPaused(folderID) {
		badge = joinBadge(pausedMarker, badge)
	}
	if badge != "" {
		badge = m.folderBadgeStyle(folderID, selected).Render(badge)
	}
	row := renderFeedRow(icon, label, badge, width)
	style := m.folderHeaderStyle(folderID, selected)
	return style.Width(width).Render(row)
}

func (m Model) renderSidebarFeedRow(feed db.Feed, selected bool, width int) string {
	badge := ""
	if feed.UnreadCount > 0 {
		badge = fmt.Sprintf("(%d)", feed.UnreadCount)
	}
	// A feed paused only through its folder is covered by the folder's mark.
	if feed.Paused {
		badge = joinBadge(pausedMarker, badge)
	}
	if badge != "" {
		badge = m.feedBadgeStyle(feed, selected).Render(badge)
	}

	prefix := "    "
	title := unescapeDisplayText(feed.Title)
	if m.iconsEnabled() {
		title = feedDisplayLabel(title, true)
	} else {
		prefix = "    " + m.feedRowPrefix(selected)
	}
	if m.refreshing[feed.ID] {
		prefix = "    " + m.spinner.View() + " "
	}
	row := renderFeedRow(prefix, title, badge, width)
	style := m.feedAccentStyle(feed, selected)
	return style.Width(width).Render(row)
}

// articleRowSegments lays out one article list row and returns it split at the
// star column: everything before the star, the star column itself, and the rest.
//
// The split exists so a caller can give the star its own foreground without an
// ANSI reset cutting the row short. lipgloss does not re-open an outer style
// after a nested Render's reset, so styling the whole row once and embedding a
// colored glyph inside it leaves the title and date unstyled — losing both the
// row's text color and, on a saved row, its background tint.
//
// All three segments are plain text, so the width math stays exact.
func articleRowSegments(prefix, star, title, age string, width int) (left, mid, right string) {
	prefixW := lipgloss.Width(prefix)
	starW := lipgloss.Width(star)
	ageW := lipgloss.Width(age)
	gapW := 2
	if age == "" {
		gapW = 0
	}
	title = stripEmailInvisibles(title)
	titleW := max(0, width-prefixW-starW-ageW-gapW)
	right = padRight(truncate(title, titleW), titleW) + strings.Repeat(" ", gapW) + age
	// Pad the tail so prefix+star+right is exactly width.
	if pad := width - prefixW - starW - lipgloss.Width(right); pad > 0 {
		right += strings.Repeat(" ", pad)
	}
	return prefix, star, right
}

// renderStyledArticleRow paints a row whose star column carries its own accent.
//
// The three segments are rendered separately so each re-states the row's colors,
// but the row style's padding must not be re-applied per segment — in the
// comfortable density it is a trailing spacer line, and three Renders would
// stack three of them and break the pane's line count. Padding is therefore
// stripped for the segments and re-emitted once, with the row's background so a
// saved row's tint covers its spacer too.
func renderStyledArticleRow(style lipgloss.Style, accent lipgloss.Color, left, star, right string, width int) string {
	body := style.UnsetPadding()
	line := body.Render(left) + body.Foreground(accent).Render(star) + body.Render(right)

	blank := body.Width(width).Render("")
	for i := 0; i < style.GetPaddingTop(); i++ {
		line = blank + "\n" + line
	}
	for i := 0; i < style.GetPaddingBottom(); i++ {
		line += "\n" + blank
	}
	return line
}

// renderArticleRow is the unstyled form of a row: the segments concatenated.
// star is its own fixed-width column between the read/unread dot and the title,
// so titles stay vertically aligned whether or not a row is saved. Callers pass
// the padding for an unsaved row rather than an empty string.
func renderArticleRow(prefix, star, title, age string, width int) string {
	left, mid, right := articleRowSegments(prefix, star, title, age, width)
	return left + mid + right
}

func (m Model) iconsEnabled() bool {
	return m.cfg.Display.Icons
}

func (m Model) headerLabel(label string) string {
	if !m.iconsEnabled() {
		return label
	}
	switch label {
	case "Feeds":
		return "◉ Feeds"
	case "Content":
		return "▣ Content"
	}
	if strings.HasPrefix(label, savedRowLabel) {
		return m.styles.StarGlyph() + " " + label
	}
	if strings.HasPrefix(label, "Articles") {
		return strings.Replace(label, "Articles", "≣ Articles", 1)
	}
	return label
}

func (m Model) feedRowPrefix(selected bool) string {
	if m.styles.PlainUI {
		if selected {
			return "> "
		}
		return "  "
	}
	if !m.iconsEnabled() {
		if selected {
			return "> "
		}
		return "  "
	}
	if selected {
		return "▸ "
	}
	return "◦ "
}

func (m Model) articleRowPrefix(read bool) string {
	if m.styles.PlainUI {
		if read {
			return "- "
		}
		return "* "
	}
	if !m.iconsEnabled() {
		if read {
			return "  "
		}
		return "o "
	}
	if read {
		return "· "
	}
	return "● "
}

// articleRowCursorPrefix marks the selected row in place of its read/unread
// dot, so the cursor stays legible when the articles pane is not focused and
// its row highlight is dimmed — the same job feedRowPrefix does in the sidebar.
// Two cells wide, like every other row prefix, and it degrades to ASCII
// wherever the dots do.
func (m Model) articleRowCursorPrefix() string {
	if m.styles.PlainUI || !m.iconsEnabled() {
		return "> "
	}
	return "→ "
}

// emptyArticlesHint explains an empty article pane. The Saved view gets its own
// wording because "no articles" reads like a bug there, when it actually means
// the user has not saved anything yet.
func (m Model) emptyArticlesHint() string {
	if len(m.sidebarRows) > 0 {
		switch kind, _ := m.currentSidebarSelection(); kind {
		case rowKindSaved:
			return fmt.Sprintf("  nothing starred yet — press %s to star an article",
				m.keys.ToggleStar.Help().Key)
		case rowKindAllUnread:
			return "  all caught up"
		case rowKindFolder:
			return "  no articles in this folder"
		}
	}
	return "  no articles"
}

func (m Model) emptyFeedsHint() string {
	if m.styles.PlainUI {
		if m.iconsEnabled() {
			return "  + press a or m to add feeds"
		}
		return "  press a or m to add feeds"
	}
	if m.iconsEnabled() {
		return "  ＋ press a or m to add feeds"
	}
	return "  press a or m to add feeds"
}

func (m Model) openFeedAddDialog() Model {
	m.overlay = overlayFeedManager
	m.feedManager = m.newFeedManager()
	m.feedManager.focusAdd()
	return m
}

func padRight(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-lipgloss.Width(s))
}

func viewLineCount(parts []string) int {
	n := 0
	for _, p := range parts {
		if p == "" {
			n++
			continue
		}
		n += strings.Count(p, "\n") + 1
	}
	return n
}

func clampView(view string, width, height int, bg lipgloss.Color) string {
	if width <= 0 || height <= 0 {
		return ""
	}

	bgStyle := lipgloss.NewStyle().Background(bg)
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, line := range lines {
		line = ansi.Truncate(line, width, "")
		if !strings.HasSuffix(line, ansi.ResetStyle) {
			line += ansi.ResetStyle
		}
		pad := width - lipgloss.Width(line)
		if pad > 0 {
			line += bgStyle.Render(strings.Repeat(" ", pad))
		}
		lines[i] = line
	}
	for len(lines) < height {
		lines = append(lines, bgStyle.Render(strings.Repeat(" ", width)))
	}
	return strings.Join(lines, "\n")
}

func fillViewWidth(view string, width int, bg lipgloss.Color) string {
	if width <= 0 || view == "" {
		return view
	}
	return clampView(view, width, strings.Count(view, "\n")+1, bg)
}

func indentBlock(view string, pad int) string {
	if view == "" || pad <= 0 {
		return view
	}
	prefix := strings.Repeat(" ", pad)
	lines := strings.Split(view, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m *Model) resetHelpVP() {
	winW := min(m.width-6, 90)
	winH := min(m.height-4, 38)
	vpW := max(1, winW-1)
	vpH := winH - 3 // inside border, minus footer row
	m.helpVP = viewport.New(vpW, vpH)
	m.helpVP.SetContent(renderHelp(vpW, m.styles, m.keys))
}

// ── Dimension helpers ─────────────────────────────────────────────────────────

const (
	layoutDefaultFeedPaneWidthPercent     = 28
	layoutDefaultArticlePaneHeightPercent = 40
	layoutResizeStepPercent               = 5
	layoutMinFeedPaneWidth                = 18
	layoutMinRightPaneWidth               = 32
	layoutMinArticlePaneHeight            = 3
	layoutMinContentPaneHeight            = 3
)

func (m Model) feedsPaneWidth() int {
	return m.feedPaneWidthForPercent(m.feedPaneWidthPercent())
}

func (m Model) articlesPaneWidth() int { return m.width - m.feedsPaneWidth() }
func (m Model) mainHeight() int        { return m.height - 1 }
func (m Model) articlesPaneOuterHeight() int {
	return m.articlePaneHeightForPercent(m.articlePaneHeightPercent())
}

// paneBorderSize is the cells one side of a pane frame occupies: 1 with pane
// borders on, 0 with them off. A frame eats into the pane's own content box
// rather than growing it, so the outer layout — pane widths, the height split,
// the resize percentages — is identical in both modes and none of that math
// needs to know whether borders are drawn.
func (m Model) paneBorderSize() int {
	if m.cfg.Display.ShowPaneBorders {
		return 1
	}
	return 0
}

// feedsPaneContentWidth is the width inside the feeds pane: the pane minus its
// frame, or minus the single divider column that stands in for one.
func (m Model) feedsPaneContentWidth() int {
	if m.cfg.Display.ShowPaneBorders {
		return max(1, m.feedsPaneWidth()-2)
	}
	return max(1, m.feedsPaneWidth()-1)
}
func (m Model) feedsPaneContentHeight() int {
	return max(1, m.mainHeight()-2*m.paneBorderSize())
}

// sidebarRowsVisible is how many sidebar rows fit in the feeds pane, after
// the optional header and the footer line.
func (m Model) sidebarRowsVisible() int {
	n := m.feedsPaneContentHeight() - 1
	if m.cfg.Display.ShowPaneHeaders {
		n--
	}
	return max(1, n)
}

// sidebarScrollOffset is the first sidebar row to draw: the stored offset,
// moved only as far as needed to keep the cursor on screen.
func (m Model) sidebarScrollOffset() int {
	return scrollWindow(m.sidebarOffset, m.sidebarCursor, len(m.sidebarRows), m.sidebarRowsVisible())
}

// feedManagerSize is the inner size of the feed manager overlay.
func (m Model) feedManagerSize() (int, int) {
	return min(m.width-4, 74), min(m.height-4, 40)
}

// scrollWindow returns the first row of a visible-row window over total rows
// that contains cursor, starting from offset and scrolling as little as
// possible so the list does not jump while the cursor moves inside it.
func scrollWindow(offset, cursor, total, visible int) int {
	if visible <= 0 || total <= visible {
		return 0
	}
	if cursor < offset {
		offset = cursor
	} else if cursor >= offset+visible {
		offset = cursor - visible + 1
	}
	return clamp(offset, 0, total-visible)
}

// articlesPaneContentWidth is the width of one article row. Borderless panes
// inset their rows by the two columns a frame would have occupied, so a row
// comes out the same width either way.
func (m Model) articlesPaneContentWidth() int { return max(1, m.articlesPaneWidth()-2) }
func (m Model) articlesPaneContentHeight() int {
	if m.cfg.Display.ShowPaneBorders {
		return max(2, m.articlesPaneOuterHeight()-2)
	}
	return max(2, m.articlesPaneOuterHeight()-1)
}
func (m Model) articleRowsVisible() int {
	if m.articleBodyLines() <= 0 {
		return 0
	}
	if m.cfg.Display.WrapListTitles {
		budget := max(1, m.articleBodyLines())
		used, count := 0, 0
		for i := m.listOffset; i < len(m.filteredArticles); i++ {
			height := lipgloss.Height(m.renderWrappedArticleRow(i))
			if used+height > budget && count > 0 {
				break
			}
			used += height
			count++
			if used >= budget {
				break
			}
		}
		return count
	}

	stride := m.styles.ListItemLineStride()
	bodyLines := max(0, m.articleBodyLines())
	return bodyLines / stride
}
func (m Model) paneHeaderHeight() int {
	if m.cfg.Display.ShowPaneHeaders {
		return 1
	}
	return 0
}
func (m Model) contentPaneOuterHeight() int {
	return max(3, m.mainHeight()-m.articlesPaneOuterHeight())
}
func (m Model) contentPaneContentWidth() int {
	return max(1, m.articlesPaneWidth()-2*m.paneBorderSize())
}
func (m Model) contentBodyHeight() int {
	return max(1, m.contentPaneOuterHeight()-2*m.paneBorderSize()-m.paneHeaderHeight())
}
func (m Model) contentBodyWidth() int {
	w := max(1, m.contentPaneContentWidth()-2)
	if cap := m.cfg.Display.ReadingWidth; cap > 0 && cap < w {
		return cap
	}
	return w
}

func (m Model) feedPaneWidthPercent() int {
	if m.cfg.Display.FeedPaneWidthPercent <= 0 {
		return layoutDefaultFeedPaneWidthPercent
	}
	return m.cfg.Display.FeedPaneWidthPercent
}

func (m Model) articlePaneHeightPercent() int {
	if m.cfg.Display.ArticlePaneHeightPercent <= 0 {
		return layoutDefaultArticlePaneHeightPercent
	}
	return m.cfg.Display.ArticlePaneHeightPercent
}

func (m Model) feedPaneWidthForPercent(percent int) int {
	if m.width <= 0 {
		return 0
	}
	percent = m.clampedFeedPaneWidthPercent(percent)
	return max(1, m.width*percent/100)
}

func (m Model) articlePaneHeightForPercent(percent int) int {
	mainH := m.mainHeight()
	if mainH <= 0 {
		return 0
	}
	percent = m.clampedArticlePaneHeightPercent(percent)
	return max(1, mainH*percent/100)
}

func (m Model) clampedFeedPaneWidthPercent(percent int) int {
	if m.width <= 0 {
		return clamp(percent, 1, 100)
	}
	minPct := ceilDiv(layoutMinFeedPaneWidth*100, m.width)
	maxWidth := m.width - layoutMinRightPaneWidth
	if maxWidth < layoutMinFeedPaneWidth {
		maxWidth = max(1, m.width/2)
	}
	maxPct := max(1, maxWidth*100/m.width)
	if maxPct < minPct {
		minPct = maxPct
	}
	return clamp(percent, minPct, maxPct)
}

func (m Model) clampedArticlePaneHeightPercent(percent int) int {
	mainH := m.mainHeight()
	if mainH <= 0 {
		return clamp(percent, 1, 100)
	}
	minPct := ceilDiv(layoutMinArticlePaneHeight*100, mainH)
	maxHeight := mainH - layoutMinContentPaneHeight
	if maxHeight < layoutMinArticlePaneHeight {
		maxHeight = max(1, mainH/2)
	}
	maxPct := max(1, maxHeight*100/mainH)
	if maxPct < minPct {
		minPct = maxPct
	}
	return clamp(percent, minPct, maxPct)
}

func ceilDiv(n, d int) int {
	if d <= 0 {
		return 0
	}
	return (n + d - 1) / d
}
