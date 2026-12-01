package plugins

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

type InstallStore interface {
	InstallPlugin(db.PluginInstallation, []string) error
}
type Installer struct {
	Root        string
	Store       InstallStore
	TideVersion string
}
type Approval struct {
	Confirmed   bool
	Permissions []string
}

// InstallDirectory makes a managed copy of a reviewed local package. It never
// executes source scripts or follows symlinks. The manager must gather approval.
func (i Installer) InstallDirectory(source string, approval Approval) (db.PluginInstallation, error) {
	var zero db.PluginInstallation
	if !approval.Confirmed {
		return zero, errors.New("installation requires explicit approval")
	}
	manifest, err := ReadManifest(source)
	if err != nil {
		return zero, err
	}
	if i.TideVersion != "" && !tideCompatible(i.TideVersion, manifest.TideRange) {
		return zero, errors.New("plugin does not support this Tide version")
	}
	if !samePermissions(manifest.Permissions, approval.Permissions) {
		return zero, errors.New("approved permissions differ from manifest")
	}
	entry, ok := manifest.Entrypoints[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return zero, fmt.Errorf("no artifact for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if i.Store == nil || i.Root == "" {
		return zero, errors.New("installer not configured")
	}
	enabled := true
	var installedItems []db.PluginInstallation
	if existingStore, ok := i.Store.(interface {
		ListPlugins() ([]db.PluginInstallation, error)
	}); ok {
		items, err := existingStore.ListPlugins()
		if err != nil {
			return zero, err
		}
		installedItems = items
		for _, item := range items {
			if item.ID == manifest.ID {
				enabled = item.Enabled
				break
			}
		}
	}
	if err := checkDependencies(manifest, installedItems); err != nil {
		return zero, err
	}
	parent := filepath.Join(i.Root, manifest.ID)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return zero, err
	}
	stage, err := os.MkdirTemp(parent, ".stage-")
	if err != nil {
		return zero, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := copyPackage(source, stage); err != nil {
		return zero, err
	}
	if _, err := ReadManifest(stage); err != nil {
		return zero, err
	}
	st, err := os.Stat(filepath.Join(stage, entry))
	if err != nil {
		return zero, err
	}
	if st.IsDir() || (runtime.GOOS != "windows" && st.Mode()&0111 == 0) {
		return zero, errors.New("entrypoint is not executable")
	}
	target := filepath.Join(parent, manifest.Version)
	if _, err := os.Stat(target); err == nil {
		return zero, errors.New("plugin version already installed")
	} else if !os.IsNotExist(err) {
		return zero, err
	}
	if err := os.Rename(stage, target); err != nil {
		return zero, err
	}
	install := db.PluginInstallation{ID: manifest.ID, Version: manifest.Version, Path: target, Enabled: enabled, InstalledAt: time.Now()}
	if err := i.Store.InstallPlugin(install, approval.Permissions); err != nil {
		_ = os.RemoveAll(target)
		return zero, err
	}
	return install, nil
}

// RefreshDevelopmentDirectory atomically replaces the managed package bytes
// for an already reviewed build of the same plugin version. It cannot change
// identity, version, permissions, or the managed install path.
func (i Installer) RefreshDevelopmentDirectory(source string, current db.PluginInstallation, approved []string) error {
	manifest, err := ReadManifest(source)
	if err != nil {
		return err
	}
	if manifest.ID != current.ID || manifest.Version != current.Version || !samePermissions(manifest.Permissions, approved) {
		return errors.New("development refresh requires the reviewed plugin version and permissions")
	}
	target := filepath.Join(i.Root, current.ID, current.Version)
	actualTarget, err := filepath.Abs(current.Path)
	if err != nil {
		return err
	}
	expectedTarget, err := filepath.Abs(target)
	if err != nil || actualTarget != expectedTarget {
		return errors.New("development refresh target is outside the managed plugin root")
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".refresh-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := copyPackage(source, stage); err != nil {
		return err
	}
	if _, err := ReadManifest(stage); err != nil {
		return err
	}
	backup := filepath.Join(parent, ".previous-"+current.Version)
	_ = os.RemoveAll(backup)
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		_ = os.Rename(backup, target)
		return err
	}
	if err := os.RemoveAll(backup); err != nil {
		return err
	}
	return nil
}

