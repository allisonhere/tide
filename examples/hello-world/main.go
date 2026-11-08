package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"

	"github.com/allisonhere/tide/sdk/go/pluginapi"
)

func main() {
	var mu sync.Mutex
	count := 0
	canvas := false
	handler := func(_ context.Context, method string, params json.RawMessage) (any, *pluginapi.RPCError) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case "tide/initialize":
			return map[string]string{"api": "1"}, nil
		case "view/event":
			var input struct {
				Key string `json:"key"`
			}
			_ = json.Unmarshal(params, &input)
			if input.Key == "c" {
				canvas = !canvas
			} else {
				count++
			}
			return nil, nil
		case "view/render":
			var size struct {
				Width  int `json:"width"`
				Height int `json:"height"`
			}
			_ = json.Unmarshal(params, &size)
			if canvas {
				width := max(1, min(size.Width, 60))
				title, hint := "✦  Hello from a custom cell canvas", "Press c to return to components"
				if width < 40 {
					title, hint = "Hello, Tide", "c: components"
				}
				if width < 15 {
					title, hint = "Hi", "c: back"
				}
				x := 0
				if width > 40 {
					x = 2
				}
				return map[string]any{"mode": "canvas", "canvas": map[string]any{"width": width, "height": 5, "runs": []map[string]any{{"x": x, "y": 1, "text": title, "fg": "#7aa2f7", "bold": true}, {"x": x, "y": 3, "text": hint, "fg": "#bb9af7"}}}}, nil
			}
			return map[string]any{"mode": "declarative", "document": map[string]any{"version": 1, "root": map[string]any{"type": "column", "children": []map[string]any{{"type": "heading", "text": "✦ Hello, Tide"}, {"type": "text", "text": "This view is rendered by an external Go plugin."}, {"type": "badge", "text": "Events received: " + strings.Repeat("·", min(count, 20))}, {"type": "button", "id": "switch", "text": "Press c for custom canvas"}}}}}, nil
		}
		return nil, &pluginapi.RPCError{Code: -32601, Message: "unknown method"}
	}
	peer := pluginapi.NewPeer(os.Stdin, os.Stdout, handler)
	_ = peer.Serve(context.Background())
}
