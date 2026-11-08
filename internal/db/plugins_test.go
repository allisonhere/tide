package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestPluginMigrationAndStorage(t *testing.T) {
	database, err := openSQLite(filepath.Join(t.TempDir(), "rss.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := database.init(); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := database.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != latestSchemaVersion {
		t.Fatalf("schema version %d", version)
	}
	p := PluginInstallation{ID: "dev.example.demo", Version: "1.0.0", Path: "/tmp/demo", Enabled: true}
	if err := database.SavePlugin(p); err != nil {
		t.Fatal(err)
	}
	if err := database.GrantPluginPermission(p.ID, "storage"); err != nil {
		t.Fatal(err)
	}
	if err := database.PutPluginValue(p.ID, "key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := database.AddPluginExportRoot(p.ID, "/vault"); err != nil {
		t.Fatal(err)
	}
	list, err := database.ListPlugins()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Enabled {
		t.Fatalf("installations: %+v", list)
	}
	if err := database.SetPluginEnabled(p.ID, false); err != nil {
		t.Fatal(err)
	}
	list, err = database.ListPlugins()
	if err != nil || list[0].Enabled {
		t.Fatalf("disable: %+v %v", list, err)
	}
	grants, err := database.ListPluginPermissions(p.ID)
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants: %v %v", grants, err)
	}
	value, err := database.GetPluginValue(p.ID, "key")
	if err != nil || string(value) != "value" {
		t.Fatalf("storage: %q %v", value, err)
	}
	if err := database.RemovePlugin(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.GetPluginValue(p.ID, "key"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("data survived removal: %v", err)
	}
	roots, err := database.ListPluginExportRoots(p.ID)
	if err != nil || len(roots) != 0 {
		t.Fatalf("export roots survived removal: %v %v", roots, err)
	}
	if err := database.migrateSchema(); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
}
