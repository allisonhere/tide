package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/allisonhere/tide/internal/db"
)

func TestHostExportBrokerAndConflicts(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	id := "dev.example.export"
	root := t.TempDir()
	outside := t.TempDir()
	if err := database.SavePlugin(db.PluginInstallation{ID: id, Version: "1.0.0", Path: root}); err != nil {
		t.Fatal(err)
	}
	if err := database.AddPluginExportRoot(id, root); err != nil {
		t.Fatal(err)
	}
	h := Host{DB: database, PluginID: id}
	path := filepath.Join(root, "Notes", "article.md")
	request := func(path, mode string) json.RawMessage {
		data, _ := json.Marshal(map[string]string{"path": path, "content": "# Example\n", "mode": mode})
		return data
	}
	if _, rpcErr := h.Handler(t.Context(), "host/export.write", request(path, "skip")); rpcErr == nil || rpcErr.Code != -32001 {
		t.Fatalf("write without grant: %v", rpcErr)
	}
	if err := database.GrantPluginPermission(id, "export.write"); err != nil {
		t.Fatal(err)
	}
	result, rpcErr := h.Handler(t.Context(), "host/export.write", request(path, "skip"))
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	if result.(ExportResult).Skipped {
		t.Fatal("first export skipped")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "# Example\n" {
		t.Fatalf("file: %q %v", data, err)
	}
	result, rpcErr = h.Handler(t.Context(), "host/export.write", request(path, "skip"))
	if rpcErr != nil || !result.(ExportResult).Skipped {
		t.Fatalf("skip: %v %v", result, rpcErr)
	}
	result, rpcErr = h.Handler(t.Context(), "host/export.write", request(path, "unique"))
	if rpcErr != nil || !strings.Contains(result.(ExportResult).Path, " (2).md") {
		t.Fatalf("unique: %v %v", result, rpcErr)
	}
	if _, rpcErr := h.Handler(t.Context(), "host/export.write", request(filepath.Join(outside, "escape.md"), "skip")); rpcErr == nil {
		t.Fatal("outside write allowed")
	}
	if _, rpcErr := h.Handler(t.Context(), "host/export.write", request(path, "overwrite")); rpcErr == nil {
		t.Fatal("silent overwrite allowed")
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		if _, rpcErr := h.Handler(t.Context(), "host/export.write", request(filepath.Join(root, "link", "bad.md"), "skip")); rpcErr == nil {
			t.Fatal("symlink escape allowed")
		}
	}
}
