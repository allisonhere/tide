package pluginapi

import "context"

type JobStatus struct {
	Status    string `json:"status"`
	Text      string `json:"text,omitempty"`
	Error     string `json:"error,omitempty"`
	Reference string `json:"reference,omitempty"`
}
type CredentialEntry struct {
	Reference string `json:"reference"`
	Title     string `json:"title"`
	Key       string `json:"key"`
}

func (p *Peer) InvalidateView(ctx context.Context) error {
	return p.Call(ctx, "host/view.invalidate", map[string]any{}, nil)
}
func (p *Peer) StartGeneration(ctx context.Context, prompt string) (string, error) {
	var out struct {
		ID string `json:"job_id"`
	}
	err := p.Call(ctx, "host/ai.start", map[string]string{"prompt": prompt}, &out)
	return out.ID, err
}
func (p *Peer) GenerationStatus(ctx context.Context, id string) (JobStatus, error) {
	var out JobStatus
	err := p.Call(ctx, "host/ai.status", map[string]string{"job_id": id}, &out)
	return out, err
}
func (p *Peer) CancelGeneration(ctx context.Context, id string) error {
	return p.Call(ctx, "host/ai.cancel", map[string]string{"job_id": id}, nil)
}
func (p *Peer) RequestCredential(ctx context.Context, namespace, key, title string) (string, error) {
	var out struct {
		ID string `json:"request_id"`
	}
	err := p.Call(ctx, "host/credentials.request", map[string]string{"namespace": namespace, "key": key, "title": title}, &out)
	return out.ID, err
}
func (p *Peer) CredentialStatus(ctx context.Context, id string) (JobStatus, error) {
	var out JobStatus
	err := p.Call(ctx, "host/credentials.status", map[string]string{"request_id": id}, &out)
	return out, err
}
func (p *Peer) GetCredential(ctx context.Context, reference string) (string, bool, error) {
	var out struct {
		Value string `json:"value"`
		Found bool   `json:"found"`
	}
	err := p.Call(ctx, "host/credentials.get", map[string]string{"reference": reference}, &out)
	return out.Value, out.Found, err
}
func (p *Peer) ListCredentials(ctx context.Context, namespace string) ([]CredentialEntry, error) {
	var out struct {
		Items []CredentialEntry `json:"items"`
	}
	err := p.Call(ctx, "host/credentials.list", map[string]string{"namespace": namespace}, &out)
	return out.Items, err
}
