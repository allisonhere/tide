# Tide Extensions architecture

Status: implementation in progress. This document records the protocol boundary and current limitations; it is not a claim that every capability below is shipped.

Tide owns the terminal, Bubble Tea event loop, theme, database, and user prompts. Plugins are external executables. A plugin writes only newline-delimited JSON-RPC 2.0 messages on stdout; stderr is diagnostic output. The host never treats plugin output as terminal escape sequences. Each frame is at most 1 MiB. Both sides use integer request IDs, JSON-RPC errors, and `$/cancelRequest` notifications. `tide/initialize` negotiates the API major version before any other request. The initial protocol major version is 1; a major mismatch rejects startup. Requests have per-call deadlines and cannot block the Bubble Tea update function.

A manifest is `tide-plugin.json` at the package root. It declares identity, semantic version, API range, executable paths by platform, requested permissions, capabilities, events, optional UI, configuration schema, and dependencies. The host validates identifiers and relative executable paths before launching. A manifest is a declaration, not an OS sandbox. Native executables may access whatever their OS account can access. Host-mediated operations require a separate permission check. Tide passes a minimal environment and no credentials by default.

The host should persist installed package versions and grants separately from plugin data. Package replacement should stage a verified archive in the same filesystem, then atomically switch an active version pointer. Disable must stop the process; reinstall must preserve data unless deletion is explicitly requested. Repeated crashes should trigger a circuit breaker. A safe-mode launch must prevent third-party startup.

Declarative UI and cell canvas are protocol payloads, never raw ANSI. The host validates component names, nesting, dimensions, colors, Unicode cell widths, and interaction IDs; it renders through TideUI/Lip Gloss inside the existing shell. Tide's global escape, settings, and quit actions take priority. Theme and resize are forwarded as events. Graphics are optional capabilities; text fallback is mandatory.

Events carry monotonically increasing host sequence numbers and origin IDs. Delivery is at most once in a running session; plugins must tolerate replay after restart and deduplicate by event ID. Plugin-originated changes may trigger one host event but cannot recursively trigger the same operation without a new user action. Event queues are bounded.

The existing SQLite schema uses `PRAGMA user_version` migrations and a single connection. Plugin metadata and namespaced storage can use new host-owned tables through that migration ladder. Article search should use the existing FTS API. Existing image support emits Kitty frames through Tide's render cycle, so a graphics extension must use that path rather than writing to the terminal.

Schema version 11 now creates `plugin_installations`, `plugin_grants`, and `plugin_kv` transactionally. The supervisor loads enabled installations in independent goroutines, retries a crashed plugin twice within a minute, then disables it while leaving its installation record and data available. `tide --safe-mode` skips all plugin startup. The in-memory permission broker is not yet wired to persisted grants or host RPC methods. No package installer is shipped yet, so installation records are not created through the UI.

TideUI v0.3.2 provides themes, panels, layout and workspace primitives. The extension UI model should map to these primitives where possible, with Lip Gloss as the cell styling layer. The public SDK must contain only protocol types and transport helpers, with no imports from Tide's `internal` packages.
