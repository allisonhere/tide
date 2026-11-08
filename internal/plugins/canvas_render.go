package plugins

import (
	"errors"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type drawnCell struct {
	glyph        string
	style        lipgloss.Style
	continuation bool
	occupied     bool
}

// RenderCanvas creates a safe Lip Gloss frame from a validated cell grid. Tide
// remains the only terminal writer. Cell runs never carry ANSI sequences.
func RenderCanvas(c Canvas, maxWidth, maxHeight int, defaultFG, defaultBG lipgloss.Color) (string, error) {
	if err := c.Validate(maxWidth, maxHeight); err != nil {
		return "", err
	}
	grid := make([][]drawnCell, c.Height)
	for y := range grid {
		grid[y] = make([]drawnCell, c.Width)
	}
	for _, r := range c.Runs {
		fg, bg := defaultFG, defaultBG
		if r.FG != "" {
			fg = lipgloss.Color(r.FG)
		}
		if r.BG != "" {
			bg = lipgloss.Color(r.BG)
		}
		style := lipgloss.NewStyle().Foreground(fg).Background(bg).Bold(r.Bold).Italic(r.Italic).Underline(r.Underline).Faint(r.Dim).Reverse(r.Reverse)
		x := r.X
		for _, glyph := range r.Text {
			width := runewidth.RuneWidth(glyph)
			if width == 0 {
				base := x - 1
				for base >= r.X && grid[r.Y][base].continuation {
					base--
				}
				if base < r.X || !grid[r.Y][base].occupied {
					return "", errors.New("combining mark has no base glyph")
				}
				grid[r.Y][base].glyph += string(glyph)
				continue
			}
			for n := 0; n < width; n++ {
				if grid[r.Y][x+n].occupied {
					return "", errors.New("overlapping canvas runs")
				}
			}
			grid[r.Y][x] = drawnCell{glyph: string(glyph), style: style, occupied: true}
			for n := 1; n < width; n++ {
				grid[r.Y][x+n] = drawnCell{continuation: true, occupied: true}
			}
			x += width
		}
	}
	var rows []string
	defaultStyle := lipgloss.NewStyle().Foreground(defaultFG).Background(defaultBG)
	for _, row := range grid {
		var b strings.Builder
		for _, cell := range row {
			if cell.continuation {
				continue
			}
			if cell.occupied {
				b.WriteString(cell.style.Render(cell.glyph))
			} else {
				b.WriteString(defaultStyle.Render(" "))
			}
		}
		rows = append(rows, b.String())
	}
	return strings.Join(rows, "\n"), nil
}
