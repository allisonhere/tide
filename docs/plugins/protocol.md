# Tide plugin protocol v1 (working draft)

Tide and each plugin exchange one UTF-8 JSON-RPC 2.0 object per newline. The maximum frame is 1 MiB, including the newline. Stdout is reserved for protocol frames; stderr is diagnostic. Tide is the only terminal writer. A plugin must never write ANSI or arbitrary text to stdout.

Tide starts a declared executable and sends `tide/initialize` with `{"api":"1.0.0","plugin_id":"..."}`. The plugin must return `{"api":"1"}` or `{"api":"1.0.0"}` within the startup timeout. Protocol methods use integer IDs. `$/cancelRequest` carries `{"id":N}`. Tide sends `tide/shutdown` before closing stdin and killing a plugin that does not exit promptly. The host enforces a 1 MiB frame limit, eight concurrent host calls per plugin, and five-second host call deadlines. The plugin process receives a minimal environment; native code is **not** OS-sandboxed.

## Plugin views

Tide calls `view/render` with `{"width":W,"height":H,"theme":"theme-name"}`. Plugin views are presented inside the Plugins section of Tide's Settings panel. The response is either:

```json
{"mode":"declarative","document":{"version":1,"root":{"type":"column","children":[{"type":"heading","text":"Hello"},{"type":"button","id":"open","text":"Open"}]}}}
```

or:

```json
{"mode":"canvas","canvas":{"width":20,"height":2,"runs":[{"x":0,"y":0,"text":"Hello","fg":"#7aa2f7","bold":true}]}}
```

Tide rejects control characters, invalid colors, out-of-bounds runs, overlapping glyphs, unsupported UI versions, duplicate interaction IDs, and oversized component trees. Component types currently accepted: `text`, `styled_text`, `heading`, `label`, `column`, `row`, `grid`, `scroll`, `tabs`, `table`, `tree`, `list`, `input`, `checkbox`, `selector`, `button`, `progress`, `gauge`, `badge`, `status`, `dialog`, `popover`, and `notification`. Fields include `id`, `text`, `value`, `children`, `columns`, `rows`, `active`, `progress`, `min_width`, and `style` (`fg`, `bg`, `bold`, `italic`, `underline`, `border`, `padding`, `align`). Tab and Shift+Tab cycle focusable IDs. The plugin view receives `view/event` with `{"key":"...","focused_id":"...","width":W,"height":H,"theme":"..."}` on key input, followed by another `view/render` call. Plugins implement the behavior of focused controls. Tide owns Escape and Ctrl+C. Mouse interaction is not complete.

A plugin may declare the `settings.view` capability. For such plugins, pressing `s` on the installed-plugin row opens the plugin workspace and sends `view/event` with `{"key":"settings"}` before rendering. The plugin should show settings for the active plugin object. Host-managed configuration fields remain available from the plugin's More menu as defaults or low-level options.

## Host methods and grants

Plugins initiate JSON-RPC requests on their stdout. Tide currently implements:

| Method | Grant | Parameters |
|---|---|---|
| `host/articles.get` | `articles.metadata.read` | `{"id":123}` |
| `host/articles.search` | `articles.metadata.read` | `{"query":"term","limit":20}` |
| `host/articles.list` | `articles.metadata.read` | `{"limit":500,"offset":0}` |
| `host/articles.open` | `articles.open` | `{"id":123}` |
| `host/notifications.create` | `notifications.create` | `{"content":"Done"}` |
| `host/clipboard.write` | `clipboard.write` | `{"content":"text to copy"}` |
| `host/articles.read` | `articles.state.write` | `{"id":123,"read":true}` |
| `host/articles.star` | `articles.state.write` | `{"id":123,"starred":true}` |
| `host/feeds.list` | `feeds.read` | `{}` |
| `host/storage.get` | `storage` | `{"key":"name"}` |
| `host/storage.put` | `storage` | `{"key":"name","value":"base64-bytes"}` |
| `host/storage.delete` | `storage` | `{"key":"name"}` |
| `host/settings.get` | `settings.read` | `{"key":"refresh_minutes"}` |
| `host/settings.set` | `settings.write` | `{"key":"refresh_minutes","setting":"15"}` |
| `host/secrets.get` | `secrets.read` | `{"key":"github_token"}` |
| `host/browser.open` | `browser.open` | `{"url":"https://..."}` |
| `host/export.roots` | `export.write` | `{}` |
| `host/export.write` | `export.write` | `{"path":"/approved/root/note.md","content":"# Note","mode":"skip"}` |

Article body and summary are omitted unless `articles.content.read` is also granted. Storage is namespaced by the plugin ID. Permission failures use code `-32001`; missing rows use `-32004`; unknown methods use `-32601`; invalid parameters use `-32602`; internal errors use `-32603`; overload uses `-32000`.

