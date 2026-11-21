package plugins

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOSSecretsKeepsCredentialOffCommandLineAndErrors(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Secret Service backend is Linux-only")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "secret-tool")
	script := `#!/bin/sh
case "$*" in *fixture-private-token*) exit 9;; esac
case "$1" in
store) IFS= read -r value || :; [ "$value" = fixture-private-token ] || exit 8;;
lookup) printf 'fixture-private-token\n';;
clear) exit 0;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	store := OSSecrets{}
	ctx := t.Context()
	if err := store.Set(ctx, "dev.example.demo", "token", "fixture-private-token"); err != nil {
		t.Fatal(err)
	}
	if value, found, err := store.Get(ctx, "dev.example.demo", "token"); err != nil || !found || value != "fixture-private-token" {
		t.Fatalf("lookup failed: found=%v err=%v", found, err)
	}
	if err := store.Delete(ctx, "dev.example.demo", "token"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '%05000d' 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Get(ctx, "dev.example.demo", "token"); err == nil {
		t.Fatal("accepted oversized credential")
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'fixture-private-token' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Get(ctx, "dev.example.demo", "token"); err == nil || strings.Contains(err.Error(), "fixture-private-token") {
		t.Fatal("backend error leaked credential")
	}
}
