package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/mcptools"
)

func startLine(t *testing.T, line string, env map[string]string, files map[string]string) (map[string]any, error) {
	t.Helper()
	command, rest, ok := Find(strings.Fields(line))
	if !ok {
		t.Fatalf("no command for %q", line)
	}
	parsed, err := command.Parse(rest, "/repo")
	if err != nil {
		return nil, err
	}
	return startArguments(parsed, func(name string) string { return env[name] }, func(path string) ([]byte, error) {
		if text, ok := files[path]; ok {
			return []byte(text), nil
		}
		return nil, os.ErrNotExist
	})
}

func TestLocalStartNamesWorkflowsAndGivesValues(t *testing.T) {
	got, err := startLine(t, "local start push --workflow ci.yml:test,lint --workflow Release --secret-file .env --var REGION=eu --secret TOKEN --detach",
		map[string]string{"TOKEN": "from-env"}, map[string]string{".env": "API_KEY=abc\n"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"repository": "/repo", "scenario": "push",
		"workflows": []any{map[string]any{"workflow": "ci.yml", "jobs": []string{"test", "lint"}}, map[string]any{"workflow": "Release"}},
		"secrets":   map[string]string{"API_KEY": "abc", "TOKEN": "from-env"},
		"variables": map[string]string{"REGION": "eu"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestLocalStartValueProblemsAreUsageErrorsWithoutValues(t *testing.T) {
	for line, part := range map[string]string{
		"local start --secret-file missing.env": "missing.env",
		"local start --secret NOT_SET":          "NOT_SET",
		"local start --var novalue":             "--var takes NAME=VALUE",
		"local start --workflow :test":          "--workflow",
	} {
		_, err := startLine(t, line, nil, nil)
		var usage UsageError
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), part) {
			t.Errorf("%q: got %v", line, err)
		}
	}
	_, err := startLine(t, "local start --var-file bad.env", nil, map[string]string{"bad.env": "s3cr3t-value-without-a-name\n"})
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("got %v", err)
	}
}

// scriptBridge answers each tool's calls in order; the last answer of a
// tool repeats.
type scriptBridge struct {
	mu      sync.Mutex
	answers map[string][]*corev1.McpBridgeCallToolResponse
	calls   []string
	args    []map[string]any
	// onCall runs before a call is answered.
	onCall func(tool string, n int)
}

func (s *scriptBridge) CallTool(_ context.Context, r *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	s.mu.Lock()
	var args map[string]any
	_ = json.Unmarshal([]byte(r.GetArgumentsJson()), &args)
	s.calls, s.args = append(s.calls, r.GetTool()), append(s.args, args)
	n := len(s.calls)
	list := s.answers[r.GetTool()]
	answer := list[0]
	if len(list) > 1 {
		s.answers[r.GetTool()] = list[1:]
	}
	hook := s.onCall
	s.mu.Unlock()
	if hook != nil {
		hook(r.GetTool(), n)
	}
	return answer, nil
}

func structured(text string) *corev1.McpBridgeCallToolResponse {
	return &corev1.McpBridgeCallToolResponse{Text: text, StructuredJson: text}
}

func connectTo(t *testing.T, bridge interface {
	CallTool(context.Context, *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error)
}) *Settings {
	t.Helper()
	old := connect
	var got Settings
	connect = func(_ context.Context, settings Settings) (*Connection, error) {
		got = settings
		return &Connection{Bridge: bridge, Close: func() {}}, nil
	}
	t.Cleanup(func() { connect = old })
	return &got
}

const started = `{"execution_id":"exec_1","workspace":"repo"}`

func TestLocalStartFollowsTheRunToItsEnd(t *testing.T) {
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.StartLocalRun: {structured(started)},
		mcptools.GetLocalRun: {
			structured(`{"state":"running","lines":[{"job":"test","text":"one"}],"next_after":1,"more":true}`),
			structured(`{"state":"running","lines":[{"text":"two"}],"next_after":2}`),
			structured(`{"state":"failed","finished":true,"message":"Job test failed.","lines":[],"next_after":2}`),
		},
	}}
	got := connectTo(t, bridge)
	var out, diagnostics bytes.Buffer
	code := Run(context.Background(), []string{"local", "start", "push"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if code != 1 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	want := "Started local run exec_1 in repo.\n[test] one\ntwo\nLocal run exec_1: failed. Job test failed.\n"
	if out.String() != want {
		t.Fatalf("out %q", &out)
	}
	if got.Tool != mcptools.StartLocalRun || got.Detach {
		t.Fatalf("settings %+v", *got)
	}
	// More lines are asked for at once, then the command waits for output.
	if bridge.args[1]["wait"] != "output" || bridge.args[2]["wait"] != "none" || bridge.args[2]["after_sequence"] != float64(1) ||
		bridge.args[3]["wait"] != "output" || bridge.args[1]["execution_id"] != "exec_1" {
		t.Fatalf("calls %v", bridge.args)
	}
}

func TestLocalStartSucceedsWithZeroAndJsonIsTheLastState(t *testing.T) {
	end := `{"state":"succeeded","finished":true,"lines":[{"text":"x"}],"next_after":1}`
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.StartLocalRun: {structured(started)}, mcptools.GetLocalRun: {structured(end)},
	}}
	connectTo(t, bridge)
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"local", "start", "--json"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	if out.String() != end+"\n" {
		t.Fatalf("out %q", &out)
	}
}

