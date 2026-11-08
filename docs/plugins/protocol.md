# Tide plugin protocol v1 (working draft)

Tide and each plugin exchange one UTF-8 JSON-RPC 2.0 object per newline. The maximum frame is 1 MiB, including the newline. Stdout is reserved for protocol frames; stderr is diagnostic. Tide is the only terminal writer. A plugin must never write ANSI or arbitrary text to stdout.

Tide starts a declared executable and sends `tide/initialize` with `{"api":"1.0.0","plugin_id":"..."}`. The plugin must return `{"api":"1"}` or `{"api":"1.0.0"}` within the startup timeout. Protocol methods use integer IDs. `$/cancelRequest` carries `{"id":N}`. Tide sends `tide/shutdown` before closing stdin and killing a plugin that does not exit promptly. The host enforces a 1 MiB frame limit, eight concurrent host calls per plugin, and five-second host call deadlines. The plugin process receives a minimal environment; native code is **not** OS-sandboxed.

## Plugin views

Tide calls `view/render` with `{"width":W,"height":H,"theme":"theme-name"}`. The response is either:

```json
{"mode":"declarative","document":{"version":1,"root":{"type":"column","children":[{"type":"heading","text":"Hello"},{"type":"button","id":"open","text":"Open"}]}}}
```

or:

```json
{"mode":"canvas","canvas":{"width":20,"height":2,"runs":[{"x":0,"y":0,"text":"Hello","fg":"#7aa2f7","bold":true}]}}
```

Tide rejects control characters, invalid colors, out-of-bounds runs, overlapping glyphs, unsupported UI versions, duplicate interaction IDs, and oversized component trees. Component types currently accepted: `text`, `styled_text`, `heading`, `label`, `column`, `row`, `grid`, `scroll`, `tabs`, `table`, `tree`, `list`, `input`, `checkbox`, `selector`, `button`, `progress`, `gauge`, `badge`, `status`, `dialog`, `popover`, and `notification`. Fields include `id`, `text`, `value`, `children`, `columns`, `rows`, `active`, `progress`, `min_width`, and `style` (`fg`, `bg`, `bold`, `italic`, `underline`, `border`, `padding`, `align`). Tab and Shift+Tab cycle focusable IDs. The plugin view receives `view/event` with `{"key":"...","focused_id":"...","width":W,"height":H,"theme":"..."}` on key input, followed by another `view/render` call. Plugins implement the behavior of focused controls. Tide owns Escape, Settings, and Ctrl+C. Mouse interaction is not complete.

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
| `host/browser.open` | `browser.open` | `{"url":"https://..."}` |
| `host/export.roots` | `export.write` | `{}` |
| `host/export.write` | `export.write` | `{"path":"/approved/root/note.md","content":"# Note","mode":"skip"}` |

Article body and summary are omitted unless `articles.content.read` is also granted. Storage is namespaced by the plugin ID. Permission failures use code `-32001`; missing rows use `-32004`; unknown methods use `-32601`; invalid parameters use `-32602`; internal errors use `-32603`; overload uses `-32000`.

The protocol is evolving. Do not rely on unlisted methods. Export writes currently support `skip` and `unique` conflict modes under a directory explicitly approved in the Plugin Manager. Overwrite and append require a host-owned per-file confirmation flow and are rejected. Annotations, plugin-to-plugin calls, graphics, and general configuration are not yet available.

Enabled plugins may subscribe to `app.started`, `app.closing`, `feed.refreshed`, `article.opened`, `article.read_changed`, `article.star_changed`, `article.selection_changed`, `article.summary_created`, `theme.changed`, and `terminal.resized` in their manifest. Tide sends `event/notify` with a host sequence number, type, origin, and data. Selection notifications report whether a selection is active; they do not contain selected text. Queues are bounded and may drop events when a plugin is slow; plugins should resync from host queries. The closing event gets a 500 ms deadline before process shutdown. Event delivery is at most once within a process session. Other event names in the target design are not yet emitted.

## Manifest and local development

The package root contains `tide-plugin.json` with a reverse-domain `id`, name, description, author, license, semantic version, API range (`1` or `1.x`), Tide range, and a map of `OS/architecture` to relative executable path. Optional fields include permissions, capabilities, events, UI contributions, dependencies, homepage, and configuration. Executable paths cannot escape the package root or resolve through a symlink outside it.

To try the Go example on Linux from the Tide repository:

```sh
mkdir -p examples/hello-world/bin
go build -o examples/hello-world/bin/hello-world ./examples/hello-world
go run .
```

Press `P`, then `i`; enter the absolute `examples/hello-world` directory, review its empty permission list, press `y`, and open it with Enter. Press `c` to switch from declarative components to a custom canvas. Build a new plugin by copying the example, choosing a unique ID, implementing `tide/initialize` and `view/render`, and packaging a compiled executable at the declared path. On Windows, build `bin/hello-world.exe` with `GOOS=windows GOARCH=amd64` and install the directory in Tide. The Go SDK is `github.com/allisonhere/tide/sdk/go/pluginapi`; other languages can implement the JSON-RPC framing directly.
