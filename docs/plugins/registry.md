# Plugin registry and published packages

Tide reads a JSON registry from the URL configured in Plugin Manager (`P`, then `u`). The URL must use HTTPS, except for loopback development servers. Tide does not ship a registry URL until an official catalog is published. A registry's `official` flag is a claim made by that registry, not a signature or independent verification.

Registry metadata is treated as untrusted input. Tide rejects terminal control characters and caps text lengths before showing names, descriptions, and changelogs in the manager. Published artifacts still require checksum verification and package permission review.

The version 1 document is `{ "version": 1, "plugins": [...] }`. Each plugin entry contains `id`, `name`, `description`, `author`, `license`, `homepage`, `category`, `keywords`, `official`, `permissions`, and `releases`. Each release contains semantic `version`, `tide_range`, `api_range`, `changelog`, and `artifacts`. Each artifact contains `platform` (`linux/amd64`, `windows/amd64`, etc.), `url`, and a 64-character hexadecimal `sha256`. Optional `signature` and `public_key` fields are reserved. Tide currently refuses signed entries because signature verification is not implemented.

```json
{
  "version": 1,
  "plugins": [{
    "id": "dev.example.reader",
    "name": "Example Reader",
    "description": "A custom reading view",
    "author": "Example Author",
    "license": "MIT",
    "homepage": "https://github.com/example/reader",
    "category": "Reading",
    "keywords": ["reader"],
    "official": false,
    "permissions": ["articles.metadata.read"],
    "releases": [{
      "version": "1.0.0",
      "tide_range": ">=0.1.0",
      "api_range": "1.x",
      "changelog": "Initial release",
      "artifacts": [{
        "platform": "linux/amd64",
        "url": "https://github.com/example/reader/releases/download/v1.0.0/tide-plugin-linux-amd64.zip",
        "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
      }]
    }]
  }]
}
```

The example checksum is illustrative. Publishers must replace it with the SHA-256 of the actual ZIP. The ZIP root must contain `tide-plugin.json` and the executable named in its `entrypoints` for the selected platform. Tide checks the checksum, package identity, version, permissions, executable, archive paths, symlinks, file count, and expanded size. It then installs through a staged managed copy. No install script or source build is executed.

For a private local archive, press `P` → `i` and enter the absolute path to a `.zip`. Tide extracts it into a temporary review directory, shows its manifest permissions and SHA-256, then rechecks that checksum after approval. The same manager input also accepts an unpacked local directory.

GitHub installation (`P`, then `h`) accepts a `https://github.com/owner/repository` URL. The default branch must contain a valid `tide-plugin.json`. The latest published release must have a matching version tag and an asset named `tide-plugin-<os>-<arch>.zip` with GitHub's `sha256:` digest metadata. Tide checks the downloaded ZIP against that digest and its internal manifest. A source-only repository, release without digest, or repository without a compatible asset is rejected. This deliberately narrows what counts as installable; it does not assert that GitHub's digest independently authenticates a publisher.

Native plugins execute with the user's OS account. Host API permissions limit Tide-mediated operations but do not sandbox the executable's own filesystem or network access. Install only code you trust. Registry and GitHub inspection are asynchronous and bounded; installation requires a separate `y` approval in the TUI.

Installing a newer release for an existing plugin updates its active package record while retaining prior version directories. A disabled plugin stays disabled. The manager stops the old process during replacement and restarts it if installation fails. Press `b` on an installed plugin to inspect its most recent retained version and approve a rollback. Rollback rechecks its manifest and permissions before activating it. Package data stays scoped to the plugin ID across versions.

Press `U` in the installed list to show compatible newer releases from the configured registry. Select an update, review its changelog, checksum, and permission list, then press `y` to install it. The installed list can still browse the entire catalog with `c`.
