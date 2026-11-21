package pluginapi

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestSettingsHelpersRoundTrip(t *testing.T) {
	leftR, leftW := io.Pipe()
	rightR, rightW := io.Pipe()
	defer leftR.Close()
	defer leftW.Close()
	defer rightR.Close()
	defer rightW.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	host := NewPeer(rightR, leftW, func(_ context.Context, method string, raw json.RawMessage) (any, *RPCError) {
		var p map[string]string
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &RPCError{Code: -32602, Message: "params"}
		}
		switch method {
		case "host/settings.get":
			if p["key"] != "interval" {
				return nil, &RPCError{Code: -32602}
			}
			return map[string]any{"value": "30", "found": false}, nil
		case "host/secrets.get":
			return map[string]any{"value": "test-token", "found": true}, nil
		case "host/settings.set":
			if p["setting"] != "15" {
				return nil, &RPCError{Code: -32602}
			}
			return nil, nil
		}
		return nil, &RPCError{Code: -32601}
	})
	peer := NewPeer(leftR, rightW, nil)
	go host.Serve(ctx)
	go peer.Serve(ctx)
	if v, found, err := peer.GetSetting(ctx, "interval"); err != nil || found || v != "30" {
		t.Fatal("setting helper failed")
	}
	if v, found, err := peer.GetSecret(ctx, "token"); err != nil || !found || v != "test-token" {
		t.Fatal("secret helper failed")
	}
	if err := peer.SetSetting(ctx, "interval", "15"); err != nil {
		t.Fatal(err)
	}
}
