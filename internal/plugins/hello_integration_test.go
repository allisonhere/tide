package plugins

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestHelloWorldPluginEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds example executable")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	manifest, err := os.ReadFile(filepath.Join(root, "templates", "hello-world", ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	name := "hello-world"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", name), "./templates/hello-world")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build example: %v\n%s", err, output)
	}
	m, err := ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Start(context.Background(), dir, m, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var frame ViewFrame
	if err := p.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24, "theme": "test"}, &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Mode != "declarative" || frame.Document.Validate() != nil {
		t.Fatalf("invalid frame: %+v", frame)
	}
	if err := p.Call(ctx, "view/event", map[string]any{"key": "c", "width": 80, "height": 24}, nil); err != nil {
		t.Fatal(err)
	}
	if err := p.Call(ctx, "view/render", map[string]any{"width": 80, "height": 24}, &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Mode != "canvas" || frame.Canvas.Validate(80, 24) != nil {
		t.Fatalf("invalid canvas: %+v", frame)
	}
}
