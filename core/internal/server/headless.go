package server

import (
	"context"
	"io"
	"time"

	"runnir/core/internal/mcptools"
)

// CLISocketName is the socket the `runnir local` commands reach a
// background Core on, in the data folder.
const CLISocketName = "cli.sock"

// LocalRunGoing reports a local run that is queued or running.
func (s *Standalone) LocalRunGoing() bool {
	return s.parts.executions.Running()+s.parts.executions.Queued() > 0
}

// ServeHeadless runs a standalone Core that answers the tools on
// DataDir/cli.sock, for local runs that outlive the command that started
// them (docs/superpowers/specs/2026-12-08-standalone-cli-design.md). It
// returns when ctx ends, when its last run has been over for linger, or
// when no run started within idle; a call that is being answered and a run
// that goes keep it. ErrAlreadyRunning: another Core serves the socket.
func ServeHeadless(ctx context.Context, options Options, app func(*Standalone) mcptools.App, idle, linger time.Duration, log io.Writer) error {
	core, err := NewStandalone(options)
	if err != nil {
		return err
	}
	defer core.Close()
	served, ok := startBridge(options.DataDir, CLISocketName, core.Tools(app(core), log), log)
	if !ok {
		return ErrAlreadyRunning
	}
	defer served.stop()
	tick := time.NewTicker(min(idle, linger, time.Second) / 2)
	defer tick.Stop()
	deadline := time.Now().Add(idle)
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			switch {
			case core.LocalRunGoing():
				deadline = now.Add(linger)
			case served.busy():
				// A start that is being planned, or a reader that waits.
			case now.After(deadline):
				return nil
			}
		}
	}
}