func TestLocalStartDetachedReturnsAtOnce(t *testing.T) {
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{mcptools.StartLocalRun: {structured(started)}}}
	got := connectTo(t, bridge)
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"local", "start", "--detach"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	if len(bridge.calls) != 1 || !got.Detach || !strings.Contains(out.String(), "runnir local get exec_1 --wait end") {
		t.Fatalf("calls %v, out %q", bridge.calls, &out)
	}
}

func TestCtrlCStopsTheRunAndASecondLeaves(t *testing.T) {
	interrupt := make(chan struct{}, 2)
	release := make(chan struct{})
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.StartLocalRun: {structured(started)},
		mcptools.GetLocalRun:   {structured(`{"state":"cancelled","finished":true,"lines":[],"next_after":0}`)},
		mcptools.StopLocalRun:  {structured(`{}`)},
	}}
	bridge.onCall = func(tool string, _ int) {
		switch tool {
		case mcptools.GetLocalRun:
			interrupt <- struct{}{}
			<-release
		case mcptools.StopLocalRun:
			close(release)
		}
	}
	connectTo(t, bridge)
	var out, diagnostics bytes.Buffer
	code := Run(context.Background(), []string{"local", "start"}, &out, &diagnostics, Settings{Folder: "/repo", Interrupt: interrupt})
	if code != 1 || !strings.Contains(diagnostics.String(), "Stopping exec_1") || !strings.Contains(out.String(), "cancelled") {
		t.Fatalf("exit %d, out %q, diagnostics %q", code, &out, &diagnostics)
	}

	// A second Ctrl-C while the stop is awaited leaves at once.
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	again := make(chan struct{}, 2)
	stuck := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.StartLocalRun: {structured(started)}, mcptools.GetLocalRun: {structured(`{}`)}, mcptools.StopLocalRun: {structured(`{}`)},
	}}
	stuck.onCall = func(tool string, _ int) {
		switch tool {
		case mcptools.GetLocalRun:
			again <- struct{}{}
			<-hang
		case mcptools.StopLocalRun:
			again <- struct{}{}
		}
	}
	connectTo(t, stuck)
	if code := Run(context.Background(), []string{"local", "start"}, &out, &diagnostics, Settings{Folder: "/repo", Interrupt: again}); code != 130 {
		t.Fatalf("exit %d", code)
	}
}

