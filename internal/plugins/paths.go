package plugins

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultRoot follows Tide's existing rss data-directory name on Linux.
func DefaultRoot() (string, error) {
	if runtime.GOOS == "windows" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "Tide", "plugins"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "rss", "plugins"), nil
}
