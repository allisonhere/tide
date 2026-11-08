package plugins

import (
	"sync"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

type fakeInstallStore struct {
	mu     sync.Mutex
	items  []db.PluginInstallation
	errors []string
}

func (f *fakeInstallStore) ListPlugins() ([]db.PluginInstallation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]db.PluginInstallation(nil), f.items...), nil
}
func (f *fakeInstallStore) SetPluginEnabled(id string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.items {
		if f.items[i].ID == id {
			f.items[i].Enabled = enabled
		}
	}
	return nil
}
func (f *fakeInstallStore) SetPluginError(id, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errors = append(f.errors, message)
	return nil
}

func TestSupervisorDisablesRepeatedStartupFailure(t *testing.T) {
	f := &fakeInstallStore{items: []db.PluginInstallation{{ID: "dev.example.broken", Path: t.TempDir(), Enabled: true}}}
	s := NewSupervisor(f, 10*time.Millisecond)
	defer s.Close()
	if err := s.StartEnabled(); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(7 * time.Second)
	for {
		states := s.States()
		if len(states) == 1 && states[0].Status == "disabled after repeated crashes" {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("never disabled: %+v", states)
		case <-time.After(20 * time.Millisecond):
		}
	}
	items, _ := f.ListPlugins()
	if items[0].Enabled {
		t.Fatal("broken plugin still enabled")
	}
	if len(f.errors) != 3 {
		t.Fatalf("error history count %d", len(f.errors))
	}
}
