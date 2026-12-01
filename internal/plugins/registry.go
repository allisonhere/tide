package plugins

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"time"
)

type Registry struct {
	Version int             `json:"version"`
	Plugins []CatalogPlugin `json:"plugins"`
}
type CatalogPlugin struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Author      string           `json:"author"`
	License     string           `json:"license"`
	Homepage    string           `json:"homepage"`
	Category    string           `json:"category"`
	Keywords    []string         `json:"keywords"`
	Official    bool             `json:"official"`
	Permissions []string         `json:"permissions"`
	Releases    []CatalogRelease `json:"releases"`
}
type CatalogRelease struct {
	Version   string     `json:"version"`
	TideRange string     `json:"tide_range"`
	APIRange  string     `json:"api_range"`
	Changelog string     `json:"changelog"`
	Artifacts []Artifact `json:"artifacts"`
}
type Artifact struct {
	Platform  string `json:"platform"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
}

func (p CatalogPlugin) CompatibleArtifact(tideVersion ...string) (CatalogRelease, Artifact, bool) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	releases := append([]CatalogRelease(nil), p.Releases...)
	sort.Slice(releases, func(i, j int) bool { return compareVersions(releases[i].Version, releases[j].Version) > 0 })
	for _, release := range releases {
		if release.APIRange != "1" && release.APIRange != "1.x" {
			continue
		}
		if len(tideVersion) > 0 && !tideCompatible(tideVersion[0], release.TideRange) {
			continue
		}
		for _, artifact := range release.Artifacts {
			if artifact.Platform == platform {
				return release, artifact, true
			}
		}
	}
	return CatalogRelease{}, Artifact{}, false
}
func tideCompatible(current, constraint string) bool {
	current = strings.TrimPrefix(current, "v")
	if !validVersionConstraint(constraint) {
		return false
	}
	if !semver.MatchString(current) {
		return true
	} // Development builds have no comparable version.
	clauses := strings.FieldsFunc(constraint, func(r rune) bool { return r == ' ' || r == ',' })
	if len(clauses) == 0 {
		return false
	}
	for _, clause := range clauses {
		op, version := "=", clause
		for _, candidate := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(clause, candidate) {
				op, version = candidate, strings.TrimPrefix(clause, candidate)
				break
			}
		}
		if !semver.MatchString(version) {
			return false
		}
		cmp := compareVersions(current, version)
		switch op {
		case ">=":
			if cmp < 0 {
				return false
			}
		case "<=":
			if cmp > 0 {
				return false
			}
		case ">":
			if cmp <= 0 {
				return false
			}
		case "<":
			if cmp >= 0 {
				return false
			}
		case "=":
			if cmp != 0 {
				return false
			}
		}
	}
	return true
}
func validVersionConstraint(constraint string) bool {
	if strings.TrimSpace(constraint) == "" {
		return false
	}
	clauses := strings.FieldsFunc(constraint, func(r rune) bool { return r == ' ' || r == ',' })
	if len(clauses) == 0 {
		return false
	}
	for _, clause := range clauses {
		version := clause
		for _, candidate := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(clause, candidate) {
				version = strings.TrimPrefix(clause, candidate)
				break
			}
		}
		if !semver.MatchString(version) {
			return false
		}
	}
	return true
}
func compareVersions(a, b string) int {
	var am, an, ap, bm, bn, bp int
	// A part that does not parse stays zero.
	_, _ = fmt.Sscanf(a, "%d.%d.%d", &am, &an, &ap)
	_, _ = fmt.Sscanf(b, "%d.%d.%d", &bm, &bn, &bp)
	for _, pair := range [][2]int{{am, bm}, {an, bn}, {ap, bp}} {
		if pair[0] > pair[1] {
			return 1
		}
		if pair[0] < pair[1] {
			return -1
		}
	}
	aPre := strings.SplitN(strings.SplitN(a, "+", 2)[0], "-", 2)
	bPre := strings.SplitN(strings.SplitN(b, "+", 2)[0], "-", 2)
	if len(aPre) == 1 && len(bPre) > 1 {
		return 1
	}
	if len(bPre) == 1 && len(aPre) > 1 {
		return -1
	}
	if len(aPre) == 1 {
		return 0
	}
	return strings.Compare(aPre[1], bPre[1])
}
func (r Registry) Validate() error {
	if r.Version != 1 {
		return fmt.Errorf("unsupported registry version %d", r.Version)
	}
	if len(r.Plugins) > 10000 {
		return errors.New("registry too large")
	}
	seen := map[string]bool{}
	for _, p := range r.Plugins {
		if !identifier.MatchString(p.ID) || p.Name == "" || p.Author == "" || p.License == "" || seen[p.ID] {
			return fmt.Errorf("invalid or duplicate catalog plugin %q", p.ID)
		}
		for _, v := range append([]string{p.Name, p.Author, p.License, p.Homepage, p.Category}, p.Keywords...) {
			if len(v) > 256 || !safeUIString(v) || strings.Contains(v, "\n") {
				return fmt.Errorf("invalid catalog text for %s", p.ID)
			}
		}
		if len(p.Description) > 4096 || !safeUIString(p.Description) || strings.Contains(p.Description, "\n") {
			return fmt.Errorf("invalid description for %s", p.ID)
		}
		seen[p.ID] = true
		for _, permission := range p.Permissions {
			if !knownPermissions[permission] {
				return fmt.Errorf("unknown permission %q", permission)
			}
		}
		for _, release := range p.Releases {
			if !semver.MatchString(release.Version) {
				return fmt.Errorf("invalid release %q", release.Version)
			}
			if release.TideRange != "" && !validVersionConstraint(release.TideRange) {
				return fmt.Errorf("invalid Tide range %q", release.TideRange)
			}
			if len(release.Changelog) > 16384 || !safeUIString(release.Changelog) {
				return fmt.Errorf("invalid changelog for %s", p.ID)
			}
			for _, artifact := range release.Artifacts {
				checksum, hexErr := hex.DecodeString(artifact.SHA256)
				if hexErr != nil || len(checksum) != sha256Size || !validArtifactURL(artifact.URL) || !strings.Contains(artifact.Platform, "/") {
					return fmt.Errorf("invalid artifact for %s", p.ID)
				}
			}
		}
	}
	return nil
}

const sha256Size = 32

func validArtifactURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && u.User == nil && u.Fragment == "" && (u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")))
}
func secureHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if !validArtifactURL(req.URL.String()) {
			return errors.New("unsafe HTTP redirect")
		}
		// A remote HTTPS endpoint must not redirect a download into a local service.
		if req.URL.Scheme == "http" {
			return errors.New("HTTP redirects are refused")
		}
		return nil
	}}
}
func FetchRegistry(ctx context.Context, rawURL string) (Registry, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !validArtifactURL(rawURL) || u.RawQuery != "" {
		return Registry{}, errors.New("registry URL must use HTTPS (localhost HTTP allowed)")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Registry{}, err
	}
	resp, err := secureHTTPClient(10 * time.Second).Do(req)
	if err != nil {
		return Registry{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Registry{}, fmt.Errorf("registry HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil {
		return Registry{}, err
	}
	if len(data) > 2<<20 {
		return Registry{}, errors.New("registry exceeds 2 MiB")
	}
	var registry Registry
	if err := json.Unmarshal(data, &registry); err != nil {
		return Registry{}, err
	}
	if err := registry.Validate(); err != nil {
		return Registry{}, err
	}
	return registry, nil
}
func SearchCatalog(r Registry, query string) []CatalogPlugin {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return r.Plugins
	}
	var out []CatalogPlugin
	for _, p := range r.Plugins {
		hay := strings.ToLower(strings.Join(append([]string{p.Name, p.Author, p.Description, p.Category, p.ID}, p.Keywords...), " "))
		if strings.Contains(hay, query) {
			out = append(out, p)
		}
	}
	return out
}

// AvailableUpdates returns catalog entries with a newer compatible release.
func AvailableUpdates(r Registry, installed map[string]string, tideVersion ...string) []CatalogPlugin {
	var updates []CatalogPlugin
	for _, p := range r.Plugins {
		current, ok := installed[p.ID]
		if !ok {
			continue
		}
		release, _, compatible := p.CompatibleArtifact(tideVersion...)
		if compatible && compareVersions(release.Version, current) > 0 {
			updates = append(updates, p)
		}
	}
	return updates
}
