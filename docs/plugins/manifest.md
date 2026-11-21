# Plugin manifest v1

Place `tide-plugin.json` at the package root. Tide accepts a UTF-8 JSON object up to 1 MiB. The executable path is relative to that root. A package intended for multiple platforms may list multiple entrypoints, but an installed package must contain the executable for the current platform.

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Unique reverse-domain identifier, for example `dev.example.reader` |
| `name`, `description`, `author`, `license` | yes | Human-readable details shown during review |
| `version` | yes | Semantic version such as `1.2.3` |
| `api_range` | yes | Currently `1` or `1.x` |
| `tide_range` | yes | Declared Tide compatibility range |
| `entrypoints` | yes | Map of `os/architecture` to relative executable path |
| `permissions` | no | Host API grants requested before installation |
| `capabilities`, `events` | no | Features and event names the plugin declares |
| `ui` | no | View contributions with `id`, `title`, and `mode` |
| `configuration` | no | Declared string settings and secret fields (see below) |
| `dependencies` | no | Plugin IDs, version constraints, and optional flag |
| `homepage` | no | Project information URL |

The currently recognized permission strings are `articles.metadata.read`, `articles.content.read`, `articles.state.write`, `articles.open`, `articles.selection.read`, `articles.annotations.write`, `feeds.read`, `feeds.write`, `notifications.create`, `browser.open`, `clipboard.write`, `storage`, `network`, `settings.read`, `settings.write`, `secrets.read`, and `export.write`. Tide currently implements only the host methods listed in [protocol.md](protocol.md). Declaring a permission does not make an unimplemented method available. `network` is descriptive; native processes can access the network directly unless an external OS sandbox is applied.

Tide validates IDs, versions, supported API ranges, permission names, UI modes, and entrypoint paths. Some declared fields are reserved for future host features. See the [Hello World manifest](../../templates/hello-world/tide-plugin.json) for a complete example.

Required dependencies must already be installed at a compatible version before installation or rollback. Optional dependencies may be absent or have a different version; plugin code should detect whether their features are available. Dependency IDs do not grant access to another plugin's private storage.

Tide currently understands simple semantic version constraints in `tide_range`: an exact version or space/comma-separated comparisons such as `>=1.0.0 <2.0.0`. A development build without a comparable version can install a package, but a tagged Tide build rejects packages outside the declared range. The registry's compatible-release selection applies the same check.

## Configuration

Declare up to 32 string fields:

```json
"configuration": {
  "fields": [
    {"key": "refresh_minutes", "title": "Refresh interval in minutes", "default": "30"},
    {"key": "github_token", "title": "GitHub access token", "secret": true}
  ]
}
```

Keys match `[a-z][a-z0-9_]{0,63}` and must be unique. Titles are single-line terminal-safe text up to 80 bytes. Values/defaults are single-line terminal-safe strings up to 4096 bytes. Secret fields cannot declare defaults. Unknown schema properties are rejected.

In the installed-plugin list, `s` opens settings; Enter edits a field. Secret input is masked and never prefilled. An empty secret clears it. Public settings live in isolated SQLite rows and survive updates/rollback; uninstall removes them. Defaults apply until a public override is saved. The SDK exposes `GetSetting`, `SetSetting`, and `GetSecret`. Plugins can read declared credentials with `secrets.read`; only the host settings form writes them.

Credentials use Linux Secret Service through `secret-tool` and require an unlocked credential collection. No plaintext fallback is provided. Other operating systems currently report credential storage unavailable. SQLite stores only credential field names and configured markers, never credential values. Secret fields removed by an update remain tracked for uninstall cleanup. Uninstall stops if credential cleanup fails; earlier cleared credentials may need re-entry if a later uninstall step fails. Missing configured credentials fail closed. Native plugins remain trusted executables with your OS privileges.

Tide discards stderr for processes declaring `secrets.read` to keep accidental credential echoes out of diagnostics. Such plugins must also avoid including secrets in view responses, notifications, storage, and errors.

`credential_namespaces` declares up to sixteen unique namespaces using the same identifier syntax as setting keys. Combined with the `credentials.request` and `credentials.read` grants, this supports multiple named private connections without placing URLs or tokens in ordinary plugin storage. The host-owned masked prompt returns a reference. See [asynchronous capabilities](protocol.md#generated-reader-sources-and-asynchronous-capabilities).

Plugins with an interactive settings surface declare the `settings.view` capability. Tide then routes **Plugins → select plugin → s** to that plugin's settings screen inside the standard centered plugin modal. Configuration fields remain useful for simple plugins and for defaults; a plugin with `settings.view` exposes those host-managed fields under **More → New briefing defaults**.

Additional recognized grants are `publications.write`, `credentials.request`, `credentials.read`, `ai.generate`, and `view.invalidate`. These capabilities are reusable across plugins; weather, calendar, traffic, and briefing composition remain plugin implementation details.
