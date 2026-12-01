package plugins

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// Document is the versioned declarative UI payload returned by view/render.
// Interaction IDs are opaque to Tide and sent back through view/event.
type Document struct {
	Version int       `json:"version"`
	Root    Component `json:"root"`
}
type Component struct {
	Type     string         `json:"type"`
	ID       string         `json:"id,omitempty"`
	Text     string         `json:"text,omitempty"`
	Value    string         `json:"value,omitempty"`
	Children []Component    `json:"children,omitempty"`
	Columns  []string       `json:"columns,omitempty"`
	Rows     [][]string     `json:"rows,omitempty"`
	Active   int            `json:"active,omitempty"`
	Progress float64        `json:"progress,omitempty"`
	MinWidth int            `json:"min_width,omitempty"`
	Style    ComponentStyle `json:"style,omitempty"`
}
type ComponentStyle struct {
	FG        string `json:"fg,omitempty"`
	BG        string `json:"bg,omitempty"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
	Border    string `json:"border,omitempty"`
	Padding   int    `json:"padding,omitempty"`
	Align     string `json:"align,omitempty"`
}

var componentTypes = map[string]bool{"text": true, "styled_text": true, "heading": true, "label": true, "column": true, "row": true, "grid": true, "scroll": true, "tabs": true, "table": true, "tree": true, "list": true, "input": true, "checkbox": true, "selector": true, "button": true, "progress": true, "gauge": true, "badge": true, "status": true, "dialog": true, "popover": true, "notification": true}

func (d Document) Validate() error {
	if d.Version != 1 {
		return fmt.Errorf("unsupported UI version %d", d.Version)
	}
	count := 0
	totalBytes := 0
	ids := map[string]bool{}
	var visit func(Component, int) error
	visit = func(c Component, depth int) error {
		count++
		if count > 2000 || depth > 24 {
			return errors.New("UI component budget exceeded")
		}
		if !componentTypes[c.Type] {
			return fmt.Errorf("unsupported UI component %q", c.Type)
		}
		if len(c.ID) > 128 || len(c.Text) > 16384 || len(c.Value) > 16384 || c.MinWidth < 0 || c.MinWidth > 1000 || c.Style.Padding < 0 || c.Style.Padding > 8 {
			return errors.New("UI component exceeds bounds")
		}
		if c.ID != "" {
			if ids[c.ID] {
				return fmt.Errorf("duplicate UI interaction ID %q", c.ID)
			}
			ids[c.ID] = true
		}
		if strings.ContainsAny(c.ID, "\r\n\x1b") || len(c.Columns) > 32 {
			return errors.New("invalid interaction ID or columns")
		}
		for _, v := range append([]string{c.ID, c.Text, c.Value}, c.Columns...) {
			totalBytes += len(v)
			if !safeUIString(v) {
				return errors.New("UI contains control character")
			}
		}
		for _, row := range c.Rows {
			if len(row) > 32 {
				return errors.New("table has too many columns")
			}
			for _, v := range row {
				totalBytes += len(v)
				if len(v) > 4096 || !safeUIString(v) {
					return errors.New("invalid table cell")
				}
			}
		}
		if totalBytes > MaxMessageBytes {
			return errors.New("UI text exceeds budget")
		}
		for _, color := range []string{c.Style.FG, c.Style.BG} {
			if color != "" && !validColor(color) {
				return fmt.Errorf("invalid color %q", color)
			}
		}
		if c.Style.Border != "" && c.Style.Border != "round" && c.Style.Border != "normal" {
			return errors.New("invalid border")
		}
		if c.Style.Align != "" && c.Style.Align != "left" && c.Style.Align != "center" && c.Style.Align != "right" {
			return errors.New("invalid alignment")
		}
		if c.Progress < 0 || c.Progress > 1 {
			return errors.New("progress outside 0..1")
		}
		if len(c.Children) > 256 || len(c.Rows) > 1000 {
			return errors.New("UI child count exceeds budget")
		}
		for _, child := range c.Children {
			if err := visit(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(d.Root, 0)
}
func (d Document) FocusableIDs() []string {
	var ids []string
	var visit func(Component)
	visit = func(c Component) {
		if c.ID != "" && (c.Type == "input" || c.Type == "checkbox" || c.Type == "selector" || c.Type == "button" || c.Type == "tabs") {
			ids = append(ids, c.ID)
		}
		if c.Type == "tabs" {
			if c.Active >= 0 && c.Active < len(c.Children) {
				visit(c.Children[c.Active])
			}
			return
		}
		for _, child := range c.Children {
			visit(child)
		}
	}
	visit(d.Root)
	return ids
}
func safeUIString(s string) bool {
	for _, r := range s {
		if r == '\n' {
			continue
		}
		if r == '\x1b' || r == '\r' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func RenderDocument(d Document, width int, fg, bg, accent lipgloss.Color) (string, error) {
	return RenderDocumentFocused(d, width, fg, bg, accent, "")
}
func RenderDocumentFocused(d Document, width int, fg, bg, accent lipgloss.Color, focusID string) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	if width < 1 || width > 1000 {
		return "", errors.New("invalid UI width")
	}
	return fillPlainBackground(renderComponent(d.Root, width, fg, bg, accent, focusID), bg), nil
}

// fillPlainBackground gives every space drawn with no background the base
// background. lipgloss joins pad shorter lines with unstyled spaces, which
// would otherwise let the terminal's own background show at line ends and
// between columns.
func fillPlainBackground(s string, bg lipgloss.Color) string {
	if bg == "" || !strings.Contains(s, " ") {
		return s
	}
	filler := lipgloss.NewStyle().Background(bg)
	var out strings.Builder
	var spaces int
	flush := func() {
		if spaces > 0 {
			out.WriteString(filler.Render(strings.Repeat(" ", spaces)))
			spaces = 0
		}
	}
	bgActive := false
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			end := i + 2
			for end < len(s) && (s[end] == ';' || s[end] == ':' || (s[end] >= '0' && s[end] <= '9')) {
				end++
			}
			if end < len(s) && s[end] == 'm' {
				flush()
				bgActive = sgrBackgroundActive(s[i+2:end], bgActive)
				out.WriteString(s[i : end+1])
				i = end + 1
				continue
			}
		}
		if s[i] == ' ' && !bgActive {
			spaces++
			i++
			continue
		}
		flush()
		out.WriteByte(s[i])
		i++
	}
	flush()
	return out.String()
}

// sgrBackgroundActive tracks whether an SGR parameter list leaves a
// background colour set.
func sgrBackgroundActive(params string, active bool) bool {
	if params == "" {
		return false
	}
	parts := strings.Split(strings.ReplaceAll(params, ":", ";"), ";")
	for i := 0; i < len(parts); i++ {
		switch p := parts[i]; {
		case p == "0" || p == "" || p == "49":
			active = false
		case p == "48":
			active = true
			if i+1 < len(parts) && parts[i+1] == "2" {
				i += 4
			} else if i+1 < len(parts) && parts[i+1] == "5" {
				i += 2
			}
		case p == "38":
			if i+1 < len(parts) && parts[i+1] == "2" {
				i += 4
			} else if i+1 < len(parts) && parts[i+1] == "5" {
				i += 2
			}
		case len(p) == 2 && (p[0] == '4' && p[1] >= '0' && p[1] <= '7'):
			active = true
		case len(p) == 3 && p[0] == '1' && p[1] == '0' && p[2] >= '0' && p[2] <= '7':
			active = true
		}
	}
	return active
}
func renderComponent(c Component, width int, fg, bg, accent lipgloss.Color, focusID string) string {
	if c.MinWidth > width {
		return ""
	}
	style := lipgloss.NewStyle().Foreground(fg).Background(bg).Bold(c.Style.Bold).Italic(c.Style.Italic).Underline(c.Style.Underline).Padding(c.Style.Padding)
	if c.Style.FG != "" {
		style = style.Foreground(lipgloss.Color(c.Style.FG))
	}
	borderBG := bg
	if c.Style.BG != "" {
		style = style.Background(lipgloss.Color(c.Style.BG))
		borderBG = lipgloss.Color(c.Style.BG)
	}
	// Border cells are drawn with the default background unless told otherwise.
	style = style.BorderBackground(borderBG)
	if c.Style.Border == "round" {
		style = style.Border(lipgloss.RoundedBorder())
	}
	if c.Style.Border == "normal" {
		style = style.Border(lipgloss.NormalBorder())
	}
	if c.Style.Align == "center" {
		style = style.Align(lipgloss.Center)
	}
	if c.Style.Align == "right" {
		style = style.Align(lipgloss.Right)
	}
	if c.ID != "" && c.ID == focusID {
		style = style.Border(lipgloss.RoundedBorder()).BorderForeground(accent)
	}
	childWidth := max(1, width-2*c.Style.Padding)
	var body string
	switch c.Type {
	case "column", "scroll", "tree", "list", "dialog", "popover", "notification":
		parts := make([]string, 0, len(c.Children)+1)
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
		for _, child := range c.Children {
			parts = append(parts, renderComponent(child, childWidth, fg, bg, accent, focusID))
		}
		body = lipgloss.JoinVertical(lipgloss.Left, parts...)
	case "row", "grid":
		parts := make([]string, 0, len(c.Children))
		n := max(1, len(c.Children))
		for _, child := range c.Children {
			parts = append(parts, renderComponent(child, max(1, childWidth/n), fg, bg, accent, focusID))
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, parts...)
	case "tabs":
		names := make([]string, 0, len(c.Children))
		for i, child := range c.Children {
			name := child.Text
			if i == c.Active {
				name = "[" + name + "]"
			}
			names = append(names, name)
		}
		body = strings.Join(names, "  ")
		if c.Active >= 0 && c.Active < len(c.Children) {
			body += "\n" + renderComponent(c.Children[c.Active], childWidth, fg, bg, accent, focusID)
		}
	case "table":
		rows := []string{strings.Join(c.Columns, "  |  ")}
		for _, row := range c.Rows {
			rows = append(rows, strings.Join(row, "  |  "))
		}
		body = strings.Join(rows, "\n")
	case "progress", "gauge":
		barWidth := max(1, min(30, childWidth-8))
		filled := int(float64(barWidth) * c.Progress)
		body = fmt.Sprintf("%s [%s%s] %d%%", c.Text, strings.Repeat("█", filled), strings.Repeat("░", barWidth-filled), int(c.Progress*100))
	case "checkbox":
		if c.Value == "true" {
			body = "[x] " + c.Text
		} else {
			body = "[ ] " + c.Text
		}
	case "input":
		body = c.Text + ": " + c.Value
	case "selector":
		body = c.Text + "  ▾ " + c.Value
	case "button":
		body = "[ " + c.Text + " ]"
	case "heading":
		body = lipgloss.NewStyle().Foreground(accent).Bold(true).Render(c.Text)
	case "badge", "status":
		body = "● " + c.Text
	default:
		body = c.Text
	}
	return style.Render(body)
}
