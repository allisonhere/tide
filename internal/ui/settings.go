package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"github.com/allisonhere/tide/internal/omarchy"
	"github.com/allisonhere/tide/internal/update"
)

// shellCommandKeywords are highlighted as commands inside the manual-install code block.
var shellCommandKeywords = map[string]bool{
	"sudo": true, "su": true, "doas": true, "install": true, "cp": true, "mv": true,
	"chmod": true, "chown": true, "rm": true, "cd": true, "export": true,
	"echo": true, "curl": true, "wget": true, "tar": true, "unzip": true,
	"dnf": true, "apt": true, "pacman": true, "brew": true, "nix-env": true,
	"sh": true, "bash": true, "fish": true, "zsh": true,
}

// ── Field index ───────────────────────────────────────────────────────────────

// settingsOverlayMaxW caps the Settings panel's width. Wide enough that a
// field's hint fits on one line on a typical terminal; it still shrinks to fit
// a narrow one.
const settingsOverlayMaxW = 84

type settingsField int

const (
	sfIcons settingsField = iota
	sfShowPaneHeaders
	sfShowPaneBorders
	sfShadow
	sfTransparent
	sfPaneCorners
	sfDateFormat
	sfMarkReadOnOpen
	sfMarkReadOnFocus
	sfFocusLine
	sfDefaultUnreadOnly
	sfRememberFolders
	sfActionableLinks
	sfFilterLinks
	sfArticleImages
	sfWrapListTitles
	sfWrapArticleTitle
	sfReadingWidth
	sfDisplayDensity
	sfBrowser
	sfFeedMaxBody
	sfFeedRefreshInterval
	sfFeedRetentionDays
	sfFeedMuteKeywords
	sfOmarchyBar
	sfUpdateCheckOnStartup
	sfUpdateCheckNow
	sfUpdateInstallNow
	sfUpdateDismissVersion
	sfUpdateRestartNow
	sfAboutHeart
	sfAboutSponsor
	sfAboutRepo
	sfAboutIssues
	sfProvider
	sfAPIKey    // visible when provider is openai/claude/gemini
	sfOllamaURL // visible when provider is ollama
	sfOllamaModel
	sfTestAIConnection
	sfSavePath
	sfMarkReadOnSummarize
	sfLearningEnabled
	sfInterest1
	sfInterest2
	sfInterest3
	sfInterest4
	sfInterest5
	sfInterest6
	sfInterest7
	sfInterest8
	sfResetLearning
	sfUpdateManualCommand
	sfRetroBg
	sfRetroFg
	sfRetroAccent
	sfTheme
	sfConfirmQuit
	// sfBackToSections is the first focusable target in the detail pane.
	// Activating it restores focus to the sidebar so users never auto-land on a text input.
	sfBackToSections
)

type settingsSection int

const (
	ssDisplay settingsSection = iota
	ssFeeds
	ssPlugins
	ssUpdates
	ssChangelog
	ssAI
	ssAbout
	settingsSectionCount
)

type settingsPaneFocus int

const (
	settingsPaneSidebar settingsPaneFocus = iota
	settingsPaneDetail
)

type settingsAction int

const (
	settingsActionNone settingsAction = iota
	settingsActionCheckUpdates
	settingsActionInstallUpdate
	settingsActionDismissVersion
	settingsActionRestartAfterUpdate
	settingsActionOpenSponsor
	settingsActionOpenRepo
	settingsActionOpenIssues
	settingsActionCopyManualInstall
)

const (
	tideRepoURL              = "https://github.com/allisonhere/tide"
	tideIssuesURL            = tideRepoURL + "/issues"
	tideSponsorURL           = "https://github.com/sponsors/allisonhere"
	settingsAboutPulsePeriod = 120 * time.Millisecond
	settingsAboutTwoColMinW  = 56
	settingsAboutCardGap     = 2
	settingsAboutFrameReset  = 4096
)

type settingsAboutPulseMsg struct{}

type settingsUpdateState struct {
	currentVersion   string
	state            updateState
	latestVersion    string
	latestIsFresh    bool
	publishedAt      time.Time
	lastChecked      time.Time
	err              string
	dismissed        bool
	manualCommand    string
	restartable      bool
	installedVersion string
	// shadowCommand removes an older tide binary still earlier on PATH after
	// the updater migrated the install to ~/.local/bin. Empty when none.
	shadowCommand string
	shadowPath    string
}

type settingsSectionBody struct {
	lines   []string
	anchors map[settingsField]int
}

var (
	layoutDensityLabels   = []string{"Comfortable", "Compact"}
	paneCornersLabels     = []string{"Square", "Round"}
	dateFormatLabels      = []string{"Relative", "Absolute", "None"}
	aiProviderLabels      = []string{"none", "OpenAI", "Claude", "Gemini", "Ollama"}
	aiProviderIDs         = []string{"", "openai", "claude", "gemini", "ollama"}
	settingsSectionLabels = [settingsSectionCount]string{
		"DISPLAY",
		"FEEDS",
		"PLUGINS",
		"UPDATES",
		"CHANGELOG",
		"AI",
		"ABOUT",
	}
)

func dateFormatIndex(s string) int {
	for i, label := range dateFormatLabels {
		if strings.EqualFold(label, s) {
			return i
		}
	}
	return 0 // default to Relative
}

func providerIndex(id string) int {
	for i, p := range aiProviderIDs {
		if p == id {
			return i
		}
	}
	return 0
}

// ── Settings ──────────────────────────────────────────────────────────────────

type Settings struct {
	// Display
	icons             bool
	showPaneHeaders   bool
	showPaneBorders   bool
	paneCornersIdx    int // 0 = square, 1 = round
	dateFormatIdx     int // 0=Relative, 1=Absolute, 2=None
	markReadOnOpen    bool
	markReadOnFocus   bool
	focusLine         bool
	defaultUnreadOnly bool
	shadow            bool
	transparent       bool
	// omarchyBar is whether Tide's unread count should sit in the Omarchy bar.
	// It is read from the bar's own config rather than Tide's, and only offered
	// where that bar runs; saving applies a change to the bar config directly.
	omarchyBarAvailable  bool
	omarchyBar           bool
	omarchyBarWas        bool
	actionableLinks      bool
	filterLinks          bool
	wrapListTitles       bool
	wrapArticleTitle     bool
	articleImages        bool
	confirmQuit          bool
	rememberFolders      bool
	layoutDensityIdx     int // 0 = comfortable, 1 = compact
	readingWidthInput    textinput.Model
	browserInput         textinput.Model
	feedMaxBodyInput     textinput.Model
	refreshIntervalInput textinput.Model
	retentionDaysInput   textinput.Model
	muteKeywordsInput    textinput.Model
	// storage backs the read-only usage line in the Feeds section.
	storage              settingsStorageState
	updateCheckOnStartup bool
	update               settingsUpdateState
	action               settingsAction

	// embeddedPlugins renders the host plugin manager inside the Plugins section.
	embeddedPlugins func(width, height int) string

	// AI
	learningDB          *db.DB
	learningEnabled     bool
	interestInputs      []textinput.Model
	interestStatus      string
	providerIdx         int
	openaiInput         textinput.Model
	claudeInput         textinput.Model
	geminiInput         textinput.Model
	ollamaURLInput      textinput.Model
	ollamaModelInput    textinput.Model
	savePathInput       textinput.Model
	markReadOnSummarize bool

	activeSection      settingsSection
	focusedPane        settingsPaneFocus
	sectionField       [settingsSectionCount]settingsField
	changelogScroll    int               // first visible line of Settings → Changelog
	changelog          *changelogMetrics // recorded by the draw; see changelogMetrics
	focusedField       settingsField
	aboutGradientFrame int
	aboutRevealFrame   int // the heart's easter egg, advanced by the pulse
	aboutRevealActive  bool
	aboutWaveFrame     int // animates the ocean scene
	detailHeight       int // height of the About pane, set during View
	aiValidatePending  bool
	aiTestError        string
	aiTestOk           bool
	shouldSave         bool
	shouldExit         bool
	themeName          string // current picker selection (drives retro color fields)
	themeIdx           int    // index into BuiltinThemes
	retroBgInput       textinput.Model
	retroFgInput       textinput.Model
	retroAccentInput   textinput.Model
}

func newSettings(cfg config.Config, updateState settingsUpdateState) Settings {
	mkInput := func(value, placeholder string, masked bool) textinput.Model {
		t := textinput.New()
		t.Placeholder = placeholder
		t.CharLimit = 500
		t.SetValue(value)
		if masked {
			t.EchoMode = textinput.EchoPassword
			if ThemeUsesASCII(cfg.Theme) {
				t.EchoCharacter = '*'
			} else {
				t.EchoCharacter = '●'
			}
		}
		return t
	}

	layoutIdx := 0
	if config.NormalizeDisplayDensity(cfg.Display.Density) == "compact" {
		layoutIdx = 1
	}
	paneCornersIdx := 0
	if config.NormalizePaneCorners(cfg.Display.PaneCorners) == "round" {
		paneCornersIdx = 1
	}
	var retroTweak config.RetroTerminalTweak
	switch cfg.Theme {
	case ThemeNameVT52:
		retroTweak = cfg.Display.VT52
	case ThemeNameVT100:
		retroTweak = cfg.Display.VT100
	}
	_, themeIdx := ThemeByName(cfg.Theme)
	s := Settings{
		icons:                cfg.Display.Icons,
		showPaneHeaders:      cfg.Display.ShowPaneHeaders,
		showPaneBorders:      cfg.Display.ShowPaneBorders,
		paneCornersIdx:       paneCornersIdx,
		themeName:            cfg.Theme,
		themeIdx:             themeIdx,
		retroBgInput:         mkInput(retroTweak.Bg, "optional #rrggbb", false),
		retroFgInput:         mkInput(retroTweak.Fg, "optional #rrggbb", false),
		retroAccentInput:     mkInput(retroTweak.Accent, "optional #rrggbb", false),
		dateFormatIdx:        dateFormatIndex(cfg.Display.DateFormat),
		markReadOnOpen:       cfg.Display.MarkReadOnOpen,
		markReadOnFocus:      cfg.Display.MarkReadOnFocus,
		focusLine:            cfg.Display.FocusLine,
		defaultUnreadOnly:    cfg.Display.DefaultUnreadOnly,
		shadow:               cfg.Display.Shadow,
		transparent:          cfg.Display.Transparent,
		omarchyBarAvailable:  omarchy.BarAvailable(),
		omarchyBar:           omarchy.BarModuleInstalled(),
		actionableLinks:      cfg.Display.ActionableLinks,
		filterLinks:          cfg.Display.FilterLinks,
		articleImages:        cfg.Display.ArticleImages,
		wrapListTitles:       cfg.Display.WrapListTitles,
		wrapArticleTitle:     cfg.Display.WrapArticleTitle,
		confirmQuit:          cfg.Display.ConfirmQuit,
		rememberFolders:      cfg.Display.RememberFolders,
		layoutDensityIdx:     layoutIdx,
		readingWidthInput:    mkInput(strconv.Itoa(cfg.Display.ReadingWidth), "0 (no limit)", false),
		browserInput:         mkInput(cfg.Display.Browser, "xdg-open", false),
		feedMaxBodyInput:     mkInput(strconv.Itoa(cfg.Feed.MaxBodyMiB), "10", false),
		refreshIntervalInput: mkInput(strconv.Itoa(cfg.Feed.RefreshIntervalMinutes), "30", false),
		retentionDaysInput:   mkInput(strconv.Itoa(cfg.Feed.RetentionDays), "0", false),
		muteKeywordsInput:    mkInput(strings.Join(cfg.Feed.MuteKeywords, ", "), "sponsored, giveaway", false),
		updateCheckOnStartup: cfg.Updates.CheckOnStartup,
		update:               updateState,
		providerIdx:          providerIndex(cfg.AI.Provider),
		learningEnabled:      cfg.AI.LearningEnabled,
		interestInputs:       mkInterestInputs(cfg.AI.FocusTopics),
		openaiInput:          mkInput(cfg.AI.OpenAIKey, "sk-...", true),
		claudeInput:          mkInput(cfg.AI.ClaudeKey, "sk-ant-...", true),
		geminiInput:          mkInput(cfg.AI.GeminiKey, "AIza...", true),
		ollamaURLInput:       mkInput(cfg.AI.OllamaURL, "http://localhost:11434", false),
		ollamaModelInput:     mkInput(cfg.AI.OllamaModel, "llama3.2", false),
		savePathInput:        mkInput(cfg.AI.SavePath, "~/", false),
		markReadOnSummarize:  cfg.AI.MarkReadOnSummarize,
		activeSection:        ssDisplay,
		focusedPane:          settingsPaneSidebar,
		sectionField: [settingsSectionCount]settingsField{
			ssDisplay:   sfBackToSections,
			ssFeeds:     sfBackToSections,
			ssPlugins:   sfBackToSections,
			ssUpdates:   sfBackToSections,
			ssChangelog: sfBackToSections,
			ssAI:        sfBackToSections,
			ssAbout:     sfBackToSections,
		},
		focusedField: sfBackToSections,
	}
	s.omarchyBarWas = s.omarchyBar
	s.changelog = &changelogMetrics{}
	s.syncMaskedEchoChars()
	s.applyFocus()
	return s
}

