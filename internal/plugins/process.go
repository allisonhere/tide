package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const MaxMessageBytes = 1 << 20

var ErrClosed = errors.New("plugin process closed")

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
type HostHandler func(context.Context, string, json.RawMessage) (any, *RPCError)
type response struct {
	data json.RawMessage
	err  error
}
type outbound struct {
	data   []byte
	result chan error
}

type Process struct {
	cmd         *exec.Cmd
	input       io.WriteCloser
	pending     map[uint64]chan response
	mu          sync.Mutex
	outbox      chan outbound
	next        atomic.Uint64
	done        chan struct{}
	exited      chan struct{}
	err         error
	handler     HostHandler
	hostCalls   chan struct{}
	diagnostics *diagnosticBuffer
}

type diagnosticBuffer struct {
	suppressed bool
	mu         sync.Mutex
	data       []byte
}

func (b *diagnosticBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.suppressed {
		return n, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) > 16<<10 {
		p = p[len(p)-(16<<10):]
	}
	b.data = append(b.data, p...)
	if len(b.data) > 16<<10 {
		b.data = append([]byte(nil), b.data[len(b.data)-(16<<10):]...)
	}
	return n, nil
}
func (b *diagnosticBuffer) String() string {
	if b == nil {
		return ""
	}
	if b.suppressed {
		return "Diagnostics disabled for plugins with secret access."
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []rune
	for _, r := range string(b.data) {
		if r == '\n' {
			out = append(out, r)
		} else if r == '\t' {
			out = append(out, ' ')
		} else if unicode.IsControl(r) {
			out = append(out, '�')
		} else {
			out = append(out, r)
		}
	}
	return string(out)
}
func (p *Process) Diagnostics() string { return p.diagnostics.String() }

// Start launches only a manifest-declared executable. It does not imply an OS sandbox.
func Start(ctx context.Context, dir string, m Manifest, timeout time.Duration) (*Process, error) {
	return StartWithHandler(ctx, dir, m, timeout, nil)
}
func StartWithHandler(ctx context.Context, dir string, m Manifest, timeout time.Duration, handler HostHandler) (*Process, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	rel, ok := m.Entrypoints[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return nil, fmt.Errorf("plugin %s has no executable for %s/%s", m.ID, runtime.GOOS, runtime.GOARCH)
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, rel)
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if real != root && !within(root, real) {
		return nil, fmt.Errorf("entrypoint escapes plugin directory")
	}
	stat, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if stat.IsDir() || (runtime.GOOS != "windows" && stat.Mode()&0111 == 0) {
		return nil, fmt.Errorf("entrypoint is not executable")
	}
	cmd := exec.CommandContext(ctx, real)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "TIDE_PLUGIN_ID=" + m.ID}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// stderr is captured in a bounded ring and never written to the terminal.
	diagnostics := &diagnosticBuffer{suppressed: hasGrant(m.Permissions, "secrets.read") || hasGrant(m.Permissions, "credentials.read")}
	cmd.Stderr = diagnostics
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, input: stdin, pending: make(map[uint64]chan response), outbox: make(chan outbound, 16), done: make(chan struct{}), exited: make(chan struct{}), handler: handler, hostCalls: make(chan struct{}, 8), diagnostics: diagnostics}
	go p.writeLoop()
	go p.readLoop(stdout)
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	initCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var reply struct {
		API string `json:"api"`
	}
	if err := p.Call(initCtx, "tide/initialize", map[string]any{"api": APIVersion, "plugin_id": m.ID}, &reply); err != nil {
		_ = p.Close()
		return nil, fmt.Errorf("initialize %s: %w", m.ID, err)
	}
	if reply.API != "1" && reply.API != APIVersion {
		_ = p.Close()
		return nil, fmt.Errorf("incompatible plugin API %q", reply.API)
	}
	return p, nil
}
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && len(rel) >= 3 && rel[:3] != ".."+string(filepath.Separator)
}

