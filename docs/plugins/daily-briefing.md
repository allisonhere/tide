# Daily Briefing

Daily Briefing demonstrates a plugin that combines Tide's local feed data with optional live services, then presents the same briefing as an interactive dashboard and a normal Tide reader article.

## Try it

From the repository root, run `go run .`. Source-checkout startup rebuilds the included plugins automatically. Press **Shift+P → a → Included with Tide → Daily Briefing** the first time, review its access, and press **y** to add it. Once installed, future `go run .` launches upgrade and refresh Daily Briefing from the current working tree automatically.

On first open, choose **Set up my briefing**. Setup is saved only after you review and accept the consent screen. You can also choose **Try a fictional sample** to preview the dashboard and combined article without connecting services or publishing anything.

## Choose what belongs in a briefing

Each named briefing can include any combination of:

- **News** from selected Tide feeds, with unread-only choice, a rolling time window, per-feed and total limits, and comma-separated include/exclude terms matched against titles and categories. Exclusions take precedence. Generated plugin sources are omitted to prevent a briefing from reading its own editions.
- **Saved headlines only** when you want a briefing focused on articles you starred in Tide.
- **Weather** for a chosen location using Open-Meteo, with a 1–7 day forecast and Celsius or Fahrenheit. Forecast sections link to Open-Meteo for attribution.
- **Calendars** from read-only ICS subscription links. Calendar links are stored as host-managed credentials. Events use the briefing's timezone and include recurring events and exceptions.
- **Driving commute** for a saved route and selected weekdays/departure time. Location lookup and traffic-aware estimates use TomTom; connect an API key in setup.
- **Optional AI overview** using Tide's configured provider. News and weather may be included when AI is enabled. Calendar and commute details are excluded unless their individual sharing switches are enabled. A structured report remains available if AI is unavailable.

The dashboard shows section timestamps, cached/stale labels, source links, selected headlines, and unavailable-service messages. **r** refreshes the dashboard. Its cache lasts up to 30 minutes for weather, 15 minutes for calendar, and 5 minutes for commute; news refreshes when Tide notifies the plugin about feed or article changes. Refresh timers run only while the plugin view is visible.

Under **OUTPUT**, **Dashboard view** and **Daily reader article** are separate switches. Enable either one or both. Article-only briefings still generate on open and provide a compact screen for opening today's edition or returning to settings.

## Reader articles

Publishing is enabled by default in setup, but the plugin first asks you to confirm what it will save. The first dashboard open each local calendar day creates one combined dated article in a generated Tide reader source. The article contains a snapshot of the report and its source links, so it can be searched, read, saved, and exported like other Tide articles.

Reopening that briefing on the same day leaves the saved edition unchanged. Press **g**, review the confirmation, and press **y** to create a separate updated edition; the original remains. If publishing is turned off, the dashboard still works without creating a source. Published articles remain in Tide if the plugin is disabled or removed. To remove them, delete the generated source through Tide's normal feed management.

## Connections and privacy

Calendar subscription URLs and the optional TomTom key are requested through Tide's masked credential dialog and held by Tide's credential backend, not plugin settings or article content. Calendar access is read-only. Live provider requests use bounded response sizes, timeouts, and same-origin redirect checks. Generated articles omit private subscription URLs and API keys.

AI generation goes through Tide's configured provider; this plugin never receives provider keys. AI is optional. The plugin sends the selected news and weather facts when enabled; calendar and commute data require their separate consent switches. Disable AI to keep report composition local and deterministic.

## Controls

| Key | Action |
| --- | --- |
| Up/Down or j/k | Move through setup fields, briefings, or the dashboard |
| Enter | Open a briefing or selected headline; edit the selected field |
| e | Edit the active briefing |
| n | Create another named briefing |
| r | Refresh current information |
| g | Review and create a separate updated article |
| v | Preview the combined article |
| a | Open today's published article |
| b | Return to the briefing list |
| c | Cancel current dashboard or AI work |
| d | Open the fictional sample from welcome or briefing selection |

In Tide's Plugin Manager, select Daily Briefing and press **s** to open the full grouped settings screen directly. You can also press **s** on the dashboard. It includes feed/topic filters, unread and saved-only controls, weather forecast length and units, calendar and commute connections, AI privacy choices, separate dashboard/article outputs, and section order. Use **s** in settings to save choices and review consent. Defaults for newly created briefings are under **More → New briefing defaults**. Section order has its own screen: select a section and press left/right to move it. Feed and calendar lists have dedicated screens. Press **b** to go back from these screens; Tide owns Escape and returns to the Plugin Manager.

## Permissions

The manifest requests article metadata and open, feed read, plugin storage/settings, network, owned publication writes, two namespaced credentials (`calendar`, `traffic`), optional AI generation, and view invalidation. Native plugins run with the user's OS account, so the `network` permission is a review signal and not an OS sandbox. The plugin does not request article body access.

## Developer checks

`go test ./examples/daily-briefing` covers feed filtering, provider response handling, recurrence cancellation, secret URL redaction, redirect policy, and the dashboard's existing digest behavior. `./build-plugins.sh` creates the bundled native packages under `dist/plugins/<os>-<architecture>/`.