func (s *Settings) syncMaskedEchoChars() {
	ch := '●'
	if ThemeUsesASCII(s.themeName) {
		ch = '*'
	}
	s.openaiInput.EchoCharacter = ch
	s.claudeInput.EchoCharacter = ch
	s.geminiInput.EchoCharacter = ch
}

// ApplyTo merges the settings screen state back into a Config.
func (s Settings) ApplyTo(cfg config.Config) config.Config {
	if pt := PickableThemes(); s.themeIdx >= 0 && s.themeIdx < len(pt) {
		cfg.Theme = pt[s.themeIdx].Name
	}
	cfg.Display.Icons = s.icons
	cfg.Display.ShowPaneHeaders = s.showPaneHeaders
	cfg.Display.ShowPaneBorders = s.showPaneBorders
	if s.paneCornersIdx == 1 {
		cfg.Display.PaneCorners = "round"
	} else {
		cfg.Display.PaneCorners = "square"
	}
	cfg.Display.DateFormat = strings.ToLower(dateFormatLabels[s.dateFormatIdx])
	cfg.Display.MarkReadOnOpen = s.markReadOnOpen
	cfg.Display.MarkReadOnFocus = s.markReadOnFocus
	cfg.Display.FocusLine = s.focusLine
	cfg.Display.DefaultUnreadOnly = s.defaultUnreadOnly
	cfg.Display.Shadow = s.shadow
	cfg.Display.Transparent = s.transparent
	cfg.Display.ActionableLinks = s.actionableLinks
	cfg.Display.FilterLinks = s.filterLinks
	cfg.Display.ArticleImages = s.articleImages
	cfg.Display.WrapListTitles = s.wrapListTitles
	cfg.Display.WrapArticleTitle = s.wrapArticleTitle
	cfg.Display.ConfirmQuit = s.confirmQuit
	cfg.Display.RememberFolders = s.rememberFolders
	if w, err := strconv.Atoi(strings.TrimSpace(s.readingWidthInput.Value())); err == nil {
		cfg.Display.ReadingWidth = max(0, w)
	}
	if s.layoutDensityIdx == 1 {
		cfg.Display.Density = "compact"
	} else {
		cfg.Display.Density = "comfortable"
	}
	cfg.Display.Browser = strings.TrimSpace(s.browserInput.Value())
	bg := strings.TrimSpace(s.retroBgInput.Value())
	fg := strings.TrimSpace(s.retroFgInput.Value())
	ac := strings.TrimSpace(s.retroAccentInput.Value())
	switch strings.ToLower(strings.TrimSpace(s.themeName)) {
	case ThemeNameVT52:
		cfg.Display.VT52 = config.RetroTerminalTweak{Bg: bg, Fg: fg, Accent: ac}
	case ThemeNameVT100:
		cfg.Display.VT100 = config.RetroTerminalTweak{Bg: bg, Fg: fg, Accent: ac}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(s.feedMaxBodyInput.Value())); err == nil && n > 0 {
		cfg.Feed.MaxBodyMiB = n
	}
	// 0 is meaningful here — it switches the background refresh off — so unlike
	// the size cap this accepts it, and only rejects negatives and junk.
	if n, err := strconv.Atoi(strings.TrimSpace(s.refreshIntervalInput.Value())); err == nil && n >= 0 {
		cfg.Feed.RefreshIntervalMinutes = n
	}
	// 0 here means "keep everything", so it is accepted the same way.
	if n, err := strconv.Atoi(strings.TrimSpace(s.retentionDaysInput.Value())); err == nil && n >= 0 {
		cfg.Feed.RetentionDays = n
	}
	cfg.Feed.MuteKeywords = config.ParseMuteKeywords(s.muteKeywordsInput.Value())
	cfg.Updates.CheckOnStartup = s.updateCheckOnStartup

	cfg.AI.Provider = aiProviderIDs[s.providerIdx]
	if value := strings.TrimSpace(s.openaiInput.Value()); value != "" {
		cfg.AI.OpenAIKey = value
	}
	if value := strings.TrimSpace(s.claudeInput.Value()); value != "" {
		cfg.AI.ClaudeKey = value
	}
	if value := strings.TrimSpace(s.geminiInput.Value()); value != "" {
		cfg.AI.GeminiKey = value
	}
	cfg.AI.OllamaURL = strings.TrimSpace(s.ollamaURLInput.Value())
	cfg.AI.OllamaModel = strings.TrimSpace(s.ollamaModelInput.Value())
	cfg.AI.SavePath = strings.TrimSpace(s.savePathInput.Value())
	cfg.AI.MarkReadOnSummarize = s.markReadOnSummarize
	cfg.AI.LearningEnabled = s.learningEnabled
	cfg.AI.FocusTopics = s.interestTopics()
	return cfg
}

// settingsStorageState is the read-only database usage shown in the Feeds
// section, so the cost of keeping everything is visible where retention is set.
type settingsStorageState struct {
	articles int64
	bytes    int64
}

func (v settingsStorageState) summary() string {
	if v.articles == 0 && v.bytes == 0 {
		return ""
	}
	return fmt.Sprintf("%s · %s", pluralArticles(v.articles), formatBytes(v.bytes))
}

func (s *Settings) setStorageState(v settingsStorageState) {
	s.storage = v
}

func (s *Settings) setUpdateState(v settingsUpdateState) {
	s.update = v
	s.ensureSectionFieldVisible(ssUpdates)
}

func (s *Settings) takeAction() settingsAction {
	action := s.action
	s.action = settingsActionNone
	return action
}

func (s *Settings) setFocusedField(field settingsField) {
	s.focusedField = field
	s.sectionField[s.activeSection] = field
	s.applyFocus()
}

func (s *Settings) clearAITestFeedback() {
	s.aiTestError = ""
	s.aiTestOk = false
}

// draftAIConfig returns the AI section as it would be written by ApplyTo, for
// network validation before save.
func (s Settings) draftAIConfig() config.AIConfig {
	return config.AIConfig{
		Provider:            aiProviderIDs[s.providerIdx],
		OpenAIKey:           strings.TrimSpace(s.openaiInput.Value()),
		ClaudeKey:           strings.TrimSpace(s.claudeInput.Value()),
		GeminiKey:           strings.TrimSpace(s.geminiInput.Value()),
		OllamaURL:           strings.TrimSpace(s.ollamaURLInput.Value()),
		OllamaModel:         strings.TrimSpace(s.ollamaModelInput.Value()),
		SavePath:            strings.TrimSpace(s.savePathInput.Value()),
		MarkReadOnSummarize: s.markReadOnSummarize,
	}
}

func (s *Settings) setFocusedPane(pane settingsPaneFocus) {
	prev := s.focusedPane
	s.focusedPane = pane
	if pane == settingsPaneDetail && prev != settingsPaneDetail {
		field := sfBackToSections
		if s.activeSection == ssAI && s.providerIdx >= 1 && s.providerIdx <= 3 {
			field = sfAPIKey
		}
		s.focusedField = field
		s.sectionField[s.activeSection] = field
	}
	s.applyFocus()
}

func (s *Settings) setActiveSection(section settingsSection) {
	if section < 0 || section >= settingsSectionCount {
		return
	}
	s.activeSection = section
	if section != ssAbout {
		s.aboutGradientFrame = 0
		s.aboutRevealFrame = 0
		s.aboutRevealActive = false
		s.aboutWaveFrame = 0 // replay the intro next time About opens
	}
	if section != ssChangelog {
		s.changelogScroll = 0
	}
	s.ensureSectionFieldVisible(section)
	s.focusedField = s.sectionField[section]
	s.applyFocus()
}

func (s *Settings) nextSection() settingsSection {
	return (s.activeSection + 1) % settingsSectionCount
}

func (s *Settings) prevSection() settingsSection {
	if s.activeSection == 0 {
		return settingsSectionCount - 1
	}
	return s.activeSection - 1
}

func (s *Settings) ensureSectionFieldVisible(section settingsSection) {
	fields := s.sectionFields(section)
	if len(fields) == 0 {
		return
	}
	current := s.sectionField[section]
	for _, f := range fields {
		if f == current {
			return
		}
	}
	s.sectionField[section] = fields[0]
	if s.activeSection == section {
		s.focusedField = fields[0]
		s.applyFocus()
	}
}

// ── Focus management ──────────────────────────────────────────────────────────

func (s *Settings) applyFocus() {
	s.browserInput.Blur()
	s.retroBgInput.Blur()
	s.retroFgInput.Blur()
	s.retroAccentInput.Blur()
	s.readingWidthInput.Blur()
	s.feedMaxBodyInput.Blur()
	s.refreshIntervalInput.Blur()
	s.retentionDaysInput.Blur()
	s.muteKeywordsInput.Blur()
	s.openaiInput.Blur()
	s.claudeInput.Blur()
	s.geminiInput.Blur()
	s.ollamaURLInput.Blur()
	s.ollamaModelInput.Blur()
	s.savePathInput.Blur()
	for i := range s.interestInputs {
		s.interestInputs[i].Blur()
	}

	if s.focusedPane != settingsPaneDetail {
		return
	}

	switch s.focusedField {
	case sfBrowser:
		s.browserInput.Focus()
	case sfReadingWidth:
		s.readingWidthInput.Focus()
	case sfFeedMaxBody:
		s.feedMaxBodyInput.Focus()
	case sfFeedRefreshInterval:
		s.refreshIntervalInput.Focus()
	case sfFeedRetentionDays:
		s.retentionDaysInput.Focus()
	case sfFeedMuteKeywords:
		s.muteKeywordsInput.Focus()
	case sfAPIKey:
		switch s.providerIdx {
		case 1:
			s.openaiInput.Focus()
		case 2:
			s.claudeInput.Focus()
		case 3:
			s.geminiInput.Focus()
		}
	case sfOllamaURL:
		s.ollamaURLInput.Focus()
	case sfOllamaModel:
		s.ollamaModelInput.Focus()
	case sfSavePath:
		s.savePathInput.Focus()
	case sfInterest1, sfInterest2, sfInterest3, sfInterest4, sfInterest5, sfInterest6, sfInterest7, sfInterest8:
		s.interestInputs[s.focusedField-sfInterest1].Focus()
	case sfRetroBg:
		s.retroBgInput.Focus()
	case sfRetroFg:
		s.retroFgInput.Focus()
	case sfRetroAccent:
		s.retroAccentInput.Focus()
	}
}

func (s Settings) visibleFields() []settingsField {
	return s.sectionFields(s.activeSection)
}

// updateInstallActionsVisible is true when a release exists on the network that is newer than the running app.
func (s Settings) updateInstallActionsVisible() bool {
	u := s.update
	if u.latestVersion == "" {
		return false
	}
	return update.IsNewerVersion(u.latestVersion, u.currentVersion)
}

// updateNowActionVisible is true when an update can be installed from the app (not when a manual shell command is required).
func (s Settings) updateNowActionVisible() bool {
	return s.updateInstallActionsVisible() && s.update.manualCommand == ""
}

