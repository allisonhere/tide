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
