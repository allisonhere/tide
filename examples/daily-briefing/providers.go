package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	ical "github.com/emersion/go-ical"
)

type location struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timezone  string  `json:"timezone"`
}
type sectionResult struct {
	Key, Title string
	Lines      []string
	Links      []sourceLink
	Fetched    time.Time
	Error      string
	Cached     bool
}
type sourceLink struct{ Title, URL string }
type dataProviders struct {
	client                                        *http.Client
	weatherURL, geocodeURL, placesURL, routingURL string
	allowHTTP                                     bool
}

func newProviders() *dataProviders {
	return &dataProviders{client: &http.Client{Timeout: 8 * time.Second}, weatherURL: "https://api.open-meteo.com/v1/forecast", geocodeURL: "https://geocoding-api.open-meteo.com/v1/search", placesURL: "https://api.tomtom.com/maps/orbis/places/discover", routingURL: "https://api.tomtom.com/routing/1/calculateRoute/"}
}
func (d *dataProviders) fetch(ctx context.Context, method, endpoint string, body io.Reader) ([]byte, error) {
	return d.fetchHeaders(ctx, method, endpoint, body, nil)
}
func (d *dataProviders) fetchHeaders(ctx context.Context, method, endpoint string, body io.Reader, headers map[string]string) ([]byte, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !(d.allowHTTP && u.Scheme == "http")) {
		return nil, errors.New("A valid HTTPS connection is required")
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, errors.New("Connection could not be prepared")
	}
	req.Header.Set("User-Agent", "Tide-Daily-Briefing/1")
	req.Header.Set("Accept", "application/json, text/calendar")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	client := *d.client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 3 || next.URL.Scheme != via[0].URL.Scheme || !strings.EqualFold(next.URL.Host, via[0].URL.Host) {
			return errors.New("redirect refused")
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Connection unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Service returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil || len(data) > 2<<20 {
		return nil, errors.New("Service response was too large or incomplete")
	}
	return data, nil
}
func (d *dataProviders) searchWeather(ctx context.Context, query string) ([]location, error) {
	u, _ := url.Parse(d.geocodeURL)
	q := u.Query()
	q.Set("name", query)
	q.Set("count", "5")
	q.Set("format", "json")
	u.RawQuery = q.Encode()
	data, err := d.fetch(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Results []struct {
			Name, Country, Admin1, Timezone string
			Latitude, Longitude             float64
		}
	}
	if json.Unmarshal(data, &result) != nil {
		return nil, errors.New("Weather location response could not be read")
	}
	var out []location
	for _, r := range result.Results {
		label := r.Name
		if r.Admin1 != "" {
			label += ", " + r.Admin1
		}
		if r.Country != "" {
			label += ", " + r.Country
		}
		out = append(out, location{Name: cleanText(label), Latitude: r.Latitude, Longitude: r.Longitude, Timezone: r.Timezone})
	}
	return out, nil
}

