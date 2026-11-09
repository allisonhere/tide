package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

func TestSupervisorRoutesSubscribedEventWithoutRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	dir, m := scriptPlugin(t, "while IFS= read -r request; do case \"$request\" in *'event/notify'*) printf '%s\\n' \"$request\" >> events.log; printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":null}';; esac; done\n")
	m.Events = []string{"feed.refreshed"}
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakeInstallStore{items: []db.PluginInstallation{{ID: m.ID, Path: dir, Enabled: true}}}
	s := NewSupervisor(f, time.Second)
	defer s.Close()
	if err := s.StartEnabled(); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2 * time.Second)
	for {
		state := s.States()
		if len(state) == 1 && state[0].Status == "running" {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("not running: %+v", state)
		case <-time.After(10 * time.Millisecond):
		}
	}
	s.Publish("feed.refreshed", map[string]int{"feed_id": 1}, "host")
	for {
		data, err := os.ReadFile(filepath.Join(dir, "events.log"))
		if err == nil && strings.Contains(string(data), "feed.refreshed") {
			break
		}
		select {
		case <-deadline:
			t.Fatal("event not delivered")
		case <-time.After(10 * time.Millisecond):
		}
	}
	state := s.States()
	if len(state) != 1 || state[0].Restarts != 0 {
		t.Fatalf("event restarted process: %+v", state)
	}
}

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

func TestSupervisorRetainsCrashDiagnostics(t *testing.T) {
	b := &diagnosticBuffer{}
	_, _ = b.Write([]byte("failure\x1b"))
	slot := &supervised{process: &Process{diagnostics: b}}
	s := &Supervisor{plugins: map[string]*supervised{"demo": slot}}
	s.setState("demo", slot, "crashed", nil, 1, nil)
	if got := s.Diagnostics("demo"); got != "failure�" {
		t.Fatalf("diagnostics = %q", got)
	}
	if got := s.Diagnostics("missing"); got != "" {
		t.Fatalf("missing diagnostics = %q", got)
	}
	next := &Process{diagnostics: &diagnosticBuffer{}}
	s.setState("demo", slot, "running", next, 1, nil)
	if got := s.Diagnostics("demo"); got != "" {
		t.Fatalf("restart retained old logs: %q", got)
	}
}