The protocol is evolving. Do not rely on unlisted methods. Export writes currently support `skip` and `unique` conflict modes under a directory explicitly approved in the Plugin Manager. Overwrite and append require a host-owned per-file confirmation flow and are rejected. Annotations, plugin-to-plugin calls, and graphics are not yet available.

Enabled plugins may subscribe to `app.started`, `app.closing`, `feed.refreshed`, `article.opened`, `article.read_changed`, `article.star_changed`, `article.selection_changed`, `article.summary_created`, `theme.changed`, and `terminal.resized` in their manifest. Tide sends `event/notify` with a host sequence number, type, origin, and data. Selection notifications report whether a selection is active; they do not contain selected text. Queues are bounded and may drop events when a plugin is slow; plugins should resync from host queries. The closing event gets a 500 ms deadline before process shutdown. Event delivery is at most once within a process session. Other event names in the target design are not yet emitted.

## Manifest and local development

The package root contains `tide-plugin.json` with a reverse-domain `id`, name, description, author, license, semantic version, API range (`1` or `1.x`), Tide range, and a map of `OS/architecture` to relative executable path. Optional fields include permissions, capabilities, events, UI contributions, dependencies, homepage, and configuration. Executable paths cannot escape the package root or resolve through a symlink outside it.

To try the Go example on Linux from the Tide repository:

```sh
mkdir -p templates/hello-world/bin
go build -o templates/hello-world/bin/hello-world ./templates/hello-world
go run .
```

Press `P`, then `i`; enter the absolute `templates/hello-world` directory, review its empty permission list, press `y`, and open it with Enter. Press `c` to switch from declarative components to a custom canvas. Build a new plugin by copying the example, choosing a unique ID, implementing `tide/initialize` and `view/render`, and packaging a compiled executable at the declared path. On Windows, build `bin/hello-world.exe` with `GOOS=windows GOARCH=amd64` and install the directory in Tide. The Go SDK is `github.com/allisonhere/tide/sdk/go/pluginapi`; other languages can implement the JSON-RPC framing directly.

Settings and secrets are restricted to the current plugin's declared configuration fields. Get methods return `{"value":"string","found":true}`. Public defaults return `found:false` with the default value; unset secrets return an empty value and `found:false`. A configured credential whose backend is unavailable or whose entry is missing returns an error. Public settings APIs reject secret fields. Secrets have no plugin-facing write method. See [manifest configuration](manifest.md#configuration) for storage and platform support.

## Generated reader sources and asynchronous capabilities

Plugins may declare these additional grants:

| Methods | Grant | Purpose |
| --- | --- | --- |
| `host/publications.source` (`ensure` alias), `.publish`, `.get`, `.list` | `publications.write` | Own a generated reader source and publish immutable article snapshots; see [publications](publications.md). |
| `host/credentials.request`, `.status` | `credentials.request` | Ask Tide to show its masked credential dialog and poll its result. |
| `host/credentials.get`, `.list` | `credentials.read` | Use credentials belonging to a declared namespace in this plugin. |
| `host/ai.start`, `.status`, `.cancel` | `ai.generate` | Start bounded text generation through Tide's configured provider without receiving provider keys. |
| `host/view.invalidate` | `view.invalidate` | Ask Tide to refresh this plugin's visible workspace. |

Credential namespaces are declared in `credential_namespaces`, for example `["calendar","traffic"]`. A request takes `{"namespace":"calendar","key":"work","title":"Work calendar"}` and immediately returns `{"request_id":"...","job_id":"..."}`. Tide owns the masked dialog. Poll `.status` with `request_id`; completion returns `{"status":"completed","reference":"calendar:work"}`. Cancellation returns `status:"cancelled"`. The reference can be passed to `.get`; its response is `{"found":true,"value":"..."}`. `.list` takes a namespace and returns public metadata under `items` with `reference`, `key`, and `title`; it never lists secret values. Credentials are stored in the OS credential store, with only cleanup markers in SQLite. Existing declared setting secrets remain supported. Credential access disables captured process stderr.

AI start takes `{"prompt":"..."}` and returns `job_id` immediately. Status takes `job_id` and returns `pending`, `completed` with `text`, `error` with a generic message, or `cancelled`. Jobs are process-scoped, cancelled when the process exits, and retained for at most ten minutes. At most two AI generations execute concurrently per plugin, each bounded to thirty seconds. Prompts are limited to 64 KiB and returned text to 128 KiB. Cancellation accepts `job_id`. Provider errors and credentials are never returned verbatim.

`host/view.invalidate` takes `{}`. Tide coalesces invalidations while a frame is in flight and ignores refresh requests for hidden workspaces. The host sends `view/visibility` with `{"visible":false}` when leaving a workspace, opening host settings/credential input, or navigating into an article. A subsequent `view/render` means the workspace is visible again. Plugins should stop dashboard refresh timers while hidden; an unknown visibility method is harmless for older plugins.
