// Package pluginapi implements Tide's newline-delimited JSON-RPC v1 protocol
// for external Go plugins. It has no dependency on Tide's internal packages.
package pluginapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const MaxFrameBytes = 1 << 20

type Message struct {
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
type Handler func(context.Context, string, json.RawMessage) (any, *RPCError)
type reply struct {
	data json.RawMessage
	err  error
}
type Peer struct {
	input   io.Reader
	output  io.Writer
	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[uint64]chan reply
	active  map[uint64]context.CancelFunc
	next    atomic.Uint64
	closed  chan struct{}
	once    sync.Once
	handler Handler
	slots   chan struct{}
}

func NewPeer(input io.Reader, output io.Writer, handler Handler) *Peer {
	return &Peer{input: input, output: output, handler: handler, pending: map[uint64]chan reply{}, active: map[uint64]context.CancelFunc{}, closed: make(chan struct{}), slots: make(chan struct{}, 8)}
}
func (p *Peer) send(msg Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if len(data)+1 > MaxFrameBytes {
		return errors.New("frame exceeds 1 MiB")
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err = p.output.Write(append(data, '\n'))
	return err
}
func (p *Peer) Call(ctx context.Context, method string, params any, out any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	id := p.next.Add(1)
	ch := make(chan reply, 1)
	p.mu.Lock()
	p.pending[id] = ch
	p.mu.Unlock()
	defer func() { p.mu.Lock(); delete(p.pending, id); p.mu.Unlock() }()
	if err := p.send(Message{JSONRPC: "2.0", ID: id, Method: method, Params: data}); err != nil {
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
		_ = p.send(Message{JSONRPC: "2.0", Method: "$/cancelRequest", Params: json.RawMessage(fmt.Sprintf(`{"id":%d}`, id))})
		return ctx.Err()
	case <-p.closed:
		return io.EOF
	}
}

// Serve dispatches host requests concurrently, so handlers may call the host
// through Peer.Call without blocking the input reader. It returns on shutdown.
func (p *Peer) Serve(ctx context.Context) error {
	defer p.close()
	r := bufio.NewReader(p.input)
	for {
		line, err := readFrame(r)
		if err != nil {
			return err
		}
		var msg Message
		if err := json.Unmarshal(line, &msg); err != nil || msg.JSONRPC != "2.0" {
			return errors.New("invalid JSON-RPC frame")
		}
		if msg.Method == "tide/shutdown" {
			return nil
		}
		if msg.Method == "$/cancelRequest" {
			var v struct {
				ID uint64 `json:"id"`
			}
			_ = json.Unmarshal(msg.Params, &v)
			p.mu.Lock()
			cancel := p.active[v.ID]
			p.mu.Unlock()
			if cancel != nil {
				cancel()
			}
			continue
		}
		if msg.Method != "" {
			if msg.ID != 0 {
				select {
				case p.slots <- struct{}{}:
					go p.handle(ctx, msg)
				default:
					_ = p.send(Message{JSONRPC: "2.0", ID: msg.ID, Error: &RPCError{Code: -32000, Message: "busy"}})
				}
			}
			continue
		}
		if msg.ID != 0 {
			p.mu.Lock()
			ch := p.pending[msg.ID]
			delete(p.pending, msg.ID)
			p.mu.Unlock()
			if ch != nil {
				if msg.Error != nil {
					ch <- reply{err: fmt.Errorf("host RPC %d: %s", msg.Error.Code, msg.Error.Message)}
				} else {
					ch <- reply{data: msg.Result}
				}
			}
		}
	}
}
func readFrame(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > MaxFrameBytes {
			return nil, errors.New("oversized frame")
		}
		line = append(line, part...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return line, err
	}
}
func (p *Peer) handle(parent context.Context, msg Message) {
	defer func() { <-p.slots }()
	ctx, cancel := context.WithCancel(parent)
	p.mu.Lock()
	p.active[msg.ID] = cancel
	p.mu.Unlock()
	defer func() { cancel(); p.mu.Lock(); delete(p.active, msg.ID); p.mu.Unlock() }()
	var result any
	var rpcErr *RPCError
	if p.handler == nil {
		rpcErr = &RPCError{Code: -32601, Message: "method unavailable"}
	} else {
		result, rpcErr = p.handler(ctx, msg.Method, msg.Params)
	}
	data, err := json.Marshal(result)
	if err != nil {
		rpcErr = &RPCError{Code: -32603, Message: "invalid result"}
		data = nil
	}
	_ = p.send(Message{JSONRPC: "2.0", ID: msg.ID, Result: data, Error: rpcErr})
}
func (p *Peer) close() { p.once.Do(func() { close(p.closed) }) }