func TestTheSandboxQuestionIsAnsweredByYesOrTheTerminal(t *testing.T) {
	jobs := []string{"CI › mac"}
	if ask, why := unsandboxed(Settings{}); ask != nil || !strings.Contains(why, "--yes") {
		t.Fatalf("without a terminal: %q", why)
	}
	if ask, why := unsandboxed(Settings{Yes: true, NoUnsandboxed: "off here"}); ask != nil || why != "off here" {
		t.Fatalf("a refusal wins over --yes: %q", why)
	}
	ask, _ := unsandboxed(Settings{Yes: true})
	if ask == nil || ask(context.Background(), jobs) != nil {
		t.Fatal("--yes did not answer yes")
	}
	for answer, yes := range map[string]bool{"y\n": true, "YES\n": true, "\n": false, "n\n": false, "": false} {
		var shown bytes.Buffer
		ask, _ := unsandboxed(Settings{Terminal: &Terminal{In: strings.NewReader(answer), Out: &shown}})
		err := ask(context.Background(), jobs)
		var refusal mcpbridge.Refusal
		if yes != (err == nil) || (!yes && !errors.As(err, &refusal)) {
			t.Errorf("%q: %v", answer, err)
		}
		if !strings.Contains(shown.String(), "CI › mac") || !strings.Contains(shown.String(), "[y/N]") {
			t.Errorf("question %q", &shown)
		}
	}
}

// Ctrl-C while the terminal question waits answers no at once.
func TestTheSandboxQuestionEndsWithTheCommand(t *testing.T) {
	in, _ := io.Pipe()
	var shown bytes.Buffer
	ask, _ := unsandboxed(Settings{Terminal: &Terminal{In: in, Out: &shown}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ask(ctx, []string{"CI › mac"}) }()
	cancel()
	select {
	case err := <-done:
		var refusal mcpbridge.Refusal
		if !errors.As(err, &refusal) || string(refusal) != "Cancelled; nothing ran." {
			t.Fatalf("got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the question did not end with the command")
	}
}

// SIGTERM ends the command while it follows a run: the run is asked to
// stop and the command leaves without waiting for its end.
func TestSIGTERMStopsTheRunAndLeaves(t *testing.T) {
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	ctx, terminate := context.WithCancel(context.Background())
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.StartLocalRun: {structured(started)}, mcptools.GetLocalRun: {structured(`{}`)}, mcptools.StopLocalRun: {structured(`{}`)},
	}}
	bridge.onCall = func(tool string, _ int) {
		if tool == mcptools.GetLocalRun {
			terminate()
			<-hang
		}
	}
	connectTo(t, bridge)
	var out, diagnostics bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- Run(ctx, []string{"local", "start"}, &out, &diagnostics, Settings{Folder: "/repo"}) }()
	select {
	case code := <-done:
		bridge.mu.Lock()
		defer bridge.mu.Unlock()
		if code != 143 || !slices.Contains(bridge.calls, mcptools.StopLocalRun) {
			t.Fatalf("exit %d, calls %v", code, bridge.calls)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM did not end the command")
	}
}

// A stop that Runnir is slow to answer does not hold the command: a second
// Ctrl-C leaves at once, and so does SIGTERM.
func TestASlowStopDoesNotHoldTheCommand(t *testing.T) {
	for _, second := range []string{"Ctrl-C", "SIGTERM"} {
		hang := make(chan struct{})
		interrupt := make(chan struct{}, 2)
		ctx, terminate := context.WithCancel(context.Background())
		bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
			mcptools.StartLocalRun: {structured(started)}, mcptools.GetLocalRun: {structured(`{}`)}, mcptools.StopLocalRun: {structured(`{}`)},
		}}
		bridge.onCall = func(tool string, _ int) {
			switch tool {
			case mcptools.GetLocalRun:
				interrupt <- struct{}{}
				<-hang
			case mcptools.StopLocalRun:
				if second == "Ctrl-C" {
					interrupt <- struct{}{}
				} else {
					terminate()
				}
				<-hang
			}
		}
		connectTo(t, bridge)
		var out, diagnostics bytes.Buffer
		done := make(chan int, 1)
		go func() {
			done <- Run(ctx, []string{"local", "start"}, &out, &diagnostics, Settings{Folder: "/repo", Interrupt: interrupt})
		}()
		want := map[string]int{"Ctrl-C": 130, "SIGTERM": 143}[second]
		select {
		case code := <-done:
			if code != want {
				t.Fatalf("%s: exit %d", second, code)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not end the command while the stop waited", second)
		}
		close(hang)
		terminate()
	}
}