func (s Settings) sectionFields(section settingsSection) []settingsField {
	switch section {
	case ssDisplay:
		// Keep this in the order viewSectionBody draws the groups.
		fields := []settingsField{sfBackToSections, sfTheme, sfTransparent, sfDisplayDensity, sfIcons, sfDateFormat}
		if config.IsRetroTerminalTheme(s.themeName) {
			fields = append(fields, sfRetroBg, sfRetroFg, sfRetroAccent)
		}
		return append(fields,
			sfShowPaneHeaders, sfShowPaneBorders, sfPaneCorners, sfShadow,
			sfReadingWidth, sfFocusLine, sfActionableLinks, sfFilterLinks, sfArticleImages, sfWrapListTitles, sfWrapArticleTitle,
			sfDefaultUnreadOnly, sfRememberFolders, sfMarkReadOnOpen, sfMarkReadOnFocus, sfBrowser, sfConfirmQuit)
	case ssFeeds:
		fields := []settingsField{sfBackToSections}
		if s.omarchyBarAvailable {
			// First, so it is in view without scrolling on a short terminal.
			fields = append(fields, sfOmarchyBar)
		}
		return append(fields, sfFeedRefreshInterval, sfFeedMaxBody, sfFeedRetentionDays, sfFeedMuteKeywords)
	case ssPlugins:
		return []settingsField{sfBackToSections}
	case ssUpdates:
		fields := []settingsField{sfBackToSections, sfUpdateCheckOnStartup, sfUpdateCheckNow}
		if s.updateNowActionVisible() {
			fields = append(fields, sfUpdateInstallNow)
		}
		if s.updateInstallActionsVisible() {
			fields = append(fields, sfUpdateDismissVersion)
		}
		if s.update.manualCommand != "" {
			fields = append(fields, sfUpdateManualCommand)
		}
		if s.update.restartable {
			fields = append(fields, sfUpdateRestartNow)
		}
		return fields
	case ssAI:
		fields := []settingsField{sfBackToSections, sfProvider}
		switch s.providerIdx {
		case 4:
			fields = append(fields, sfOllamaURL, sfOllamaModel)
		case 1, 2, 3:
			fields = append(fields, sfAPIKey)
		}
		fields = append(fields, sfTestAIConnection, sfSavePath, sfMarkReadOnSummarize)
		for i := 0; i < s.visibleInterestSlots(); i++ {
			fields = append(fields, sfInterest1+settingsField(i))
		}
		fields = append(fields, sfLearningEnabled, sfResetLearning)
		return fields
	case ssChangelog:
		return []settingsField{sfBackToSections}
	case ssAbout:
		if ThemeUsesASCII(s.themeName) {
			// The plain screen's heart is decoration only.
			return []settingsField{sfBackToSections, sfAboutSponsor, sfAboutRepo, sfAboutIssues}
		}
		return []settingsField{sfBackToSections, sfAboutHeart, sfAboutSponsor, sfAboutRepo, sfAboutIssues}
	default:
		return nil
	}
}

func settingsActionURL(action settingsAction) string {
	switch action {
	case settingsActionOpenSponsor:
		return tideSponsorURL
	case settingsActionOpenRepo:
		return tideRepoURL
	case settingsActionOpenIssues:
		return tideIssuesURL
	default:
		return ""
	}
}

func settingsAboutPulseCmd() tea.Cmd {
	return tea.Tick(settingsAboutPulsePeriod, func(time.Time) tea.Msg {
		return settingsAboutPulseMsg{}
	})
}

func (s Settings) aboutPulseCmd() tea.Cmd {
	if s.activeSection != ssAbout {
		return nil
	}
	return tea.Batch(settingsAboutPulseCmd(), settingsAboutWaveCmd())
}

func (s Settings) nextField() settingsField {
	fields := s.visibleFields()
	if len(fields) == 0 {
		return s.focusedField
	}
	for i, f := range fields {
		if f == s.focusedField {
			if i < len(fields)-1 {
				return fields[i+1]
			}
			return s.focusedField
		}
	}
	return fields[0]
}

func (s Settings) prevField() settingsField {
	fields := s.visibleFields()
	if len(fields) == 0 {
		return s.focusedField
	}
	for i, f := range fields {
		if f == s.focusedField {
			if i > 0 {
				return fields[i-1]
			}
			return s.focusedField
		}
	}
	return fields[len(fields)-1]
}

func (s Settings) isTextInput() bool {
	if s.focusedPane != settingsPaneDetail {
		return false
	}
	switch s.focusedField {
	case sfBrowser, sfFeedMaxBody, sfFeedRefreshInterval, sfFeedRetentionDays, sfFeedMuteKeywords, sfReadingWidth, sfAPIKey, sfOllamaURL, sfOllamaModel, sfSavePath, sfInterest1, sfInterest2, sfInterest3, sfInterest4, sfInterest5, sfInterest6, sfInterest7, sfInterest8,
		sfRetroBg, sfRetroFg, sfRetroAccent:
		return true
	}
	return false
}

func (s Settings) updateFocusedTextInput(msg tea.Msg) (Settings, tea.Cmd, bool) {
	s.clearAITestFeedback()
	var cmd tea.Cmd
	switch s.focusedField {
	case sfBrowser:
		s.browserInput, cmd = s.browserInput.Update(msg)
	case sfReadingWidth:
		s.readingWidthInput, cmd = s.readingWidthInput.Update(msg)
	case sfFeedMaxBody:
		s.feedMaxBodyInput, cmd = s.feedMaxBodyInput.Update(msg)
	case sfFeedRefreshInterval:
		s.refreshIntervalInput, cmd = s.refreshIntervalInput.Update(msg)
	case sfFeedRetentionDays:
		s.retentionDaysInput, cmd = s.retentionDaysInput.Update(msg)
	case sfFeedMuteKeywords:
		s.muteKeywordsInput, cmd = s.muteKeywordsInput.Update(msg)
	case sfAPIKey:
		switch s.providerIdx {
		case 1:
			s.openaiInput, cmd = s.openaiInput.Update(msg)
		case 2:
			s.claudeInput, cmd = s.claudeInput.Update(msg)
		case 3:
			s.geminiInput, cmd = s.geminiInput.Update(msg)
		}
	case sfOllamaURL:
		s.ollamaURLInput, cmd = s.ollamaURLInput.Update(msg)
	case sfOllamaModel:
		s.ollamaModelInput, cmd = s.ollamaModelInput.Update(msg)
	case sfSavePath:
		s.savePathInput, cmd = s.savePathInput.Update(msg)
	case sfInterest1, sfInterest2, sfInterest3, sfInterest4, sfInterest5, sfInterest6, sfInterest7, sfInterest8:
		i := s.focusedField - sfInterest1
		s.interestInputs[i], cmd = s.interestInputs[i].Update(msg)
	case sfRetroBg:
		s.retroBgInput, cmd = s.retroBgInput.Update(msg)
	case sfRetroFg:
		s.retroFgInput, cmd = s.retroFgInput.Update(msg)
	case sfRetroAccent:
		s.retroAccentInput, cmd = s.retroAccentInput.Update(msg)
	}
	return s, cmd, false
}

func selectedAIKeyFormat(value string) string {
	value = strings.TrimSpace(value)
	switch {
	case strings.HasPrefix(value, "sk-ant-"):
		return "Claude"
	case strings.HasPrefix(value, "AIza"):
		return "Gemini"
	case strings.HasPrefix(value, "sk-"):
		return "OpenAI"
	default:
		return ""
	}
}

func selectedAIKeyExpectation(providerIdx int) (providerName, expectedPrefix string) {
	switch providerIdx {
	case 1:
		return "OpenAI", "sk-"
	case 2:
		return "Claude", "sk-ant-"
	case 3:
		return "Gemini", "AIza"
	default:
		return "", ""
	}
}

func (s Settings) selectedAIKeyValue() string {
	switch s.providerIdx {
	case 1:
		return strings.TrimSpace(s.openaiInput.Value())
	case 2:
		return strings.TrimSpace(s.claudeInput.Value())
	case 3:
		return strings.TrimSpace(s.geminiInput.Value())
	default:
		return ""
	}
}

func (s Settings) selectedAIKeyValidation() (string, bool) {
	providerName, expectedPrefix := selectedAIKeyExpectation(s.providerIdx)
	if providerName == "" {
		return "", true
	}

	value := s.selectedAIKeyValue()
	if value == "" {
		return fmt.Sprintf("%s key is empty; expected %s", providerName, expectedPrefix), false
	}

	format := selectedAIKeyFormat(value)
	if format == "" {
		return fmt.Sprintf("%s keys usually start with %s", providerName, expectedPrefix), false
	}
	if format != providerName {
		return fmt.Sprintf("Looks like %s, but %s is selected.", format, providerName), false
	}
	return fmt.Sprintf("Format looks like %s", providerName), true
}

func (s Settings) focusedTextInputCursorPosition() int {
	switch s.focusedField {
	case sfBrowser:
		return s.browserInput.Position()
	case sfReadingWidth:
		return s.readingWidthInput.Position()
	case sfFeedMaxBody:
		return s.feedMaxBodyInput.Position()
	case sfFeedRefreshInterval:
		return s.refreshIntervalInput.Position()
	case sfFeedRetentionDays:
		return s.retentionDaysInput.Position()
	case sfFeedMuteKeywords:
		return s.muteKeywordsInput.Position()
	case sfAPIKey:
		switch s.providerIdx {
		case 1:
			return s.openaiInput.Position()
		case 2:
			return s.claudeInput.Position()
		case 3:
			return s.geminiInput.Position()
		}
	case sfOllamaURL:
		return s.ollamaURLInput.Position()
	case sfOllamaModel:
		return s.ollamaModelInput.Position()
	case sfSavePath:
		return s.savePathInput.Position()
	case sfInterest1, sfInterest2, sfInterest3, sfInterest4, sfInterest5, sfInterest6, sfInterest7, sfInterest8:
		return s.interestInputs[s.focusedField-sfInterest1].Position()
	case sfRetroBg:
		return s.retroBgInput.Position()
	case sfRetroFg:
		return s.retroFgInput.Position()
	case sfRetroAccent:
		return s.retroAccentInput.Position()
	}
	return -1
}

func (s Settings) isPickerField() bool {
	switch s.focusedField {
	case sfProvider, sfDisplayDensity, sfTheme, sfDateFormat, sfPaneCorners:
		return true
	}
	return false
}

// ── Update ────────────────────────────────────────────────────────────────────

