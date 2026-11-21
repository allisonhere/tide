# Plugin view protocol v1

Tide asks a plugin for a `view/render` frame with the current width, height, and theme name. The plugin may return a declarative `document` or a custom `canvas`; both remain inside Tide's shell. Tide owns focus, the terminal, Escape, Settings (`S`), and quit (`Ctrl+C`). `view/event` sends a key string, current size, and `focused_id` before the next render. Resize triggers another render. Mouse targets are not yet routed.

## Declarative document

Return `{"mode":"declarative","document":{"version":1,"root":COMPONENT}}`. Components have a `type`, optional `id`, `text`, `value`, `children`, `columns`, `rows`, `active`, `progress`, `min_width`, and `style`. Supported types: text, styled text, heading, label, column, row, grid, scroll, tabs, table, tree, list, input, checkbox, selector, button, progress, gauge, badge, status, dialog, popover, notification. These are currently rendered as display elements. Plugins handle keys at the view level and return a new frame.

`style` accepts `fg` and `bg` as `#RRGGBB`, plus `bold`, `italic`, `underline`, `border` (`normal` or `round`), `padding` (0–8), and `align` (`left`, `center`, or `right`). Omitting colors inherits the host theme. Tide rejects control characters, invalid colors, duplicate interaction IDs, trees deeper than 24, more than 2,000 components, and oversized text or tables. `min_width` can hide an element when the panel is too narrow. Tab and Shift+Tab cycle IDs on inputs, checkboxes, selectors, buttons, and tabs; Tide draws a focus border. Plugins receive the focused ID with each key event and implement the control behavior.

## Custom cell canvas

Return `{"mode":"canvas","canvas":{"width":W,"height":H,"runs":[...]}}`. A run has zero-based `x`, `y`, and `text`. Optional fields include `fg`, `bg`, `bold`, `italic`, `underline`, `dim`, `reverse`, and `interaction_id`. Each run is drawn into a validated cell grid. Tide checks Unicode display widths, bounds, overlaps, control characters, dimensions, and frame size. Plugins should provide a smaller text-first layout when width is tight. Terminal escape sequences and direct terminal writes are never accepted.

The [Hello World example](../../templates/hello-world/main.go) demonstrates switching between both modes. GitHub Watcher and Story Threads show larger custom canvases. Graphics capabilities, embedded panels, and mouse interaction remain future protocol work.
