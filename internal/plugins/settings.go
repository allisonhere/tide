package plugins

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/allisonhere/tide/internal/db"
)

var settingKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type SettingField struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Secret  bool   `json:"secret,omitempty"`
	Default string `json:"default,omitempty"`
}
type Configuration struct {
	Fields []SettingField `json:"fields"`
}

func (m Manifest) Settings() ([]SettingField, error) {
	if len(m.Configuration) == 0 || string(m.Configuration) == "null" {
		return nil, nil
	}
	var c Configuration
	dec := json.NewDecoder(strings.NewReader(string(m.Configuration)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, errors.New("invalid configuration schema")
	}
	if len(c.Fields) > 32 {
		return nil, errors.New("too many settings")
	}
	seen := map[string]bool{}
	for _, f := range c.Fields {
		if !settingKey.MatchString(f.Key) || seen[f.Key] || f.Title == "" || len(f.Title) > 80 || !safeUIString(f.Title) || strings.Contains(f.Title, "\n") || len(f.Default) > 4096 || strings.ContainsAny(f.Default, "\r\n") || !safeUIString(f.Default) || (f.Secret && f.Default != "") {
			return nil, errors.New("invalid configuration field")
		}
		seen[f.Key] = true
	}
	return c.Fields, nil
}

// SettingsStore keeps public values in SQLite and credentials in the OS store.
// Secret values are never returned to the manager's settings list.
type SettingsStore struct {
	DB       *db.DB
	PluginID string
	Secrets  SecretStore
}
type SettingValue struct {
	Field      SettingField
	Value      string
	Configured bool
}

func (s SettingsStore) fields() ([]SettingField, error) {
	var path string
	if err := s.DB.QueryRow(`SELECT path FROM plugin_installations WHERE id=?`, s.PluginID).Scan(&path); err != nil {
		return nil, err
	}
	m, err := ReadManifest(path)
	if err != nil {
		return nil, err
	}
	if m.ID != s.PluginID {
		return nil, errors.New("plugin identity mismatch")
	}
	return m.Settings()
}
func (s SettingsStore) field(key string, secret bool) (SettingField, error) {
	fields, err := s.fields()
	if err != nil {
		return SettingField{}, err
	}
	for _, f := range fields {
		if f.Key == key && f.Secret == secret {
			return f, nil
		}
	}
	return SettingField{}, errors.New("unknown setting")
}
func (s SettingsStore) Get(ctx context.Context, key string, secret bool) (string, bool, error) {
	f, err := s.field(key, secret)
	if err != nil {
		return "", false, err
	}
	if secret {
		var marker int
		err := s.DB.QueryRow(`SELECT secret FROM plugin_settings WHERE plugin_id=? AND key=? AND secret=1`, s.PluginID, key).Scan(&marker)
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		if s.Secrets == nil {
			return "", false, ErrSecretUnavailable
		}
		value, found, err := s.Secrets.Get(ctx, s.PluginID, key)
		if err != nil || !found {
			return "", false, ErrSecretUnavailable
		}
		return value, true, nil
	}
	var value string
	err = s.DB.QueryRow(`SELECT value FROM plugin_settings WHERE plugin_id=? AND key=? AND secret=0`, s.PluginID, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return f.Default, false, nil
	}
	return value, err == nil, err
}
func (s SettingsStore) List() ([]SettingValue, error) {
	fields, err := s.fields()
	if err != nil {
		return nil, err
	}
	out := make([]SettingValue, 0, len(fields))
	for _, f := range fields {
		v := SettingValue{Field: f, Value: f.Default}
		var value string
		err := s.DB.QueryRow(`SELECT value FROM plugin_settings WHERE plugin_id=? AND key=? AND secret=?`, s.PluginID, f.Key, f.Secret).Scan(&value)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		v.Configured = err == nil
		if !f.Secret && err == nil {
			v.Value = value
		}
		out = append(out, v)
	}
	return out, nil
}
func (s SettingsStore) Set(ctx context.Context, key, value string, secret bool) error {
	if _, err := s.field(key, secret); err != nil {
		return err
	}
	if len(value) > 4096 || !safeUIString(value) || strings.ContainsAny(value, "\r\n") {
		return errors.New("invalid setting value")
	}
	stored := value
	if secret {
		if s.Secrets == nil {
			return ErrSecretUnavailable
		}
		if value == "" {
			if err := s.Secrets.Delete(ctx, s.PluginID, key); err != nil {
				return err
			}
			_, err := s.DB.Exec(`DELETE FROM plugin_settings WHERE plugin_id=? AND key=? AND secret=1`, s.PluginID, key)
			return err
		}
		if err := s.Secrets.Set(ctx, s.PluginID, key, value); err != nil {
			return err
		}
		stored = ""
	}
	_, err := s.DB.Exec(`INSERT INTO plugin_settings(plugin_id,key,value,secret) VALUES(?,?,?,?) ON CONFLICT(plugin_id,key,secret) DO UPDATE SET value=excluded.value`, s.PluginID, key, stored, secret)
	return err
}

// ClearSecrets removes every tracked credential, including fields removed by updates.
func (s SettingsStore) ClearSecrets(ctx context.Context) error {
	rows, err := s.DB.Query(`SELECT key FROM plugin_settings WHERE plugin_id=? AND secret=1`, s.PluginID)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, key := range keys {
		if s.Secrets == nil {
			return ErrSecretUnavailable
		}
		if err := s.Secrets.Delete(ctx, s.PluginID, key); err != nil {
			return err
		}
	}
	return nil
}