// Forecast variables and attribution follow https://open-meteo.com/en/docs.
func (d *dataProviders) weather(ctx context.Context, p profile, now time.Time) sectionResult {
	r := sectionResult{Key: "weather", Title: "Weather", Fetched: now, Links: []sourceLink{{"Open-Meteo", "https://open-meteo.com/"}}}
	if p.WeatherLocation == nil {
		r.Error = "Choose a weather location in setup"
		return r
	}
	u, _ := url.Parse(d.weatherURL)
	q := u.Query()
	q.Set("latitude", strconv.FormatFloat(p.WeatherLocation.Latitude, 'f', 6, 64))
	q.Set("longitude", strconv.FormatFloat(p.WeatherLocation.Longitude, 'f', 6, 64))
	q.Set("current", "temperature_2m,weather_code")
	q.Set("daily", "temperature_2m_max,temperature_2m_min,precipitation_probability_max")
	days := p.WeatherDays
	if days < 1 || days > 7 {
		days = 1
	}
	q.Set("forecast_days", strconv.Itoa(days))
	q.Set("timezone", p.Timezone)
	if p.Fahrenheit {
		q.Set("temperature_unit", "fahrenheit")
	}
	u.RawQuery = q.Encode()
	data, err := d.fetch(ctx, "GET", u.String(), nil)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	var result struct {
		Current struct {
			Temperature float64 `json:"temperature_2m"`
			Code        int     `json:"weather_code"`
		}
		Daily struct {
			Date []string  `json:"time"`
			High []float64 `json:"temperature_2m_max"`
			Low  []float64 `json:"temperature_2m_min"`
			Rain []float64 `json:"precipitation_probability_max"`
		}
	}
	if json.Unmarshal(data, &result) != nil || len(result.Daily.High) == 0 || len(result.Daily.Low) == 0 || len(result.Daily.Rain) == 0 {
		r.Error = "Forecast response was incomplete"
		return r
	}
	unit := "°C"
	if p.Fahrenheit {
		unit = "°F"
	}
	r.Lines = []string{p.WeatherLocation.Name, fmt.Sprintf("Now %.0f%s · %s", result.Current.Temperature, unit, weatherDescription(result.Current.Code))}
	count := min(days, min(len(result.Daily.High), min(len(result.Daily.Low), len(result.Daily.Rain))))
	for i := 0; i < count; i++ {
		label := fmt.Sprintf("Day %d", i+1)
		if i < len(result.Daily.Date) {
			if date, err := time.Parse("2006-01-02", result.Daily.Date[i]); err == nil {
				label = date.Format("Mon Jan 2")
			}
		}
		r.Lines = append(r.Lines, fmt.Sprintf("%s · High %.0f%s · Low %.0f%s · Rain %.0f%%", label, result.Daily.High[i], unit, result.Daily.Low[i], unit, result.Daily.Rain[i]))
	}
	return r
}
func weatherDescription(code int) string {
	switch {
	case code == 0:
		return "Clear"
	case code <= 3:
		return "Cloudy"
	case code == 45 || code == 48:
		return "Fog"
	case code >= 51 && code <= 67:
		return "Rain"
	case code >= 71 && code <= 77:
		return "Snow"
	case code >= 80 && code <= 82:
		return "Showers"
	case code >= 85 && code <= 86:
		return "Snow showers"
	case code >= 95:
		return "Thunderstorms"
	default:
		return "Conditions unavailable"
	}
}

