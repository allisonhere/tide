#!/usr/bin/env bash
# Build the repository plugins into native packages the Plugin Manager can find.
set -euo pipefail
plugin_project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd -- "$plugin_project_dir"
plugin_platform="$(go env GOOS)-$(go env GOARCH)"
plugin_suffix=""
if [[ "$(go env GOOS)" == windows ]]; then plugin_suffix=".exe"; fi
for plugin_name in daily-briefing github-watcher story-threads markdown-export hello-world; do
  plugin_package="dist/plugins/$plugin_platform/$plugin_name"
  mkdir -p -- "$plugin_package/bin"
  go build -trimpath -o "$plugin_package/bin/$plugin_name$plugin_suffix" "./examples/$plugin_name"
  cp -- "examples/$plugin_name/tide-plugin.json" "$plugin_package/tide-plugin.json"
  printf 'Built %s\n' "$plugin_name"
done
printf '\nReady. Run Tide, press Shift+P, then a → Included with Tide.\n'