func (s Settings) Update(msg tea.Msg, keys KeyMap) (Settings, tea.Cmd, bool) {
	if _, ok := msg.(settingsAboutPulseMsg); ok {
		if s.activeSection != ssAbout {
			s.aboutGradientFrame = 0
			return s, nil, false
		}
		s.aboutGradientFrame++
		if s.aboutGradientFrame >= settingsAboutFrameReset {
			s.aboutGradientFrame = 0
		}
		if s.aboutRevealActive {
			s.aboutRevealFrame++
			if s.aboutRevealFrame >= settingsAboutRevealTotal {
				s.aboutRevealFrame = 0
				s.aboutRevealActive = false
			}
		}
		return s, settingsAboutPulseCmd(), false
	}
	if _, ok := msg.(settingsAboutWaveMsg); ok {
		if s.activeSection != ssAbout {
			s.aboutWaveFrame = 0
			return s, nil, false
		}
		s.aboutWaveFrame++
		// Settle after a while so an idle Tide stops redrawing the scene.
		if s.aboutWaveFrame >= settingsAboutWaveSettleFrame {
			return s, nil, false
		}
		return s, settingsAboutWaveCmd(), false
	}

	if res, ok := msg.(AIValidateDoneMsg); ok {
		s.aiValidatePending = false
		if res.Err != nil {
			s.aiTestError = res.Err.Error()
			s.aiTestOk = false
		} else {
			s.aiTestError = ""
			s.aiTestOk = true
		}
		return s, nil, false
	}

	// Route cursor-blink ticks to the active text input.
	if _, ok := msg.(tea.KeyMsg); !ok {
		if s.isTextInput() {
			return s.updateFocusedTextInput(msg)
		}
		return s, nil, false
	}

	key := msg.(tea.KeyMsg)
	if s.isTextInput() && key.Type == tea.KeyRunes {
		return s.updateFocusedTextInput(msg)
	}

	// Global: ctrl+s saves immediately. Esc from detail keeps edits in the
	// settings model and moves back to categories; esc from categories saves.
	switch key.String() {
	case "ctrl+s":
		return s.saveAndExit()
	case "esc":
		if s.focusedPane == settingsPaneDetail {
			s.setFocusedPane(settingsPaneSidebar)
			return s, nil, false
		}
		return s.saveAndExit()
	case "q":
		if s.focusedPane != settingsPaneSidebar {
			break
		}
		s.shouldSave = false
		s.shouldExit = true
		return s, nil, true
	}

	if s.focusedPane == settingsPaneSidebar {
		switch {
		case keyMatches(key, keys.Up):
			s.setActiveSection(s.prevSection())
			return s, s.aboutPulseCmd(), false
		case keyMatches(key, keys.Down):
			s.setActiveSection(s.nextSection())
			return s, s.aboutPulseCmd(), false
		case keyMatches(key, keys.Right), keyMatches(key, keys.Enter), keyMatches(key, keys.Tab):
			s.setFocusedPane(settingsPaneDetail)
			return s, nil, false
		default:
			return s, nil, false
		}
	}

	if s.isTextInput() && key.Type == tea.KeyLeft {
		if s.focusedTextInputCursorPosition() == 0 {
			s.setFocusedPane(settingsPaneSidebar)
			return s, nil, false
		}
		return s.updateFocusedTextInput(msg)
	}

	if !s.isTextInput() && !s.isPickerField() && keyMatches(key, keys.Left) {
		s.setFocusedPane(settingsPaneSidebar)
		return s, nil, false
	}

	if s.activeSection == ssChangelog && s.handleChangelogKey(key.String()) {
		return s, nil, false
	}

	// Tab / shift+tab navigate within the active section.
	switch {
	case keyMatches(key, keys.Tab):
		s.setFocusedField(s.nextField())
		return s, nil, false

	case key.String() == "shift+tab":
		s.setFocusedField(s.prevField())
		return s, nil, false
	}

	// Field-specific handling.
	switch s.focusedField {
	case sfBackToSections:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter), keyMatches(key, keys.Left):
			s.setFocusedPane(settingsPaneSidebar)
			return s, nil, false
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
			return s, nil, false
		case keyMatches(key, keys.Up):
			// Up from the back link stays put; it's the first focusable row.
			return s, nil, false
		}
		return s, nil, false
	case sfIcons:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.icons = !s.icons
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfShowPaneHeaders:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.showPaneHeaders = !s.showPaneHeaders
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfShowPaneBorders:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.showPaneBorders = !s.showPaneBorders
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfPaneCorners:
		switch {
		case keyMatches(key, keys.Left):
			s.paneCornersIdx = (s.paneCornersIdx + len(paneCornersLabels) - 1) % len(paneCornersLabels)
			s.setFocusedField(sfPaneCorners)
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) || keyMatches(key, keys.Right):
			s.paneCornersIdx = (s.paneCornersIdx + 1) % len(paneCornersLabels)
			s.setFocusedField(sfPaneCorners)
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfDateFormat:
		if keyMatches(key, keys.Left) {
			s.dateFormatIdx = (s.dateFormatIdx + len(dateFormatLabels) - 1) % len(dateFormatLabels)
			s.setFocusedField(sfDateFormat)
		} else if keyMatches(key, keys.Right) || keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.dateFormatIdx = (s.dateFormatIdx + 1) % len(dateFormatLabels)
			s.setFocusedField(sfDateFormat)
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfDisplayDensity:
		switch {
		case keyMatches(key, keys.Left):
			s.layoutDensityIdx = (s.layoutDensityIdx + len(layoutDensityLabels) - 1) % len(layoutDensityLabels)
			s.setFocusedField(sfDisplayDensity)
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) || keyMatches(key, keys.Right):
			s.layoutDensityIdx = (s.layoutDensityIdx + 1) % len(layoutDensityLabels)
			s.setFocusedField(sfDisplayDensity)
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfTheme:
		pt := PickableThemes()
		switch {
		case keyMatches(key, keys.Left):
			s.themeIdx = (s.themeIdx + len(pt) - 1) % len(pt)
			s.themeName = pt[s.themeIdx].Name
			s.syncMaskedEchoChars()
			s.ensureSectionFieldVisible(ssDisplay)
			s.setFocusedField(sfTheme)
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) || keyMatches(key, keys.Right):
			s.themeIdx = (s.themeIdx + 1) % len(pt)
			s.themeName = pt[s.themeIdx].Name
			s.syncMaskedEchoChars()
			s.ensureSectionFieldVisible(ssDisplay)
			s.setFocusedField(sfTheme)
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfMarkReadOnOpen:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.markReadOnOpen = !s.markReadOnOpen
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfMarkReadOnFocus:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.markReadOnFocus = !s.markReadOnFocus
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfFocusLine:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.focusLine = !s.focusLine
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfShadow:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.shadow = !s.shadow
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfTransparent:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.transparent = !s.transparent
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfOmarchyBar:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.omarchyBar = !s.omarchyBar
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfDefaultUnreadOnly:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.defaultUnreadOnly = !s.defaultUnreadOnly
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfRememberFolders:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.rememberFolders = !s.rememberFolders
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfActionableLinks:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.actionableLinks = !s.actionableLinks
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfFilterLinks:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.filterLinks = !s.filterLinks
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfArticleImages:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.articleImages = !s.articleImages
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfWrapListTitles:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.wrapListTitles = !s.wrapListTitles
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfWrapArticleTitle:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.wrapArticleTitle = !s.wrapArticleTitle
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfConfirmQuit:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.confirmQuit = !s.confirmQuit
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfLearningEnabled, sfResetLearning:
		return s.updateInterestField(key, keys)
	case sfMarkReadOnSummarize:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.markReadOnSummarize = !s.markReadOnSummarize
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfUpdateCheckOnStartup:
		if keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) {
			s.updateCheckOnStartup = !s.updateCheckOnStartup
		} else if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
		} else if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
		}

	case sfUpdateCheckNow:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionCheckUpdates
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfUpdateInstallNow:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionInstallUpdate
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfUpdateDismissVersion:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionDismissVersion
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfUpdateManualCommand:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) || keyMatches(key, keys.CopyText):
			s.action = settingsActionCopyManualInstall
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfUpdateRestartNow:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionRestartAfterUpdate
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfAboutHeart:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.aboutRevealActive = true
			s.aboutRevealFrame = 0
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfAboutSponsor:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionOpenSponsor
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfAboutRepo:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionOpenRepo
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfAboutIssues:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			s.action = settingsActionOpenIssues
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfTestAIConnection:
		switch {
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter):
			if s.aiValidatePending {
				return s, nil, false
			}
			if s.providerIdx == 0 {
				s.aiTestError = "choose an AI provider first"
				s.aiTestOk = false
				return s, nil, false
			}
			if msg, ok := s.selectedAIKeyValidation(); !ok {
				s.aiTestError = msg
				s.aiTestOk = false
				return s, nil, false
			}
			s.aiValidatePending = true
			s.aiTestError = ""
			s.aiTestOk = false
			cfg := s.draftAIConfig()
			return s, validateAICredentialsCmd(cfg), false
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}
		return s, nil, false

	case sfProvider:
		switch {
		case keyMatches(key, keys.Left):
			s.clearAITestFeedback()
			s.providerIdx = (s.providerIdx + len(aiProviderLabels) - 1) % len(aiProviderLabels)
			s.ensureSectionFieldVisible(ssAI)
			s.setFocusedField(sfProvider)
		case keyMatches(key, keys.Space) || keyMatches(key, keys.Enter) || keyMatches(key, keys.Right):
			s.clearAITestFeedback()
			s.providerIdx = (s.providerIdx + 1) % len(aiProviderLabels)
			s.ensureSectionFieldVisible(ssAI)
			s.setFocusedField(sfProvider)
		case keyMatches(key, keys.Down):
			s.setFocusedField(s.nextField())
		case keyMatches(key, keys.Up):
			s.setFocusedField(s.prevField())
		}

	case sfBrowser, sfFeedMaxBody, sfFeedRefreshInterval, sfFeedRetentionDays, sfFeedMuteKeywords, sfReadingWidth, sfAPIKey, sfOllamaURL, sfOllamaModel, sfSavePath,
		sfInterest1, sfInterest2, sfInterest3, sfInterest4, sfInterest5, sfInterest6, sfInterest7, sfInterest8,
		sfRetroBg, sfRetroFg, sfRetroAccent:
		// Enter advances to next field; everything else goes to the text input.
		if keyMatches(key, keys.Enter) {
			s.setFocusedField(s.nextField())
			return s, nil, false
		}
		if keyMatches(key, keys.Up) {
			s.setFocusedField(s.prevField())
			return s, nil, false
		}
		if keyMatches(key, keys.Down) {
			s.setFocusedField(s.nextField())
			return s, nil, false
		}
		return s.updateFocusedTextInput(msg)
	}

	return s, nil, false
}

func (s Settings) saveAndExit() (Settings, tea.Cmd, bool) {
	s.shouldSave = true
	s.shouldExit = true
	return s, nil, true
}

// ── View ──────────────────────────────────────────────────────────────────────

func (s Settings) View(width, height int, chrome managerChrome) string {
	gap := lipgloss.NewStyle().Background(chrome.baseBg).Width(width).Render("")
	hints := s.viewHints(width, chrome)
	bodyH := max(1, height-lipgloss.Height(gap)-lipgloss.Height(hints))
	body := s.viewSplit(width, bodyH, chrome)

	return lipgloss.JoinVertical(lipgloss.Left, gap, body, hints)
}

// settingsDetailSize is the area the detail pane gets inside a Settings panel
// of the given size: the sidebar split plus the gap and hint rows.
func settingsDetailSize(width, height int) (int, int) {
	leftW := clamp(width/4, 14, 18)
	if width-leftW-1 < 32 {
		leftW = max(14, width-33)
	}
	return max(18, width-leftW-1), max(1, height-2)
}

func (s Settings) viewSplit(width, height int, chrome managerChrome) string {
	leftW := clamp(width/4, 14, 18)
	if width-leftW-1 < 32 {
		leftW = max(14, width-33)
	}
	rightW := max(18, width-leftW-1)
	left := s.viewSectionsPane(leftW, height, chrome)
	right := s.viewSectionPane(rightW, height, chrome)
	dividerGlyph := "│"
	if chrome.plainUI {
		dividerGlyph = "|"
	}
	dividerCell := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(chrome.border).
		Render(dividerGlyph)
	separator := strings.TrimSuffix(strings.Repeat(dividerCell+"\n", height), "\n")
	return lipgloss.JoinHorizontal(lipgloss.Top, left, separator, right)
}

func (s Settings) viewSectionsPane(width, height int, chrome managerChrome) string {
	blank := lipgloss.NewStyle().Background(chrome.baseBg).Width(width).Render("")
	rows := make([]string, 0, settingsSectionCount*2)
	for i, label := range settingsSectionLabels {
		selected := settingsSection(i) == s.activeSection
		subtitle := ""
		if settingsSection(i) == ssAI && s.providerIdx > 0 {
			subtitle = strings.ToLower(aiProviderLabels[s.providerIdx])
		}
		if i > 0 {
			rows = append(rows, blank)
		}
		rows = append(rows, s.renderSectionNavRow(width, label, subtitle, selected, s.focusedPane == settingsPaneSidebar, chrome))
	}
	body := lipgloss.JoinVertical(lipgloss.Left, rows...)
	section := clampView(body, width, height, chrome.baseBg)
	return lipgloss.NewStyle().Width(width).Height(height).Background(chrome.baseBg).Render(section)
}

