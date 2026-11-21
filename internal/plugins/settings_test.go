package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allisonhere/tide/internal/db"
)

type memorySecrets map[string]string

func (s memorySecrets) Get(_ context.Context, id, key string) (string, bool, error) {
	v, ok := s[id+"/"+key]
	return v, ok, nil
}
func (s memorySecrets) Set(_ context.Context, id, key, value string) error {
	s[id+"/"+key] = value
	return nil
}
func (s memorySecrets) Delete(_ context.Context, id, key string) error {
	delete(s, id+"/"+key)
	return nil
}

func settingsFixture(t *testing.T) (*db.DB, SettingsStore) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	m := validManifest()
	m.Configuration = json.RawMessage(`{"fields":[{"key":"interval","title":"Interval","default":"30"},{"key":"token","title":"Token","secret":true}]}`)
	dir := t.TempDir()
	data, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := database.SavePlugin(db.PluginInstallation{ID: m.ID, Version: m.Version, Path: dir}); err != nil {
		t.Fatal(err)
	}
	return database, SettingsStore{DB: database, PluginID: m.ID, Secrets: memorySecrets{}}
}
func TestSettingsIsolationAndCredentials(t *testing.T) {
	database, s := settingsFixture(t)
	ctx := t.Context()
	if value, found, err := s.Get(ctx, "interval", false); err != nil || found || value != "30" {
		t.Fatalf("default: %q %v %v", value, found, err)
	}
	if err := s.Set(ctx, "interval", "15", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "token", "sensitive-test-token", true); err != nil {
		t.Fatal(err)
	}
	// The ordinary storage API and settings table never contain credential bytes.
	if _, err := database.GetPluginValue(s.PluginID, "token"); err == nil {
		t.Fatal("secret in ordinary storage")
	}
	rows, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Value != "15" || rows[1].Value != "" || !rows[1].Configured {
		t.Fatalf("list: %+v", rows)
	}
	var stored string
	if err := database.QueryRow(`SELECT value FROM plugin_settings WHERE plugin_id=? AND key='token'`, s.PluginID).Scan(&stored); err != nil || stored != "" {
		t.Fatal("secret stored in DB")
	}
	if value, found, err := s.Get(ctx, "token", true); err != nil || !found || value != "sensitive-test-token" {
		t.Fatal("secret retrieval failed")
	}
	other := s
	other.PluginID = "dev.other.demo"
	if _, _, err := other.Get(ctx, "token", true); err == nil {
		t.Fatal("cross-plugin secret retrieval")
	}
	if _, _, err := s.Get(ctx, "token", false); err == nil {
		t.Fatal("secret exposed as setting")
	}
	if err := s.Set(ctx, "token", "oops", false); err == nil {
		t.Fatal("public write of secret")
	}
	if err := s.Set(ctx, "undeclared", "x", false); err == nil {
		t.Fatal("undeclared key accepted")
	}
	if err := s.Set(ctx, "interval", "\x1b", false); err == nil {
		t.Fatal("unsafe value accepted")
	}
	if err := s.ClearSecrets(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(ctx, "token", true); !errors.Is(err, ErrSecretUnavailable) {
		t.Fatal("missing credential did not fail closed")
	}
	if err := s.Set(ctx, "token", "", true); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.Get(ctx, "token", true); err != nil || found {
		t.Fatal("credential not cleared")
	}
	if err := database.RemovePlugin(s.PluginID); err != nil {
		t.Fatal(err)
	}
	var count int
	database.QueryRow(`SELECT count(*) FROM plugin_settings`).Scan(&count)
	if count != 0 {
		t.Fatal("settings survived uninstall")
	}
}
func TestConfigurationSchemaValidation(t *testing.T) {
	for _, raw := range []string{`{"fields":[{"key":"bad.key","title":"Bad"}]}`, `{"fields":[{"key":"token","title":"Token","secret":true,"default":"leak"}]}`, `{"fields":[{"key":"x","title":"X"},{"key":"x","title":"Y"}]}`, `{"fields":[{"key":"x","title":"\u001b"}]}`, `{"unsupported":true}`} {
		m := validManifest()
		m.Configuration = json.RawMessage(raw)
		if err := m.Validate(); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
func TestHostConfigurationPermissions(t *testing.T) {
	database, s := settingsFixture(t)
	h := Host{DB: database, PluginID: s.PluginID, Secrets: s.Secrets}
	for _, spec := range []struct{ method, permission, raw string }{{"host/settings.get", "settings.read", `{"key":"interval"}`}, {"host/settings.set", "settings.write", `{"key":"interval","setting":"10"}`}, {"host/secrets.get", "secrets.read", `{"key":"token"}`}} {
		if _, err := h.Handler(t.Context(), spec.method, json.RawMessage(spec.raw)); err == nil || err.Code != -32001 {
			t.Fatal("missing permission check")
		}
		if err := database.GrantPluginPermission(s.PluginID, spec.permission); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Handler(t.Context(), spec.method, json.RawMessage(spec.raw)); err != nil {
			t.Fatalf("granted method %s: %v", spec.method, err)
		}
	}
	result, err := h.Handler(t.Context(), "host/settings.get", json.RawMessage(`{"key":"token"}`))
	if err == nil || result != nil {
		t.Fatal("credential exposed through settings")
	}
	if err := s.Set(t.Context(), "token", "sensitive-test-token", true); err != nil {
		t.Fatal(err)
	}
	s.Secrets = nil
	h.Secrets = nil
	_, rpcErr := h.Handler(t.Context(), "host/secrets.get", json.RawMessage(`{"key":"token"}`))
	if rpcErr == nil || strings.Contains(rpcErr.Message, "sensitive-test-token") {
		t.Fatal("unsafe credential failure")
	}
}
func TestSecretAccessSuppressesDiagnostics(t *testing.T) {
	b := &diagnosticBuffer{suppressed: true}
	secret := "never-log-this"
	if n, err := b.Write([]byte(secret)); err != nil || n != len(secret) {
		t.Fatal("suppressed writer failed")
	}
	if len(b.data) != 0 || strings.Contains(b.String(), secret) {
		t.Fatal("credential reached diagnostics")
	}
}
