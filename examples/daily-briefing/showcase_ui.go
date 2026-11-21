package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
)

type setupField struct {
	Key, Label, Value string
	Toggle            bool
}

type setupSection struct {
	Key, Title, Description string
	Fields                  []setupField
}

func setupSections(pr profile) []setupSection {
	on := func(v bool) string {
		if v {
			return "On"
		}
		return "Off"
	}
	place := func(p *location) string {
		if p == nil {
			return "Choose a location"
		}
		return p.Name
	}
	days := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	var selected []string
	for _, d := range pr.Weekdays {
		if d >= 0 && d < len(days) {
			selected = append(selected, days[d])
		}
	}
	return []setupSection{
		{"general", "GENERAL", "Name this briefing and choose its local time.", []setupField{{"name", "Name", pr.Name, false}, {"timezone", "Time zone", pr.Timezone, false}}},
		{"output", "OUTPUT", "Choose where each edition appears in Tide.", []setupField{{"dashboard", "Dashboard view", on(pr.Dashboard), true}, {"publish", "Daily reader article", on(pr.Publish), true}, {"order", "Section order", strings.Join(pr.Order, " → "), false}}},
		{"news", "NEWS", "Shape the stories included in your briefing.", []setupField{{"news", "Include news", on(pr.News), true}, {"feeds", "Choose feeds", "Choose feeds", false}, {"include", "Topics to include", pr.Include, false}, {"exclude", "Topics to skip", pr.Exclude, false}, {"hours", "Look back (hours)", strconv.Itoa(pr.Options.Hours), false}, {"max", "Maximum headlines", strconv.Itoa(pr.Options.MaxArticles), false}, {"per_feed", "Headlines per feed", strconv.Itoa(pr.Options.PerFeed), false}, {"unread", "Unread only", on(pr.Prefs.UnreadOnly), true}, {"saved", "Saved only", on(pr.SavedOnly), true}}},
		{"weather", "WEATHER", "Add a local forecast to each edition.", []setupField{{"weather", "Include weather", on(pr.Weather), true}, {"city", "Location", place(pr.WeatherLocation), false}, {"units", "Temperature units", map[bool]string{false: "Celsius", true: "Fahrenheit"}[pr.Fahrenheit], true}, {"forecast_days", "Forecast length (days)", strconv.Itoa(pr.WeatherDays), false}}},
		{"calendar", "CALENDAR", "Connect read-only calendars and choose what appears.", []setupField{{"calendar", "Include calendar", on(pr.Calendar), true}, {"calendar_add", "Connect subscription", "Add securely", false}, {"calendar_list", "Connected calendars", fmt.Sprintf("%d selected", len(pr.Calendars)), false}}},
		{"commute", "COMMUTE", "Build a traffic-aware driving commute.", []setupField{{"commute", "Include driving commute", on(pr.Commute), true}, {"traffic", "Traffic service", map[bool]string{false: "Add API key securely", true: "Connected — replace key"}[pr.TrafficRef != ""], false}, {"origin", "From", place(pr.Origin), false}, {"destination", "To", place(pr.Destination), false}, {"departure", "Departure time", pr.Departure, false}, {"weekdays", "Days of week", strings.Join(selected, ","), false}}},
		{"writing", "WRITING", "Control optional AI writing and what it may receive.", []setupField{{"ai", "Optional AI overview", on(pr.AI), true}, {"calendar_ai", "Share calendar with AI", on(pr.CalendarAI), true}, {"commute_ai", "Share commute with AI", on(pr.CommuteAI), true}}},
	}
}

func setupFields(pr profile) []setupField {
	var fields []setupField
	for _, section := range setupSections(pr) {
		fields = append(fields, section.Fields...)
	}
	return fields
}

