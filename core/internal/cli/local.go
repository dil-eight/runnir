package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/values"
)

// startArguments turns `local start`'s own flags into the tool's
// arguments: the workflows named, and the values read from files and the
// environment. An error is a usage error and never holds a value.
func startArguments(parsed Parsed, env func(string) string, readFile func(string) ([]byte, error)) (map[string]any, error) {
	out := parsed.Arguments
	var workflows []any
	for _, text := range parsed.Own["workflow"] {
		name, jobs, _ := strings.Cut(text, ":")
		if strings.TrimSpace(name) == "" {
			return nil, UsageError("--workflow takes NAME or NAME:JOB,JOB.")
		}
		entry := map[string]any{"workflow": name}
		if jobs != "" {
			entry["jobs"] = strings.Split(jobs, ",")
		}
		workflows = append(workflows, entry)
	}
	if workflows != nil {
		out["workflows"] = workflows
	}
	sources := values.Sources{SecretFiles: parsed.Own["secret-file"], VarFiles: parsed.Own["var-file"],
		SecretNames: parsed.Own["secret"], Vars: parsed.Own["var"]}
	secrets, variables, err := sources.Given(env, readFile)
	var problem values.Problem
	if errors.As(err, &problem) {
		return nil, UsageError(problem)
	}
	if err != nil {
		return nil, err
	}
	if len(secrets) > 0 {
		out["secrets"] = secrets
	}
	if len(variables) > 0 {
		out["variables"] = variables
	}
	return out, nil
}

// localRun is what the CLI reads of runnir_get_local_run's answer.
type localRun struct {
	State    string `json:"state"`
	Finished bool   `json:"finished"`
	Message  string `json:"message"`
	Lines    []struct {
		Job  string `json:"job"`
		Text string `json:"text"`
	} `json:"lines"`
	NextAfter uint64 `json:"next_after"`
	More      bool   `json:"more"`
}

// follower follows one local run to its end.
type follower struct {
	bridge                  mcp.Bridge
	repository, executionID string
	asJSON                  bool
	out, diagnostics        io.Writer
	interrupt               <-chan struct{}
	// terminate ends the command (SIGTERM): the run is asked to stop and
	// the command leaves without waiting for it.
	terminate <-chan struct{}
}

// terminated asks the run to stop, for a short while, and gives SIGTERM's
// exit code. Without the app the Core in this process removes the run's
// containers as it closes.
func (f follower) terminated(ctx context.Context, stopping bool) int {
	if !stopping {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		f.stop(ctx)
	}
	return 143
}

func (f follower) call(ctx context.Context, tool string, arguments map[string]any) (*corev1.McpBridgeCallToolResponse, error) {
	arguments["repository"], arguments["execution_id"] = f.repository, f.executionID
	data, err := json.Marshal(arguments)
	if err != nil {
		return nil, err
	}
	return f.bridge.CallTool(ctx, &corev1.McpBridgeCallToolRequest{Client: client, Tool: tool, ArgumentsJson: string(data)})
}

// stop asks for the run to stop; the follower goes on until its containers
// are removed. Nothing is said once ctx has ended: the command has left.
func (f follower) stop(ctx context.Context) {
	if answer, err := f.call(ctx, mcptools.StopLocalRun, map[string]any{}); err != nil {
		if ctx.Err() == nil {
			fmt.Fprintln(f.diagnostics, "runnir: the stop did not reach Runnir")
		}
	} else if answer.GetIsError() {
		fmt.Fprintln(f.diagnostics, inCommands(answer.GetText()))
	}
}

// stopAside asks for the stop without waiting for the answer, so another
// Ctrl-C or SIGTERM is heard while Runnir answers; ctx ends the request.
func (f follower) stopAside(ctx context.Context) {
	fmt.Fprintf(f.diagnostics, "Stopping %s; its containers are removed. Ctrl-C again leaves at once.\n", f.executionID)
	go f.stop(ctx)
}

// follow prints the run's lines as they come and returns the command's
// exit code: 0 only for a run that succeeded. The first interrupt stops
// the run, the second leaves at once (130).
func (f follower) follow(ctx context.Context, stopFirst bool) int {
	type result struct {
		answer *corev1.McpBridgeCallToolResponse
		err    error
	}
	interrupt, stopping := f.interrupt, false
	select {
	case <-f.terminate:
		return f.terminated(ctx, false)
	default:
	}
	// A stop still waiting for its answer ends when the command leaves.
	stops, endStops := context.WithCancel(ctx)
	defer endStops()
	if stopFirst {
		f.stopAside(stops)
		stopping = true
	}
	var after uint64
	wait := "output"
	for {
		done := make(chan result, 1)
		arguments := map[string]any{"after_sequence": after, "wait": wait, "wait_seconds": 60, "lines": 2000}
		go func() {
			answer, err := f.call(ctx, mcptools.GetLocalRun, arguments)
			done <- result{answer, err}
		}()
		var got result
	waiting:
		for {
			select {
			case got = <-done:
				break waiting
			case <-f.terminate:
				return f.terminated(ctx, stopping)
			case <-interrupt:
				if stopping {
					return 130
				}
				stopping = true
				f.stopAside(stops)
			}
		}
		if got.err != nil {
			fmt.Fprintln(f.diagnostics, "runnir: Runnir stopped answering; the run may still be going.")
			return 1
		}
		if got.answer.GetIsError() {
			fmt.Fprintln(f.diagnostics, inCommands(got.answer.GetText()))
			return 1
		}
		var run localRun
		if err := json.Unmarshal([]byte(got.answer.GetStructuredJson()), &run); err != nil {
			fmt.Fprintln(f.diagnostics, "runnir: the run's state could not be read")
			return 1
		}
		if !f.asJSON {
			for _, line := range run.Lines {
				if line.Job != "" {
					fmt.Fprintf(f.out, "[%s] %s\n", line.Job, line.Text)
				} else {
					fmt.Fprintln(f.out, line.Text)
				}
			}
		}
		after = run.NextAfter
		// More lines than one answer holds are asked for at once.
		wait = "output"
		if run.More {
			wait = "none"
			continue
		}
		if !run.Finished {
			continue
		}
		if f.asJSON {
			fmt.Fprintln(f.out, got.answer.GetStructuredJson())
		} else {
			summary := "Local run " + f.executionID + ": " + run.State + "."
			if run.Message != "" {
				summary += " " + run.Message
			}
			fmt.Fprintln(f.out, summary)
		}
		if run.State == "succeeded" {
			return 0
		}
		return 1
	}
}