// Calendar subscription URLs are credentials and must never be returned in
// rendered lines, citations, or errors. Parse RFC 5545 with go-ical's recurrence
// set (rrule-go); overrides are keyed by UID + original recurrence instant.
func parseCalendar(ctx context.Context, data []byte, loc *time.Location, day time.Time) ([]calendarEvent, error) {
	cal, err := ical.NewDecoder(strings.NewReader(string(data))).Decode()
	if err != nil {
		return nil, errors.New("Calendar data could not be read")
	}
	start := time.Date(day.In(loc).Year(), day.In(loc).Month(), day.In(loc).Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	if len(cal.Children) > 2000 {
		return nil, errors.New("Calendar contains too many components")
	}
	type override struct {
		component *ical.Component
		at        time.Time
	}
	overrides := map[string]map[int64]override{}
	for _, c := range cal.Children {
		if c.Name != ical.CompEvent {
			continue
		}
		id, _ := c.Props.Text("UID")
		if prop := c.Props.Get("RECURRENCE-ID"); prop != nil {
			at, e := prop.DateTime(loc)
			if e != nil {
				return nil, errors.New("Calendar recurrence timezone is unsupported")
			}
			if overrides[id] == nil {
				overrides[id] = map[int64]override{}
			}
			overrides[id][at.Unix()] = override{c, at}
		}
	}
	var out []calendarEvent
	appendEvent := func(c *ical.Component, at time.Time, duration time.Duration, allDay bool) {
		status, _ := c.Props.Text("STATUS")
		if status == "CANCELLED" {
			return
		}
		if !at.Before(end) || !at.Add(duration).After(start) {
			return
		}
		title, _ := c.Props.Text("SUMMARY")
		if title == "" {
			title = "Untitled event"
		}
		where, _ := c.Props.Text("LOCATION")
		out = append(out, calendarEvent{Title: cleanText(title), Location: cleanText(where), Start: at, End: at.Add(duration), AllDay: allDay})
	}
	for _, c := range cal.Children {
		if err := ctx.Err(); err != nil {
			return nil, errors.New("Calendar refresh cancelled")
		}
		if c.Name != ical.CompEvent || c.Props.Get("RECURRENCE-ID") != nil {
			continue
		}
		status, _ := c.Props.Text("STATUS")
		if status == "CANCELLED" {
			continue
		}
		id, _ := c.Props.Text("UID")
		dt := c.Props.Get("DTSTART")
		if dt == nil {
			continue
		}
		at, err := dt.DateTime(loc)
		if err != nil {
			return nil, errors.New("Calendar event timezone is unsupported")
		}
		allDay := dt.ValueType() == ical.ValueDate
		duration := time.Hour
		if allDay {
			duration = at.AddDate(0, 0, 1).Sub(at)
		}
		if stop := c.Props.Get("DTEND"); stop != nil {
			until, e := stop.DateTime(loc)
			if e != nil {
				return nil, errors.New("Calendar end time is unsupported")
			}
			duration = until.Sub(at)
		} else if dur := c.Props.Get("DURATION"); dur != nil {
			duration, err = dur.Duration()
			if err != nil {
				return nil, errors.New("Calendar duration is invalid")
			}
		}
		if duration <= 0 {
			duration = time.Minute
		}
		if duration > 31*24*time.Hour {
			return nil, errors.New("Calendar event duration exceeds 31 days")
		}
		occurrences := []time.Time{at}
		if rule := c.Props.Get("RRULE"); rule != nil {
			upper := strings.ToUpper(rule.Value)
			if strings.Contains(upper, "FREQ=SECONDLY") || strings.Contains(upper, "FREQ=MINUTELY") {
				return nil, errors.New("Minute-by-minute recurrence is not supported")
			}
		}
		set, e := c.RecurrenceSet(loc)
		if e != nil {
			return nil, errors.New("Calendar recurrence could not be read")
		}
		if set != nil {
			occurrences = set.Between(start.Add(-duration), end, false)
			if len(occurrences) > 500 {
				return nil, errors.New("Too many calendar occurrences today")
			}
		}
		for _, when := range occurrences {
			if _, exists := overrides[id][when.Unix()]; exists {
				continue
			}
			appendEvent(c, when, duration, allDay)
		}
	}
	// Include moved overrides even when their original occurrence falls outside
	// today's window. Excluded/cancelled originals remain suppressed.
	for _, entries := range overrides {
		for _, o := range entries {
			c := o.component
			dt := c.Props.Get("DTSTART")
			if dt == nil {
				continue
			}
			at, e := dt.DateTime(loc)
			if e != nil {
				return nil, errors.New("Calendar override time is unsupported")
			}
			dur := time.Hour
			allDay := dt.ValueType() == ical.ValueDate
			if allDay {
				dur = at.AddDate(0, 0, 1).Sub(at)
			}
			if stop := c.Props.Get("DTEND"); stop != nil {
				until, e := stop.DateTime(loc)
				if e == nil {
					dur = until.Sub(at)
				}
			}
			appendEvent(c, at, dur, allDay)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AllDay != out[j].AllDay {
			return out[i].AllDay
		}
		return out[i].Start.Before(out[j].Start)
	})
	return out, nil
}

type calendarEvent struct {
	Title, Location string
	Start, End      time.Time
	AllDay          bool
}

func (d *dataProviders) calendar(ctx context.Context, links []calendarConnection, resolve func(context.Context, string) (string, error), loc *time.Location, now time.Time) sectionResult {
	r := sectionResult{Key: "calendar", Title: "Calendar", Fetched: now}
	if len(links) == 0 {
		r.Error = "Connect a calendar subscription in setup"
		return r
	}
	for _, link := range links {
		raw, err := resolve(ctx, link.Reference)
		if err != nil {
			r.Lines = append(r.Lines, link.Name+": credential unavailable")
			continue
		}
		raw = strings.TrimSpace(raw)
		if strings.HasPrefix(raw, "webcal://") {
			raw = "https://" + strings.TrimPrefix(raw, "webcal://")
		}
		data, err := d.fetch(ctx, "GET", raw, nil)
		if err != nil {
			r.Lines = append(r.Lines, link.Name+": unavailable")
			continue
		}
		events, err := parseCalendar(ctx, data, loc, now)
		if err != nil {
			r.Lines = append(r.Lines, link.Name+": "+err.Error())
			continue
		}
		r.Links = append(r.Links, sourceLink{Title: link.Name})
		if len(events) == 0 {
			r.Lines = append(r.Lines, link.Name+": no events today")
		}
		for i, e := range events {
			if i >= 50 {
				r.Lines = append(r.Lines, "Additional events omitted")
				break
			}
			when := e.Start.In(loc).Format("15:04")
			if e.AllDay {
				when = "All day"
			}
			line := when + " · " + e.Title + " · " + link.Name
			if e.Location != "" {
				line += " · " + e.Location
			}
			r.Lines = append(r.Lines, line)
		}
	}
	return r
}

func departureTime(p profile, now time.Time, loc *time.Location) (time.Time, bool) {
	parts := strings.Split(p.Departure, ":")
	if len(parts) != 2 {
		return time.Time{}, false
	}
	hour, e1 := strconv.Atoi(parts[0])
	minute, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return time.Time{}, false
	}
	today := now.In(loc)
	for offset := 0; offset < 8; offset++ {
		day := today.AddDate(0, 0, offset)
		allowed := false
		for _, w := range p.Weekdays {
			if w == int(day.Weekday()) {
				allowed = true
			}
		}
		if !allowed {
			continue
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
		if !at.Before(now) {
			return at, true
		}
	}
	return time.Time{}, false
}
func (d *dataProviders) searchPlace(ctx context.Context, query, key string) ([]location, error) {
	// Request/response shapes are from https://docs.tomtom.com/places-search-api/documentation/places-search/discover.
	body, _ := json.Marshal(map[string]any{"query": query, "maxResults": 5})
	data, err := d.fetchHeaders(ctx, "POST", d.placesURL, strings.NewReader(string(body)), map[string]string{"TomTom-Api-Key": key, "TomTom-Api-Version": "3", "Attributes": "results(title,position,subtitles)"})
	if err != nil {
		return nil, err
	}
	var response struct {
		Results []struct {
			Title     string
			Position  struct{ Coordinates []float64 }
			Subtitles []string
		}
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, errors.New("Location search response could not be read")
	}
	var out []location
	for _, r := range response.Results {
		if len(r.Position.Coordinates) != 2 {
			continue
		}
		name := r.Title
		if len(r.Subtitles) > 0 {
			name += ", " + strings.Join(r.Subtitles, ", ")
		}
		if name != "" {
			out = append(out, location{Name: cleanText(name), Latitude: r.Position.Coordinates[1], Longitude: r.Position.Coordinates[0]})
		}
	}
	return out, nil
}

// Routing fields follow TomTom Calculate Route documentation; failures are
// deliberately generic because the request URL contains a credential.
func (d *dataProviders) commute(ctx context.Context, p profile, key string, loc *time.Location, now time.Time) sectionResult {
	r := sectionResult{Key: "commute", Title: "Commute", Fetched: now, Links: []sourceLink{{"TomTom", "https://www.tomtom.com/"}}}
	if key == "" {
		r.Error = "Connect a traffic-service key in setup"
		return r
	}
	if p.Origin == nil || p.Destination == nil {
		r.Error = "Choose a saved origin and destination in setup"
		return r
	}
	depart, ok := departureTime(p, now, loc)
	if !ok {
		r.Error = "Choose a departure time and weekdays"
		return r
	}
	endpoint := fmt.Sprintf("%s%.6f,%.6f:%.6f,%.6f/json", d.routingURL, p.Origin.Latitude, p.Origin.Longitude, p.Destination.Latitude, p.Destination.Longitude)
	u, _ := url.Parse(endpoint)
	q := u.Query()
	q.Set("key", key)
	q.Set("traffic", "true")
	q.Set("travelMode", "car")
	q.Set("departAt", depart.Format(time.RFC3339))
	q.Set("computeTravelTimeFor", "all")
	u.RawQuery = q.Encode()
	data, err := d.fetch(ctx, "GET", u.String(), nil)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	var response struct {
		Routes []struct {
			Summary struct {
				TravelTime int `json:"travelTimeInSeconds"`
				Delay      int `json:"trafficDelayInSeconds"`
				NoTraffic  int `json:"noTrafficTravelTimeInSeconds"`
				Length     int `json:"lengthInMeters"`
			}
		}
	}
	if json.Unmarshal(data, &response) != nil || len(response.Routes) == 0 || response.Routes[0].Summary.TravelTime <= 0 {
		r.Error = "Route estimate was unavailable"
		return r
	}
	s := response.Routes[0].Summary
	r.Lines = []string{p.Origin.Name + " → " + p.Destination.Name, "Departure " + depart.In(loc).Format("Mon 15:04"), fmt.Sprintf("Estimated drive %d min · Traffic delay %d min", (s.TravelTime+59)/60, (s.Delay+59)/60)}
	return r
}
