package plugins

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

// InstallArtifact downloads a published ZIP, checks its SHA-256, rejects unsafe
// archive entries, then uses the same managed-copy transaction as local installs.
func (i Installer) InstallArtifact(ctx context.Context, artifact Artifact, id, version string, approval Approval) (db.PluginInstallation, error) {
	if !approval.Confirmed {
		return db.PluginInstallation{}, errors.New("installation requires explicit approval")
	}
	if artifact.Signature != "" {
		return db.PluginInstallation{}, errors.New("signed artifacts require a configured trusted key; signature verification is not implemented")
	}
	if !validArtifactURL(artifact.URL) {
		return db.PluginInstallation{}, errors.New("invalid artifact URL")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, artifact.URL, nil)
	if err != nil {
		return db.PluginInstallation{}, err
	}
	resp, err := secureHTTPClient(30 * time.Second).Do(req)
	if err != nil {
		return db.PluginInstallation{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return db.PluginInstallation{}, fmt.Errorf("artifact HTTP %d", resp.StatusCode)
	}
	temp, err := os.CreateTemp("", "tide-plugin-*.zip")
	if err != nil {
		return db.PluginInstallation{}, err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	defer func() { _ = temp.Close() }()
	n, err := io.Copy(temp, io.LimitReader(resp.Body, 100<<20+1))
	if err != nil {
		return db.PluginInstallation{}, err
	}
	if n > 100<<20 {
		return db.PluginInstallation{}, errors.New("artifact exceeds 100 MiB")
	}
	return i.InstallArchiveFile(temp.Name(), artifact.SHA256, id, version, approval)
}
func (i Installer) InstallArchiveFile(archivePath, expectedSHA, id, version string, approval Approval) (db.PluginInstallation, error) {
	if !approval.Confirmed {
		return db.PluginInstallation{}, errors.New("installation requires explicit approval")
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return db.PluginInstallation{}, err
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, 100<<20+1))
	_ = file.Close()
	if err != nil {
		return db.PluginInstallation{}, err
	}
	if n > 100<<20 {
		return db.PluginInstallation{}, errors.New("artifact exceeds 100 MiB")
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(actual, expectedSHA) {
		return db.PluginInstallation{}, errors.New("artifact SHA-256 mismatch")
	}
	stage, err := os.MkdirTemp("", "tide-plugin-extract-*")
	if err != nil {
		return db.PluginInstallation{}, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := extractZIP(archivePath, stage); err != nil {
		return db.PluginInstallation{}, err
	}
	m, err := ReadManifest(stage)
	if err != nil {
		return db.PluginInstallation{}, err
	}
	if m.ID != id || m.Version != version {
		return db.PluginInstallation{}, errors.New("artifact manifest differs from selected release")
	}
	return i.InstallDirectory(stage, approval)
}

// InspectArchiveFile returns the package manifest and checksum for permission
// review. InstallArchiveFile rechecks the checksum after approval, so a local
// archive replaced between inspection and installation is refused.
func InspectArchiveFile(archivePath string) (Manifest, string, error) {
	var zero Manifest
	file, err := os.Open(archivePath)
	if err != nil {
		return zero, "", err
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, 100<<20+1))
	_ = file.Close()
	if err != nil {
		return zero, "", err
	}
	if n > 100<<20 {
		return zero, "", errors.New("artifact exceeds 100 MiB")
	}
	stage, err := os.MkdirTemp("", "tide-plugin-review-*")
	if err != nil {
		return zero, "", err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := extractZIP(archivePath, stage); err != nil {
		return zero, "", err
	}
	manifest, err := ReadManifest(stage)
	if err != nil {
		return zero, "", err
	}
	return manifest, hex.EncodeToString(hash.Sum(nil)), nil
}
func extractZIP(archivePath, dest string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	if len(r.File) > 1000 {
		return errors.New("archive has too many entries")
	}
	var total uint64
	for _, f := range r.File {
		name := f.Name
		clean := path.Clean(name)
		if name == "" || strings.HasPrefix(name, "/") || clean == ".." || strings.HasPrefix(clean, "../") || clean != strings.TrimSuffix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, ":") {
			return fmt.Errorf("unsafe archive path %q", name)
		}
		if f.Mode()&os.ModeSymlink != 0 || (!f.FileInfo().IsDir() && !f.Mode().IsRegular()) {
			return fmt.Errorf("archive contains link or special file %q", name)
		}
		if f.UncompressedSize64 > 100<<20 || total > (100<<20)-f.UncompressedSize64 {
			return errors.New("archive expands beyond 100 MiB")
		}
		total += f.UncompressedSize64
		target := filepath.Join(dest, filepath.FromSlash(clean))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.Mode().Perm()&0700)
		if err != nil {
			_ = in.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
		_ = in.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if uint64(n) != f.UncompressedSize64 {
			return errors.New("archive entry size mismatch")
		}
	}
	return nil
}
