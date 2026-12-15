package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
)

func renderHelp(width int, styles Styles, keys KeyMap) string {
	type entry struct{ key, desc string }
	type section struct {
		name    string
		entries []entry
	}

	bind := func(b key.Binding) entry {
		h := b.Help()
		return entry{h.Key, h.Desc}
	}

	sections := []section{
		{
			name: "Navigation",
			entries: []entry{
				{keys.NextPane.Help().Key, "next pane"},
				{keys.PrevPane.Help().Key, "previous pane"},
				{keys.Left.Help().Key, "move left across panes"},
				{keys.Right.Help().Key, "move right across panes"},
				{keys.ResizeLeft.Help().Key + "/" + keys.ResizeRight.Help().Key, "resize feed pane"},
				{keys.ResizeUp.Help().Key + "/" + keys.ResizeDown.Help().Key, "resize articles/content split"},
				bind(keys.Up),
				bind(keys.Down),
				{keys.Enter.Help().Key, "open article / enter pane"},
				bind(keys.Back),
			},
		},
		{
			name: "Articles / Content",
			entries: []entry{
				{keys.Up.Help().Key + "/" + keys.Down.Help().Key, "move content focus line; scroll only when needed"},
				{keys.MarkRead.Help().Key, "mark read; next article in list"},
				{keys.MarkAllRead.Help().Key, "mark selected feed or folder as read; on All Unread, press twice"},
				{keys.OpenBrowser.Help().Key, "open selected link (content) or article URL"},
				{keys.NextLink.Help().Key, "next actionable link in content"},
				{keys.PrevLink.Help().Key, "previous actionable link in content"},
				{keys.ContentSearch.Help().Key, "find text in current article; enter/down next, up previous"},
				{keys.VisualSelect.Help().Key, "character-wise selection; h/l/j/k extend, v or esc cancels"},
				{keys.VisualLine.Help().Key, "line-wise selection; v switches mode, V or esc cancels"},
				{keys.CopyText.Help().Key, "copy the selection, or the whole article when nothing is selected"},
				{keys.CopyLink.Help().Key, "copy the article's link"},
				{keys.ToggleImage.Help().Key, "show/hide the lead image for this article (when article images are on)"},
				{keys.Search.Help().Key, "search titles, content, and summaries across stored local feeds"},
				{keys.UnreadOnly.Help().Key, "toggle unread-only view; off also shows read articles"},
				{keys.ToggleStar.Help().Key, "star / unstar the selected article"},
			},
		},
		{
			name: "Saved, All Unread and folders",
			entries: []entry{
				{keys.ToggleStar.Help().Key, "star the selected article, or unstar it"},
				{"★ Saved", "virtual feed at the top of the sidebar; every starred article"},
				{"All Unread", "virtual feed under Saved; unread articles across all local feeds"},
				{"folder row", "lists its feeds' articles together; follows the unread-only toggle"},
				{"", "merged lists name each article's feed beside its date"},
				{keys.Search.Help().Key + " is:starred", "limit a search to starred articles"},
				{"is:starred", "on its own, browses everything starred"},
			},
		},
		{
			name: "Feeds",
			entries: []entry{
				{keys.Refresh.Help().Key, "refresh the selected feed, a folder's feeds, or all local feeds (All Unread)"},
				{keys.RefreshAll.Help().Key, "refresh every feed, due or not"},
				{"", "feeds also refresh in the background; see S → Feeds"},
				bind(keys.FeedManager),
				{keys.Add.Help().Key, "add feed from anywhere"},
			},
		},
		{
			name: "Feed Manager",
			entries: []entry{
				{keys.Add.Help().Key, "add feed or GReader source"},
				{keys.AddFolder.Help().Key, "add folder"},
				{"Shift+C", "change summary coverage for the selected feed or folder (AI configured)"},
				{keys.Enter.Help().Key, "browse remote feed / edit local feed / enter form"},
				{keys.Left.Help().Key, "from field start, back to left list"},
				{keys.Edit.Help().Key, "edit local feed or GReader settings"},
				{keys.Move.Help().Key, "move feed to a folder"},
				{keys.Pause.Help().Key, "pause/resume background refresh of the feed or folder"},
				{keys.Delete.Help().Key, "delete selected local feed"},
				bind(keys.Import),
				bind(keys.Export),
			},
		},
		{
			name: "Settings",
			entries: []entry{
				{"P", "plugin manager (S → Plugins)"},
				{"S → AI", "interests: topics that guide group summaries, with optional learning"},
				{"S → Display", "pane header bars: titles above panes; off moves them to the status bar"},
				{"S → Display", "pane borders: frame each pane; off uses dividers, giving back two rows"},
				{"S → Display", "pane corners: square or round frames"},
				{"S → Display", "layout density: comfortable or compact (default compact)"},
				{"S → Display", "focus line: highlight current readable content line"},
				{"S → Display", "actionable article links: show links block and enable link navigation"},
				{"S → Display", "article images: lead image at the top of the content pane (Kitty only)"},
				{"S → Display", "wrap list titles and article title independently (off by default)"},
				{"S → Feeds", "refresh every: background refresh in minutes; 0 = startup and f/F"},
				{"S → Feeds", "delete read after: retention in days; 0 keeps everything"},
				{"", "retention never deletes starred, summarized, or unread articles"},
				{"S → Feeds", "mute titles containing: new articles matching a keyword arrive already read"},
				{"S → Feeds", "show in Omarchy bar: unread count in the bar (Omarchy only)"},
				{"S → Display", "modal drop shadow: shadow behind dialogs; adapts to the theme"},
				{"S → Display", "transparent background: let the terminal's opacity show through; rows and dialogs stay solid"},
				{"S → Changelog", "release notes for this version; ↑/↓ scroll, space pages"},
				{"ctrl+s", "in Settings: save and close from anywhere"},
			},
		},
		{
			name: "Command Line",
			entries: []entry{
				{"tide --refresh", "refresh every local feed and exit; safe while Tide is open"},
				{"tide --unread-count", "print the number of unread articles"},
				{"tide --bar", "unread status as Waybar/Omarchy bar JSON"},
				{"tide --help", "list the flags"},
			},
		},
		{
			name: "AI Summaries",
			entries: []entry{
				{keys.Summary.Help().Key, "AI summary of the article, from articles or content"},
				{keys.Summary.Help().Key, "in feeds: summarize everything (All Unread), a folder, or a feed"},
				{keys.Summary.Help().Key, "on the Group summary row: generate or refresh"},
				{"Shift+C", "on the Group summary row: change coverage"},
				{keys.Back.Help().Key, "on the Group summary row: undo a coverage change, or cancel a running summary"},
				{keys.CopyText.Help().Key, "copy summary"},
				{keys.SaveMD.Help().Key, "save summary as .md"},
			},
		},
		{
			name: "App",
			entries: []entry{
				{"Updates", "after installation: enter restarts cleanly; esc closes the completion modal; Settings → Updates also offers restart"},
				bind(keys.ThemePicker),
				bind(keys.Settings),
				bind(keys.UpdateInstall),
				bind(keys.UpdateIgnore),
				bind(keys.Help),
				bind(keys.Quit),
			},
		},
	}

	contentW := max(1, width)
	bodyInnerW := max(1, contentW-styles.HelpSectionBody.GetHorizontalFrameSize())
	keyW := min(20, max(8, bodyInnerW/3))
	descW := max(1, bodyInnerW-keyW)
	sectionBg := terminalColorAsColor(styles.HelpSectionBody.GetBackground())

	lines := []string{
		lipgloss.NewStyle().
			Width(contentW).
			Render("  Help — Keyboard Shortcuts"),
		"",
		styles.HelpSectionBody.Width(contentW).Render(
			"The status bar always shows these shortcuts on the left: m feed manager · S settings · / search · ? help.",
		),
		"",
	}

	for _, s := range sections {
		rows := []string{styles.HelpSection.Width(contentW).Render(s.name)}
		for _, e := range s.entries {
			line := styles.HelpKey.Width(keyW).Render(" " + e.key)
			line += styles.HelpDesc.Width(descW).Render(e.desc)
			line = clampView(line, bodyInnerW, 1, sectionBg)
			rows = append(rows, styles.HelpSectionBody.Width(contentW).Render(line))
		}
		rows = append(rows, styles.HelpSectionBody.Width(contentW).Render(""))
		lines = append(lines, strings.Join(rows, "\n"), "")
	}

	content := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	return lipgloss.NewStyle().
		Width(width).
		PaddingTop(1).
		Render(content)
}
