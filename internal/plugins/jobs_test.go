package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIJobsReturnImmediatelyAndCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 2)
	jobs := NewHostJobs(ctx, func(ctx context.Context, _ string) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		return "", errors.New("private-provider-key")
	})
	before := time.Now()
	first, err := jobs.StartAI("Write a briefing")
	if err != nil || time.Since(before) > time.Second {
		t.Fatal("AI start blocked")
	}
	<-started
	second, err := jobs.StartAI("Other job")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := jobs.StartAI("too many"); err == nil {
		t.Fatal("unbounded AI concurrency")
	}
	if status, err := jobs.Status(first); err != nil || status.Status != "pending" {
		t.Fatal("pending job missing")
	}
	host := Host{Jobs: jobs}
	if _, err := host.handleJobs(t.Context(), "host/ai.cancel", json.RawMessage(`{"job_id":"`+first+`"}`)); err != nil {
		t.Fatal(err)
	}
	if status, _ := jobs.Status(first); status.Status != "cancelled" {
		t.Fatal("cancel failed")
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for {
		status, _ := jobs.Status(second)
		if status.Status != "pending" {
			if strings.Contains(status.Error, "private-provider-key") {
				t.Fatal("provider secret leaked")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("shutdown did not cancel job")
		}
		time.Sleep(time.Millisecond)
	}
}
func TestCredentialPromptIsolationAndSecretStorage(t *testing.T) {
	database, store := settingsFixture(t)
	var path string
	database.QueryRow(`SELECT path FROM plugin_installations WHERE id=?`, store.PluginID).Scan(&path)
	manifest, err := ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	manifest.CredentialNamespaces = []string{"calendar"}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(path, ManifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	jobs := NewHostJobs(t.Context(), nil)
	prompts := make(chan CredentialPrompt, 1)
	host := Host{DB: database, PluginID: store.PluginID, Secrets: store.Secrets, Jobs: jobs, RequestCredential: func(_ context.Context, p CredentialPrompt) error { prompts <- p; return nil }}
	raw := json.RawMessage(`{"namespace":"calendar","key":"work","title":"Work calendar"}`)
	if _, err := host.Handler(t.Context(), "host/credentials.request", raw); err == nil || err.Code != -32001 {
		t.Fatal("request bypassed permission")
	}
	for _, grant := range []string{"credentials.request", "credentials.read"} {
		if err := database.GrantPluginPermission(store.PluginID, grant); err != nil {
			t.Fatal(err)
		}
	}
	result, rpcErr := host.Handler(t.Context(), "host/credentials.request", raw)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	request := result.(map[string]string)["request_id"]
	prompt := <-prompts
	if prompt.RequestID != request {
		t.Fatal("wrong prompt")
	}
	secret := "https://private.invalid/calendar-token"
	if err := jobs.CompleteCredential(t.Context(), database, store.Secrets, store.PluginID, request, secret, false); err != nil {
		t.Fatal(err)
	}
	status, _ := jobs.Status(request)
	if status.Status != "completed" || status.Reference != "calendar:work" {
		t.Fatalf("completion: %+v", status)
	}
	list, err2 := host.Handler(t.Context(), "host/credentials.list", json.RawMessage(`{"namespace":"calendar"}`))
	if err2 != nil {
		t.Fatal(err2)
	}
	encoded, _ := json.Marshal(list)
	if strings.Contains(string(encoded), secret) {
		t.Fatal("secret exposed in metadata")
	}
	var stored string
	if err := database.QueryRow(`SELECT value FROM plugin_settings WHERE plugin_id=? AND key=?`, store.PluginID, "credential/calendar:work").Scan(&stored); err != nil || stored != "" {
		t.Fatal("secret in DB")
	}
	got, err3 := host.Handler(t.Context(), "host/credentials.get", json.RawMessage(`{"reference":"calendar:work"}`))
	if err3 != nil || got.(map[string]any)["value"] != secret {
		t.Fatal("credential get failed")
	}
	if _, err := host.Handler(t.Context(), "host/credentials.get", json.RawMessage(`{"reference":"other:work"}`)); err == nil {
		t.Fatal("undeclared namespace exposed")
	}
	if err := jobs.CompleteCredential(t.Context(), database, store.Secrets, store.PluginID, request, "overwrite", false); err == nil {
		t.Fatal("completed prompt replayed")
	}
	if err := store.ClearSecrets(t.Context()); err != nil {
		t.Fatal(err)
	}
	if value, found, _ := store.Secrets.Get(t.Context(), store.PluginID, "credential/calendar:work"); found || value != "" {
		t.Fatal("credential survived cleanup")
	}
}

type blockedCredentialStore struct {
	started chan struct{}
	release chan struct{}
	memorySecrets
}

func (s *blockedCredentialStore) Set(ctx context.Context, id, key, value string) error {
	s.started <- struct{}{}
	select {
	case <-s.release:
		return s.memorySecrets.Set(ctx, id, key, value)
	case <-ctx.Done():
		return ctx.Err()
	}
}
func TestCredentialCompletionCannotRaceOrReplay(t *testing.T) {
	database, store := settingsFixture(t)
	jobs := NewHostJobs(t.Context(), nil)
	id, err := jobs.create(&CredentialPrompt{Namespace: "calendar", Key: "work", Title: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	backend := &blockedCredentialStore{started: make(chan struct{}, 1), release: make(chan struct{}), memorySecrets: memorySecrets{}}
	done := make(chan error, 1)
	go func() {
		done <- jobs.CompleteCredential(t.Context(), database, backend, store.PluginID, id, "first", false)
	}()
	<-backend.started
	if err := jobs.CompleteCredential(t.Context(), database, backend, store.PluginID, id, "second", false); err == nil {
		t.Fatal("concurrent completion accepted")
	}
	if err := jobs.CompleteCredential(t.Context(), database, backend, store.PluginID, id, "", true); err == nil {
		t.Fatal("cancellation raced an in-flight credential save")
	}
	close(backend.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	value, _, _ := backend.Get(t.Context(), store.PluginID, "credential/calendar:work")
	if value != "first" {
		t.Fatal("credential changed by replay")
	}
}
func TestJobStatusRespectsCapabilityTypeAndTerminalCancel(t *testing.T) {
	jobs := NewHostJobs(t.Context(), func(context.Context, string) (string, error) { return "complete", nil })
	id, err := jobs.StartAI("prompt")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		status, _ := jobs.Status(id)
		if status.Status == "completed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("job not complete")
		}
		time.Sleep(time.Millisecond)
	}
	host := Host{Jobs: jobs}
	if _, err := host.handleJobs(t.Context(), "host/credentials.status", json.RawMessage(`{"request_id":"`+id+`"}`)); err == nil {
		t.Fatal("credentials capability read AI job result")
	}
	if _, err := host.handleJobs(t.Context(), "host/ai.cancel", json.RawMessage(`{"job_id":"`+id+`"}`)); err != nil {
		t.Fatal(err)
	}
	status, _ := jobs.Status(id)
	if status.Status != "completed" {
		t.Fatal("cancellation overwrote completed output")
	}
}
