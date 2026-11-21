# Plugin-published articles

A plugin with the reviewed `publications.write` permission can create a reader source and publish immutable editions. The host supplies the plugin identity; callers cannot choose an owner or publish into another plugin's source.

| Method | Parameters | Result |
| --- | --- | --- |
| `host/publications.source` (alias `host/publications.ensure`) | `key`, `title`, optional `description` | Feed metadata including `ID`, `Kind`, `PluginID`, `SourceKey`, `Active` |
| `host/publications.publish` | `source_key`, `key`, `title`, Markdown `content`, RFC3339 `published_at` | Article fields and `article_id` |
| `host/publications.get` | `source_key`, `key` | The original stored article; missing keys return `-32004` |
| `host/publications.list` | `source_key`, optional `limit` | `items` with `article_id`, `key`, `title`, `published_at`; at most 50 |

Keys identify sources and editions within the current plugin. Repeating a publication key returns the first stored edition, preserving its original content, publication date, read status, and saved status. Use a new key for a deliberate updated edition. The Go SDK provides `EnsurePublicationSource`, `PublishEdition`, `GetEdition`, and `ListEditions`.

Sources use `Kind: "plugin"` and a local `tide-plugin://` identity rather than a network feed URL. They appear in the normal reader and search, but are excluded from RSS fetching and OPML subscription export. Plugins choosing RSS feeds for input should exclude generated sources to avoid consuming their own editions.

Only enabled installed plugins can create sources or publish. Disabling or removing a plugin leaves its sources and articles intact, marks their source inactive, and retains plugin provenance. Generated editions survive automatic read-article retention. Users can explicitly delete their source through the feed manager when they want its history removed.

Source creation and publication notify the host to refresh its reader source list. Notification failure never rolls back an already committed edition; retrying the same key is safe.
