# Plugin lifecycle and recovery

Tide loads enabled installed plugins after opening its database. `--safe-mode` skips third-party startup while leaving installation records and data intact. Each plugin starts as a child process with stdin/stdout reserved for newline-delimited JSON-RPC. Tide sends `tide/initialize` and rejects a mismatched API major version or startup timeout. Plugins receive a minimal environment and no Tide credentials.

The supervisor runs each plugin independently. Calls from the Bubble Tea UI use asynchronous commands and deadlines, so a slow plugin does not block keyboard handling. Events use bounded queues; a slow plugin may miss an event and should query host state to resynchronize. `event/notify` carries a sequence number, event type, origin, and data. A plugin should treat notifications as hints and make its own operations idempotent.

On a process crash, Tide records the error, retries twice with a short delay, and disables the package after three crashes within a minute. Disabling stops the process. Re-enabling starts it again. During an update, Tide stops the old process, verifies and activates the new package, and restarts the old one if installation fails. A rollback activates a retained package after a new permission review.

Tide sends `tide/shutdown` during clean termination, then closes the process if it does not exit promptly. The installed list shows the last error, runtime state, restart count, and last start time. Use `--safe-mode` to recover from a plugin that breaks startup, then open Plugins and disable or remove it.

Host permissions are checked on each host RPC call against persisted grants. They limit what Tide does for a plugin; they do not restrict the child process's own OS privileges. An optional OS sandbox backend is not yet implemented.