func (s Settings) viewSectionPane(width, height int, chrome managerChrome) string {
	if s.activeSection == ssPlugins && s.embeddedPlugins != nil {
		return lipgloss.NewStyle().Width(width).Height(height).Background(chrome.baseBg).Render(clampView(s.embeddedPlugins(width, height), width, height, chrome.baseBg))
	}
	if s.activeSection == ssAbout && !chrome.plainUI {
		// The ocean scene fills the pane on black, with no title row.
		black := lipgloss.Color("#000000")
		chrome.baseBg = black
		chrome.muted = readableText(chrome.muted, black, 4.5)
		s.detailHeight = height
		body := s.viewSectionBody(width, chrome)
		return lipgloss.NewStyle().Width(width).Height(height).Background(black).Render(s.scrollSectionBody(body, width, height, chrome))
	}
	title := settingsSectionLabels[s.activeSection]
	body := s.viewSectionBody(width, chrome)
	titleRow := softRail(chrome, s.focusedPane == settingsPaneDetail, chrome.baseBg) +
		lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.accent).Bold(true).Render(title)
	titleRow = padStyled(titleRow, width, chrome.baseBg)
	headingGap := lipgloss.NewStyle().Background(chrome.baseBg).Width(width).Render("")
	bodyHeight := max(1, height-2)
	if s.activeSection == ssChangelog && s.changelog != nil {
		s.changelog.page, s.changelog.total = bodyHeight, len(body.lines)
	}
	section := lipgloss.JoinVertical(lipgloss.Left, titleRow, headingGap, s.scrollSectionBody(body, width, bodyHeight, chrome))
	return lipgloss.NewStyle().Width(width).Height(height).Background(chrome.baseBg).Render(section)
}

func (s Settings) scrollSectionBody(body settingsSectionBody, width, height int, chrome managerChrome) string {
	if len(body.lines) == 0 {
		return clampView("", width, height, chrome.baseBg)
	}
	offset := 0
	if s.activeSection == ssChangelog {
		offset = clamp(s.changelogScroll, 0, max(0, len(body.lines)-height))
	} else if anchor, ok := body.anchors[s.focusedField]; ok {
		offset = settingsScrollOffset(len(body.lines), anchor, height)
	}
	end := min(len(body.lines), offset+height)
	return clampView(strings.Join(body.lines[offset:end], "\n"), width, height, chrome.baseBg)
}

func settingsScrollOffset(totalLines, anchorLine, height int) int {
	if totalLines <= height || height <= 0 {
		return 0
	}
	anchorLine = clamp(anchorLine, 0, totalLines-1)
	offset := anchorLine - height/2
	return clamp(offset, 0, totalLines-height)
}

func (s Settings) viewSectionBody(width int, chrome managerChrome) settingsSectionBody {
	if s.activeSection == ssChangelog {
		return s.renderChangelogSection(width, chrome)
	}
	if s.activeSection == ssAbout {
		var body settingsSectionBody
		if chrome.plainUI {
			body = s.renderPlainAboutSection(width, chrome)
		} else {
			body = s.renderAboutOceanSection(width, chrome)
		}
		body = s.prependBackLink(body, width, chrome)
		return body
	}

	b := newSettingsFormBuilder(s, width, chrome)
	b.addBackLink()
	switch s.activeSection {
	case ssDisplay:
		b.addGroup("Appearance")
		b.addThemeSelector()
		b.addToggle("Transparent background", s.transparent, sfTransparent)
		b.addDensitySelector()
		b.addToggle("Icons", s.icons, sfIcons)
		b.addDateFormatSelector()
		if config.IsRetroTerminalTheme(s.themeName) {
			b.addGroup("Terminal colors")
			b.addInput("VT background (#rrggbb)", s.retroBgInput, sfRetroBg)
			b.addInput("VT foreground (#rrggbb)", s.retroFgInput, sfRetroFg)
			b.addInput("VT accent (#rrggbb)", s.retroAccentInput, sfRetroAccent)
		}
		b.addGroup("Panes")
		b.addToggle("Pane header bars", s.showPaneHeaders, sfShowPaneHeaders)
		b.addToggle("Pane borders", s.showPaneBorders, sfShowPaneBorders)
		if s.showPaneBorders {
			b.addPaneCornersSelector()
		}
		b.addToggle("Modal drop shadow", s.shadow, sfShadow)
		b.addGroup("Reading")
		b.addInput("Reading width (columns)", s.readingWidthInput, sfReadingWidth)
		b.addToggle("Focus line", s.focusLine, sfFocusLine)
		b.addToggle("Actionable article links", s.actionableLinks, sfActionableLinks)
		b.addToggle("Filter links from articles", s.filterLinks, sfFilterLinks)
		b.addToggle("Article images", s.articleImages, sfArticleImages)
		b.addToggle("Wrap list titles", s.wrapListTitles, sfWrapListTitles)
		b.addToggle("Wrap article title", s.wrapArticleTitle, sfWrapArticleTitle)
		b.addGroup("Behavior")
		b.addToggle("Default to unread only", s.defaultUnreadOnly, sfDefaultUnreadOnly)
		b.addToggle("Remember collapsed folders", s.rememberFolders, sfRememberFolders)
		b.addToggle("Mark read on open", s.markReadOnOpen, sfMarkReadOnOpen)
		b.addToggle("Mark read on focus", s.markReadOnFocus, sfMarkReadOnFocus)
		b.addInput("Browser command", s.browserInput, sfBrowser)
		b.addToggle("Confirm before quitting", s.confirmQuit, sfConfirmQuit)

	case ssFeeds:
		if s.omarchyBarAvailable {
			b.addGroup("Omarchy bar")
			b.addToggle("Show in Omarchy bar", s.omarchyBar, sfOmarchyBar)
		}
		b.addGroup("Refresh")
		b.addInput("Refresh every (minutes)", s.refreshIntervalInput, sfFeedRefreshInterval)
		b.addInput("Feed max size (MiB)", s.feedMaxBodyInput, sfFeedMaxBody)
		b.addGroup("Library")
		b.addInput("Delete read after (days)", s.retentionDaysInput, sfFeedRetentionDays)
		b.addValue("Stored", s.storage.summary(), false)
		b.addGroup("Filtering")
		b.addInput("Mute titles containing", s.muteKeywordsInput, sfFeedMuteKeywords)
	case ssPlugins:
		// The plugin manager is rendered inline by the host (embeddedPlugins).
		b.addGroup("Plugins")

	case ssUpdates:
		b.addGroup("Updates")
		b.addValue("Current version", s.update.currentVersion, false)
		b.addToggle("Check on startup", s.updateCheckOnStartup, sfUpdateCheckOnStartup)
		if !s.update.lastChecked.IsZero() {
			b.addValue("Last checked", relativeTime(s.update.lastChecked), false)
		}
		b.addAction("Check now", "", sfUpdateCheckNow)
		if s.update.latestVersion != "" {
			b.addValue("Latest version", s.update.latestVersion, false)
		}
		if !s.update.publishedAt.IsZero() {
			b.addValue("Published", s.update.publishedAt.Format("Jan 2, 2006"), false)
		}
		b.addValue("Status", s.update.statusLabel(), false)
		if s.updateNowActionVisible() {
			b.addAction("Update now", "Update now", sfUpdateInstallNow)
		}
		if s.updateInstallActionsVisible() {
			b.addAction("Ignore", "", sfUpdateDismissVersion)
		}
		if s.update.manualCommand != "" {
			focused := s.focusedField == sfUpdateManualCommand
			b.markAnchor(sfUpdateManualCommand)
			for _, line := range s.manualInstallCommandLines(b.width, s.update.manualCommand, focused, chrome) {
				b.addLine(line)
			}
			if hint := s.fieldHint(sfUpdateManualCommand); hint != "" {
				b.addHint(hint)
			}
			b.addBlank()
		}
		if s.update.restartable {
			b.addAction("Restart now", "launch updated Tide", sfUpdateRestartNow)
		}
		if s.update.shadowCommand != "" {
			hintStyle := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(chrome.muted)
			b.addBlank()
			b.addLine(hintStyle.Width(b.contentW).Render("  " + s.update.shadowPath + " is still earlier on PATH."))
			b.addLine(hintStyle.Width(b.contentW).Render("  Remove it so tide starts this version:"))
			for _, cl := range wrapShellCommand(s.update.shadowCommand, max(1, b.contentW-4)) {
				b.addLine(hintStyle.Width(b.contentW).Render("    " + cl))
			}
		}

	case ssAI:
		b.addAISection()

	}

	if len(b.body.lines) == 0 {
		b.body.lines = append(b.body.lines, b.blank)
	}

	return b.body
}

type settingsFormBuilder struct {
	s          Settings
	width      int
	contentW   int
	labelW     int
	hintIndent string
	chrome     managerChrome
	ind        lipgloss.Style
	blank      string
	body       settingsSectionBody
}

func newSettingsFormBuilder(s Settings, width int, chrome managerChrome) settingsFormBuilder {
	contentW := max(1, width)
	labelW := formLabelWidth(contentW)
	return settingsFormBuilder{
		s:          s,
		width:      width,
		contentW:   contentW,
		labelW:     labelW,
		hintIndent: "",
		chrome:     chrome,
		ind:        lipgloss.NewStyle().Background(chrome.baseBg).Width(width),
		blank:      lipgloss.NewStyle().Background(chrome.baseBg).Width(width).Render(""),
		body:       settingsSectionBody{anchors: make(map[settingsField]int)},
	}
}

func (b *settingsFormBuilder) addLine(line string) {
	b.body.lines = append(b.body.lines, b.ind.Render(line))
}

func (b *settingsFormBuilder) addHint(text string) {
	for _, line := range renderFormHintLines(b.hintIndent+text, b.contentW, b.chrome) {
		b.addLine(line)
	}
}

func (b *settingsFormBuilder) addBlank() {
	b.body.lines = append(b.body.lines, b.blank)
}

func (b *settingsFormBuilder) markAnchor(field settingsField) {
	b.body.anchors[field] = len(b.body.lines)
}

