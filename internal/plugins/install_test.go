package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/allisonhere/tide/internal/db"
)

type fakeInstallerStore struct {
	installed db.PluginInstallation
	grants    []string
	err       error
}

func (f *fakeInstallerStore) InstallPlugin(p db.PluginInstallation, grants []string) error {
	if f.err != nil {
		return f.err
	}
	f.installed = p
	f.grants = grants
	return nil
}
func packageFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	m := validManifest()
	m.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "bin/plugin"}
	m.Permissions = []string{"storage"}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "plugin"), []byte("plugin"), 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestInstallDirectoryApprovalAndRollback(t *testing.T) {
	source := packageFixture(t)
	root := t.TempDir()
	store := &fakeInstallerStore{}
	installer := Installer{Root: root, Store: store}
	if _, err := installer.InstallDirectory(source, Approval{}); err == nil {
		t.Fatal("installed without approval")
	}
	if _, err := installer.InstallDirectory(source, Approval{Confirmed: true}); err == nil {
		t.Fatal("installed without permission review")
	}
	store.err = errors.New("database failure")
	if _, err := installer.InstallDirectory(source, Approval{Confirmed: true, Permissions: []string{"storage"}}); err == nil {
		t.Fatal("ignored database error")
	}
	path := filepath.Join(root, "dev.example.demo", "1.2.3")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("staged package survived failed commit: %v", err)
	}
	store.err = nil
	p, err := installer.InstallDirectory(source, Approval{Confirmed: true, Permissions: []string{"storage"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != path || store.installed.Path != path || len(store.grants) != 1 {
		t.Fatalf("install result: %+v %+v", p, store)
	}
	if _, err := installer.InstallDirectory(source, Approval{Confirmed: true, Permissions: []string{"storage"}}); err == nil {
		t.Fatal("overwrote installed version")
	}
}
func TestInstallDirectoryRejectsSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink privilege varies")
	}
	source := packageFixture(t)
	if err := os.Symlink(filepath.Join(source, ManifestName), filepath.Join(source, "linked")); err != nil {
		t.Fatal(err)
	}
	installer := Installer{Root: t.TempDir(), Store: &fakeInstallerStore{}}
	if _, err := installer.InstallDirectory(source, Approval{Confirmed: true, Permissions: []string{"storage"}}); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestUpdatePreservesDisabledStateAndRollback(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	installer := Installer{Root: t.TempDir(), Store: database}
	source := packageFixture(t)
	approval := Approval{Confirmed: true, Permissions: []string{"storage"}}
	first, err := installer.InstallDirectory(source, approval)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetPluginEnabled(first.ID, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(source, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Version = "1.2.4"
	data, _ = json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(source, ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	updated, err := installer.InstallDirectory(source, approval)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.Version != "1.2.4" {
		t.Fatalf("updated: %+v", updated)
	}
	if _, err := installer.Rollback(updated, first.Version, Approval{Confirmed: true}); err == nil {
		t.Fatal("rollback skipped permission review")
	}
	restored, err := installer.Rollback(updated, first.Version, approval)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Enabled || restored.Version != first.Version || restored.Path != first.Path {
		t.Fatalf("rollback: %+v", restored)
	}
}

func TestInstallDirectoryRequiredDependency(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	source := packageFixture(t)
	manifestPath := filepath.Join(source, ManifestName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Dependencies = []Dependency{{ID: "dev.example.prerequisite", Version: ">=2.0.0"}}
	data, _ = json.Marshal(manifest)
	if err := os.WriteFile(manifestPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	installer := Installer{Root: t.TempDir(), Store: database}
	approval := Approval{Confirmed: true, Permissions: []string{"storage"}}
	if _, err := installer.InstallDirectory(source, approval); err == nil {
		t.Fatal("installed without required dependency")
	}
	if err := database.SavePlugin(db.PluginInstallation{ID: "dev.example.prerequisite", Version: "1.0.0", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := installer.InstallDirectory(source, approval); err == nil {
		t.Fatal("installed with incompatible dependency")
	}
	if err := database.SavePlugin(db.PluginInstallation{ID: "dev.example.prerequisite", Version: "2.1.0", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := installer.InstallDirectory(source, approval); err != nil {
		t.Fatal(err)
	}
}
