package pluginapi

import "context"

// GetSetting returns a declared public setting or its manifest default.
// found indicates a saved override rather than a default.
func (p *Peer) GetSetting(ctx context.Context, key string) (value string, found bool, err error) {
	return p.getConfiguration(ctx, "host/settings.get", key)
}

// GetSecret returns a declared credential scoped to this plugin. Never log it.
func (p *Peer) GetSecret(ctx context.Context, key string) (value string, found bool, err error) {
	return p.getConfiguration(ctx, "host/secrets.get", key)
}
func (p *Peer) getConfiguration(ctx context.Context, method, key string) (string, bool, error) {
	var out struct {
		Value string `json:"value"`
		Found bool   `json:"found"`
	}
	err := p.Call(ctx, method, map[string]string{"key": key}, &out)
	return out.Value, out.Found, err
}
func (p *Peer) SetSetting(ctx context.Context, key, value string) error {
	return p.Call(ctx, "host/settings.set", map[string]string{"key": key, "setting": value}, nil)
}
