package plugins

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type zipEntry struct {
	name string
	data []byte
	mode os.FileMode
}

func fixtureZIP(t *testing.T, entries []zipEntry) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "package.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, entry := range entries {
		h := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		h.SetMode(entry.mode)
		out, err := writer.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	return path, hex.EncodeToString(hash[:])
}
func TestArchiveInstallChecksumAndPaths(t *testing.T) {
	m := validManifest()
	m.Entrypoints = map[string]string{runtime.GOOS + "/" + runtime.GOARCH: "bin/plugin"}
	data, _ := json.Marshal(m)
	path, sum := fixtureZIP(t, []zipEntry{{ManifestName, data, 0600}, {"bin/plugin", []byte("binary"), 0700}})
	inspected, inspectedSum, err := InspectArchiveFile(path)
	if err != nil || inspected.ID != m.ID || inspectedSum != sum {
		t.Fatalf("inspect: %+v %q %v", inspected, inspectedSum, err)
	}
	store := &fakeInstallerStore{}
	installer := Installer{Root: t.TempDir(), Store: store}
	approval := Approval{Confirmed: true}
	if _, err := installer.InstallArchiveFile(path, "wrong", m.ID, m.Version, approval); err == nil {
		t.Fatal("checksum failure accepted")
	}
	installed, err := installer.InstallArchiveFile(path, sum, m.ID, m.Version, approval)
	if err != nil {
		t.Fatal(err)
	}
	if installed.ID != m.ID {
		t.Fatalf("install: %+v", installed)
	}
	badPath, badSum := fixtureZIP(t, []zipEntry{{"../escape", []byte("bad"), 0600}})
	if _, _, err := InspectArchiveFile(badPath); err == nil {
		t.Fatal("inspection accepted traversal")
	}
	if _, err := installer.InstallArchiveFile(badPath, badSum, m.ID, m.Version, approval); err == nil {
		t.Fatal("archive traversal accepted")
	}
	linkPath, linkSum := fixtureZIP(t, []zipEntry{{"link", []byte("outside"), os.ModeSymlink | 0777}})
	if _, err := installer.InstallArchiveFile(linkPath, linkSum, m.ID, m.Version, approval); err == nil {
		t.Fatal("archive symlink accepted")
	}
}
