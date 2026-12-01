# Using plugins in Tide

Press **Shift+P**, or open **Settings** and choose **Plugins**. Plugin management is the Plugins section of Settings: its list is the default view, and add, settings, review, and error-log screens stay inside that pane. Opening a plugin shows its workspace in the same pane. Escape steps back one screen, and from the plugin list it returns to the Settings sections (← does the same); press Escape again to close Settings.

The main screen shows your installed plugins by name, with a description and an On/Off status. Use the arrow keys to choose one. Press **Enter** to open it or **s** to change its settings. If it is off, Enter takes you to the option to turn it on.

## Add a plugin

If included plugins are available and none are installed yet, press **Enter** to choose one. Otherwise press **a** and choose **Included with Tide**. The picker offers Daily Briefing, GitHub Watcher, Story Threads, and Markdown Export when built from this repo. Select one and press Enter to review it, then **y** to install. Installation makes a managed copy, so the original package stays untouched.

For other plugins, press **a** and choose where your plugin comes from:

- **From a folder or ZIP file:** enter the full path to a plugin you downloaded or built. A folder must contain `tide-plugin.json` and the compiled plugin executable.
- **From GitHub:** paste a repository link. Its Releases must contain a compiled Tide plugin for your computer; source code alone is not enough.
- **Browse a plugin catalog:** choose a plugin from a publisher's catalog you have connected. If no catalog is connected, this option becomes **Connect a plugin catalog**. A catalog address is optional and must come from a publisher; Tide does not currently provide a built-in public catalog.

Tide shows the plugin's name, author, and requested access in plain language before installation. Use the arrow keys to read longer access lists. Press **y** to add it or **n** to cancel. Only install plugins you trust: they run programs using your computer account.

## Settings and other actions

Press **s** to edit the selected plugin's settings. Secrets are masked while you type, and existing secret values are never displayed. An empty secret clears it. Credential storage currently requires Linux Secret Service; see [configuration](manifest.md#configuration).

Press **m** for **More**:

- Turn a plugin on or off without deleting its data.
- Choose an export folder for plugins that can save files.
- View its error log, or restore a version previously installed on this computer.
- Open **Technical details** for its version, permissions, and installation folder.
- Remove the plugin and its saved data and credentials after confirmation.
- Open **Catalog and updates** to connect a catalog or check for updates.

Escape leaves a screen or cancels an unfinished action. Existing direct shortcuts remain available, but you can reach these actions through the menus.

## Build the included plugins from source

From the repository root:

```sh
go run .
```

When Tide starts from this source checkout it rebuilds every plugin under `examples/` into `dist/plugins/<os>-<architecture>/` before plugin discovery. Repository plugins you previously installed are upgraded and atomically refreshed to match the working-tree version and manifest. This makes each `go run .` use the plugin source currently in the working tree. Tide does not automatically install repository plugins you never selected. Packaged and externally installed plugins retain the normal review flow.

`./build-plugins.sh` remains available when you only want to build plugin packages without starting Tide. Compiled binaries are ignored by Git; the plugin source and manifests remain in `examples/`. A packaged app can instead put these package folders under `plugins/` next to the Tide executable. Discovery does not launch or install anything automatically.

To verify actual built executables without changing your normal installation:

```sh
TIDE_TEST_BUNDLED=1 go test ./internal/plugins -run TestBundledPackagesRun
```

This installs the four packages into a temporary database/directory, negotiates the protocol, requests each view, and checks its validity.