func (b *settingsFormBuilder) addBackLink() {
	b.markAnchor(sfBackToSections)
	b.addLine(b.s.renderBackLinkRow(b.s.focusedField == sfBackToSections, b.width, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addGroup(label string) {
	b.addLine(renderSoftGroupTitle(label, b.contentW, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addControl(label string, field settingsField, control string) {
	b.markAnchor(field)
	b.addLine(renderSoftRow(label, b.s.focusedField == field, control, b.contentW, b.labelW, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addToggle(label string, on bool, field settingsField) {
	focused := b.s.focusedField == field
	b.markAnchor(field)
	b.addLine(b.s.renderToggle(label, on, focused, b.width, b.chrome))
	if hint := b.s.fieldHint(field); hint != "" {
		b.addHint(hint)
	}
	b.addBlank()
}

func (b *settingsFormBuilder) addInput(label string, input textinput.Model, field settingsField) {
	focused := b.s.focusedField == field
	rowFieldW := max(1, b.contentW-b.labelW)
	controlW := max(1, rowFieldW-4)
	fieldW := min(controlW, b.s.inputWidth(field, controlW))
	control := renderInsetControl(renderTextInput(input, fieldW, focused, false, b.chrome), rowFieldW, 2, b.chrome)
	b.markAnchor(field)
	b.addLine(renderSoftRow(label, focused, control, b.contentW, b.labelW, b.chrome))
	if hint := b.s.fieldHint(field); hint != "" {
		b.addHint(hint)
	}
	b.addBlank()
}

func (b *settingsFormBuilder) addBareInput(input textinput.Model, field settingsField) {
	focused := b.s.focusedField == field
	inputW := max(1, b.contentW-4)
	b.markAnchor(field)
	b.addLine(renderInsetControl(renderTextInput(input, inputW, focused, false, b.chrome), b.contentW, 2, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addValue(label, value string, focused bool) {
	if value == "" {
		return
	}
	b.addLine(b.s.renderValueRow(label, value, focused, b.width, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addAction(label, hint string, field settingsField) {
	focused := b.s.focusedField == field
	b.markAnchor(field)
	b.addLine(b.s.renderActionRow(label, hint, focused, b.width, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addThemeSelector() {
	b.markAnchor(sfTheme)
	b.addLine(b.s.renderThemeSelector(b.width, b.chrome))
	b.addBlank()
}

func (b *settingsFormBuilder) addDensitySelector() {
	b.markAnchor(sfDisplayDensity)
	b.addLine(b.s.renderDensitySelector(b.width, b.chrome))
	if hint := b.s.fieldHint(sfDisplayDensity); hint != "" {
		b.addHint(hint)
	}
	b.addBlank()
}

func (b *settingsFormBuilder) addPaneCornersSelector() {
	b.markAnchor(sfPaneCorners)
	b.addLine(b.s.renderPaneCornersSelector(b.width, b.chrome))
	if hint := b.s.fieldHint(sfPaneCorners); hint != "" {
		b.addHint(hint)
	}
	b.addBlank()
}

func (b *settingsFormBuilder) addDateFormatSelector() {
	b.markAnchor(sfDateFormat)
	b.addLine(b.s.renderDateFormatSelector(b.width, b.chrome))
	if hint := b.s.fieldHint(sfDateFormat); hint != "" {
		b.addHint(hint)
	}
	b.addBlank()
}

func (b *settingsFormBuilder) addAISection() {
	b.addGroup("Provider credentials")
	b.addControl("Provider", sfProvider, renderSettingsPicker(min(max(12, b.contentW-b.labelW), 18), aiProviderLabels[b.s.providerIdx], b.s.focusedField == sfProvider, b.chrome))

	switch b.s.providerIdx {
	case 1:
		b.addBareInput(b.s.openaiInput, sfAPIKey)
	case 2:
		b.addBareInput(b.s.claudeInput, sfAPIKey)
	case 3:
		b.addBareInput(b.s.geminiInput, sfAPIKey)
	case 4:
		b.addInput("Ollama URL", b.s.ollamaURLInput, sfOllamaURL)
		b.addInput("Model", b.s.ollamaModelInput, sfOllamaModel)
	}

	b.addAITestConnection()
	b.addGroup("Summary output")
	b.addBareInput(b.s.savePathInput, sfSavePath)

	b.addControl("Mark read on summarize", sfMarkReadOnSummarize,
		renderSoftToggle(b.s.markReadOnSummarize, b.s.focusedField == sfMarkReadOnSummarize, b.chrome))
	b.addInterestSettings()
}

func (b *settingsFormBuilder) addAITestConnection() {
	focused := b.s.focusedField == sfTestAIConnection
	b.markAnchor(sfTestAIConnection)
	badge := b.s.renderAITestBadge(focused, b.chrome)
	status := b.s.renderAIConnectionStatus(max(1, b.contentW-b.labelW-lipgloss.Width(badge)-1), focused, b.chrome)
	gap := lipgloss.NewStyle().Background(b.chrome.baseBg).Render(" ")
	b.addLine(renderFormControlRow(badge+gap+status, b.contentW, b.chrome))
	b.addBlank()
}

type aiConnectionState int

const (
	aiConnectionIdle aiConnectionState = iota
	aiConnectionPending
	aiConnectionSuccess
	aiConnectionError
)

func (s Settings) aiConnectionState() aiConnectionState {
	switch {
	case s.aiValidatePending:
		return aiConnectionPending
	case s.aiTestError != "":
		return aiConnectionError
	case s.aiTestOk:
		return aiConnectionSuccess
	default:
		return aiConnectionIdle
	}
}

func (s Settings) aiConnectionStatusLabel() string {
	switch s.aiConnectionState() {
	case aiConnectionPending:
		return "checking"
	case aiConnectionError:
		return "failed"
	case aiConnectionSuccess:
		return "ok"
	default:
		return "ready"
	}
}

func (s Settings) inputWidth(field settingsField, maxWidth int) int {
	switch field {
	case sfFeedMaxBody, sfFeedRefreshInterval, sfFeedRetentionDays, sfReadingWidth:
		return min(maxWidth, 12)
	case sfRetroBg, sfRetroFg, sfRetroAccent:
		return min(maxWidth, 44)
	case sfBrowser, sfSavePath:
		return min(maxWidth, 36)
	case sfOllamaURL, sfOllamaModel:
		return min(maxWidth, 44)
	default:
		return min(maxWidth, 32)
	}
}

// Wide enough for "Feed max size (MiB)" with sectionLabel horizontal padding inside Width().
const labelColW = 22

func (s Settings) viewHints(width int, chrome managerChrome) string {
	if s.focusedPane == settingsPaneSidebar {
		return renderSoftHints(width, chrome,
			"↑/↓", "section",
			"→", "edit",
			"esc", "save & close",
			"q", "discard",
		)
	}
	if s.activeSection == ssPlugins && s.embeddedPlugins != nil {
		return renderSoftHints(width, chrome, "esc", "sections")
	}
	if s.isPickerField() {
		return renderSoftHints(width, chrome,
			"←/→", "change",
			"↑/↓", "field",
			"tab", "next",
			"esc", "categories",
		)
	}
	if s.activeSection == ssChangelog {
		return renderSoftHints(width, chrome,
			"↑/↓", "scroll",
			"space", "page",
			"home/end", "top/bottom",
			"esc", "categories",
		)
	}
	if s.activeSection == ssUpdates && s.focusedField == sfUpdateManualCommand {
		return renderSoftHints(width, chrome,
			"enter", "copy",
			"c", "copy",
			"tab", "next",
			"esc", "categories",
		)
	}
	return renderSoftHints(width, chrome,
		"←", "sections",
		"↑/↓", "field",
		"tab", "next",
		"esc", "categories",
	)
}

func (s Settings) renderSectionNavRow(width int, label, subtitle string, selected, paneFocused bool, chrome managerChrome) string {
	fg, subFg := chrome.muted, chrome.muted
	bold := false
	display := titleCaseSectionLabel(label)
	if selected {
		display = strings.ToUpper(label)
		fg = chrome.accent
		bold = true
	}

	marker := softRail(chrome, selected && paneFocused, chrome.baseBg)
	innerW := max(1, width-lipgloss.Width(marker)-1)
	var row string
	if subtitle == "" {
		row = padRight(truncate(display, innerW), innerW)
	} else {
		subW := lipgloss.Width(subtitle)
		labelW := max(1, innerW-subW-1)
		left := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(fg).Bold(bold).Width(labelW).Render(truncate(display, labelW))
		spacer := lipgloss.NewStyle().Background(chrome.baseBg).Width(1).Render("")
		right := lipgloss.NewStyle().Background(chrome.baseBg).Foreground(subFg).Render(subtitle)
		row = left + spacer + right
	}
	styled := marker + lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(fg).
		Bold(bold).
		Render(row)
	return padStyled(styled, width, chrome.baseBg)
}

// titleCaseSectionLabel converts an uppercase section label ("DISPLAY") to the
// quiet form used for unselected sidebar rows ("Display"). Short acronyms such
// as "AI" stay uppercase.
func titleCaseSectionLabel(label string) string {
	if label == "" || strings.ToUpper(label) != label || len([]rune(label)) <= 2 {
		return label
	}
	lower := strings.ToLower(label)
	return strings.ToUpper(lower[:1]) + lower[1:]
}

func (s Settings) renderFieldLabel(label string, focused bool, _ int, chrome managerChrome) string {
	style := chrome.sectionLabel
	if focused {
		style = chrome.sectionLabelActive
	}
	return style.Width(labelColW).Render(padRight(label, labelColW))
}

func (s Settings) renderValueRow(label, value string, focused bool, width int, chrome managerChrome) string {
	labelW := formLabelWidth(width)
	valueW := max(1, width-labelW)
	trimmed := strings.TrimSpace(value)
	lines := wrapShellCommand(trimmed, valueW)
	valueStyle := chrome.body.Foreground(chrome.text)
	if len(lines) == 1 {
		return renderSoftRow(label, focused, valueStyle.Width(valueW).Render(lines[0]), width, labelW, chrome)
	}
	padCont := lipgloss.NewStyle().Background(chrome.baseBg).Width(labelW).Render("")
	var b strings.Builder
	for i, line := range lines {
		if i == 0 {
			b.WriteString(renderSoftRow(label, focused, valueStyle.Render(line), width, labelW, chrome))
			continue
		}
		b.WriteString("\n")
		b.WriteString(padCont)
		b.WriteString(valueStyle.Render(line))
	}
	return b.String()
}

// manualInstallCommandLines renders the "Copy Command" label, COPY badge, and solid black bordered code block (one terminal line each).
// rowContentW is the usable width for this row; the box is drawn 5 cells narrower than that so it does not span the full detail width.
func (s Settings) manualInstallCommandLines(rowContentW int, command string, focused bool, chrome managerChrome) []string {
	labelRow := s.renderFieldLabel("Copy Command", focused, rowContentW, chrome) + s.renderBadge("COPY", focused, chrome)
	borderFg := lipgloss.Color("#2a2a2a")
	if focused {
		borderFg = chrome.highlight
	}
	codeBg := lipgloss.Color("#000000")
	kwFg := lipgloss.Color("#a6e3a1")
	flagFg := lipgloss.Color("#fab387")
	urlFg := lipgloss.Color("#f9e2af")
	pipeFg := lipgloss.Color("#89dceb")
	defFg := lipgloss.Color("#e8e8e8")
	boxW := max(1, rowContentW-5)
	// Border (2) + horizontal padding (2+2).
	innerTextW := max(1, boxW-6)
	wrapped := wrapShellCommand(command, innerTextW)
	styledLines := make([]string, 0, len(wrapped))
	for _, line := range wrapped {
		lineStyled := styleShellCommandLine(line, codeBg, kwFg, flagFg, urlFg, pipeFg, defFg)
		styledLines = append(styledLines, padStyledCodeLine(lineStyled, codeBg, innerTextW))
	}
	inner := lipgloss.JoinVertical(lipgloss.Left, styledLines...)
	box := lipgloss.NewStyle().
		Background(codeBg).
		Border(lipPaneBorder(chrome.plainUI)).
		BorderForeground(borderFg).
		PaddingTop(1).PaddingBottom(1).PaddingLeft(2).PaddingRight(2).
		Width(boxW).
		Align(lipgloss.Left).
		Render(inner)
	lines := []string{labelRow}
	lines = append(lines, strings.Split(box, "\n")...)
	return lines
}

func styleShellCommandLine(line string, bg, kwFg, flagFg, urlFg, pipeFg, defFg lipgloss.Color) string {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return lipgloss.NewStyle().Background(bg).Foreground(defFg).Render("")
	}
	var b strings.Builder
	for i, tok := range parts {
		if i > 0 {
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(defFg).Render(" "))
		}
		fg := shellTokenForeground(tok, kwFg, flagFg, urlFg, pipeFg, defFg)
		b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(fg).Render(tok))
	}
	return b.String()
}

func shellTokenForeground(tok string, kwFg, flagFg, urlFg, pipeFg, defFg lipgloss.Color) lipgloss.Color {
	if tok == "|" {
		return pipeFg
	}
	trim := strings.Trim(tok, `"'`)
	if strings.Contains(trim, "://") || strings.HasPrefix(strings.ToLower(trim), "http") {
		return urlFg
	}
	if strings.HasPrefix(tok, "-") {
		return flagFg
	}
	low := strings.ToLower(trim)
	if shellCommandKeywords[low] {
		return kwFg
	}
	if strings.Contains(tok, "/") || strings.HasPrefix(tok, "~/") {
		return defFg
	}
	if isNumericShellToken(trim) {
		return flagFg
	}
	return defFg
}

func isNumericShellToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func padStyledCodeLine(styled string, bg lipgloss.Color, targetCells int) string {
	w := lipgloss.Width(styled)
	if w >= targetCells {
		return styled
	}
	pad := targetCells - w
	return styled + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", pad))
}

func wrapShellCommand(s string, maxW int) []string {
	s = strings.TrimSpace(s)
	if maxW < 1 {
		maxW = 1
	}
	if s == "" {
		return []string{""}
	}
	words := strings.Fields(s)
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, w := range words {
		if lipgloss.Width(w) > maxW {
			flush()
			out = append(out, hardWrapString(w, maxW)...)
			continue
		}
		try := w
		if cur.Len() > 0 {
			try = cur.String() + " " + w
		}
		if lipgloss.Width(try) <= maxW {
			if cur.Len() > 0 {
				cur.WriteString(" ")
			}
			cur.WriteString(w)
		} else {
			flush()
			cur.WriteString(w)
		}
	}
	flush()
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func hardWrapString(s string, maxW int) []string {
	if maxW < 1 {
		maxW = 1
	}
	var out []string
	runes := []rune(s)
	for len(runes) > 0 {
		var b strings.Builder
		for len(runes) > 0 {
			nextR := runes[0]
			cand := b.String() + string(nextR)
			if b.Len() > 0 && lipgloss.Width(cand) > maxW {
				break
			}
			if b.Len() == 0 && lipgloss.Width(string(nextR)) > maxW {
				b.WriteRune(nextR)
				runes = runes[1:]
				break
			}
			b.WriteRune(nextR)
			runes = runes[1:]
		}
		if b.Len() > 0 {
			out = append(out, b.String())
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func (s Settings) renderBackLinkRow(focused bool, width int, chrome managerChrome) string {
	label := "← Back to sections"
	style := chrome.body.Foreground(chrome.muted)
	if focused {
		style = chrome.sectionLabelActive
	}
	return style.Width(max(1, width)).Render(label)
}

// prependBackLink inserts the back-link row and a blank separator at the top of an
// already-rendered section body, bumping existing anchors by the insertion count.
func (s Settings) prependBackLink(body settingsSectionBody, width int, chrome managerChrome) settingsSectionBody {
	ind := lipgloss.NewStyle().Background(chrome.baseBg).Width(width)
	blank := lipgloss.NewStyle().Background(chrome.baseBg).Width(width).Render("")
	prefix := []string{
		ind.Render(s.renderBackLinkRow(s.focusedField == sfBackToSections, width, chrome)),
		blank,
	}
	shift := len(prefix)
	out := settingsSectionBody{
		lines:   append(prefix, body.lines...),
		anchors: make(map[settingsField]int, len(body.anchors)+1),
	}
	out.anchors[sfBackToSections] = 0
	for f, i := range body.anchors {
		out.anchors[f] = i + shift
	}
	return out
}

func (s Settings) renderActionRow(label, hint string, focused bool, width int, chrome managerChrome) string {
	labelW := formLabelWidth(width)
	badge := s.renderBadge("ENTER", focused, chrome)
	hintText := ""
	if hint != "" {
		hintText = "  " + hint
	}
	controlW := max(1, width-2-labelW)
	control := badge + renderFormInlineStatus(hintText, max(1, controlW-lipgloss.Width(badge)), chrome)
	return renderSoftRow(label, focused, control, width, labelW, chrome)
}

func (s Settings) renderToggle(label string, on bool, focused bool, width int, chrome managerChrome) string {
	control := renderSoftToggle(on, focused, chrome)
	return renderSoftRow(label, focused, control, width, formLabelWidth(width), chrome)
}

func (u settingsUpdateState) statusLabel() string {
	switch u.state {
	case updateStateChecking:
		return "checking for Tide updates..."
	case updateStateAvailable:
		if u.dismissed {
			return "Tide update dismissed"
		}
		return "Tide update available"
	case updateStateDownloading:
		return "downloading Tide update..."
	case updateStateInstalling:
		return "installing Tide update..."
	case updateStateInstalled:
		if u.installedVersion != "" {
			return "Tide updated to " + u.installedVersion
		}
		return "Tide update installed"
	case updateStateNeedsElevation:
		return "admin permission required"
	case updateStateError:
		if u.err != "" {
			return u.err
		}
		return "update failed"
	default:
		if u.lastChecked.IsZero() {
			return "not checked yet"
		}
		return "up to date"
	}
}

func (s Settings) renderBadge(text string, focused bool, chrome managerChrome) string {
	return renderFormBadge(text, focused, chrome)
}

func (s Settings) aiTestBadgeColors(focused bool, chrome managerChrome) (lipgloss.Color, lipgloss.Color, bool) {
	switch s.aiConnectionState() {
	case aiConnectionPending:
		return chrome.pendingFg, contrastFg(chrome.pendingFg), true
	case aiConnectionSuccess:
		return chrome.successFg, contrastFg(chrome.successFg), true
	case aiConnectionError:
		return chrome.errorFg, contrastFg(chrome.errorFg), true
	default:
		if focused {
			return chrome.highlight, chrome.highlightFg, true
		}
		return chrome.accent, chrome.accentFg, false
	}
}

func (s Settings) renderAITestBadge(focused bool, chrome managerChrome) string {
	text := "TEST"
	bg, fg, bold := s.aiTestBadgeColors(focused, chrome)
	return renderFormBadgeStyled(text, max(7, lipgloss.Width(text)+2), bg, fg, bold)
}

func (s Settings) renderAIConnectionStatus(width int, focused bool, chrome managerChrome) string {
	state := s.aiConnectionState()
	if width <= 0 {
		return ""
	}

	glyph := aiConnectionStatusGlyph(chrome.plainUI, state)
	indicatorFg := chrome.muted
	labelFg := chrome.muted
	switch state {
	case aiConnectionPending:
		indicatorFg = chrome.pendingFg
	case aiConnectionSuccess:
		indicatorFg = chrome.successFg
		labelFg = chrome.text
	case aiConnectionError:
		indicatorFg = chrome.errorFg
		labelFg = chrome.errorFg
	}
	if focused && state == aiConnectionIdle {
		indicatorFg = chrome.text
		labelFg = chrome.text
	}

	indicator := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(indicatorFg).
		Bold(state != aiConnectionIdle).
		Render(glyph)
	if width <= lipgloss.Width(indicator) {
		return indicator
	}

	labelWidth := max(1, width-lipgloss.Width(indicator)-1)
	label := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(labelFg).
		Render(truncate(s.aiConnectionStatusLabel(), labelWidth))
	gap := lipgloss.NewStyle().Background(chrome.baseBg).Render(" ")
	return indicator + gap + label
}

func (s Settings) renderProviderSelector(width int, chrome managerChrome) string {
	focused := s.focusedField == sfProvider
	providerName := aiProviderLabels[s.providerIdx]
	labelW := formLabelWidth(width)
	pickerW := max(1, width-labelW-2) // minus the 2-cell focus rail
	return renderSoftRow("Provider", focused, renderSettingsPicker(pickerW, providerName, focused, chrome), width, labelW, chrome)
}

func (s Settings) renderDateFormatSelector(width int, chrome managerChrome) string {
	focused := s.focusedField == sfDateFormat
	name := dateFormatLabels[s.dateFormatIdx]
	labelW := formLabelWidth(width)
	pickerW := max(1, width-labelW-2) // minus the 2-cell focus rail
	return renderSoftRow("Dates", focused, renderSettingsPicker(pickerW, name, focused, chrome), width, labelW, chrome)
}

func (s Settings) renderDensitySelector(width int, chrome managerChrome) string {
	focused := s.focusedField == sfDisplayDensity
	name := layoutDensityLabels[s.layoutDensityIdx]
	labelW := formLabelWidth(width)
	pickerW := max(1, width-labelW-2) // minus the 2-cell focus rail
	return renderSoftRow("Layout density", focused, renderSettingsPicker(pickerW, name, focused, chrome), width, labelW, chrome)
}

func (s Settings) renderPaneCornersSelector(width int, chrome managerChrome) string {
	focused := s.focusedField == sfPaneCorners
	name := paneCornersLabels[s.paneCornersIdx]
	labelW := formLabelWidth(width)
	pickerW := max(1, width-labelW-2) // minus the 2-cell focus rail
	return renderSoftRow("Pane corners", focused, renderSettingsPicker(pickerW, name, focused, chrome), width, labelW, chrome)
}

func (s Settings) renderThemeSelector(width int, chrome managerChrome) string {
	focused := s.focusedField == sfTheme
	name := pickableThemeLabelAt(s.themeIdx)
	labelW := formLabelWidth(width)
	pickerW := max(1, width-labelW-2) // minus the 2-cell focus rail
	return renderSoftRow("Theme", focused, renderSettingsPicker(pickerW, name, focused, chrome), width, labelW, chrome)
}

// renderSettingsPicker delegates to the soft-panel picker: the ‹› affordance is
// pinned to the right edge instead of bracketing the value with ◀ ▶ chevrons.
// Kept as a named wrapper so the existing call sites need no change.
func renderSettingsPicker(width int, value string, focused bool, chrome managerChrome) string {
	return renderSoftPicker(width, value, focused, chrome)
}

func (s Settings) fieldHint(field settingsField) string {
	switch field {
	case sfBrowser:
		return "leave blank to use the system default browser"
	case sfFeedMaxBody:
		return "larger feeds need more memory; default is 10 MiB"
	case sfFeedRefreshInterval:
		return "how often feeds refresh in the background; 0 = only on startup and f/F"
	case sfFeedRetentionDays:
		return "0 keeps everything; starred, summarized and unread articles are never deleted"
	case sfFeedMuteKeywords:
		return "comma-separated; new articles whose title contains one arrive already read"
	case sfTransparent:
		return "let your terminal's background opacity show through the theme background; selected rows and dialogs stay solid"
	case sfShadow:
		return "darken the area just behind dialogs so they stand out from the panes; not used on the VT52 theme"
	case sfOmarchyBar:
		return "adds or removes Tide's unread count in the bar when you save; click it to open Tide"
	case sfReadingWidth:
		return "max columns for article text; 0 = no limit (e.g. 80, 100)"
	case sfTestAIConnection:
		if s.aiValidatePending {
			return "Contacting provider..."
		}
		if s.aiTestError != "" {
			return s.aiTestError
		}
		if s.aiTestOk {
			return "Connection OK."
		}
		return "Checks the current draft with the live provider."

	case sfAPIKey:
		if msg, ok := s.selectedAIKeyValidation(); msg != "" {
			if ok {
				return msg + "."
			}
			return msg
		}
		return "Only the active provider key is used."
	case sfOllamaURL:
		return "Local Ollama endpoint."
	case sfSavePath:
		return "Directory for exported markdown summaries."
	case sfRetroBg, sfRetroFg, sfRetroAccent:
		return "leave blank to use the built-in palette for this theme"
	case sfDisplayDensity:
		return "comfortable adds vertical spacing in lists; compact fits more rows on small terminals"
	case sfActionableLinks:
		return "enable ctrl+n / ctrl+p to select links in article content; o opens selected link"
	case sfFilterLinks:
		return "strip bare URLs from the article body text"
	case sfArticleImages:
		return "show the article's lead image at the top of the content pane (Kitty-capable terminals; i toggles per article)"
	case sfFocusLine:
		return "highlight the current readable line in the content pane"
	case sfShowPaneHeaders:
		return "show pane titles and shortcuts above content; when off, both move to the status line"
	case sfShowPaneBorders:
		return "frame each pane; when off, panes are separated by single divider lines and gain two rows"
	case sfPaneCorners:
		return "square or rounded corners on pane frames"
	case sfUpdateManualCommand:
		return "enter or c copies the command"
	default:
		return ""
	}
}

func (s Settings) renderAboutSection(width int, chrome managerChrome) settingsSectionBody {
	ind := lipgloss.NewStyle().Background(chrome.baseBg).Width(width)
	blank := lipgloss.NewStyle().Background(chrome.baseBg).Width(width).Render("")
	bodyW := max(1, width)
	lines := []string{}
	addBlock := func(block string) int {
		start := len(lines)
		lines = append(lines, strings.Split(block, "\n")...)
		return start
	}
	addBlock(ind.Render(s.renderAboutHero(bodyW, chrome)))
	lines = append(lines, blank)
	linksStart := addBlock(ind.Render(s.renderAboutLinks(bodyW, chrome)))
	lines = append(lines, blank)
	addBlock(ind.Render(s.renderAboutClosingNote(bodyW, chrome)))
	return settingsSectionBody{
		lines: lines,
		anchors: map[settingsField]int{
			sfAboutRepo:   linksStart,
			sfAboutIssues: linksStart,
		},
	}
}

// renderPlainAboutSection is the original About screen with a sponsor card,
// for plain themes that cannot draw the ocean scene.
func (s Settings) renderPlainAboutSection(width int, chrome managerChrome) settingsSectionBody {
	body := s.renderAboutSection(width, chrome)
	card := s.renderAboutLinkCard(max(1, width), "SPONSOR", "buy me a coffee", tideSponsorURL, s.focusedField == sfAboutSponsor, chrome)
	at := body.anchors[sfAboutRepo]
	lines := append([]string{}, body.lines[:at]...)
	lines = append(lines, strings.Split(card, "\n")...)
	shift := len(lines) - at
	body.lines = append(lines, body.lines[at:]...)
	body.anchors = map[settingsField]int{sfAboutSponsor: at, sfAboutRepo: at + shift, sfAboutIssues: at + shift}
	return body
}

func (s Settings) renderAboutHero(width int, chrome managerChrome) string {
	panelW := max(1, width-4)
	contentW := max(1, panelW-2)
	tagline := aboutCenterText(truncate("Your feeds, no algorithm, no bullshit", contentW), contentW)
	lines := []string{
		s.renderAboutHeroTextLine(aboutCenterText("TIDE", contentW), contentW, 0, true),
		s.renderAboutHeroTextLine("", contentW, 1, false),
		s.renderAboutHeroTextLine(tagline, contentW, 2, false),
		s.renderAboutHeroTextLine("", contentW, 3, false),
	}

	panelBg := lipgloss.Color("#000000")
	panel := lipgloss.NewStyle().
		Width(panelW).
		Background(panelBg).
		Border(lipPaneBorder(chrome.plainUI)).
		BorderForeground(lipgloss.Color("#193847")).
		BorderBackground(panelBg).
		Padding(0, 1).
		Render(strings.Join(lines, "\n"))

	return lipgloss.NewStyle().Width(width).Background(chrome.baseBg).Render(panel)
}

func (s Settings) renderAboutLinks(width int, chrome managerChrome) string {
	repoCard := s.renderAboutLinkCard(width, "REPOSITORY", "view source on GitHub", tideRepoURL, s.focusedField == sfAboutRepo, chrome)
	issuesCard := s.renderAboutLinkCard(width, "ISSUES", "report bugs or track changes", tideIssuesURL, s.focusedField == sfAboutIssues, chrome)

	if width < settingsAboutTwoColMinW {
		return lipgloss.JoinVertical(lipgloss.Left, repoCard, "", issuesCard)
	}

	leftW := max(20, (width-settingsAboutCardGap)/2)
	rightW := max(20, width-leftW-settingsAboutCardGap)
	repoCard = s.renderAboutLinkCard(leftW, "REPOSITORY", "view source on GitHub", tideRepoURL, s.focusedField == sfAboutRepo, chrome)
	issuesCard = s.renderAboutLinkCard(rightW, "ISSUES", "report bugs or track changes", tideIssuesURL, s.focusedField == sfAboutIssues, chrome)
	gap := lipgloss.NewStyle().
		Width(settingsAboutCardGap).
		Height(max(lipgloss.Height(repoCard), lipgloss.Height(issuesCard))).
		Background(chrome.baseBg).
		Render("")
	return lipgloss.JoinHorizontal(lipgloss.Top, repoCard, gap, issuesCard)
}

func (s Settings) renderAboutLinkCard(width int, title, hint, url string, focused bool, chrome managerChrome) string {
	bg := chrome.surfaceBg
	border := chrome.border
	titleFg := chrome.text
	bodyFg := chrome.muted
	urlFg := chrome.accent
	if focused {
		if isDark(bg) {
			bg = adjustLightness(bg, 0.07)
		} else {
			bg = adjustLightness(bg, -0.07)
		}
		border = chrome.highlight
		titleFg = chrome.text
		bodyFg = readableText(chrome.text, bg, 3.5)
		urlFg = titleFg
	}

	panelW := max(1, width-4)
	textW := max(1, panelW-2)
	badge := s.renderBadge("ENTER", focused, chrome)
	titleText := lipgloss.NewStyle().Background(bg).Foreground(titleFg).Bold(true).Render(title)
	titleGap := max(1, textW-lipgloss.Width(titleText)-lipgloss.Width(badge))
	titleLine := titleText + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", titleGap)) + badge

	bodyStyle := lipgloss.NewStyle().Background(bg).Foreground(bodyFg)
	urlStyle := lipgloss.NewStyle().Background(bg).Foreground(urlFg).Bold(focused)
	content := strings.Join([]string{
		clampView(titleLine, textW, 1, bg),
		bodyStyle.Width(textW).Render(truncate(hint, textW)),
		urlStyle.Width(textW).Render(truncate(url, textW)),
	}, "\n")

	card := lipgloss.NewStyle().
		Width(panelW).
		Background(bg).
		Border(lipPaneBorder(chrome.plainUI)).
		BorderForeground(border).
		BorderBackground(bg).
		Padding(0, 1).
		Render(content)

	return lipgloss.NewStyle().Width(width).Background(chrome.baseBg).Render(card)
}

func (s Settings) renderAboutClosingNote(width int, chrome managerChrome) string {
	signoff := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(chrome.muted).
		Italic(true).
		Width(max(1, width)).
		Align(lipgloss.Center).
		Render("Thanks for taking a look -allie")

	heart := lipgloss.NewStyle().
		Background(chrome.baseBg).
		Foreground(lipgloss.Color("#e64553")).
		Bold(true).
		Width(max(1, width)).
		Align(lipgloss.Center).
		Render("♥")

	heartBlock := lipgloss.NewStyle().
		Background(chrome.baseBg).
		PaddingTop(2).
		Render(heart)

	return lipgloss.NewStyle().
		Background(chrome.baseBg).
		PaddingTop(4).
		Render(lipgloss.JoinVertical(lipgloss.Left, signoff, heartBlock))
}

func (s Settings) renderAboutHeroTextLine(text string, width, row int, bold bool) string {
	runes := []rune(text)
	if len(runes) > width {
		runes = []rune(truncate(text, width))
	}

	var b strings.Builder
	for i := 0; i < width; i++ {
		ch := ' '
		if i < len(runes) {
			ch = runes[i]
		}
		sceneBg := aboutHeroBackground(s.aboutGradientFrame, row, i, width)
		sceneFg := aboutHeroTextForeground(sceneBg, row, ch)
		reveal, shimmer := aboutHeroRevealMask(s.aboutGradientFrame, row, i, width)
		bg := aboutHeroMaskedBackground(sceneBg, reveal, shimmer)
		fg := aboutHeroMaskedForeground(sceneFg, bg, reveal, shimmer, ch != ' ')
		b.WriteString(renderAboutHeroCell(ch, bg, fg, bold && reveal > 0.32))
	}
	return b.String()
}

func renderAboutHeroCell(ch rune, bg, fg lipgloss.Color, bold bool) string {
	return lipgloss.NewStyle().
		Background(bg).
		Foreground(fg).
		Bold(bold).
		Render(string(ch))
}

func aboutHeroBackground(frame, row, col, width int) lipgloss.Color {
	skyTop := lipgloss.Color("#071524")
	skyMid := lipgloss.Color("#0d2d45")
	horizon := lipgloss.Color("#15556f")
	waterTop := lipgloss.Color("#0c3b56")
	waterMid := lipgloss.Color("#0a3149")
	waterDeep := lipgloss.Color("#072235")
	foamGlow := lipgloss.Color("#5ca6bf")

	x := float64(col) / math.Max(1, float64(width-1))

	switch row {
	case 0:
		glow := clamp01(0.22 + 0.18*math.Sin(x*math.Pi))
		bg := blendLipglossColor(skyTop, skyMid, glow)
		bg = blendLipglossColor(bg, horizon, clamp01(0.12+0.10*math.Sin(x*6.4)))
		return bg
	case 1:
		horizonGlow := clamp01(0.42 + 0.24*math.Sin((x-0.5)*math.Pi))
		bg := blendLipglossColor(skyMid, horizon, horizonGlow)
		return blendLipglossColor(bg, foamGlow, clamp01(0.05+0.08*math.Sin(x*9.0)))
	case 2:
		swell := clamp01(0.26 + 0.18*math.Sin(x*8.8) + 0.12*math.Sin(x*15.0))
		bg := blendLipglossColor(waterTop, waterMid, swell)
		return blendLipglossColor(bg, horizon, clamp01(0.10+0.08*math.Sin(x*6.5)))
	default:
		trough := clamp01(0.22 + 0.16*math.Sin(x*10.5) + 0.08*math.Sin(x*21.0))
		bg := blendLipglossColor(waterMid, waterDeep, trough)
		return blendLipglossColor(bg, foamGlow, clamp01(0.06+0.05*math.Sin(x*12.0)))
	}
}

func aboutHeroTextForeground(bg lipgloss.Color, row int, ch rune) lipgloss.Color {
	if ch == ' ' {
		return readableText(lipgloss.Color("#dceef6"), bg, 4.5)
	}
	switch row {
	case 0:
		return readableText(lipgloss.Color("#f4fbff"), bg, 5)
	default:
		return readableText(lipgloss.Color("#c2dde9"), bg, 4.5)
	}
}

func aboutHeroRevealMask(frame, row, col, width int) (float64, float64) {
	span := math.Max(6, float64(width-1))
	travel := span + 16
	head := math.Mod(float64(frame)*0.78, travel) - 8
	center := head + float64(row)*1.2
	x := float64(col)

	trailWidth := math.Max(4.5, float64(width)*0.12)
	headWidth := math.Max(1.4, float64(width)*0.03)
	trailCenter := center - 4.2

	trailD := (x - trailCenter) / trailWidth
	bandD := (x - center) / (trailWidth * 0.62)
	shimmerD := (x - center) / headWidth
	trail := math.Exp(-trailD * trailD)
	band := math.Exp(-bandD * bandD)
	shimmer := math.Exp(-shimmerD * shimmerD)

	reveal := clamp01(trail*0.72 + band*0.54)
	return reveal, clamp01(shimmer)
}

func aboutHeroMaskedBackground(sceneBg lipgloss.Color, reveal, shimmer float64) lipgloss.Color {
	bg := blendLipglossColor(lipgloss.Color("#000000"), sceneBg, clamp01(reveal))
	if shimmer > 0 {
		bg = blendLipglossColor(bg, lipgloss.Color("#7edfff"), clamp01(shimmer*0.22))
	}
	return bg
}

func aboutHeroMaskedForeground(sceneFg, bg lipgloss.Color, reveal, shimmer float64, visible bool) lipgloss.Color {
	if !visible || reveal <= 0.03 {
		return lipgloss.Color("#000000")
	}
	fg := blendLipglossColor(lipgloss.Color("#000000"), sceneFg, clamp01(reveal*1.08))
	if shimmer > 0 {
		fg = blendLipglossColor(fg, lipgloss.Color("#ffffff"), clamp01(0.32+shimmer*0.46))
	}
	if contrastRatio(fg, bg) < 4.5 {
		return readableText(fg, bg, 4.5)
	}
	return fg
}

func aboutCenterText(s string, width int) string {
	runes := []rune(s)
	if len(runes) >= width {
		return string(runes[:width])
	}
	left := (width - len(runes)) / 2
	right := width - len(runes) - left
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", right)
}

func clamp01(v float64) float64 {
	return math.Max(0, math.Min(1, v))
}

func blendLipglossColor(a, b lipgloss.Color, t float64) lipgloss.Color {
	ar, ag, ab, okA := hexToRGB(a)
	br, bg, bb, okB := hexToRGB(b)
	if !okA || !okB {
		return a
	}
	t = math.Max(0, math.Min(1, t))
	r := ar + (br-ar)*t
	g := ag + (bg-ag)*t
	bl := ab + (bb-ab)*t
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x",
		uint8(math.Round(r*255)),
		uint8(math.Round(g*255)),
		uint8(math.Round(bl*255)),
	))
}
