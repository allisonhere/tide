package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/mattn/go-runewidth"
)

var ErrPermission = errors.New("plugin permission denied")

// Broker checks host-mediated operations against grants approved by the user.
// It is not an OS sandbox for native executables.
type Broker struct {
	mu          sync.RWMutex
	grants      map[string]map[string]bool
	exportRoots map[string][]string
}

func NewBroker() *Broker {
	return &Broker{grants: map[string]map[string]bool{}, exportRoots: map[string][]string{}}
}
func (b *Broker) Grant(id, permission string) error {
	if !knownPermissions[permission] {
		return fmt.Errorf("unknown permission %q", permission)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.grants[id] == nil {
		b.grants[id] = map[string]bool{}
	}
	b.grants[id][permission] = true
	return nil
}
func (b *Broker) Revoke(id, permission string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.grants[id], permission)
}
func (b *Broker) Check(id, permission string) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if !b.grants[id][permission] {
		return fmt.Errorf("%w: %s requires %s", ErrPermission, id, permission)
	}
	return nil
}
func (b *Broker) ApproveExportRoot(id, path string) error {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	st, err := os.Stat(real)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("export root is not a directory")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.exportRoots[id] = append(b.exportRoots[id], real)
	return nil
}
func (b *Broker) CheckExport(id, path string) error {
	if err := b.Check(id, "export.write"); err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return err
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, root := range b.exportRoots[id] {
		if parent == root || within(root, parent) {
			return nil
		}
	}
	return ErrPermission
}

type Canvas struct {
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Runs   []CellRun `json:"runs"`
}
type CellRun struct {
	X           int    `json:"x"`
	Y           int    `json:"y"`
	Text        string `json:"text"`
	FG          string `json:"fg,omitempty"`
	BG          string `json:"bg,omitempty"`
	Bold        bool   `json:"bold,omitempty"`
	Italic      bool   `json:"italic,omitempty"`
	Underline   bool   `json:"underline,omitempty"`
	Dim         bool   `json:"dim,omitempty"`
	Reverse     bool   `json:"reverse,omitempty"`
	Interaction string `json:"interaction,omitempty"`
}

func (c Canvas) Validate(maxWidth, maxHeight int) error {
	if c.Width < 1 || c.Height < 1 || c.Width > maxWidth || c.Height > maxHeight || c.Width*c.Height > 40000 {
		return errors.New("canvas dimensions exceed budget")
	}
	if len(c.Runs) > 40000 {
		return errors.New("too many canvas runs")
	}
	totalBytes := 0
	for _, r := range c.Runs {
		totalBytes += len(r.Text) + len(r.Interaction)
		if len(r.Text) > 16384 || totalBytes > MaxMessageBytes {
			return errors.New("canvas text exceeds budget")
		}
		if r.X < 0 || r.Y < 0 || r.Y >= c.Height {
			return errors.New("run outside canvas")
		}
		for _, color := range []string{r.FG, r.BG} {
			if color != "" && !validColor(color) {
				return fmt.Errorf("invalid color %q", color)
			}
		}
		for _, ch := range r.Text {
			if ch == '\x1b' || ch == '\x00' || ch == '\n' || ch == '\r' || unicode.IsControl(ch) {
				return errors.New("canvas contains control character")
			}
		}
		if r.X+runewidth.StringWidth(r.Text) > c.Width {
			return errors.New("run exceeds canvas width")
		}
		if len(r.Interaction) > 128 {
			return errors.New("interaction ID too long")
		}
	}
	return nil
}
func validColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}
