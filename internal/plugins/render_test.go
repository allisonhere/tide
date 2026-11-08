package plugins

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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
