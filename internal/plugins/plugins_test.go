package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func validManifest() Manifest {
	return Manifest{ID: "dev.example.demo", Name: "Demo", Description: "test", Author: "Example", License: "MIT", Version: "1.2.3", APIRange: "1.x", TideRange: ">=0.1.0", Entrypoints: map[string]string{"linux/amd64": "bin/demo"}}
}
func TestManifestValidation(t *testing.T) {
	m := validManifest()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Entrypoints["linux/amd64"] = "../evil"
	if err := m.Validate(); err == nil {
		t.Fatal("accepted escaping entrypoint")
	}
	m = validManifest()
	m.Permissions = []string{"unrestricted"}
	if err := m.Validate(); err == nil {
		t.Fatal("accepted unknown permission")
	}
	m = validManifest()
	m.ID = "demo"
	if err := m.Validate(); err == nil {
		t.Fatal("accepted non-domain ID")
	}
	m = validManifest()
	m.Name = "Demo\x1b[31m"
	if err := m.Validate(); err == nil {
		t.Fatal("accepted terminal escape in metadata")
	}
}
func TestReadManifestRejectsOversize(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), make([]byte, 1<<20+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); err == nil {
		t.Fatal("accepted oversized manifest")
	}
}
func TestBrokerExportPath(t *testing.T) {
	root := t.TempDir()
	b := NewBroker()
	id := "dev.example.demo"
	if err := b.Grant(id, "export.write"); err != nil {
		t.Fatal(err)
	}
	if err := b.ApproveExportRoot(id, root); err != nil {
		t.Fatal(err)
	}
	if err := b.CheckExport(id, filepath.Join(root, "note.md")); err != nil {
		t.Fatal(err)
	}
	if err := b.CheckExport(id, filepath.Join(t.TempDir(), "note.md")); !errors.Is(err, ErrPermission) {
		t.Fatalf("outside path: %v", err)
	}
	b.Revoke(id, "export.write")
	if err := b.CheckExport(id, filepath.Join(root, "note.md")); !errors.Is(err, ErrPermission) {
		t.Fatalf("revoked: %v", err)
	}
}
func TestCanvasValidation(t *testing.T) {
	c := Canvas{Width: 4, Height: 1, Runs: []CellRun{{Text: "界", FG: "#ff00aa"}}}
	if err := c.Validate(80, 24); err != nil {
		t.Fatal(err)
	}
	c.Runs[0].X = 3
	if err := c.Validate(80, 24); err == nil {
		t.Fatal("accepted wide glyph overflow")
	}
	c.Runs[0] = CellRun{Text: "\x1b[31m"}
	if err := c.Validate(80, 24); err == nil {
		t.Fatal("accepted escape")
	}
}
func TestEntrypointSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink privilege varies")
	}
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "run")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "bin", "demo")); err != nil {
		t.Fatal(err)
	}
	m := validManifest()
	m.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "bin/demo"}
	_, err := Start(t.Context(), root, m, 0)
	if err == nil {
		t.Fatal("launched escaped executable")
	}
}
