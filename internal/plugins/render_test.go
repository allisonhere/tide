package plugins

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func TestCanvasRenderUnicodeAndSafety(t *testing.T) {
	c := Canvas{Width: 4, Height: 1, Runs: []CellRun{{X: 0, Y: 0, Text: "界", FG: "#00ff00"}, {X: 2, Y: 0, Text: "é"}}}
	out, err := RenderCanvas(c, 80, 24, lipgloss.Color("#ffffff"), lipgloss.Color("#000000"))
	if err != nil {
		t.Fatal(err)
	}
	if ansi.StringWidth(out) != 4 {
		t.Fatalf("width=%d: %q", ansi.StringWidth(out), out)
	}
	c.Runs[1].X = 1
	if _, err := RenderCanvas(c, 80, 24, "#ffffff", "#000000"); err == nil {
		t.Fatal("overlapping wide glyph accepted")
	}
	c.Runs[1] = CellRun{X: 2, Text: "\x1b[31m"}
	if _, err := RenderCanvas(c, 80, 24, "#ffffff", "#000000"); err == nil {
		t.Fatal("escape accepted")
	}
}
func TestDeclarativeDocumentValidationAndRender(t *testing.T) {
	d := Document{Version: 1, Root: Component{Type: "column", Children: []Component{{Type: "heading", Text: "Dashboard"}, {Type: "progress", Text: "Sync", Progress: 0.5}, {Type: "button", ID: "open", Text: "Open"}}}}
	out, err := RenderDocument(d, 60, "#ffffff", "#000000", "#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Dashboard") || !strings.Contains(out, "Open") {
		t.Fatalf("render: %q", out)
	}
	d.Root.Children[2].Text = "\x1b[31m"
	if err := d.Validate(); err == nil {
		t.Fatal("escape accepted")
	}
	d.Root.Children[2].Text = "Open"
	d.Version = 2
	if err := d.Validate(); err == nil {
		t.Fatal("unsupported UI version accepted")
	}
}
func TestDeclarativeFocusIDsAndDuplicateRejection(t *testing.T) {
	d := Document{Version: 1, Root: Component{Type: "column", Children: []Component{{Type: "button", ID: "first", Text: "First"}, {Type: "text", ID: "label", Text: "Label"}, {Type: "input", ID: "second", Text: "Input"}}}}
	if ids := d.FocusableIDs(); len(ids) != 2 || ids[0] != "first" || ids[1] != "second" {
		t.Fatalf("focus order: %v", ids)
	}
	view, err := RenderDocumentFocused(d, 40, "#ffffff", "#000000", "#ff0000", "second")
	if err != nil || !strings.Contains(view, "Input") {
		t.Fatalf("focused render: %q %v", view, err)
	}
	d.Root.Children[2].ID = "first"
	if err := d.Validate(); err == nil {
		t.Fatal("duplicate interaction ID accepted")
	}
}

// unstyledSpaces counts visible cells (spaces and borders alike) drawn while
// no background colour is active.
func unstyledSpaces(s string) int {
	count, bgActive := 0, false
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			end := i + 2
			for end < len(s) && (s[end] == ';' || (s[end] >= '0' && s[end] <= '9')) {
				end++
			}
			if end < len(s) && s[end] == 'm' {
				bgActive = sgrBackgroundActive(s[i+2:end], bgActive)
				i = end + 1
				continue
			}
		}
		if s[i] != '\n' && !bgActive {
			count++
		}
		i++
	}
	return count
}

func TestDeclarativeRenderLeavesNoUnstyledPadding(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	d := Document{Version: 1, Root: Component{Type: "column", Children: []Component{
		{Type: "heading", Text: "Hi"},
		{Type: "text", Text: "A much longer line of text than the heading"},
		{Type: "row", Children: []Component{
			{Type: "column", Children: []Component{{Type: "text", Text: "one"}, {Type: "text", Text: "two"}, {Type: "text", Text: "three"}}},
			{Type: "text", Text: "side"},
		}},
		{Type: "button", ID: "boxed", Text: "Boxed", Style: ComponentStyle{Border: "round"}},
	}}}
	// The premise: lipgloss joins leave unstyled spaces behind.
	if unstyledSpaces(renderComponent(d.Root, 60, "#ffffff", "#112233", "#ff0000", "")) == 0 {
		t.Fatal("document no longer produces unstyled padding, so this test checks nothing")
	}
	out, err := RenderDocument(d, 60, "#ffffff", "#112233", "#ff0000")
	if err != nil {
		t.Fatal(err)
	}
	if n := unstyledSpaces(out); n != 0 {
		t.Fatalf("%d spaces drawn without a background: %q", n, out)
	}
	if !strings.Contains(ansi.Strip(out), "A much longer line of text") {
		t.Fatalf("text lost: %q", out)
	}
	// Filling must not change what is on screen, only how it is coloured.
	for _, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(line); w > 60 {
			t.Fatalf("line wider than the document: %d", w)
		}
	}
}
