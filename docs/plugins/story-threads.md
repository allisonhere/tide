# Story Threads (current reference implementation)

Build `examples/story-threads` to `examples/story-threads/bin/story-threads` (or `.exe` on Windows), then install its directory from Tide's Plugin Manager. The plugin requests article metadata, article content, article-open, and storage grants. It reads up to 500 recent local articles and groups them offline. No cloud service or AI is required.

The deterministic clustering algorithm normalizes headline terms, scores shared weighted terms and content overlap, requires two uncommon headline terms for nonidentical titles, and limits automatic matches to a 96-hour publication window. Exact normalized titles are treated as syndicated duplicates within that window. A thread ID hashes its oldest article ID, so adding newer articles preserves the ID. The plugin rebuilds on `feed.refreshed` and on `r` without blocking Tide's UI. Tests cover related coverage, an unrelated article sharing a location keyword, a stale duplicate, stable IDs, and manual corrections.

The canvas view displays chronological branches and source counts. `j/k` select a thread, Enter expands it, `m` merges with the next thread, `s` splits the newest article, `h` hides a thread, `U` restores hidden threads, `r` rebuilds, and `o` opens the newest article in Tide's reader. Merge, split, and hide corrections persist in plugin-scoped storage.

Current limitations: the plugin rebuilds its bounded 500-article window after a refresh rather than incrementally updating only changed articles. AI clustering suggestions, per-article context actions, selective correction undo, and cross-device correction sync are not implemented. Remote Google Reader articles are not persisted in Tide's local DB and therefore do not appear here.