func openSetupSection(s *showcaseState, key string, detail bool) {
	for i, section := range setupSections(s.Draft) {
		if section.Key == key {
			s.SettingsSection = i
			break
		}
	}
	s.FieldCursor = 0
	if detail {
		s.SettingsPane = 1
	} else {
		s.SettingsPane = 0
	}
}
func (p *briefing) showEvent(ctx context.Context, key string) {
	s := p.show
	if s == nil {
		return
	}
	if s.Loading {
		if key == "settings" {
			s.Mode = "settings_pending"
			s.Status = "Loading briefing settings…"
			return
		}
		if key == "r" {
			go p.loadShowcase()
		}
		return
	}
	if key == "settings" {
		p.stopShowcaseJob()
		if pr, ok := p.activeProfile(); ok {
			s.Draft = pr
			s.DraftNew = false
			s.Mode = "setup"
			openSetupSection(s, "output", false)
			s.Status = "Settings for this briefing"
		} else if len(s.Config.Profiles) > 0 {
			s.Draft = copyProfile(s.Config.Profiles[0])
			s.DraftNew = false
			s.Mode = "setup"
			openSetupSection(s, "output", false)
			s.Status = "Settings for this briefing"
		} else {
			s.Draft = copyProfile(s.Defaults)
			s.Draft.ID = uniqueID()
			s.Draft.Name = "My morning"
			s.DraftNew = true
			s.Mode = "setup"
			openSetupSection(s, "output", false)
			s.Status = "Create your first briefing"
		}
		return
	}
	if key == "c" && s.Busy {
		p.stopShowcaseJob()
		s.Status = "Cancelled. Your last published edition is unchanged."
		return
	}
	if s.Editing {
		switch key {
		case "enter":
			p.applyShowInput(ctx)
		case "b":
			s.Input += "b"
		case "backspace", "ctrl+h":
			r := []rune(s.Input)
			if len(r) > 0 {
				s.Input = string(r[:len(r)-1])
			}
		case "ctrl+u":
			s.Input = ""
		case "ctrl+g":
			s.Editing = false
			s.Input = ""
			s.Status = ""
		default:
			if !strings.HasPrefix(key, "ctrl+") && !strings.HasPrefix(key, "alt+") && !strings.HasPrefix(key, "shift+") && len(s.Input)+len(key) <= 512 {
				s.Input += key
			}
		}
		return
	}
	switch s.Mode {
	case "welcome":
		switch key {
		case "enter", "n":
			if len(s.Config.Profiles) > 0 {
				s.Draft = copyProfile(s.Config.Profiles[0])
				s.DraftNew = false
			} else {
				s.Draft = defaultProfile("My morning")
				s.DraftNew = true
			}
			s.Mode = "setup"
			openSetupSection(s, "general", false)
			s.Status = ""
		case "d":
			p.openSample()
		}
	case "profiles":
		switch key {
		case "j", "down":
			s.ProfileCursor = min(max(0, len(s.Config.Profiles)-1), s.ProfileCursor+1)
		case "k", "up":
			s.ProfileCursor = max(0, s.ProfileCursor-1)
		case "n":
			s.Draft = copyProfile(s.Defaults)
			s.Draft.ID = uniqueID()
			s.Draft.Name = "New briefing"
			s.DraftNew = true
			s.Mode = "setup"
			openSetupSection(s, "general", false)
			s.Status = ""
		case "d":
			p.openSample()
		case "enter", "e":
			if s.ProfileCursor < len(s.Config.Profiles) {
				pr := s.Config.Profiles[s.ProfileCursor]
				previousActive := s.Config.Active
				s.Config.Active = pr.ID
				if err := p.saveShowcaseConfig(ctx, s.Config); err != nil {
					s.Config.Active = previousActive
					s.Status = "The active briefing couldn't be saved"
					return
				}
				s.Report = dashboardReport{}
				p.cursor = 0
				p.prefs = pr.Prefs
				p.config = pr.Options
				if key == "e" || !pr.Complete {
					s.Draft = copyProfile(pr)
					s.DraftNew = false
					s.Mode = "setup"
					openSetupSection(s, "general", false)
				} else {
					s.Mode = "dashboard"
					p.startDashboard(false, false)
				}
			}
		}
	case "dashboard":
		switch key {
		case "b":
			p.stopShowcaseJob()
			s.Mode = "profiles"
			s.Report = dashboardReport{}
			s.Status = ""
		case "e", "s":
			p.stopShowcaseJob()
			if pr, ok := p.activeProfile(); ok {
				s.Draft = pr
				s.Mode = "setup"
				openSetupSection(s, "output", false)
				s.Status = ""
			}
		case "r":
			if s.Report.Sample {
				s.Report = sampleReport(s.Draft, time.Now())
			} else {
				p.startDashboard(true, false)
			}
		case "g":
			if s.Report.Sample {
				s.Status = "Sample editions are previews only; no articles are published"
			} else if pr, ok := p.activeProfile(); ok && pr.Publish {
				s.Mode = "regenerate"
			} else {
				s.Status = "Enable daily article publishing in setup first"
			}
		case "v":
			pr, _ := p.activeProfile()
			if s.Report.Sample {
				pr = s.Draft
			}
			content := s.Report.EditionContent
			if content == "" {
				content = composeEdition(pr, s.Report)
			}
			s.PreviewLines = strings.Split(content, "\n")
			s.Mode = "preview"
			s.Scroll = 0
		case "a":
			if s.Report.EditionID > 0 {
				if p.call(ctx, "host/articles.open", map[string]int64{"id": s.Report.EditionID}, nil) != nil {
					s.Status = "The edition could not be opened"
				}
			} else {
				s.Status = "No published edition yet. Enable publishing in setup."
			}
		case "j", "down":
			s.Scroll++
		case "k", "up":
			s.Scroll = max(0, s.Scroll-1)
		case "[":
			p.cursor = max(0, p.cursor-1)
		case "]":
			p.cursor = min(max(0, len(s.Report.Articles)-1), p.cursor+1)
		case "enter", "o":
			if p.cursor < len(s.Report.Articles) {
				if p.call(ctx, "host/articles.open", map[string]int64{"id": s.Report.Articles[p.cursor].ID}, nil) != nil {
					s.Status = "This headline could not be opened"
				}
			}
		case "f":
			if pr, ok := p.activeProfile(); ok {
				s.Draft = pr
				s.Mode = "setup"
				openSetupSection(s, "news", true)
				s.FieldCursor = 1
				s.Status = "Choose News sources to change this briefing's feeds"
			}
		case "u":
			if pr, ok := p.activeProfile(); ok {
				config := s.Config
				config.Profiles = append([]profile(nil), s.Config.Profiles...)
				pr.Prefs.UnreadOnly = !pr.Prefs.UnreadOnly
				for i, old := range config.Profiles {
					if old.ID == pr.ID {
						config.Profiles[i] = pr
					}
				}
				if p.saveShowcaseConfig(ctx, config) != nil {
					s.Status = "The preference couldn't be saved"
				} else {
					s.Config = config
					p.startDashboard(true, false)
				}
			}
		}
	case "regenerate":
		switch key {
		case "y":
			s.Mode = "dashboard"
			p.startDashboard(true, true)
		case "n", "b":
			s.Mode = "dashboard"
		}
	case "preview":
		switch key {
		case "b":
			s.Mode = "dashboard"
			s.Scroll = 0
		case "j", "down":
			s.Scroll = min(max(0, len(s.PreviewLines)-1), s.Scroll+1)
		case "k", "up":
			s.Scroll = max(0, s.Scroll-1)
		}
	case "setup":
		sections := setupSections(s.Draft)
		s.SettingsSection = min(max(0, s.SettingsSection), len(sections)-1)
		fields := sections[s.SettingsSection].Fields
		switch key {
		case "j", "down":
			if s.SettingsPane == 0 {
				s.SettingsSection = min(len(sections)-1, s.SettingsSection+1)
				s.FieldCursor = 0
			} else {
				s.FieldCursor = min(len(fields)-1, s.FieldCursor+1)
			}
		case "k", "up":
			if s.SettingsPane == 0 {
				s.SettingsSection = max(0, s.SettingsSection-1)
				s.FieldCursor = 0
			} else {
				s.FieldCursor = max(0, s.FieldCursor-1)
			}
		case "right", "l":
			s.SettingsPane = 1
		case "left", "h", "shift+tab":
			s.SettingsPane = 0
		case "tab":
			s.SettingsPane = 1 - s.SettingsPane
		case "b":
			if s.SettingsPane == 1 {
				s.SettingsPane = 0
				return
			}
			s.Editing = false
			s.Status = ""
			if s.DraftNew || !s.Draft.Complete {
				s.Mode = "profiles"
			} else {
				s.Mode = "dashboard"
				p.startDashboard(false, false)
			}
		case "s":
			if err := validateProfile(s.Draft); err != nil {
				s.Status = err.Error()
			} else {
				s.Mode = "consent"
				s.Status = ""
			}
		case "enter", " ":
			if s.SettingsPane == 0 {
				s.SettingsPane = 1
			} else if s.FieldCursor < len(fields) {
				p.chooseSetupField(ctx, fields[s.FieldCursor])
			}
		}
	case "consent":
		switch key {
		case "y":
			p.showSaveDraft(ctx)
		case "n", "b":
			s.Mode = "setup"
		}
	case "feeds":
		switch key {
		case "j", "down":
			p.feedCursor = min(max(0, len(p.feeds)-1), p.feedCursor+1)
		case "k", "up":
			p.feedCursor = max(0, p.feedCursor-1)
		case "pgdown", "ctrl+d":
			p.feedCursor = min(max(0, len(p.feeds)-1), p.feedCursor+5)
		case "pgup", "ctrl+u":
			p.feedCursor = max(0, p.feedCursor-5)
		case "home", "g":
			p.feedCursor = 0
		case "end", "G":
			p.feedCursor = max(0, len(p.feeds)-1)
		case " ":
			if p.feedCursor < len(p.feeds) {
				id := p.feeds[p.feedCursor].ID
				p.draft[id] = !p.draft[id]
				p.draftAll = false
			}
		case "a":
			p.draftAll = true
			for _, f := range p.feeds {
				p.draft[f.ID] = true
			}
		case "n":
			p.draftAll = false
			p.draft = map[int64]bool{}
		case "b":
			s.Mode = "setup"
		case "enter":
			s.Draft.Prefs.AllFeeds = p.draftAll
			s.Draft.Prefs.FeedIDs = nil
			if !p.draftAll {
				for _, f := range p.feeds {
					if p.draft[f.ID] {
						s.Draft.Prefs.FeedIDs = append(s.Draft.Prefs.FeedIDs, f.ID)
					}
				}
			}
			s.Mode = "setup"
		}
	case "order":
		switch key {
		case "j", "down":
			s.OrderCursor = min(3, s.OrderCursor+1)
		case "k", "up":
			s.OrderCursor = max(0, s.OrderCursor-1)
		case "home", "g":
			s.OrderCursor = 0
		case "end", "G":
			s.OrderCursor = max(0, len(s.Draft.Order)-1)
		case "[", "left":
			if s.OrderCursor > 0 {
				i := s.OrderCursor
				s.Draft.Order[i-1], s.Draft.Order[i] = s.Draft.Order[i], s.Draft.Order[i-1]
				s.OrderCursor--
			}
		case "]", "right":
			if s.OrderCursor < 3 {
				i := s.OrderCursor
				s.Draft.Order[i+1], s.Draft.Order[i] = s.Draft.Order[i], s.Draft.Order[i+1]
				s.OrderCursor++
			}
		case "b", "enter":
			s.Mode = "setup"
		}
	case "calendars":
		switch key {
		case "j", "down":
			s.LocationCursor = min(max(0, len(s.Draft.Calendars)-1), s.LocationCursor+1)
		case "k", "up":
			s.LocationCursor = max(0, s.LocationCursor-1)
		case "home", "g":
			s.LocationCursor = 0
		case "end", "G":
			s.LocationCursor = max(0, len(s.Draft.Calendars)-1)
		case "d":
			if s.LocationCursor < len(s.Draft.Calendars) {
				i := s.LocationCursor
				s.Draft.Calendars = append(s.Draft.Calendars[:i], s.Draft.Calendars[i+1:]...)
				s.LocationCursor = min(i, max(0, len(s.Draft.Calendars)-1))
			}
		case "b":
			s.Mode = "setup"
		}
	case "locations":
		switch key {
		case "j", "down":
			s.LocationCursor = min(max(0, len(s.Locations)-1), s.LocationCursor+1)
		case "k", "up":
			s.LocationCursor = max(0, s.LocationCursor-1)
		case "pgdown", "ctrl+d":
			s.LocationCursor = min(max(0, len(s.Locations)-1), s.LocationCursor+5)
		case "pgup", "ctrl+u":
			s.LocationCursor = max(0, s.LocationCursor-5)
		case "home", "g":
			s.LocationCursor = 0
		case "end", "G":
			s.LocationCursor = max(0, len(s.Locations)-1)
		case "b":
			s.Mode = "setup"
		case "enter":
			if s.LocationCursor < len(s.Locations) {
				loc := s.Locations[s.LocationCursor]
				switch s.SearchTarget {
				case "city":
					s.Draft.WeatherLocation = &loc
				case "origin":
					s.Draft.Origin = &loc
				case "destination":
					s.Draft.Destination = &loc
				}
				s.Mode = "setup"
				s.Status = "Location selected"
			}
		}
	case "credentials":
		if key == "b" {
			s.Mode = "setup"
			s.Status = "The connection request may still be open in Tide"
		}
	}
}
func (p *briefing) chooseSetupField(ctx context.Context, field setupField) {
	s := p.show
	s.Status = ""
	switch field.Key {
	case "news":
		s.Draft.News = !s.Draft.News
	case "unread":
		s.Draft.Prefs.UnreadOnly = !s.Draft.Prefs.UnreadOnly
	case "saved":
		s.Draft.SavedOnly = !s.Draft.SavedOnly
	case "weather":
		s.Draft.Weather = !s.Draft.Weather
	case "calendar":
		s.Draft.Calendar = !s.Draft.Calendar
	case "commute":
		s.Draft.Commute = !s.Draft.Commute
	case "units":
		s.Draft.Fahrenheit = !s.Draft.Fahrenheit
	case "ai":
		s.Draft.AI = !s.Draft.AI
	case "calendar_ai":
		s.Draft.CalendarAI = !s.Draft.CalendarAI
	case "commute_ai":
		s.Draft.CommuteAI = !s.Draft.CommuteAI
	case "publish":
		s.Draft.Publish = !s.Draft.Publish
	case "dashboard":
		s.Draft.Dashboard = !s.Draft.Dashboard
	case "feeds":
		s.Busy = true
		s.Status = "Loading your feeds…"
		providersGeneration := s.Generation
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var available []feed
			err := p.call(ctx, "host/feeds.list", map[string]any{}, &available)
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.show.Generation != providersGeneration {
				return
			}
			p.show.Busy = false
			if err != nil {
				p.show.Status = "Your feeds could not be loaded"
				go p.invalidate()
				return
			}
			p.feeds = nil
			p.draft = map[int64]bool{}
			p.draftAll = p.show.Draft.Prefs.AllFeeds
			p.feedCursor = 0
			for _, f := range available {
				if f.Kind == "plugin" {
					continue
				}
				p.feeds = append(p.feeds, f)
				p.draft[f.ID] = p.draftAll
				for _, id := range p.show.Draft.Prefs.FeedIDs {
					if id == f.ID {
						p.draft[f.ID] = true
					}
				}
			}
			sort.Slice(p.feeds, func(i, j int) bool { return strings.ToLower(p.feeds[i].Title) < strings.ToLower(p.feeds[j].Title) })
			p.show.Mode = "feeds"
			p.show.Status = ""
			go p.invalidate()
		}()
	case "calendar_add":
		s.EditKey = "calendar_name"
		s.Input = "Personal calendar"
		s.Editing = true
	case "calendar_list":
		s.Mode = "calendars"
		s.LocationCursor = 0
	case "traffic":
		p.requestCredential(ctx, "traffic", "Traffic service API key")
	case "order":
		s.Mode = "order"
		s.OrderCursor = 0
	default:
		s.EditKey = field.Key
		s.Input = field.Value
		if field.Key == "city" || field.Key == "origin" || field.Key == "destination" {
			s.Input = ""
		}
		s.Editing = true
	}
}
func (p *briefing) applyShowInput(ctx context.Context) {
	s := p.show
	value := strings.TrimSpace(s.Input)
	key := s.EditKey
	switch key {
	case "name":
		s.Draft.Name = cleanText(value)
	case "timezone":
		if _, err := time.LoadLocation(value); err != nil {
			s.Status = "Use an IANA timezone, such as Europe/London"
			return
		}
		s.Draft.Timezone = value
	case "include":
		s.Draft.Include = cleanText(value)
	case "exclude":
		s.Draft.Exclude = cleanText(value)
	case "hours", "max", "per_feed", "forecast_days":
		n, err := strconv.Atoi(value)
		limit := map[string]int{"hours": 168, "max": 100, "per_feed": 20, "forecast_days": 7}[key]
		if err != nil || n < 1 || n > limit {
			s.Status = fmt.Sprintf("Choose a number from 1 to %d", limit)
			return
		}
		switch key {
		case "hours":
			s.Draft.Options.Hours = n
		case "max":
			s.Draft.Options.MaxArticles = n
		case "per_feed":
			s.Draft.Options.PerFeed = n
		case "forecast_days":
			s.Draft.WeatherDays = n
		}
	case "departure":
		if _, err := time.Parse("15:04", value); err != nil {
			s.Status = "Enter a time like 08:30"
			return
		}
		s.Draft.Departure = value
	case "weekdays":
		names := map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}
		seen := map[int]bool{}
		var days []int
		for _, word := range strings.Split(value, ",") {
			day, ok := names[strings.ToLower(strings.TrimSpace(word))]
			if !ok {
				s.Status = "Use comma-separated days such as Mon,Tue,Wed,Thu,Fri"
				return
			}
			if !seen[day] {
				seen[day] = true
				days = append(days, day)
			}
		}
		s.Draft.Weekdays = days
	case "calendar_name":
		if value == "" || len(value) > 80 || strings.Contains(value, "://") {
			s.Status = "Give the calendar a short name, not its private URL"
			return
		}
		s.Editing = false
		s.Input = ""
		p.requestCredential(ctx, "calendar", cleanText(value))
		return
	case "city", "origin", "destination":
		if len(value) < 2 {
			s.Status = "Enter a place name or address"
			return
		}
		s.Editing = false
		s.Input = ""
		p.searchShowLocation(key, value)
		return
	}
	s.Editing = false
	s.Input = ""
	s.Status = ""
}
func (p *briefing) requestCredential(ctx context.Context, namespace, name string) {
	s := p.show
	key := uniqueID()
	var out struct {
		RequestID string `json:"request_id"`
		JobID     string `json:"job_id"`
	}
	title := name
	if namespace == "calendar" {
		title = "Calendar subscription: " + name
	}
	if p.call(ctx, "host/credentials.request", map[string]string{"namespace": namespace, "key": key, "title": title}, &out) != nil {
		s.Status = "Tide couldn't open its secure connection dialog"
		return
	}
	id := out.RequestID
	if id == "" {
		id = out.JobID
	}
	if id == "" {
		s.Status = "The connection dialog did not return a request"
		return
	}
	s.Mode = "credentials"
	s.CredentialRequest = id
	s.CredentialNamespace = namespace
	s.CredentialName = name
	s.Status = "Enter the secret in Tide's secure dialog"
	draftID := s.Draft.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				p.mu.Lock()
				if p.show.CredentialRequest == id {
					p.show.CredentialRequest = ""
					p.show.Status = "The connection request expired"
					p.show.Mode = "setup"
				}
				p.mu.Unlock()
				p.invalidate()
				return
			case <-ticker.C:
				var result struct{ Status, Reference string }
				if p.call(ctx, "host/credentials.status", map[string]string{"request_id": id}, &result) != nil {
					continue
				}
				if result.Status == "pending" || result.Status == "waiting" {
					continue
				}
				p.mu.Lock()
				if p.show.CredentialRequest != id {
					p.mu.Unlock()
					return
				}
				p.show.CredentialRequest = ""
				p.show.Mode = "setup"
				p.show.Status = "Connection cancelled"
				if (result.Status == "complete" || result.Status == "completed" || result.Status == "done") && result.Reference != "" && p.show.Draft.ID == draftID {
					if namespace == "calendar" {
						p.show.Draft.Calendars = append(p.show.Draft.Calendars, calendarConnection{Name: name, Reference: result.Reference})
					} else {
						p.show.Draft.TrafficRef = result.Reference
					}
					p.show.Status = "Connected. Save the briefing to use it."
				}
				p.mu.Unlock()
				p.invalidate()
				return
			}
		}
	}()
}
func (p *briefing) searchShowLocation(target, query string) {
	s := p.show
	if s.Busy {
		return
	}
	s.Busy = true
	s.Status = "Finding matching places…"
	s.SearchTarget = target
	draft := copyProfile(s.Draft)
	providers := s.Providers
	generation := s.Generation
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var locations []location
		var err error
		if target == "city" {
			locations, err = providers.searchWeather(ctx, query)
		} else {
			var key string
			key, err = p.resolveCredential(ctx, draft.TrafficRef)
			if err == nil {
				locations, err = providers.searchPlace(ctx, query, key)
			} else {
				err = fmt.Errorf("Connect a traffic-service key before searching route addresses")
			}
		}
		p.mu.Lock()
		if p.show.Generation != generation {
			p.mu.Unlock()
			return
		}
		p.show.Busy = false
		if err != nil {
			p.show.Status = err.Error()
		} else if len(locations) == 0 {
			p.show.Status = "No matching places found. Try a more specific name."
		} else {
			p.show.Locations = locations
			p.show.LocationCursor = 0
			p.show.Mode = "locations"
			p.show.Status = "Choose the correct place before saving"
		}
		p.mu.Unlock()
		p.invalidate()
	}()
}
func (p *briefing) openSample() {
	s := p.show
	p.stopShowcaseJob()
	sample := defaultProfile("Sample morning")
	sample.ID = "sample"
	sample.News = true
	sample.Weather = true
	sample.Calendar = true
	sample.Commute = true
	sample.Publish = false
	sample.Complete = true
	s.Draft = sample
	s.Report = sampleReport(sample, time.Now())
	s.Report.EditionContent = composeEdition(sample, s.Report)
	s.Mode = "dashboard"
	s.Scroll = 0
	s.Status = "Fictional sample · No live services and nothing published"
}
func (p *briefing) showRender(width, height int) canvas {
	s := p.show
	width = max(1, min(width, 200))
	height = max(1, min(height, 100))
	c := canvas{Width: width, Height: height}
	if s == nil {
		return c
	}
	if s.Mode == "setup" && !s.Editing && !s.Loading {
		return renderSetupCanvas(s, width, height)
	}
	if !s.Editing && (s.Mode == "feeds" || s.Mode == "order" || s.Mode == "calendars" || s.Mode == "locations") {
		return p.renderSetupSelection(width, height)
	}
	var title, subtitle, footer string
	var body []string
	selected := -1
	title = "Daily Briefing"
	if s.Loading {
		body = []string{"Loading your saved briefings…"}
		footer = "Esc Plugins"
	} else {
		switch s.Mode {
		case "welcome":
			subtitle = "Build a morning that fits you"
			body = []string{"Choose news, weather, calendar, and a driving commute.", "See your dashboard and publish one combined daily article.", "", "Enter  Set up my briefing", "d      Try a fictional sample without connecting services"}
			footer = "Enter Set up  ·  d Sample  ·  Esc Plugins"
		case "profiles":
			subtitle = "Your briefings"
			for i, pr := range s.Config.Profiles {
				label := pr.Name
				if !pr.Complete {
					label += " · Setup needed"
				}
				prefix := "  "
				if i == s.ProfileCursor {
					prefix = "› "
					selected = i
				}
				body = append(body, prefix+label)
			}
			if len(body) == 0 {
				body = []string{"Create a briefing to choose what belongs in your day."}
			}
			footer = "↑/↓ Choose · Enter Open · e Edit · n New · d Sample"
		case "setup":
			title = "Briefing settings"
			subtitle = s.Draft.Name
			for i, field := range setupFields(s.Draft) {
				prefix := "  "
				if i == s.FieldCursor {
					prefix = "› "
					selected = i
				}
				value := field.Value
				if value == "" {
					value = "Not set"
				}
				body = append(body, prefix+field.Label+"  ·  "+value)
			}
			footer = "↑/↓ Choose · Enter Edit/Toggle · s Save · b Back"
		case "consent":
			title = "Save this briefing?"
			subtitle = s.Draft.Name
			body = []string{"Your choices are saved only for this plugin."}
			if s.Draft.Dashboard {
				body = append(body, "", "Dashboard view enabled:", "Opening the plugin shows current briefing sections and headlines.")
			}
			if s.Draft.Publish {
				body = append(body, "", "Enable daily article publishing:", "The first opening each day creates one combined article.", "It appears in a generated reader source named "+s.Draft.Name+".", "Published articles remain if you turn off or remove the plugin.")
			} else if s.Draft.Dashboard {
				body = append(body, "", "No reader source or article will be created.")
			}
			if s.Draft.AI {
				body = append(body, "", "AI writing uses your configured Tide provider.", "Weather and news may be sent to that provider.")
				if s.Draft.CalendarAI {
					body = append(body, "Calendar content will also be sent to AI.")
				}
				if s.Draft.CommuteAI {
					body = append(body, "Commute details will also be sent to AI.")
				}
			}
			footer = "y Save and open · n Keep editing"
		case "feeds":
			title = "Choose news feeds"
			subtitle = "Changes apply when you save this briefing"
			for i, f := range p.feeds {
				check := "[ ] "
				if p.draft[f.ID] {
					check = "[x] "
				}
				prefix := "  "
				if i == p.feedCursor {
					prefix = "› "
					selected = i
				}
				body = append(body, prefix+check+f.Title)
			}
			if len(body) == 0 {
				body = []string{"Add subscriptions in Tide to include news."}
			}
			footer = "↑/↓ Choose · Space Toggle · a All · n None · Enter Apply · b Back"
		case "order":
			title = "Order your sections"
			for i, key := range s.Draft.Order {
				prefix := "  "
				if i == s.OrderCursor {
					prefix = "› "
					selected = i
				}
				body = append(body, prefix+key)
			}
			footer = "↑/↓ Choose · ←/→ Move section · Enter Done"
		case "calendars":
			title = "Connected calendars"
			subtitle = "Removing a selection keeps the credential available to this plugin"
			for i, calendar := range s.Draft.Calendars {
				prefix := "  "
				if i == s.LocationCursor {
					prefix = "› "
					selected = i
				}
				body = append(body, prefix+calendar.Name)
			}
			if len(body) == 0 {
				body = []string{"Choose Connect a calendar in setup to add a subscription."}
			}
			footer = "↑/↓ Choose · d Remove selection · b Back"
		case "locations":
			title = "Choose a location"
			for i, loc := range s.Locations {
				prefix := "  "
				if i == s.LocationCursor {
					prefix = "› "
					selected = i
				}
				body = append(body, prefix+loc.Name)
			}
			footer = "↑/↓ Choose · Enter Select · b Back"
		case "credentials":
			title = "Secure connection"
			body = []string{"Enter the private URL or API key in Tide's connection dialog.", "Secrets never appear in the briefing or its saved settings."}
			footer = "b Back · Esc Plugins"
		case "regenerate":
			title = "Generate an updated edition?"
			body = []string{"This creates another combined article with current information.", "Today's existing edition remains unchanged.", "AI writing may make another provider request if enabled."}
			footer = "y Generate new edition · n Cancel"
		case "preview":
			title = "Combined article preview"
			subtitle = "Published editions preserve the data and timestamps from generation"
			body = s.PreviewLines
			footer = "↑/↓ Scroll · b Dashboard"
		case "dashboard":
			pr, _ := p.activeProfile()
			if s.Report.Sample {
				pr = s.Draft
				subtitle = "Fictional sample · No live services connected"
			} else {
				subtitle = "Your latest dashboard · " + pr.Timezone
			}
			title = pr.Name
			if title == "" {
				title = "Daily Briefing"
			}
			if !pr.Dashboard && !s.Report.Sample {
				body = []string{"Dashboard view is off for this briefing.", "Today's reader article is generated when you open this plugin.", "", "Press a to open today's article or s to change outputs."}
			} else if s.Report.Overview != "" {
				body = append(body, "OVERVIEW", s.Report.Overview, "")
			}
			if (pr.Dashboard || s.Report.Sample) && s.Report.AINote != "" {
				body = append(body, s.Report.AINote, "")
			}
			for _, section := range s.Report.Sections {
				if !pr.Dashboard && !s.Report.Sample {
					break
				}
				body = append(body, strings.ToUpper(section.Title))
				if !section.Fetched.IsZero() {
					stamp := "Updated " + section.Fetched.In(mustZone(pr.Timezone)).Format("Mon 15:04 MST")
					if section.Cached {
						stamp += " · Cached"
					}
					body = append(body, stamp)
				}
				if section.Error != "" {
					body = append(body, "Unavailable: "+section.Error)
				}
				body = append(body, section.Lines...)
				body = append(body, "")
			}
			if pr.Dashboard && len(s.Report.Sections) == 0 {
				body = []string{"Your selected sections will appear here."}
			}
			if (pr.Dashboard || s.Report.Sample) && len(s.Report.Articles) > 0 {
				body = append(body, "OPEN A HEADLINE  ([ and ] choose)")
				for i, a := range s.Report.Articles {
					prefix := "  "
					if i == p.cursor {
						prefix = "› "
					}
					body = append(body, prefix+a.Title)
				}
			}
			footer = "↑/↓ Scroll · Enter Headline · a Article · v Preview · s Settings · b Briefings"
		}
	}
	if s.Editing {
		title = "Edit " + setupLabel(s.EditKey)
		subtitle = "Enter Apply · Ctrl+U Clear · Ctrl+G Cancel"
		body = []string{s.Input + "▌"}
		footer = "Type your choice · Enter Apply · Ctrl+G Cancel"
		selected = -1
	}
	// Wrap text before calculating the viewport; action hints are reserved at
	// the bottom and never lost behind a long calendar or headline list.
	wrapped := func(lines []string) []string {
		var out []string
		for _, line := range lines {
			line = cleanText(line)
			for runewidth.StringWidth(line) > width {
				part := runewidth.Truncate(line, width, "")
				if part == "" {
					break
				}
				out = append(out, part)
				line = strings.TrimSpace(strings.TrimPrefix(line, part))
			}
			out = append(out, line)
		}
		return out
	}
	// Lists use one clipped row each so their selection index stays stable.
	listing := s.Mode == "profiles" || s.Mode == "setup" || s.Mode == "feeds" || s.Mode == "order" || s.Mode == "locations" || s.Mode == "calendars"
	if !listing {
		body = wrapped(body)
	}
	hints := wrapped([]string{footer})
	if s.Mode == "dashboard" {
		extra := "r Refresh · g Updated edition · c Cancel work"
		hints = append(hints, wrapped([]string{extra})...)
	}
	status := s.Status
	if s.Busy {
		status = "Working… " + status
	}
	statusLines := []string{}
	if status != "" {
		statusLines = wrapped([]string{status})
		if len(statusLines) > 2 {
			statusLines = statusLines[:2]
		}
	}
	top := 2
	if subtitle != "" {
		top = 3
	}
	bottom := len(hints) + len(statusLines)
	capacity := max(0, height-top-bottom)
	offset := s.Scroll
	if listing {
		offset = max(0, selected-capacity+1)
	}
	offset = min(max(0, offset), max(0, len(body)-capacity))
	if !listing {
		s.Scroll = offset
	}
	add := func(y int, text string, bold, dim, reverse bool) {
		if y < 0 || y >= height {
			return
		}
		c.Runs = append(c.Runs, cellRun{X: 0, Y: y, Text: runewidth.Truncate(cleanText(text), width, ""), Bold: bold, Dim: dim, Reverse: reverse})
	}
	add(0, title, true, false, false)
	if subtitle != "" && height > 2 {
		add(1, subtitle, false, true, false)
	}
	for i := 0; i < capacity && offset+i < len(body); i++ {
		add(top+i, body[offset+i], listing && offset+i == selected, false, listing && offset+i == selected)
	}
	y := max(top, height-bottom)
	for _, line := range statusLines {
		add(y, line, false, true, false)
		y++
	}
	for _, line := range hints {
		add(y, line, false, true, false)
		y++
	}
	return c
}

