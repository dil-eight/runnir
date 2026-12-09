package github

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// CLIToken finds a github.com token for the CLI, which never stores one:
// GH_TOKEN, then GITHUB_TOKEN, then what gh holds. source names where it
// came from and is empty when there is none; it is safe to print.
func CLIToken(ctx context.Context, env func(string) string, gh func(ctx context.Context, args ...string) (string, error)) (token, source string) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if value := strings.TrimSpace(env(name)); value != "" {
			return value, name
		}
	}
	if out, err := gh(ctx, "auth", "token", "--hostname", "github.com"); err == nil {
		if value := strings.TrimSpace(out); value != "" {
			return value, "gh"
		}
	}
	return "", ""
}

// RunGh runs the gh on PATH for at most five seconds and returns its
// standard output. Its diagnostics are dropped: they may quote a host.
func RunGh(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", args...).Output()
	return string(out), err
}