func (p *Process) readLoop(out io.Reader) {
	defer func() { _ = p.cmd.Wait(); close(p.exited) }()
	reader := bufio.NewReader(out)
	for {
		var line []byte
		var err error
		for {
			var part []byte
			part, err = reader.ReadSlice('\n')
			if len(line)+len(part) > MaxMessageBytes {
				p.finish(errors.New("plugin sent oversized message"))
				_ = p.cmd.Process.Kill()
				return
			}
			line = append(line, part...)
			if err != bufio.ErrBufferFull {
				break
			}
		}
		if err != nil {
			if err == io.EOF {
				err = ErrClosed
			}
			p.finish(err)
			return
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil || msg.JSONRPC != "2.0" {
			p.finish(errors.New("invalid JSON-RPC frame"))
			_ = p.cmd.Process.Kill()
			return
		}
		if msg.ID == 0 {
			continue
		}
		if msg.Method != "" {
			if p.handler == nil {
				p.sendHostError(msg.ID, -32601, "host method unavailable")
				continue
			}
			select {
			case p.hostCalls <- struct{}{}:
				go p.handleHostCall(msg)
			default:
				p.sendHostError(msg.ID, -32000, "too many host requests")
			}
			continue
		}
		p.mu.Lock()
		ch := p.pending[msg.ID]
		delete(p.pending, msg.ID)
		p.mu.Unlock()
		if ch != nil {
			if msg.Error != nil {
				ch <- response{err: fmt.Errorf("plugin RPC %d: %s", msg.Error.Code, msg.Error.Message)}
			} else {
				ch <- response{data: msg.Result}
			}
		}
	}
}
func (p *Process) sendHostError(id uint64, code int, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_ = p.send(ctx, rpcMessage{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: code, Message: message}})
}
func (p *Process) handleHostCall(msg rpcMessage) {
	defer func() { <-p.hostCalls }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, rpcErr := p.handler(ctx, msg.Method, msg.Params)
	data, err := json.Marshal(result)
	if err != nil {
		rpcErr = &RPCError{Code: -32603, Message: "invalid host result"}
		data = nil
	}
	_ = p.send(ctx, rpcMessage{JSONRPC: "2.0", ID: msg.ID, Result: data, Error: rpcErr})
}
func (p *Process) Done() <-chan struct{} { return p.done }
func (p *Process) Error() error          { p.mu.Lock(); defer p.mu.Unlock(); return p.err }
func (p *Process) writeLoop() {
	for {
		select {
		case <-p.done:
			return
		case item := <-p.outbox:
			_, err := p.input.Write(item.data)
			item.result <- err
			if err != nil {
				p.finish(err)
				return
			}
		}
	}
}
func (p *Process) finish(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.done:
		return
	default:
	}
	p.err = err
	close(p.done)
	for id, ch := range p.pending {
		ch <- response{err: err}
		delete(p.pending, id)
	}
}
func (p *Process) send(ctx context.Context, msg rpcMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if len(data) > MaxMessageBytes-1 {
		return errors.New("request exceeds 1 MiB")
	}
	item := outbound{data: append(data, '\n'), result: make(chan error, 1)}
	select {
	case p.outbox <- item:
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return ErrClosed
	}
	select {
	case err = <-item.result:
		return err
	case <-ctx.Done():
		// Closing the pipe unblocks a child that stopped reading. The process is
		// no longer usable, so abort it rather than leaving a stuck writer.
		_ = p.input.Close()
		_ = p.cmd.Process.Kill()
		p.finish(ctx.Err())
		return ctx.Err()
	case <-p.done:
		return ErrClosed
	}
}
func (p *Process) Call(ctx context.Context, method string, params any, out any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	id := p.next.Add(1)
	ch := make(chan response, 1)
	p.mu.Lock()
	select {
	case <-p.done:
		err = p.err
		p.mu.Unlock()
		return err
	default:
	}
	p.pending[id] = ch
	p.mu.Unlock()
	if err := p.send(ctx, rpcMessage{JSONRPC: "2.0", ID: id, Method: method, Params: data}); err != nil {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if out != nil {
			return json.Unmarshal(r.data, out)
		}
		return nil
	case <-ctx.Done():
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		cancelCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_ = p.send(cancelCtx, rpcMessage{JSONRPC: "2.0", Method: "$/cancelRequest", Params: json.RawMessage(fmt.Sprintf(`{"id":%d}`, id))})
		return ctx.Err()
	case <-p.done:
		// A plugin may exit immediately after sending its final response. Prefer
		// that completed response over the simultaneously closed process signal.
		select {
		case r := <-ch:
			if r.err != nil {
				return r.err
			}
			if out != nil {
				return json.Unmarshal(r.data, out)
			}
			return nil
		default:
		}
		return p.err
	}
}
func (p *Process) Close() error {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_ = p.send(shutdownCtx, rpcMessage{JSONRPC: "2.0", Method: "tide/shutdown"})
	_ = p.input.Close()
	select {
	case <-p.exited:
	case <-time.After(500 * time.Millisecond):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
	p.finish(ErrClosed)
	return nil
}
