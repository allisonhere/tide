package plugins

import (
	"context"
	"errors"
	"fmt"
	"github.com/allisonhere/tide/internal/db"
	"sync"
	"time"
)

// InstallationStore is implemented by Tide's SQLite DB. The supervisor never
// exposes the database handle to plugin processes.
type InstallationStore interface {
	ListPlugins() ([]db.PluginInstallation, error)
	SetPluginEnabled(id string, enabled bool) error
	SetPluginError(id, message string) error
}

type RunningState struct {
	ID          string
	Status      string
	Restarts    int
	LastError   string
	LastStarted time.Time
}

type supervised struct {
	state   RunningState
	process *Process
	cancel  context.CancelFunc
}

// Supervisor runs enabled plugins in independent goroutines. Three crashes in
// a 60-second window disable a plugin without deleting its installation/data.
type Supervisor struct {
	mu             sync.RWMutex
	wg             sync.WaitGroup
	store          InstallationStore
	plugins        map[string]*supervised
	ctx            context.Context
	cancel         context.CancelFunc
	startupTimeout time.Duration
}

func NewSupervisor(store InstallationStore, startupTimeout time.Duration) *Supervisor {
	if startupTimeout <= 0 {
		startupTimeout = 5 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Supervisor{store: store, plugins: map[string]*supervised{}, ctx: ctx, cancel: cancel, startupTimeout: startupTimeout}
}

// StartEnabled returns promptly. A safe-mode caller simply omits this call.
func (s *Supervisor) StartEnabled() error {
	items, err := s.store.ListPlugins()
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Enabled {
			s.Start(item)
		}
	}
	return nil
}
func (s *Supervisor) Start(item db.PluginInstallation) {
	s.mu.Lock()
	if existing := s.plugins[item.ID]; existing != nil {
		if existing.state.Status != "disabled after repeated crashes" && existing.state.Status != "stopped" {
			s.mu.Unlock()
			return
		}
		existing.cancel()
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.plugins[item.ID] = &supervised{state: RunningState{ID: item.ID, Status: "starting"}, cancel: cancel}
	s.wg.Add(1)
	s.mu.Unlock()
	go func() { defer s.wg.Done(); s.run(ctx, item) }()
}
func (s *Supervisor) run(ctx context.Context, item db.PluginInstallation) {
	crashes := 0
	window := time.Now()
	for {
		if ctx.Err() != nil {
			s.setState(item.ID, "stopped", nil, 0, nil)
			return
		}
		manifest, err := ReadManifest(item.Path)
		if err == nil && manifest.ID != item.ID {
			err = fmt.Errorf("manifest ID %s does not match installed ID %s", manifest.ID, item.ID)
		}
		var p *Process
		if err == nil {
			p, err = Start(ctx, item.Path, manifest, s.startupTimeout)
		}
		if err == nil {
			s.setState(item.ID, "running", p, crashes, nil)
			select {
			case <-ctx.Done():
				_ = p.Close()
				s.setState(item.ID, "stopped", nil, crashes, nil)
				return
			case <-p.Done():
				err = p.Error()
			}
		}
		if ctx.Err() != nil {
			s.setState(item.ID, "stopped", nil, crashes, nil)
			return
		}
		if time.Since(window) > time.Minute {
			window = time.Now()
			crashes = 0
		}
		crashes++
		s.setState(item.ID, "crashed", nil, crashes, err)
		_ = s.store.SetPluginError(item.ID, err.Error())
		if crashes >= 3 {
			_ = s.store.SetPluginEnabled(item.ID, false)
			s.setState(item.ID, "disabled after repeated crashes", nil, crashes, err)
			return
		}
		select {
		case <-time.After(time.Duration(crashes) * time.Second):
		case <-ctx.Done():
			s.setState(item.ID, "stopped", nil, crashes, nil)
			return
		}
	}
}
func (s *Supervisor) setState(id, status string, p *Process, restarts int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.plugins[id]
	if v == nil {
		return
	}
	v.state.Status = status
	v.state.Restarts = restarts
	v.process = p
	if p != nil {
		v.state.LastStarted = time.Now()
	}
	if err != nil {
		v.state.LastError = err.Error()
	}
}
func (s *Supervisor) States() []RunningState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]RunningState, 0, len(s.plugins))
	for _, p := range s.plugins {
		out = append(out, p.state)
	}
	return out
}
func (s *Supervisor) Call(ctx context.Context, id, method string, params any, out any) error {
	s.mu.RLock()
	p := s.plugins[id]
	var process *Process
	if p != nil {
		process = p.process
	}
	s.mu.RUnlock()
	if process == nil {
		return errors.New("plugin is not running")
	}
	return process.Call(ctx, method, params, out)
}
func (s *Supervisor) Stop(id string) {
	s.mu.Lock()
	p := s.plugins[id]
	if p != nil {
		delete(s.plugins, id)
	}
	s.mu.Unlock()
	if p != nil {
		p.cancel()
	}
}
func (s *Supervisor) Close() {
	s.cancel()
	s.mu.RLock()
	ids := make([]string, 0, len(s.plugins))
	for id := range s.plugins {
		ids = append(ids, id)
	}
	s.mu.RUnlock()
	for _, id := range ids {
		s.Stop(id)
	}
	s.wg.Wait()
}
