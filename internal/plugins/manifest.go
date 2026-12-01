package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const APIVersion = "1.0.0"
const ManifestName = "tide-plugin.json"

var identifier = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*){2,}$`)
var semver = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)(?:[-+][0-9A-Za-z.-]+)?$`)

type Manifest struct {
	CredentialNamespaces []string          `json:"credential_namespaces,omitempty"`
	ID                   string            `json:"id"`
	Name                 string            `json:"name"`
	Description          string            `json:"description"`
	Author               string            `json:"author"`
	License              string            `json:"license"`
	Homepage             string            `json:"homepage,omitempty"`
	Version              string            `json:"version"`
	APIRange             string            `json:"api_range"`
	TideRange            string            `json:"tide_range"`
	Entrypoints          map[string]string `json:"entrypoints"`
	Permissions          []string          `json:"permissions,omitempty"`
	Capabilities         []string          `json:"capabilities,omitempty"`
	Events               []string          `json:"events,omitempty"`
	Configuration        json.RawMessage   `json:"configuration,omitempty"`
	UI                   []UIContribution  `json:"ui,omitempty"`
	Dependencies         []Dependency      `json:"dependencies,omitempty"`
}
type UIContribution struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Mode  string `json:"mode"`
}
type Dependency struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Optional bool   `json:"optional,omitempty"`
}

var knownPermissions = map[string]bool{
	"articles.metadata.read": true, "articles.content.read": true, "articles.state.write": true,
	"articles.open":           true,
	"articles.selection.read": true, "articles.annotations.write": true, "feeds.read": true,
	"feeds.write": true, "notifications.create": true, "browser.open": true,
	"publications.write": true, "credentials.read": true, "credentials.request": true, "ai.generate": true, "view.invalidate": true,
	"settings.read": true, "settings.write": true, "secrets.read": true,
	"clipboard.write": true, "storage": true, "network": true, "export.write": true,
}

func ParseManifest(data []byte) (Manifest, error) {
	var m Manifest
	if len(data) > 1<<20 {
		return m, errors.New("manifest exceeds 1 MiB")
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("parse manifest: %w", err)
	}
	return m, m.Validate()
}
func ReadManifest(dir string) (Manifest, error) {
	file, err := os.Open(filepath.Join(dir, ManifestName))
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return Manifest{}, err
	}
	if info.Size() > 1<<20 {
		return Manifest{}, errors.New("manifest exceeds 1 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, 1<<20+1))
	if err != nil {
		return Manifest{}, err
	}
	return ParseManifest(data)
}
func (m Manifest) Validate() error {
	seenNamespaces := map[string]bool{}
	if len(m.CredentialNamespaces) > 16 {
		return errors.New("too many credential namespaces")
	}
	for _, namespace := range m.CredentialNamespaces {
		if !settingKey.MatchString(namespace) || seenNamespaces[namespace] {
			return errors.New("invalid credential namespace")
		}
		seenNamespaces[namespace] = true
	}

	if _, err := m.Settings(); err != nil {
		return err
	}
	if !identifier.MatchString(m.ID) {
		return fmt.Errorf("invalid reverse-domain plugin id %q", m.ID)
	}
	if m.Name == "" || m.Author == "" || m.License == "" || m.Description == "" {
		return errors.New("name, description, author and license are required")
	}
	for _, v := range []string{m.Name, m.Author, m.License, m.Homepage} {
		if len(v) > 256 || !safeUIString(v) || strings.Contains(v, "\n") {
			return errors.New("invalid plugin metadata text")
		}
	}
	if len(m.Description) > 4096 || !safeUIString(m.Description) || strings.Contains(m.Description, "\n") {
		return errors.New("invalid plugin description")
	}
	if !semver.MatchString(m.Version) {
		return fmt.Errorf("invalid semantic version %q", m.Version)
	}
	if m.APIRange != "1" && m.APIRange != "1.x" {
		return fmt.Errorf("unsupported API range %q", m.APIRange)
	}
	if !validVersionConstraint(m.TideRange) {
		return errors.New("valid Tide version range required")
	}
	if len(m.Entrypoints) == 0 {
		return errors.New("no entrypoints")
	}
	for platform, p := range m.Entrypoints {
		if !strings.Contains(platform, "/") {
			return fmt.Errorf("invalid platform %q", platform)
		}
		clean := filepath.Clean(p)
		if p == "" || filepath.IsAbs(p) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean != p {
			return fmt.Errorf("unsafe entrypoint %q", p)
		}
	}
	for _, p := range m.Permissions {
		if !knownPermissions[p] {
			return fmt.Errorf("unknown permission %q", p)
		}
	}
	for _, d := range m.Dependencies {
		if !identifier.MatchString(d.ID) || d.ID == m.ID {
			return fmt.Errorf("invalid dependency %q", d.ID)
		}
		if d.Version != "" && !validVersionConstraint(d.Version) {
			return fmt.Errorf("invalid dependency version range %q", d.Version)
		}
	}
	for _, u := range m.UI {
		if u.ID == "" || (u.Mode != "declarative" && u.Mode != "canvas") {
			return fmt.Errorf("invalid UI contribution %q", u.ID)
		}
		if len(u.ID) > 128 || len(u.Title) > 256 || !safeUIString(u.ID) || !safeUIString(u.Title) || strings.ContainsAny(u.ID+u.Title, "\n") {
			return errors.New("invalid UI contribution text")
		}
	}
	return nil
}
