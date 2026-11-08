package plugins

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// ResolveGitHubPlugin inspects a repository manifest and a published release.
// It never builds source or runs a repository script. The returned catalog entry
// still requires an explicit user approval before InstallArtifact is called.
func ResolveGitHubPlugin(ctx context.Context, repositoryURL string) (CatalogPlugin, error) {
	u, err := url.Parse(repositoryURL)
	if err != nil || u.Scheme != "https" || u.Hostname() != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return CatalogPlugin{}, errors.New("enter a https://github.com/owner/repository URL")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || !githubSegment.MatchString(parts[0]) || !githubSegment.MatchString(strings.TrimSuffix(parts[1], ".git")) {
		return CatalogPlugin{}, errors.New("GitHub URL must identify a repository")
	}
	return resolveGitHubPlugin(ctx, "https://api.github.com", parts[0], strings.TrimSuffix(parts[1], ".git"), repositoryURL)
}

var githubSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func resolveGitHubPlugin(ctx context.Context, apiBase, owner, repo, homepage string) (CatalogPlugin, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	base := strings.TrimRight(apiBase, "/") + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	client := secureHTTPClient(15 * time.Second)
	get := func(endpoint string, target any) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "tide-extensions")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("GitHub API HTTP %d for %s", resp.StatusCode, endpoint)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
		if err != nil {
			return err
		}
		if len(body) > 1<<20 {
			return errors.New("GitHub response exceeds 1 MiB")
		}
		return json.Unmarshal(body, target)
	}
	var content struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := get("/contents/"+ManifestName, &content); err != nil {
		return CatalogPlugin{}, err
	}
	if content.Encoding != "base64" {
		return CatalogPlugin{}, errors.New("GitHub manifest is not base64 encoded")
	}
	manifestBytes, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(content.Content, "\n", ""))
	if err != nil {
		return CatalogPlugin{}, err
	}
	manifest, err := ParseManifest(manifestBytes)
	if err != nil {
		return CatalogPlugin{}, err
	}
	var release struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		Assets  []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := get("/releases/latest", &release); err != nil {
		return CatalogPlugin{}, err
	}
	if strings.TrimPrefix(release.TagName, "v") != manifest.Version {
		return CatalogPlugin{}, errors.New("release tag and repository manifest version differ")
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	if _, ok := manifest.Entrypoints[platform]; !ok {
		return CatalogPlugin{}, fmt.Errorf("plugin does not support %s", platform)
	}
	assetName := "tide-plugin-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	var artifact Artifact
	for _, asset := range release.Assets {
		if asset.Name == assetName {
			artifact = Artifact{Platform: platform, URL: asset.URL, SHA256: strings.TrimPrefix(asset.Digest, "sha256:")}
			if !strings.HasPrefix(asset.Digest, "sha256:") {
				return CatalogPlugin{}, errors.New("release asset lacks a SHA-256 digest")
			}
			break
		}
	}
	if artifact.URL == "" {
		return CatalogPlugin{}, fmt.Errorf("release has no %s artifact", assetName)
	}
	p := CatalogPlugin{ID: manifest.ID, Name: manifest.Name, Description: manifest.Description, Author: manifest.Author, License: manifest.License, Homepage: homepage, Permissions: manifest.Permissions, Releases: []CatalogRelease{{Version: manifest.Version, TideRange: manifest.TideRange, APIRange: manifest.APIRange, Changelog: release.Body, Artifacts: []Artifact{artifact}}}}
	if err := (Registry{Version: 1, Plugins: []CatalogPlugin{p}}).Validate(); err != nil {
		return CatalogPlugin{}, err
	}
	return p, nil
}
