# Troubleshooting plugins

- **The plugin is missing after restart:** Check that it is enabled in `P` → Plugins. Start Tide with `--safe-mode` only for recovery; that flag intentionally skips plugin startup.
- **No compatible platform:** The manifest needs an entrypoint for your `os/architecture`, and a registry or GitHub release needs a matching ZIP artifact. Tide currently supports API range `1` or `1.x`.
- **Installation rejected:** Inspect the manager's status line. A changed permission list, wrong SHA-256, missing executable, unsafe archive path, symlink, unsupported platform, or mismatched release version stops installation before activation. Local directories and ZIP files both use `P` → `i`.
- **GitHub URL rejected:** Use a repository URL, not a source file or branch URL. The latest published release needs `tide-plugin-<os>-<arch>.zip` and a `sha256:` digest. Source-only repositories need a separate local build and `P` → `i` installation.
- **The view fails to render:** Check for a JSON-RPC frame over 1 MiB, unsupported UI version, terminal control characters, invalid RGB colors, overlapping canvas runs, or coordinates outside the declared grid. Write diagnostics to stderr only.
- **Permission denied:** The method requires a grant approved during installation. Select the installed plugin to see its granted permissions in the details pane. The package's manifest and the approved permission list must agree. Export writes additionally require an approved directory set with `g` on the selected installed plugin.
- **Repeated crashes:** Tide limits restarts and records the last error in the installed list. Disable the plugin with `e`, then reinstall or roll back with `b`. `--safe-mode` starts Tide without launching third-party plugins.

Native plugin executables share your OS user privileges unless you add an external sandbox. Host grants do not restrict direct filesystem or network calls made by the executable.

The process host retains the most recent 16 KiB of each process's stderr in memory, available through `Process.Diagnostics()`. Terminal control characters are sanitized. This buffer resets when a new process starts and can be viewed with `l` on the selected plugin in the Plugin Manager. Use `j`/`k` to scroll, `r` to refresh, and Escape to return. After a crash, the last process buffer remains available until the next process starts or the plugin is removed from the supervisor.

- **Plugin settings:** Select an installed plugin and press `s`. Secret fields show configured/not-set status and masked input; empty input clears a credential. If saving fails, check that `secret-tool` is installed and your Secret Service is unlocked. There is no plaintext fallback; credential storage is currently Linux-only. Plugins declaring `secrets.read` have stderr capture disabled. GitHub Watcher reads settings again when refreshed with `r`.
