package db

import (
	"database/sql"
	"errors"
	"time"
)

type PluginInstallation struct {
	ID          string
	Version     string
	Path        string
	Enabled     bool
	InstalledAt time.Time
	LastError   string
}

func (db *DB) ListPlugins() ([]PluginInstallation, error) {
	rows, err := db.Query(`SELECT id,version,path,enabled,installed_at,last_error FROM plugin_installations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PluginInstallation
	for rows.Next() {
		var p PluginInstallation
		var enabled, installed int64
		if err := rows.Scan(&p.ID, &p.Version, &p.Path, &enabled, &installed, &p.LastError); err != nil {
			return nil, err
		}
		p.Enabled = enabled != 0
		p.InstalledAt = time.Unix(installed, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}
func (db *DB) SavePlugin(p PluginInstallation) error {
	if p.ID == "" || p.Version == "" || p.Path == "" {
		return errors.New("plugin ID, version and path required")
	}
	if p.InstalledAt.IsZero() {
		p.InstalledAt = time.Now()
	}
	_, err := db.Exec(`INSERT INTO plugin_installations(id,version,path,enabled,installed_at,last_error) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET version=excluded.version,path=excluded.path,enabled=excluded.enabled,installed_at=excluded.installed_at,last_error=excluded.last_error`, p.ID, p.Version, p.Path, p.Enabled, p.InstalledAt.Unix(), p.LastError)
	return err
}

// InstallPlugin atomically swaps the active package record and its reviewed grants.
func (db *DB) InstallPlugin(p PluginInstallation, permissions []string) error {
	if p.ID == "" || p.Version == "" || p.Path == "" {
		return errors.New("plugin ID, version and path required")
	}
	if p.InstalledAt.IsZero() {
		p.InstalledAt = time.Now()
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO plugin_installations(id,version,path,enabled,installed_at,last_error) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET version=excluded.version,path=excluded.path,enabled=excluded.enabled,installed_at=excluded.installed_at,last_error=excluded.last_error`, p.ID, p.Version, p.Path, p.Enabled, p.InstalledAt.Unix(), p.LastError); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM plugin_grants WHERE plugin_id=?`, p.ID); err != nil {
		return err
	}
	for _, permission := range permissions {
		if _, err := tx.Exec(`INSERT INTO plugin_grants(plugin_id,permission) VALUES(?,?)`, p.ID, permission); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (db *DB) SetPluginEnabled(id string, enabled bool) error {
	r, err := db.Exec(`UPDATE plugin_installations SET enabled=? WHERE id=?`, enabled, id)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
func (db *DB) SetPluginError(id, message string) error {
	_, err := db.Exec(`UPDATE plugin_installations SET last_error=? WHERE id=?`, message, id)
	return err
}
func (db *DB) RemovePlugin(id string) error {
	_, err := db.Exec(`DELETE FROM plugin_installations WHERE id=?`, id)
	return err
}
func (db *DB) GrantPluginPermission(id, permission string) error {
	_, err := db.Exec(`INSERT OR IGNORE INTO plugin_grants(plugin_id,permission) VALUES(?,?)`, id, permission)
	return err
}
func (db *DB) RevokePluginPermission(id, permission string) error {
	_, err := db.Exec(`DELETE FROM plugin_grants WHERE plugin_id=? AND permission=?`, id, permission)
	return err
}
func (db *DB) ListPluginPermissions(id string) ([]string, error) {
	rows, err := db.Query(`SELECT permission FROM plugin_grants WHERE plugin_id=? ORDER BY permission`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (db *DB) PutPluginValue(id, key string, value []byte) error {
	if key == "" || len(key) > 256 || len(value) > 1<<20 {
		return errors.New("plugin key/value exceeds bounds")
	}
	_, err := db.Exec(`INSERT INTO plugin_kv(plugin_id,key,value) VALUES(?,?,?) ON CONFLICT(plugin_id,key) DO UPDATE SET value=excluded.value`, id, key, value)
	return err
}
func (db *DB) GetPluginValue(id, key string) ([]byte, error) {
	var value []byte
	err := db.QueryRow(`SELECT value FROM plugin_kv WHERE plugin_id=? AND key=?`, id, key).Scan(&value)
	return value, err
}
func (db *DB) DeletePluginValue(id, key string) error {
	_, err := db.Exec(`DELETE FROM plugin_kv WHERE plugin_id=? AND key=?`, id, key)
	return err
}
func (db *DB) AddPluginExportRoot(id, path string) error {
	_, err := db.Exec(`INSERT OR IGNORE INTO plugin_export_roots(plugin_id,path) VALUES(?,?)`, id, path)
	return err
}
func (db *DB) ListPluginExportRoots(id string) ([]string, error) {
	rows, err := db.Query(`SELECT path FROM plugin_export_roots WHERE plugin_id=? ORDER BY path`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		out = append(out, path)
	}
	return out, rows.Err()
}
func (db *DB) RemovePluginExportRoot(id, path string) error {
	_, err := db.Exec(`DELETE FROM plugin_export_roots WHERE plugin_id=? AND path=?`, id, path)
	return err
}
