package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

// localTools are the tools a background Core answers.
var localTools = map[string]bool{
	mcptools.ListLocalRuns: true, mcptools.GetLocalRun: true, mcptools.StartLocalRun: true, mcptools.StopLocalRun: true,
}

// backgroundLog is the background Core's log in the data folder: the
// tools' lines, which never hold a value.
const backgroundLog = "cli-core.log"

// backgroundError is a sentence about the background Core.
type backgroundError string

func (e backgroundError) Error() string { return string(e) }

// startBackground starts `runnir serve --headless` as a process of its
// own, which outlives this command, and waits for its socket.
func startBackground(ctx context.Context, settings Settings) error {
	spawn := settings.Spawn
	if spawn == nil {
		spawn = spawnServe
	}
	log := filepath.Join(settings.DataDir, backgroundLog)
	if err := spawn(settings.DataDir); err != nil {
		return backgroundError("the background Core could not start: " + err.Error())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if listens(settings.DataDir, server.CLISocketName) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return backgroundError("the background Core did not start; its log is " + log)
}

// tokenVariables hold GitHub tokens. The background Core outlives the
// command that read one, so it gets none (AGENTS.md: a token lives for the
// length of one command).
var tokenVariables = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}

// withoutTokens is env without the variables that hold GitHub tokens.
func withoutTokens(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.ContainsFunc(tokenVariables, func(token string) bool { return strings.EqualFold(name, token) }) {
			out = append(out, entry)
		}
	}
	return out
}

func spawnServe(dataDir string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dataDir, backgroundLog), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(executable, "serve", "--headless", "--data-dir", dataDir)
	cmd.Env = withoutTokens(os.Environ())
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
