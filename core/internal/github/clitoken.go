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

// EnterpriseToken finds a token for an Enterprise server's host as gh
// does: GH_ENTERPRISE_TOKEN, GITHUB_ENTERPRISE_TOKEN, then gh's own. As
// with gh, a token from the environment goes only to a host known as
// GitHub: known (the Runnir app added the server), GH_HOST, or a host gh
// is signed in to; any other origin may not be GitHub at all.
func EnterpriseToken(ctx context.Context, env func(string) string, gh func(ctx context.Context, args ...string) (string, error), host string, known bool) (token, source string) {
	fromGh := ""
	if out, err := gh(ctx, "auth", "token", "--hostname", host); err == nil {
		fromGh = strings.TrimSpace(out)
	}
	if known || fromGh != "" || strings.EqualFold(strings.TrimSpace(env("GH_HOST")), host) {
		for _, name := range []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
			if value := strings.TrimSpace(env(name)); value != "" {
				return value, name
			}
		}
	}
	if fromGh != "" {
		return fromGh, "gh"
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
