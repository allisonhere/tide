package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func scriptPlugin(t *testing.T, body string) (string, Manifest) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell process fixture is Unix-only")
	}
	dir := t.TempDir()
	m := validManifest()
	m.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "plugin"}
	script := "#!/bin/sh\nIFS= read -r init\nprintf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"api\":\"1\"}}'\n" + body
	if err := os.WriteFile(filepath.Join(dir, "plugin"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return dir, m
}

func TestDiagnosticBuffer(t *testing.T) {
	var b diagnosticBuffer
	large := strings.Repeat("x", 32<<10)
	if n, err := b.Write([]byte(large)); err != nil || n != len(large) {
		t.Fatalf("write = %d, %v", n, err)
	}
	_, _ = b.Write([]byte("end\n\t\x1b\x00"))
	if len(b.data) != 16<<10 || !strings.HasSuffix(b.String(), "end\n ��") {
		t.Fatalf("unexpected diagnostic tail: length=%d suffix=%q", len(b.data), b.String()[len(b.String())-14:])
	}
	if got := (&Process{}).Diagnostics(); got != "" {
		t.Fatalf("empty process diagnostics = %q", got)
	}
}

func TestProcessCapturesStderr(t *testing.T) {
	dir, m := scriptPlugin(t, "printf 'diagnostic\\n' >&2\nIFS= read -r request\n")
	p, err := Start(context.Background(), dir, m, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(p.Diagnostics(), "diagnostic\n") {
		if time.Now().After(deadline) {
			t.Fatal("stderr not captured")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestProcessCallAndCrash(t *testing.T) {
	dir, m := scriptPlugin(t, "IFS= read -r request\nprintf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"ok\":true}}'\nexit 0\n")
	p, err := Start(context.Background(), dir, m, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		OK bool `json:"ok"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := p.Call(ctx, "demo/action", nil, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Fatal("missing response")
	}
	select {
	case <-p.done:
	case <-time.After(time.Second):
		t.Fatal("crash not detected")
	}
	if err := p.Call(ctx, "demo/again", nil, nil); err == nil {
		t.Fatal("accepted call after exit")
	}
}
func TestProcessTimeoutAndCancellation(t *testing.T) {
	dir, m := scriptPlugin(t, "IFS= read -r request\nIFS= read -r cancellation\nprintf '%s\\n' \"$cancellation\" >&2\nsleep 2\n")
	p, err := Start(context.Background(), dir, m, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = p.Call(ctx, "demo/hang", nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("cancelled call blocked")
	}
}
func TestProcessRejectsOversizedOutput(t *testing.T) {
	dir, m := scriptPlugin(t, "printf 'x%.0s' $(seq 1 1100000)\n")
	// The fixture may lack seq on stripped-down systems.
	if _, err := os.Stat("/usr/bin/seq"); err != nil {
		t.Skip("seq unavailable")
	}
	p, err := Start(context.Background(), dir, m, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = p.Call(ctx, "demo/large", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "oversized") {
		t.Fatalf("got %v", err)
	}
}
func TestProcessServesPluginHostRequest(t *testing.T) {
	dir, m := scriptPlugin(t, "printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":77,\"method\":\"host/ping\",\"params\":{}}'\nseen_host=0; seen_request=0; while IFS= read -r answer; do case \"$answer\" in *'\"id\":77'*) seen_host=1;; *'demo/request'*) seen_request=1;; esac; if [ \"$seen_host\" = 1 ] && [ \"$seen_request\" = 1 ]; then printf '%s\\n' '{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"ok\":true}}'; exit 0; fi; done\n")
	handler := func(_ context.Context, method string, _ json.RawMessage) (any, *RPCError) {
		if method != "host/ping" {
			return nil, &RPCError{Code: -32601, Message: "unknown"}
		}
		return map[string]bool{"pong": true}, nil
	}
	p, err := StartWithHandler(context.Background(), dir, m, time.Second, handler)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var out struct {
		OK bool `json:"ok"`
	}
	if err := p.Call(ctx, "demo/request", nil, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Fatal("plugin did not receive host response")
	}
}
