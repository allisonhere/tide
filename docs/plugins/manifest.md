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
| `configuration` | no | Versioned plugin settings schema (declared, not yet rendered by Tide) |
| `dependencies` | no | Plugin IDs, version constraints, and optional flag |
| `homepage` | no | Project information URL |

The currently recognized permission strings are `articles.metadata.read`, `articles.content.read`, `articles.state.write`, `articles.open`, `articles.selection.read`, `articles.annotations.write`, `feeds.read`, `feeds.write`, `notifications.create`, `browser.open`, `clipboard.write`, `storage`, `network`, and `export.write`. Tide currently implements only the host methods listed in [protocol.md](protocol.md). Declaring a permission does not make an unimplemented method available. `network` is descriptive; native processes can access the network directly unless an external OS sandbox is applied.

Tide validates IDs, versions, supported API ranges, permission names, UI modes, and entrypoint paths. Some declared fields are reserved for future host features. See the [Hello World manifest](../../examples/hello-world/tide-plugin.json) for a complete example.

Required dependencies must already be installed at a compatible version before installation or rollback. Optional dependencies may be absent or have a different version; plugin code should detect whether their features are available. Dependency IDs do not grant access to another plugin's private storage.

Tide currently understands simple semantic version constraints in `tide_range`: an exact version or space/comma-separated comparisons such as `>=1.0.0 <2.0.0`. A development build without a comparable version can install a package, but a tagged Tide build rejects packages outside the declared range. The registry's compatible-release selection applies the same check.