func renderSetupCanvas(s *showcaseState, width, height int) canvas {
	c := canvas{Width: width, Height: height}
	sections := setupSections(s.Draft)
	if len(sections) == 0 {
		return c
	}
	s.SettingsSection = min(max(0, s.SettingsSection), len(sections)-1)
	section := sections[s.SettingsSection]
	s.FieldCursor = min(max(0, s.FieldCursor), max(0, len(section.Fields)-1))
	add := func(x, y int, value string, bold, dim, reverse bool) {
		if x < 0 || x >= width || y < 0 || y >= height {
			return
		}
		value = runewidth.Truncate(cleanText(value), width-x, "")
		if value != "" {
			c.Runs = append(c.Runs, cellRun{X: x, Y: y, Text: value, Bold: bold, Dim: dim, Reverse: reverse})
		}
	}
	add(0, 0, "Briefing settings", true, false, false)
	if height > 1 {
		add(0, 1, s.Draft.Name, false, true, false)
	}

	footer := "↑/↓ choose · Enter open · s save · b back"
	if s.SettingsPane == 1 {
		footer = "↑/↓ field · Enter edit/toggle · ← sections · s save"
	}
	statusRows := 0
	if s.Status != "" {
		statusRows = 1
	}
	contentTop := 3
	contentBottom := max(contentTop, height-1-statusRows)
	contentHeight := max(0, contentBottom-contentTop)

	// At narrow widths, show one pane at a time. This keeps labels and values
	// readable instead of compressing the form into a grid of fragments.
	if width < 60 {
		if s.SettingsPane == 0 {
			for i, item := range sections {
				y := contentTop + i
				if y >= contentBottom {
					break
				}
				selected := i == s.SettingsSection
				marker := "  "
				if selected {
					marker = "› "
				}
				add(0, y, marker+item.Title, selected, !selected, selected)
			}
		} else {
			add(0, contentTop, "‹ SECTIONS  /  "+section.Title, true, false, false)
			add(0, contentTop+1, section.Description, false, true, false)
			renderSetupFields(&c, section.Fields, s.FieldCursor, 0, contentTop+3, width, max(0, contentHeight-3), add)
		}
	} else {
		sidebarW := min(18, max(14, width/4))
		for i, item := range sections {
			y := contentTop + i*2
			if y >= contentBottom {
				break
			}
			selected := i == s.SettingsSection
			marker := "  "
			if selected {
				marker = "› "
			}
			add(0, y, marker+item.Title, selected, !selected || s.SettingsPane == 1, selected && s.SettingsPane == 0)
		}
		railX := sidebarW
		for y := contentTop; y < contentBottom; y++ {
			add(railX, y, "│", false, true, false)
		}
		detailX := sidebarW + 3
		detailW := max(1, width-detailX)
		add(detailX, contentTop, section.Title, true, false, false)
		add(detailX, contentTop+1, section.Description, false, true, false)
		renderSetupFields(&c, section.Fields, s.FieldCursor, detailX, contentTop+3, detailW, max(0, contentHeight-3), add)
	}
	if s.Status != "" {
		add(0, height-2, s.Status, false, true, false)
	}
	add(0, height-1, footer, false, true, false)
	return c
}

