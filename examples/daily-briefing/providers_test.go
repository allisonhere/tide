package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseCalendarRecurrenceCancellationAndAllDay(t *testing.T) {
	data := `BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VEVENT
UID:daily
DTSTART:20261109T090000Z
DTEND:20261109T100000Z
RRULE:FREQ=DAILY;COUNT=3
SUMMARY:Daily standup
END:VEVENT
BEGIN:VEVENT
UID:daily
RECURRENCE-ID:20261109T090000Z
DTSTART:20261109T090000Z
DTEND:20261109T100000Z
STATUS:CANCELLED
SUMMARY:Daily standup
END:VEVENT
BEGIN:VEVENT
UID:all-day
DTSTART;VALUE=DATE:20261109
DTEND;VALUE=DATE:20261110
SUMMARY:Holiday
END:VEVENT
BEGIN:VEVENT
UID:moved-series
DTSTART:20261108T090000Z
DTEND:20261108T100000Z
RRULE:FREQ=DAILY;COUNT=2
SUMMARY:Moved meeting
END:VEVENT
BEGIN:VEVENT
UID:moved-series
RECURRENCE-ID:20261108T090000Z
DTSTART:20261109T110000Z
DTEND:20261109T120000Z
SUMMARY:Moved meeting
END:VEVENT
END:VCALENDAR`
	day := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	events, err := parseCalendar(context.Background(), []byte(data), time.UTC, day)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].Title != "Holiday" || !events[0].AllDay || events[1].Title != "Moved meeting" && events[2].Title != "Moved meeting" {
		t.Fatalf("unexpected events after cancelled recurrence: %+v", events)
	}
	if events[1].Start.Hour() != 9 || events[2].Start.Hour() != 11 {
		t.Fatalf("moved recurrence was not shifted and sorted correctly: %+v", events)
	}
}

func TestWeatherProviderUsesForecastAndAttribution(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("latitude") != "41.881000" || r.URL.Query().Get("temperature_unit") != "fahrenheit" || r.URL.Query().Get("forecast_days") != "3" {
			t.Errorf("unexpected forecast query: %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"current":{"temperature_2m":68,"weather_code":1},"daily":{"time":["2026-11-09","2026-11-10","2026-11-11"],"temperature_2m_max":[72,70,68],"temperature_2m_min":[55,54,53],"precipitation_probability_max":[10,20,30]}}`)
	}))
	defer server.Close()
	provider := newProviders()
	provider.allowHTTP = true
	provider.client = server.Client()
	provider.weatherURL = server.URL
	brief := profile{Timezone: "America/Chicago", Fahrenheit: true, WeatherDays: 3, WeatherLocation: &location{Name: "Chicago", Latitude: 41.881, Longitude: -87.623}}
	result := provider.weather(context.Background(), brief, time.Now())
	if result.Error != "" || len(result.Links) != 1 || result.Links[0].Title != "Open-Meteo" || !strings.Contains(strings.Join(result.Lines, " "), "68°F") || len(result.Lines) != 5 {
		t.Fatalf("forecast/attribution missing: %+v", result)
	}
}

func TestCalendarProviderNeverRendersPrivateSubscriptionURL(t *testing.T) {
	secretURL := "https://calendar.example/private/secret-token.ics"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/private/secret-token.ics" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n")
	}))
	defer server.Close()
	provider := newProviders()
	provider.client = server.Client()
	provider.allowHTTP = true
	links := []calendarConnection{{Name: "Personal", Reference: "calendar:one"}}
	result := provider.calendar(context.Background(), links, func(context.Context, string) (string, error) { return server.URL + "/private/secret-token.ics", nil }, time.UTC, time.Now())
	if strings.Contains(fmt.Sprint(result), secretURL) || strings.Contains(fmt.Sprint(result), "secret-token") {
		t.Fatalf("private URL leaked into calendar result: %+v", result)
	}
}

func TestProviderRejectsCrossOriginRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "secret") }))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) }))
	defer redirect.Close()
	provider := newProviders()
	provider.allowHTTP = true
	provider.client = redirect.Client()
	if _, err := provider.fetch(context.Background(), http.MethodGet, redirect.URL, nil); err == nil {
		t.Fatal("cross-origin redirect was followed")
	}
}