// RefreshInstalledDevelopmentBundles makes already-installed repository
// plugins match the working tree. Running from a source checkout is an explicit
// development action, so an installed repository plugin follows its source
// version and manifest grants. Plugins the user has never installed stay out.
func RefreshInstalledDevelopmentBundles(database *db.DB, installer Installer) error {
	installed, err := database.ListPlugins()
	if err != nil {
		return err
	}
	byID := make(map[string]BundledPlugin)
	for _, bundle := range DiscoverBundled(BundledRoots()) {
		byID[bundle.Manifest.ID] = bundle
	}
	for _, current := range installed {
		bundle, ok := byID[current.ID]
		if !ok {
			continue
		}
		grants, err := database.ListPluginPermissions(current.ID)
		if err != nil {
			return err
		}
		approval := Approval{Confirmed: true, Permissions: bundle.Manifest.Permissions}
		if bundle.Manifest.Version == current.Version {
			if err := installer.RefreshDevelopmentDirectory(bundle.Path, current, bundle.Manifest.Permissions); err != nil {
				return fmt.Errorf("refresh %s: %w", current.ID, err)
			}
			if !samePermissions(bundle.Manifest.Permissions, grants) {
				if _, err := installer.Rollback(current, current.Version, approval); err != nil {
					return fmt.Errorf("activate %s development permissions: %w", current.ID, err)
				}
			}
			continue
		}
		target := filepath.Join(installer.Root, current.ID, bundle.Manifest.Version)
		if _, err := os.Stat(target); err == nil {
			candidate := current
			candidate.Version = bundle.Manifest.Version
			candidate.Path = target
			if err := installer.RefreshDevelopmentDirectory(bundle.Path, candidate, bundle.Manifest.Permissions); err != nil {
				return fmt.Errorf("refresh %s candidate: %w", current.ID, err)
			}
			if _, err := installer.Rollback(current, bundle.Manifest.Version, approval); err != nil {
				return fmt.Errorf("activate %s development version: %w", current.ID, err)
			}
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if _, err := installer.InstallDirectory(bundle.Path, approval); err != nil {
			return fmt.Errorf("upgrade %s development version: %w", current.ID, err)
		}
	}
	return nil
}
func samePermissions(want, got []string) bool {
	if len(want) != len(got) {
		return false
	}
	count := map[string]int{}
	for _, p := range want {
		count[p]++
	}
	for _, p := range got {
		count[p]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

func checkDependencies(manifest Manifest, installed []db.PluginInstallation) error {
	for _, dependency := range manifest.Dependencies {
		found := false
		for _, item := range installed {
			if item.ID != dependency.ID {
				continue
			}
			found = true
			if !dependency.Optional && dependency.Version != "" && !tideCompatible(item.Version, dependency.Version) {
				return fmt.Errorf("dependency %s requires version %s; installed %s", dependency.ID, dependency.Version, item.Version)
			}
			break
		}
		if !found && !dependency.Optional {
			return fmt.Errorf("required plugin dependency %s is not installed", dependency.ID)
		}
	}
	return nil
}

// Rollback activates an already installed, reviewed package version. Package
// directories remain intact after updates so rollback needs no network access.
func (i Installer) Rollback(current db.PluginInstallation, version string, approval Approval) (db.PluginInstallation, error) {
	if !approval.Confirmed {
		return db.PluginInstallation{}, errors.New("rollback requires explicit approval")
	}
	if !semver.MatchString(version) || i.Root == "" || i.Store == nil {
		return db.PluginInstallation{}, errors.New("invalid rollback target")
	}
	target := filepath.Join(i.Root, current.ID, version)
	manifest, err := ReadManifest(target)
	if err != nil {
		return db.PluginInstallation{}, err
	}
	if i.TideVersion != "" && !tideCompatible(i.TideVersion, manifest.TideRange) {
		return db.PluginInstallation{}, errors.New("rollback package does not support this Tide version")
	}
	if manifest.ID != current.ID || manifest.Version != version || !samePermissions(manifest.Permissions, approval.Permissions) {
		return db.PluginInstallation{}, errors.New("rollback manifest or permissions differ from approval")
	}
	if existingStore, ok := i.Store.(interface {
		ListPlugins() ([]db.PluginInstallation, error)
	}); ok {
		items, err := existingStore.ListPlugins()
		if err != nil {
			return db.PluginInstallation{}, err
		}
		if err := checkDependencies(manifest, items); err != nil {
			return db.PluginInstallation{}, err
		}
	}
	entry, ok := manifest.Entrypoints[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return db.PluginInstallation{}, errors.New("rollback package does not support this platform")
	}
	info, err := os.Lstat(filepath.Join(target, entry))
	if err != nil {
		return db.PluginInstallation{}, err
	}
	if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		return db.PluginInstallation{}, errors.New("rollback executable is invalid")
	}
	activated := db.PluginInstallation{ID: current.ID, Version: version, Path: target, Enabled: current.Enabled, InstalledAt: time.Now()}
	if err := i.Store.InstallPlugin(activated, approval.Permissions); err != nil {
		return db.PluginInstallation{}, err
	}
	return activated, nil
}

func copyPackage(source, dest string) error {
	root, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	count := 0
	var total int64
	return filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		count++
		if count > 1000 {
			return errors.New("package has too many files")
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("package contains symlink")
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("package path escapes root")
		}
		out := filepath.Join(dest, rel)
		if d.IsDir() {
			return os.Mkdir(out, 0700)
		}
		if !d.Type().IsRegular() {
			return errors.New("package contains special file")
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > 100<<20 {
			return errors.New("package exceeds 100 MiB")
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm()&0700)
		if err != nil {
			_ = in.Close()
			return err
		}
		_, copyErr := io.Copy(file, in)
		_ = in.Close()
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}