func (p *briefing) renderSetupSelection(width, height int) canvas {
	s := p.show
	c := canvas{Width: width, Height: height}
	add := func(x, y int, value string, bold, dim, reverse bool) {
		if x < 0 || x >= width || y < 0 || y >= height {
			return
		}
		value = runewidth.Truncate(cleanText(value), width-x, "")
		if value != "" {
			c.Runs = append(c.Runs, cellRun{X: x, Y: y, Text: value, Bold: bold, Dim: dim, Reverse: reverse})
		}
	}

	section, title, description, footer := "SETTINGS", "Choose", "", "↑/↓ choose · Enter apply · b back"
	selected := 0
	var rows []string
	switch s.Mode {
	case "feeds":
		section, title = "NEWS", "Choose feeds"
		description = "Select which Tide subscriptions can contribute headlines."
		selected = p.feedCursor
		for _, feed := range p.feeds {
			check := "[ ]"
			if p.draft[feed.ID] {
				check = "[x]"
			}
			rows = append(rows, check+"  "+feed.Title)
		}
		footer = "↑/↓ choose · Space toggle · a all · n none · Enter apply · b back"
	case "order":
		section, title = "OUTPUT", "Section order"
		description = "Move sections into the order used by the dashboard and article."
		selected = s.OrderCursor
		for i, key := range s.Draft.Order {
			rows = append(rows, fmt.Sprintf("%d  %s", i+1, titleCase(key)))
		}
		footer = "↑/↓ choose · ←/→ move · Enter done · b back"
	case "calendars":
		section, title = "CALENDAR", "Connected calendars"
		description = "Choose a connection to remove from this briefing."
		selected = s.LocationCursor
		for _, calendar := range s.Draft.Calendars {
			rows = append(rows, calendar.Name)
		}
		footer = "↑/↓ choose · d remove · b back"
	case "locations":
		section, title = "LOCATION", "Choose a location"
		description = "Confirm the matching place before it is saved."
		selected = s.LocationCursor
		for _, location := range s.Locations {
			rows = append(rows, location.Name)
		}
		footer = "↑/↓ choose · Enter select · b back"
	}
	if len(rows) == 0 {
		switch s.Mode {
		case "feeds":
			rows = []string{"No subscriptions yet — add feeds in Tide first."}
		case "calendars":
			rows = []string{"No calendars connected to this briefing."}
		default:
			rows = []string{"No choices available."}
		}
		selected = -1
	}

	add(0, 0, "Briefing settings  /  "+section, true, false, false)
	if height > 1 {
		add(0, 1, title, true, false, false)
	}
	if height > 2 {
		add(0, 2, description, false, true, false)
	}
	statusRows := 0
	if s.Status != "" {
		statusRows = 1
	}
	listTop := 4
	listBottom := max(listTop, height-1-statusRows)
	capacity := max(0, listBottom-listTop)
	offset := 0
	if selected >= 0 && capacity > 0 {
		offset = min(max(0, selected-capacity+2), max(0, len(rows)-capacity))
	}
	for i := 0; i < capacity && offset+i < len(rows); i++ {
		index := offset + i
		active := index == selected
		marker := "  "
		if active {
			marker = "› "
		}
		add(0, listTop+i, marker+rows[index], active, selected < 0, active)
	}
	if len(rows) > capacity && capacity > 0 {
		indicator := fmt.Sprintf("%d–%d/%d", offset+1, min(len(rows), offset+capacity), len(rows))
		add(max(0, width-runewidth.StringWidth(indicator)), 2, indicator, false, true, false)
	}
	if s.Status != "" {
		add(0, height-2, s.Status, false, true, false)
	}
	add(0, height-1, footer, false, true, false)
	return c
}

