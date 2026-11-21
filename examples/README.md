# Plugins included in this repository

These are working Tide plugins, built and installed separately from the host:

| Plugin | What it does |
| --- | --- |
| [Daily Briefing](daily-briefing) | Combine chosen news, weather, calendar, commute, and optional AI into a dashboard and dated reader articles. |
| [GitHub Watcher](github-watcher) | Follow repository releases, issues, pull requests, and activity. An optional token enables private repositories. |
| [Story Threads](story-threads) | Group related articles into offline story timelines. |
| [Markdown Export](markdown-export) | Preview and save articles as Markdown in an approved folder. |

Run Tide from the repo root:

```sh
go run .
```

Tide rebuilds all four packages before opening and upgrades repository plugins you previously installed to the working-tree version. Use `./build-plugins.sh` only when you want to build the packages without starting Tide.

In Tide, press **Shift+P → a → Included with Tide**. Pick a plugin, review its requested access, and press **y** to add it. If no plugins are installed yet, Enter on the Plugins screen opens the included list directly.

Compiled packages go to `dist/plugins/<os>-<architecture>/` and are not committed to Git. Their source and manifests live here. The host always asks for approval before installation; it does not run every plugin just because it is included.

A minimal starter plugin lives in [`templates/hello-world`](../templates/hello-world); it is not listed in the manager.

See the [Plugin Manager guide](../docs/plugins/manager.md) and [plugin tutorial](../docs/plugins/tutorial.md).
