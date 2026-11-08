package pluginapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestPeerServesAndCallsHost(t *testing.T) {
	toPluginR, toPluginW := io.Pipe()
	fromPluginR, fromPluginW := io.Pipe()
	defer toPluginW.Close()
	defer fromPluginR.Close()
	var peer *Peer
	peer = NewPeer(toPluginR, fromPluginW, func(ctx context.Context, method string, _ json.RawMessage) (any, *RPCError) {
		if method == "tide/initialize" {
			return map[string]string{"api": "1"}, nil
		}
		if method == "view/render" {
			var response struct {
				Pong bool `json:"pong"`
			}
			if err := peer.Call(ctx, "host/ping", map[string]bool{"ping": true}, &response); err != nil {
				return nil, &RPCError{Code: -32603, Message: err.Error()}
			}
			return response, nil
		}
		return nil, &RPCError{Code: -32601, Message: "unknown"}
	})
	done := make(chan error, 1)
	go func() { done <- peer.Serve(context.Background()) }()
	_, _ = io.WriteString(toPluginW, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tide/initialize\"}\n")
	buf := make([]byte, 2048)
	n, err := fromPluginR.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), `"api":"1"`) {
		t.Fatalf("init response %q %v", buf[:n], err)
	}
	_, _ = io.WriteString(toPluginW, "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"view/render\"}\n")
	n, err = fromPluginR.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), `"host/ping"`) {
		t.Fatalf("host request %q %v", buf[:n], err)
	}
	_, _ = io.WriteString(toPluginW, "{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"pong\":true}}\n")
	n, err = fromPluginR.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), `"pong":true`) {
		t.Fatalf("view response %q %v", buf[:n], err)
	}
	_, _ = io.WriteString(toPluginW, "{\"jsonrpc\":\"2.0\",\"method\":\"tide/shutdown\"}\n")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown hung")
	}
}
func TestReadFrameBounded(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader(strings.Repeat("x", MaxFrameBytes+1) + "\n"))
	if _, err := readFrame(reader); err == nil {
		t.Fatal("accepted oversized frame")
	}
}
