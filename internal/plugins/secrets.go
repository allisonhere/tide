package plugins

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

var ErrSecretUnavailable = errors.New("OS credential store unavailable; Linux requires secret-tool and an unlocked Secret Service")

type SecretStore interface {
	Get(context.Context, string, string) (string, bool, error)
	Set(context.Context, string, string, string) error
	Delete(context.Context, string, string) error
}

// OSSecrets uses Secret Service without putting credentials in arguments or errors.
// Unsupported platforms fail closed rather than storing plaintext.
type OSSecrets struct{}

// Keep backend output bounded even if an externally created entry is oversized.
type credentialOutput struct {
	data     []byte
	overflow bool
}

func (b *credentialOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := 4097 - len(b.data)
	if len(p) > remaining {
		b.overflow = true
		p = p[:remaining]
	}
	b.data = append(b.data, p...)
	return n, nil
}

func secretCommand(ctx context.Context, action, id, key, value string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", ErrSecretUnavailable
	}
	args := []string{action}
	if action == "store" {
		args = append(args, "--label=Tide plugin credential")
	}
	args = append(args, "application", "tide", "plugin", id, "key", key)
	cmd := exec.CommandContext(ctx, "secret-tool", args...)
	if action == "store" {
		cmd.Stdin = strings.NewReader(value)
	}
	var out, stderr credentialOutput
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		if (action == "lookup" || action == "clear") && errors.As(err, &exit) && exit.ExitCode() == 1 && len(stderr.data) == 0 && !out.overflow {
			return "", nil
		}
		return "", ErrSecretUnavailable
	}
	if out.overflow {
		return "", ErrSecretUnavailable
	}
	result := strings.TrimSuffix(string(out.data), "\n")
	if len(result) > 4096 || !safeUIString(result) || strings.ContainsAny(result, "\r\n") {
		return "", ErrSecretUnavailable
	}
	return result, nil
}
func (OSSecrets) Get(ctx context.Context, id, key string) (string, bool, error) {
	v, err := secretCommand(ctx, "lookup", id, key, "")
	return v, v != "", err
}
func (OSSecrets) Set(ctx context.Context, id, key, value string) error {
	_, err := secretCommand(ctx, "store", id, key, value)
	return err
}
func (OSSecrets) Delete(ctx context.Context, id, key string) error {
	_, err := secretCommand(ctx, "clear", id, key, "")
	return err
}
