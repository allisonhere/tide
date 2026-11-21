package plugins

import (
	"context"
	"errors"
	"fmt"
	"github.com/allisonhere/tide/internal/ai"
	"github.com/allisonhere/tide/internal/config"
	"github.com/allisonhere/tide/internal/db"
	"sync"
	"sync/atomic"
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

// UIAction is a host-owned navigation request. Plugins never mutate Bubble Tea
// state directly; the UI receives this through a bounded channel.
type UIAction struct {
	PublicationsChanged bool

	Credential *CredentialPrompt
	Invalidate bool

	PluginID      string
	ArticleID     int64
	Notification  string
	Clipboard     string
	CopyClipboard bool
}

type supervised struct {
	jobs *HostJobs

	state         RunningState
	diagnostics   string
	process       *Process
	cancel        context.CancelFunc
	done          chan struct{}
	events        chan eventEnvelope
	subscriptions map[string]bool
}
type eventEnvelope struct {
	Sequence uint64 `json:"sequence"`
	Type     string `json:"type"`
	Origin   string `json:"origin"`
	Data     any    `json:"data"`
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
	eventSeq       atomic.Uint64
	actions        chan UIAction
}

func NewSupervisor(store InstallationStore, startupTimeout time.Duration) *Supervisor {
	if startupTimeout <= 0 {
		startupTimeout = 5 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Supervisor{store: store, plugins: map[string]*supervised{}, ctx: ctx, cancel: cancel, startupTimeout: startupTimeout, actions: make(chan UIAction, 32)}
}

func (s *Supervisor) Actions() <-chan UIAction { return s.actions }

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
	slot := &supervised{state: RunningState{ID: item.ID, Status: "starting"}, cancel: cancel, done: make(chan struct{}), events: make(chan eventEnvelope, 32)}
	s.plugins[item.ID] = slot
	s.wg.Add(1)
	s.mu.Unlock()
	go func() { defer s.wg.Done(); defer close(slot.done); s.run(ctx, item, slot) }()
}
func (s *Supervisor) run(ctx context.Context, item db.PluginInstallation, slot *supervised) {
	crashes := 0
	window := time.Now()
	for {
		if ctx.Err() != nil {
			s.setState(item.ID, slot, "stopped", nil, 0, nil)
			return
		}
		manifest, err := ReadManifest(item.Path)
		if err == nil && manifest.ID != item.ID {
			err = fmt.Errorf("manifest ID %s does not match installed ID %s", manifest.ID, item.ID)
		}
		var p *Process
		jobCtx, cancelJobs := context.WithCancel(ctx)
		if err == nil {
			var handler HostHandler
			if database, ok := s.store.(*db.DB); ok {
				queue := func(callCtx context.Context, action UIAction) error {
					select {
					case s.actions <- action:
						return nil
					case <-callCtx.Done():
						return callCtx.Err()
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				jobs := NewHostJobs(jobCtx, func(callCtx context.Context, prompt string) (string, error) {
					cfg, err := config.Load()
					if err != nil {
						return "", err
					}
					return ai.Generate(callCtx, cfg.AI, prompt)
				})
				s.mu.Lock()
				slot.jobs = jobs
				s.mu.Unlock()
				host := Host{PublicationsChanged: func(callCtx context.Context) error {
					return queue(callCtx, UIAction{PluginID: item.ID, PublicationsChanged: true})
				}, Jobs: jobs, Invalidate: func(callCtx context.Context) error {
					return queue(callCtx, UIAction{PluginID: item.ID, Invalidate: true})
				}, RequestCredential: func(callCtx context.Context, prompt CredentialPrompt) error {
					return queue(callCtx, UIAction{PluginID: item.ID, Credential: &prompt})
				}, Secrets: OSSecrets{}, DB: database, PluginID: item.ID, OpenArticle: func(callCtx context.Context, articleID int64) error {
					return queue(callCtx, UIAction{PluginID: item.ID, ArticleID: articleID})
				}, Notify: func(callCtx context.Context, message string) error {
					return queue(callCtx, UIAction{PluginID: item.ID, Notification: message})
				}, CopyText: func(callCtx context.Context, content string) error {
					return queue(callCtx, UIAction{PluginID: item.ID, Clipboard: content, CopyClipboard: true})
				}}
				handler = host.Handler
			}
			p, err = StartWithHandler(ctx, item.Path, manifest, s.startupTimeout, handler)
		}
		if err == nil {
			s.mu.Lock()
			slot.subscriptions = map[string]bool{}
			for _, event := range manifest.Events {
				slot.subscriptions[event] = true
			}
			s.mu.Unlock()
			s.setState(item.ID, slot, "running", p, crashes, nil)
			s.enqueue(slot, eventEnvelope{Sequence: s.eventSeq.Add(1), Type: "app.started", Origin: "host"})
		running:
			for {
				select {
				case event := <-slot.events:
					callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
					_ = p.Call(callCtx, "event/notify", event, nil)
					cancel()
				case <-ctx.Done():
					_ = p.Close()
					cancelJobs()
					s.setState(item.ID, slot, "stopped", nil, crashes, nil)
					return
				case <-p.Done():
					err = p.Error()
					break running
				}
			}
		}
		cancelJobs()
		if ctx.Err() != nil {
			s.setState(item.ID, slot, "stopped", nil, crashes, nil)
			return
		}
		if time.Since(window) > time.Minute {
			window = time.Now()
			crashes = 0
		}
		crashes++
		s.setState(item.ID, slot, "crashed", nil, crashes, err)
		_ = s.store.SetPluginError(item.ID, err.Error())
		if crashes >= 3 {
			_ = s.store.SetPluginEnabled(item.ID, false)
			s.setState(item.ID, slot, "disabled after repeated crashes", nil, crashes, err)
			return
		}
		select {
		case <-time.After(time.Duration(crashes) * time.Second):
		case <-ctx.Done():
			s.setState(item.ID, slot, "stopped", nil, crashes, nil)
			return
		}
	}
}
func (s *Supervisor) enqueue(slot *supervised, event eventEnvelope) {
	if !slot.subscriptions[event.Type] {
		return
	}
	select {
	case slot.events <- event:
	default:
	}
}

// Publish queues a host event without waiting for any plugin or touching the UI loop.
func (s *Supervisor) Publish(eventType string, data any, origin string) {
	if origin == "" {
		origin = "host"
	}
	event := eventEnvelope{Sequence: s.eventSeq.Add(1), Type: eventType, Origin: origin, Data: data}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, slot := range s.plugins {
		if slot.state.Status == "running" {
			s.enqueue(slot, event)
		}
	}
}
func (s *Supervisor) setState(id string, slot *supervised, status string, p *Process, restarts int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.plugins[id]
	if v == nil || v != slot {
		return
	}
	v.state.Status = status
	v.state.Restarts = restarts
	if v.process != nil && p == nil {
		v.diagnostics = v.process.Diagnostics()
	}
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

// Diagnostics returns sanitized stderr from the current or most recent process.
func (s *Supervisor) Diagnostics(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	slot := s.plugins[id]
	if slot == nil {
		return ""
	}
	if slot.process != nil {
		return slot.process.Diagnostics()
	}
	return slot.diagnostics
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
		<-p.done
	}
}
func (s *Supervisor) Close() {
	// Give subscribed processes a bounded closing notification before shutdown.
	s.mu.RLock()
	closing := make([]*Process, 0, len(s.plugins))
	for _, slot := range s.plugins {
		if slot.process != nil && slot.subscriptions["app.closing"] {
			closing = append(closing, slot.process)
		}
	}
	s.mu.RUnlock()
	var closingWG sync.WaitGroup
	for _, process := range closing {
		closingWG.Add(1)
		go func(p *Process) {
			defer closingWG.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			_ = p.Call(ctx, "event/notify", eventEnvelope{Sequence: s.eventSeq.Add(1), Type: "app.closing", Origin: "host"}, nil)
		}(process)
	}
	closingWG.Wait()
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

// CompleteCredential resolves only a request belonging to the current process.
func (s *Supervisor) CompleteCredential(ctx context.Context, id, requestID, value string, cancelled bool) error {
	database, ok := s.store.(*db.DB)
	if !ok {
		return errors.New("credential store unavailable")
	}
	s.mu.RLock()
	slot := s.plugins[id]
	var jobs *HostJobs
	if slot != nil {
		jobs = slot.jobs
	}
	s.mu.RUnlock()
	return jobs.CompleteCredential(ctx, database, OSSecrets{}, id, requestID, value, cancelled)
}
