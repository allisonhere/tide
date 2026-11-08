package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ExportResult struct {
	Path    string `json:"path"`
	Skipped bool   `json:"skipped"`
}

// WriteExport writes only beneath a user-approved root. Current safe modes are
// skip and unique; overwriting or appending existing notes needs a host-owned
// per-file confirmation dialog and is deliberately rejected for now.
func (h Host) WriteExport(path, content, mode string) (ExportResult, error) {
	if mode != "skip" && mode != "unique" {
		return ExportResult{}, errors.New("unsupported export conflict mode")
	}
	if len(content) > 2<<20 {
		return ExportResult{}, errors.New("export exceeds 2 MiB")
	}
	if filepath.Ext(path) != ".md" {
		return ExportResult{}, errors.New("export filename must end in .md")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ExportResult{}, err
	}
	roots, err := h.DB.ListPluginExportRoots(h.PluginID)
	if err != nil {
		return ExportResult{}, err
	}
	var root, rel string
	for _, candidate := range roots {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			continue
		}
		relative, err := filepath.Rel(resolved, abs)
		if err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			root, rel = resolved, relative
			break
		}
	}
	if root == "" {
		return ExportResult{}, ErrPermission
	}
	parts := strings.Split(filepath.Dir(rel), string(filepath.Separator))
	parent := root
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		parent = filepath.Join(parent, part)
		st, err := os.Lstat(parent)
		if os.IsNotExist(err) {
			if err := os.Mkdir(parent, 0700); err != nil {
				return ExportResult{}, err
			}
			continue
		}
		if err != nil {
			return ExportResult{}, err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return ExportResult{}, errors.New("export path contains symlink or non-directory")
		}
	}
	base := filepath.Join(parent, filepath.Base(rel))
	for n := 1; n <= 1000; n++ {
		target := base
		if n > 1 {
			ext := filepath.Ext(base)
			target = strings.TrimSuffix(base, ext) + fmt.Sprintf(" (%d)", n) + ext
		}
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			if mode == "skip" {
				return ExportResult{Path: target, Skipped: true}, nil
			}
			continue
		}
		if err != nil {
			return ExportResult{}, err
		}
		_, writeErr := file.WriteString(content)
		closeErr := file.Close()
		if writeErr != nil {
			_ = os.Remove(target)
			return ExportResult{}, writeErr
		}
		if closeErr != nil {
			return ExportResult{}, closeErr
		}
		return ExportResult{Path: target}, nil
	}
	return ExportResult{}, errors.New("too many filename collisions")
}
