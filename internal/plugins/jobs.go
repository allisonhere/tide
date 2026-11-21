package plugins

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/allisonhere/tide/internal/db"
)

type CredentialPrompt struct{ RequestID, Namespace, Key, Title string }
type JobResult struct {
	Status    string `json:"status"`
	Text      string `json:"text,omitempty"`
	Error     string `json:"error,omitempty"`
	Reference string `json:"reference,omitempty"`
}
type hostJob struct {
	Result  JobResult
	Created time.Time
	Prompt  *CredentialPrompt
	Cancel  context.CancelFunc
	Saving  bool
}

// HostJobs is per process: stop/restart cancels AI work and discards pending
// prompts. API responses contain generic failures rather than provider errors.
type HostJobs struct {
	mu       sync.Mutex
	jobs     map[string]*hostJob
	ctx      context.Context
	generate func(context.Context, string) (string, error)
	aiSlots  chan struct{}
}

func NewHostJobs(ctx context.Context, generate func(context.Context, string) (string, error)) *HostJobs {
	return &HostJobs{ctx: ctx, generate: generate, jobs: map[string]*hostJob{}, aiSlots: make(chan struct{}, 2)}
}
func (j *HostJobs) create(prompt *CredentialPrompt) (string, error) {
	if j == nil {
		return "", errors.New("job service unavailable")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for id, job := range j.jobs {
		if time.Since(job.Created) > 10*time.Minute {
			delete(j.jobs, id)
		}
	}
	if len(j.jobs) >= 64 {
		return "", errors.New("too many pending jobs")
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", errors.New("job service unavailable")
	}
	id := hex.EncodeToString(token[:])
	j.jobs[id] = &hostJob{Result: JobResult{Status: "pending"}, Created: time.Now(), Prompt: prompt}
	return id, nil
}
func (j *HostJobs) Status(id string) (JobResult, error) {
	if j == nil {
		return JobResult{}, errors.New("job service unavailable")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	job := j.jobs[id]
	if job == nil {
		return JobResult{}, errors.New("unknown job")
	}
	if job.Result.Status == "pending" && (j.ctx.Err() != nil || time.Since(job.Created) > 10*time.Minute) {
		job.Result = JobResult{Status: "cancelled"}
	}
	return job.Result, nil
}
func (j *HostJobs) finish(id string, result JobResult) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if job := j.jobs[id]; job != nil && job.Result.Status == "pending" {
		job.Result = result
	}
}
func (j *HostJobs) StartAI(prompt string) (string, error) {
	if j == nil || j.generate == nil {
		return "", errors.New("AI generation unavailable")
	}
	if prompt == "" || len(prompt) > 64<<10 {
		return "", errors.New("invalid AI prompt")
	}
	select {
	case j.aiSlots <- struct{}{}:
	default:
		return "", errors.New("AI service busy")
	}
	id, err := j.create(nil)
	if err != nil {
		<-j.aiSlots
		return "", err
	}
	ctx, cancel := context.WithTimeout(j.ctx, 30*time.Second)
	j.mu.Lock()
	j.jobs[id].Cancel = cancel
	j.mu.Unlock()
	go func() {
		defer cancel()
		defer func() { <-j.aiSlots }()
		text, err := j.generate(ctx, prompt)
		result := JobResult{Status: "completed", Text: text}
		if err != nil || len(text) > 128<<10 {
			result = JobResult{Status: "error", Error: "AI generation failed; use the structured briefing or check Tide AI settings."}
		}
		j.finish(id, result)
	}()
	return id, nil
}
func credentialReference(namespace, key string) string { return namespace + ":" + key }
func (h Host) credentialAllowed(namespace, key string) bool {
	if !settingKey.MatchString(namespace) || !settingKey.MatchString(key) {
		return false
	}
	var path string
	if h.DB.QueryRow(`SELECT path FROM plugin_installations WHERE id=?`, h.PluginID).Scan(&path) != nil {
		return false
	}
	m, err := ReadManifest(path)
	if err != nil || m.ID != h.PluginID {
		return false
	}
	for _, allowed := range m.CredentialNamespaces {
		if allowed == namespace {
			return true
		}
	}
	return false
}
func (h Host) handleJobs(ctx context.Context, method string, raw json.RawMessage) (any, *RPCError) {
	var p struct{ Prompt, JobID, RequestID, Namespace, Key, Title, Reference string }
	// JSON's case-insensitive names do not cover snake_case.
	var wire struct {
		Prompt    string `json:"prompt"`
		JobID     string `json:"job_id"`
		RequestID string `json:"request_id"`
		Namespace string `json:"namespace"`
		Key       string `json:"key"`
		Title     string `json:"title"`
		Reference string `json:"reference"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return nil, &RPCError{Code: -32602, Message: "invalid job parameters"}
	}
	p.Prompt = wire.Prompt
	p.JobID = wire.JobID
	p.RequestID = wire.RequestID
	p.Namespace = wire.Namespace
	p.Key = wire.Key
	p.Title = wire.Title
	p.Reference = wire.Reference
	fail := func(message string) (any, *RPCError) { return nil, &RPCError{Code: -32602, Message: message} }
	switch method {
	case "host/view.invalidate":
		if h.Invalidate == nil {
			return fail("view unavailable")
		}
		return nil, hostError(h.Invalidate(ctx))
	case "host/ai.start":
		id, err := h.Jobs.StartAI(p.Prompt)
		if err != nil {
			return fail(err.Error())
		}
		return map[string]string{"job_id": id}, nil
	case "host/ai.cancel":
		j := h.Jobs
		if j == nil {
			return fail("job service unavailable")
		}
		j.mu.Lock()
		job := j.jobs[p.JobID]
		if job != nil && job.Cancel != nil && job.Result.Status == "pending" {
			job.Cancel()
			job.Result = JobResult{Status: "cancelled"}
		}
		j.mu.Unlock()
		return nil, nil
	case "host/ai.status", "host/credentials.status":
		id := p.JobID
		if p.RequestID != "" {
			id = p.RequestID
		}
		if h.Jobs == nil {
			return fail("unknown job")
		}
		h.Jobs.mu.Lock()
		job := h.Jobs.jobs[id]
		correctKind := job != nil && ((method == "host/credentials.status" && job.Prompt != nil) || (method == "host/ai.status" && job.Prompt == nil))
		h.Jobs.mu.Unlock()
		if !correctKind {
			return fail("unknown job")
		}
		result, err := h.Jobs.Status(id)
		if err != nil {
			return fail("unknown job")
		}
		return result, nil
	case "host/credentials.request":
		if !h.credentialAllowed(p.Namespace, p.Key) || p.Title == "" || len(p.Title) > 128 || !safeUIString(p.Title) || strings.Contains(p.Title, "\n") {
			return fail("invalid credential request")
		}
		if h.RequestCredential == nil {
			return fail("credential input unavailable")
		}
		prompt := CredentialPrompt{Namespace: p.Namespace, Key: p.Key, Title: p.Title}
		id, err := h.Jobs.create(&prompt)
		if err != nil {
			return fail(err.Error())
		}
		prompt.RequestID = id
		if err := h.RequestCredential(ctx, prompt); err != nil {
			h.Jobs.finish(id, JobResult{Status: "error", Error: "Credential input unavailable"})
			return fail("credential input unavailable")
		}
		return map[string]string{"request_id": id, "job_id": id}, nil
	case "host/credentials.get":
		if p.Reference != "" {
			parts := strings.SplitN(p.Reference, ":", 2)
			if len(parts) != 2 {
				return fail("invalid credential reference")
			}
			p.Namespace, p.Key = parts[0], parts[1]
		}
		if !h.credentialAllowed(p.Namespace, p.Key) {
			return fail("undeclared credential namespace")
		}
		key := "credential/" + credentialReference(p.Namespace, p.Key)
		var marker int
		err := h.DB.QueryRow(`SELECT secret FROM plugin_settings WHERE plugin_id=? AND key=? AND secret=1`, h.PluginID, key).Scan(&marker)
		if errors.Is(err, sql.ErrNoRows) {
			return map[string]any{"found": false, "value": ""}, nil
		}
		if err != nil {
			return nil, hostError(err)
		}
		if h.Secrets == nil {
			return fail("credential store unavailable")
		}
		value, found, err := h.Secrets.Get(ctx, h.PluginID, key)
		if err != nil || !found {
			return fail("credential store unavailable")
		}
		return map[string]any{"found": true, "value": value}, nil
	case "host/credentials.list":
		if !h.credentialAllowed(p.Namespace, "probe") {
			return fail("undeclared credential namespace")
		}
		rows, err := h.DB.Query(`SELECT key FROM plugin_settings WHERE plugin_id=? AND secret=1 ORDER BY key`, h.PluginID)
		if err != nil {
			return nil, hostError(err)
		}
		var refs []string
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				rows.Close()
				return nil, hostError(err)
			}
			if strings.HasPrefix(key, "credential/"+p.Namespace+":") {
				refs = append(refs, strings.TrimPrefix(key, "credential/"))
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, hostError(err)
		}
		items := make([]map[string]string, 0, len(refs))
		for _, ref := range refs {
			title := ref
			if value, err := h.DB.GetPluginValue(h.PluginID, "__credential_title/"+ref); err == nil {
				title = string(value)
			}
			parts := strings.SplitN(ref, ":", 2)
			items = append(items, map[string]string{"reference": ref, "title": title, "key": parts[1]})
		}
		return map[string]any{"items": items}, nil
	}
	return fail("unknown operation")
}

// CompleteCredential is called only by Tide's masked input form.
func (j *HostJobs) CompleteCredential(ctx context.Context, database *db.DB, secrets SecretStore, pluginID, id, value string, cancelled bool) error {
	if j == nil {
		return errors.New("credential request expired")
	}
	j.mu.Lock()
	job := j.jobs[id]
	if job == nil || job.Prompt == nil || job.Result.Status != "pending" || job.Saving || time.Since(job.Created) > 10*time.Minute || j.ctx.Err() != nil {
		j.mu.Unlock()
		return errors.New("credential request expired")
	}
	prompt := *job.Prompt
	if !cancelled {
		job.Saving = true
	}
	j.mu.Unlock()
	if !cancelled {
		defer func() {
			j.mu.Lock()
			if current := j.jobs[id]; current != nil {
				current.Saving = false
			}
			j.mu.Unlock()
		}()
	}
	operationCtx, cancelOperation := context.WithCancel(ctx)
	stop := context.AfterFunc(j.ctx, cancelOperation)
	defer func() { stop(); cancelOperation() }()
	ctx = operationCtx
	if cancelled {
		j.finish(id, JobResult{Status: "cancelled"})
		return nil
	}
	if value == "" || len(value) > 4096 || !safeUIString(value) || strings.ContainsAny(value, "\r\n") {
		return errors.New("enter a single-line credential")
	}
	if secrets == nil {
		return ErrSecretUnavailable
	}
	ref := credentialReference(prompt.Namespace, prompt.Key)
	key := "credential/" + ref
	// Persist the cleanup marker before contacting the external store, so a
	// subsequent database failure cannot orphan an untracked credential.
	if _, err := database.Exec(`INSERT INTO plugin_settings(plugin_id,key,value,secret) VALUES(?,?,?,1) ON CONFLICT(plugin_id,key,secret) DO NOTHING`, pluginID, key, ""); err != nil {
		return err
	}
	if err := secrets.Set(ctx, pluginID, key, value); err != nil {
		return ErrSecretUnavailable
	}
	if err := database.PutPluginValue(pluginID, "__credential_title/"+ref, []byte(prompt.Title)); err != nil {
		return err
	}
	j.finish(id, JobResult{Status: "completed", Reference: ref})
	return nil
}