func titleCase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + strings.ToLower(value[1:])
}

func renderSetupFields(_ *canvas, fields []setupField, cursor, x, y, width, height int, add func(int, int, string, bool, bool, bool)) {
	if height <= 0 || len(fields) == 0 {
		return
	}
	rowHeight := 2
	visible := max(1, (height+1)/rowHeight)
	offset := min(max(0, cursor-visible+1), max(0, len(fields)-visible))
	labelW := min(25, max(12, width/2))
	for i := offset; i < len(fields) && i < offset+visible; i++ {
		rowY := y + (i-offset)*rowHeight
		selected := i == cursor
		marker := "  "
		if selected {
			marker = "› "
		}
		label := runewidth.Truncate(fields[i].Label, max(1, labelW-2), "")
		value := fields[i].Value
		if value == "" {
			value = "Not set"
		}
		if fields[i].Toggle {
			value = "[ " + value + " ]"
		}
		if width >= 34 {
			add(x, rowY, marker+label, selected, false, selected)
			add(x+labelW, rowY, value, selected, !selected, selected)
		} else {
			add(x, rowY, marker+label+"  ·  "+value, selected, !selected, selected)
		}
	}
}
func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}
func setupLabel(key string) string {
	labels := map[string]string{"name": "briefing name", "timezone": "time zone", "include": "topics to include (comma-separated)", "exclude": "topics to skip (comma-separated)", "hours": "news lookback in hours", "max": "maximum headlines", "per_feed": "headlines per feed", "forecast_days": "weather forecast days (1–7)", "city": "weather location search", "origin": "origin address search", "destination": "destination address search", "departure": "departure time (24 hour)", "weekdays": "days of week (Mon,Tue,Wed,Thu,Fri)", "calendar_name": "calendar name"}
	return labels[key]
}
