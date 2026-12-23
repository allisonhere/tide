package ui

import (
	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/feed"
	"github.com/allisonhere/tide/internal/update"
)

type FeedsLoadedMsg struct {
	Feeds         []db.Feed
	Folders       []db.Folder
	RemoteStreams map[int64]string
	SavedCount    int64
	Err           error
}
type ArticlesLoadedMsg struct {
	// Kind and the id beside it name what the load was for, so a result that
	// lands after the sidebar has moved on is dropped. The zero Kind is a single
	// feed, named by FeedID; a folder load is named by FolderID.
	Kind     sidebarRowKind
	FeedID   int64
	FolderID int64
	Articles []db.Article
	Err      error
}
type FeedRefreshedMsg struct {
	FeedID      int64
	Title       string
	Description string
	FaviconURL  string
	Articles    []db.Article
	Err         error
	Result      *feed.FetchResult // full result; always non-nil when coming from refreshFeedCmd
	Manual      bool              // true when triggered by user keypress (f), not startup auto-refresh
}
type FeedSavedMsg struct {
	Feed db.Feed
	Err  error
}
type RemoteFeedAddedMsg struct {
	StreamID     string
	Title        string
	FeedCount    int
	SettingsOnly bool
	Source       config.SourceConfig
	Err          error
}
type FeedDeletedMsg struct {
	FeedID int64
	Err    error
}
type FolderSavedMsg struct {
	Folder db.Folder
	Err    error
}

// FeedPauseToggledMsg reports a feed (FeedID) or folder (FolderID) whose
// background refresh was paused or resumed.
type FeedPauseToggledMsg struct {
	FeedID   int64
	FolderID int64
	Name     string
	Paused   bool
	Err      error
}
type FolderDeletedMsg struct {
	FolderID int64
	Err      error
}
type OPMLImportedMsg struct {
	Count   int // feeds added
	Skipped int // feeds that could not be added, normally already subscribed
	Err     error
}
type OPMLExportedMsg struct {
	Path string
	Err  error
}
type ArticleContentFetchedMsg struct {
	ArticleID int64
	Content   string
	Err       error
}
type ArticleReadUpdatedMsg struct {
	ArticleID int64
	FeedID    int64
	WasRead   bool
	Read      bool
	Advance   bool
	Err       error
}

// ArticleStarUpdatedMsg reports the outcome of a save/unsave. WasStarred lets
// the model correct the Saved badge without re-querying.
type ArticleStarUpdatedMsg struct {
	ArticleID  int64
	WasStarred bool
	Starred    bool
	Err        error
}
type FeedsReadUpdatedMsg struct {
	FeedIDs []int64
	Err     error
}
type UpdateCheckedMsg struct {
	Result update.CheckResult
	Manual bool
	Err    error
}
type UpdateDownloadedMsg struct {
	Asset update.DownloadedAsset
	Err   error
}
type UpdateInstalledMsg struct {
	Result update.InstallResult
	Err    error
}

// UpdateProgressTickMsg advances the fake download/install progress bar shown
// in the update overlay. It is time-driven, not byte-driven.
type UpdateProgressTickMsg struct{}

type AISummaryFetchedMsg struct {
	ArticleID int64
	Summary   string
	Err       error
}

// AIValidateDoneMsg is sent after settings triggers an async AI credential check.
type AIValidateDoneMsg struct {
	Err error
}
type SummarySavedMsg struct {
	Path string
	Err  error
}
type ClipboardCopiedMsg struct {
	Err error
}
type StatusClearMsg struct{}

// OmarchyBarUpdatedMsg reports adding or removing Tide's Omarchy bar module.
type OmarchyBarUpdatedMsg struct {
	Enabled bool
	Err     error
}
type ErrMsg struct{ Err error }

// SearchResultsMsg carries the outcome of a library-wide FTS query. Seq
// identifies the keystroke that dispatched it so late results from an
// abandoned query can be dropped.
type SearchResultsMsg struct {
	Seq     int
	Query   string
	Results []db.SearchResult
	Err     error
}
