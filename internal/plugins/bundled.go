package plugins

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// SourceCheckoutRoot finds Tide's repository root from the current directory.
// It is intentionally cwd-based: packaged Tide installs never qualify.
func SourceCheckoutRoot() (string, bool) {
	current, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for {
		data, err := os.ReadFile(filepath.Join(current, "go.mod"))
		if err == nil && strings.TrimSpace(strings.SplitN(string(data), "\n", 2)[0]) == "module github.com/allisonhere/tide" {
			return current, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		current = parent
	}
}

// BuildDevelopmentBundles compiles every repository example that declares a
// plugin manifest. Source-checkout startup calls this before plugin discovery,
// so `go run .` never launches a stale dist binary.
func BuildDevelopmentBundles(ctx context.Context, root string) error {
	entries, err := os.ReadDir(filepath.Join(root, "examples"))
	if err != nil {
		return fmt.Errorf("read plugin examples: %w", err)
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		source := filepath.Join(root, "examples", entry.Name())
		manifest, err := ReadManifest(source)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("read %s plugin: %w", entry.Name(), err)
		}
		binary, ok := manifest.Entrypoints[runtime.GOOS+"/"+runtime.GOARCH]
		if !ok {
			continue
		}
		packageRoot := filepath.Join(root, "dist", "plugins", platform, entry.Name())
		binaryPath := filepath.Join(packageRoot, binary)
		if err := os.MkdirAll(filepath.Dir(binaryPath), 0700); err != nil {
			return fmt.Errorf("prepare %s plugin: %w", entry.Name(), err)
		}
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", binaryPath, "./examples/"+entry.Name())
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			message := strings.TrimSpace(string(output))
			if message == "" {
				message = err.Error()
			}
			return fmt.Errorf("build %s plugin: %s", entry.Name(), message)
		}
		manifestData, err := os.ReadFile(filepath.Join(source, ManifestName))
		if err != nil {
			return fmt.Errorf("read %s manifest: %w", entry.Name(), err)
		}
		if err := os.WriteFile(filepath.Join(packageRoot, ManifestName), manifestData, 0600); err != nil {
			return fmt.Errorf("stage %s manifest: %w", entry.Name(), err)
		}
	}
	return nil
}

// BundledPlugin is a ready-to-install local package. Discovery never launches it.
type BundledPlugin struct {
	Path     string
	Manifest Manifest
}

// BundledRoots supports packaged distributions next to the Tide executable and
// native packages built from this repository, including when run with go run.
func BundledRoots() []string {
	var roots []string
	if executable, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Join(filepath.Dir(executable), "plugins"))
	}
	if root, ok := SourceCheckoutRoot(); ok {
		roots = append(roots, filepath.Join(root, "dist", "plugins", runtime.GOOS+"-"+runtime.GOARCH))
	}
	return roots
}

// DiscoverBundled lists only validated packages containing a runnable native
// entrypoint. Installation still requires the normal explicit permission review.
func DiscoverBundled(roots []string) []BundledPlugin {
	var out []BundledPlugin
	seen := map[string]bool{}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			path := filepath.Join(root, entry.Name())
			manifest, err := ReadManifest(path)
			if err != nil || seen[manifest.ID] {
				continue
			}
			executable, ok := manifest.Entrypoints[runtime.GOOS+"/"+runtime.GOARCH]
			if !ok {
				continue
			}
			// Apply the same executable containment rule as process startup.
			real, err := filepath.EvalSymlinks(filepath.Join(path, executable))
			if err != nil {
				continue
			}
			realRoot, err := filepath.EvalSymlinks(path)
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(realRoot, real)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			stat, err := os.Stat(real)
			if err != nil || !stat.Mode().IsRegular() || (runtime.GOOS != "windows" && stat.Mode()&0111 == 0) {
				continue
			}
			seen[manifest.ID] = true
			out = append(out, BundledPlugin{Path: path, Manifest: manifest})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Manifest.Name) < strings.ToLower(out[j].Manifest.Name)
	})
	return out
}
