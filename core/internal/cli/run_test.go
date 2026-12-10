package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

type fakeBridge struct {
	tool, arguments string
	answer          *corev1.McpBridgeCallToolResponse
}

func (f *fakeBridge) CallTool(_ context.Context, r *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	f.tool, f.arguments = r.GetTool(), r.GetArgumentsJson()
	return f.answer, nil
}

func with(t *testing.T, bridge *fakeBridge, standalone bool, source string) *Settings {
	t.Helper()
	old := connect
	var got Settings
	connect = func(_ context.Context, settings Settings) (*Connection, error) {
		got = settings
		connection := &Connection{Bridge: bridge, Standalone: standalone, TokenSource: source, Close: func() {}}
		if standalone && source == "" {
			connection.NoToken = "No GitHub token was found: set GH_TOKEN, sign in with `gh auth login`, or sign in to the Runnir app."
		}
		return connection, nil
	}
	t.Cleanup(func() { connect = old })
	return &got
}

func TestRunPrintsTextAndJson(t *testing.T) {
	bridge := &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "2 runs\n{\"runs\":[]}", StructuredJson: `{"runs":[]}`}}
	with(t, bridge, false, "")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"runs", "list", "--limit", "2"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	if bridge.tool != "runnir_list_runs" || !strings.Contains(bridge.arguments, `"limit":2`) || !strings.Contains(bridge.arguments, `"repository":"/repo"`) {
		t.Fatalf("called %s with %s", bridge.tool, bridge.arguments)
	}
	if out.String() != "2 runs\n{\"runs\":[]}\n" {
		t.Fatalf("text: %q", &out)
	}
	out.Reset()
	Run(context.Background(), []string{"--json", "runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if out.String() != "{\"runs\":[]}\n" {
		t.Fatalf("json: %q", &out)
	}
}

func TestRunRepoAndStandaloneReachConnect(t *testing.T) {
	got := with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "ok"}}, true, "gh")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"workflows", "list", "--repo", "/other", "--standalone"}, &out, &diagnostics, Settings{Folder: "/repo"})
	// What --repo /other is on this system: D:\other on Windows.
	want, _ := filepath.Abs("/other")
	if got.Folder != want || !got.Standalone {
		t.Fatalf("settings: %+v", *got)
	}
}

func TestRunARefusalExitsOne(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "No such run.", IsError: true}}, false, "")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"runs", "get", "9"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if out.Len() != 0 || !strings.Contains(diagnostics.String(), "No such run.") {
		t.Fatalf("out %q, diagnostics %q", &out, &diagnostics)
	}
}

func TestRunWithoutATokenSaysHowToGiveOne(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "Sign in to GitHub first.", IsError: true}}, true, "")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if !strings.Contains(diagnostics.String(), "GH_TOKEN") || !strings.Contains(diagnostics.String(), "gh auth login") {
		t.Fatalf("diagnostics: %q", &diagnostics)
	}
}

func TestRunUsage(t *testing.T) {
	with(t, &fakeBridge{}, false, "")
	for _, line := range [][]string{{}, {"nope"}, {"runs"}, {"runs", "get"}, {"runs", "list", "--repo"}} {
		var out, diagnostics bytes.Buffer
		if code := Run(context.Background(), line, &out, &diagnostics, Settings{Folder: "/repo"}); code != 2 {
			t.Errorf("%v: exit %d", line, code)
		}
		if diagnostics.Len() == 0 {
			t.Errorf("%v: nothing said", line)
		}
	}
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"--help"}, &out, &diagnostics, Settings{}); code != 0 || !strings.Contains(out.String(), "runs list") {
		t.Fatalf("help: exit %d, %q", code, &out)
	}
}

func TestDoctorNeverPrintsAToken(t *testing.T) {
	with(t, &fakeBridge{}, true, "GH_TOKEN")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"doctor"}, &out, &diagnostics, Settings{Folder: "/repo", DataDir: "/data"}); code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	for _, want := range []string{"Core: standalone", "GitHub token: from GH_TOKEN", "Data folder: /data"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor lacks %q: %s", want, &out)
		}
	}
}

func TestStandaloneRunsListAsksGitHubFirst(t *testing.T) {
	bridge := &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "ok"}}
	with(t, bridge, true, "gh")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if !strings.Contains(bridge.arguments, `"refresh":true`) {
		t.Fatalf("arguments: %s", bridge.arguments)
	}
	Run(context.Background(), []string{"runs", "list", "--refresh=false"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if !strings.Contains(bridge.arguments, `"refresh":false`) {
		t.Fatalf("an explicit choice was replaced: %s", bridge.arguments)
	}
	with(t, bridge, false, "")
	Run(context.Background(), []string{"runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if strings.Contains(bridge.arguments, "refresh") {
		t.Fatalf("the app's Core has its own sync: %s", bridge.arguments)
	}
}

// A relative --repo means the same folder whether the app answers or not.
func TestRunMakesARelativeRepoAbsolute(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	t.Chdir(root)
	for _, standalone := range []bool{false, true} {
		bridge := &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "ok"}}
		got := with(t, bridge, standalone, "gh")
		var out, diagnostics bytes.Buffer
		if code := Run(context.Background(), []string{"workflows", "list", "--repo", "."}, &out, &diagnostics, Settings{Folder: "/elsewhere"}); code != 0 {
			t.Fatalf("exit %d: %s", code, &diagnostics)
		}
		var arguments struct{ Repository string }
		if err := json.Unmarshal([]byte(bridge.arguments), &arguments); err != nil {
			t.Fatal(err)
		}
		if arguments.Repository != root || got.Folder != root {
			t.Errorf("standalone %v: the tool got %q and the connection %q, want %q", standalone, arguments.Repository, got.Folder, root)
		}
	}
}

func TestDoctorNamesActAndTheEngine(t *testing.T) {
	found := corev1.ToolState_TOOL_STATE_FOUND
	cases := []struct {
		readiness *corev1.ToolReadiness
		want      []string
	}{
		{&corev1.ToolReadiness{
			BundledAct: &corev1.ToolStatus{State: found, Version: "0.2.84", Path: "/opt/runnir/act"},
			Engine:     &corev1.ContainerEngine{State: found, Name: "OrbStack"},
		}, []string{"act: bundled 0.2.84 (/opt/runnir/act)", "Container engine: OrbStack, running", "Background Core: none"}},
		{&corev1.ToolReadiness{
			BundledAct:   &corev1.ToolStatus{State: corev1.ToolState_TOOL_STATE_MISSING},
			InstalledAct: &corev1.ToolStatus{State: found, Version: "0.2.80", Path: "/usr/local/bin/act"},
			Engine:       &corev1.ContainerEngine{State: corev1.ToolState_TOOL_STATE_STOPPED, Name: "Docker Desktop"},
		}, []string{"act: installed 0.2.80 (/usr/local/bin/act)", "Container engine: Docker Desktop, not running"}},
		{&corev1.ToolReadiness{}, []string{"act: not found", "Container engine: none found"}},
		{nil, []string{"act: not found", "Container engine: none found"}},
	}
	for _, c := range cases {
		old := connect
		connect = func(context.Context, Settings) (*Connection, error) {
			return &Connection{Standalone: true, Close: func() {},
				Readiness: func(context.Context) *corev1.ToolReadiness { return c.readiness }}, nil
		}
		var out, diagnostics bytes.Buffer
		code := Run(context.Background(), []string{"doctor"}, &out, &diagnostics, Settings{Folder: "/repo", DataDir: t.TempDir()})
		connect = old
		for _, want := range c.want {
			if code != 0 || !strings.Contains(out.String(), want) {
				t.Errorf("exit %d, doctor lacks %q: %s", code, want, &out)
			}
		}
	}
	// Through the app its Tools settings say the same; doctor adds nothing.
	with(t, &fakeBridge{}, false, "")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"doctor"}, &out, &diagnostics, Settings{Folder: "/repo", DataDir: "/data"})
	if strings.Contains(out.String(), "act:") || strings.Contains(out.String(), "Background Core") {
		t.Fatalf("through the app: %s", &out)
	}
}

func TestALocalRunsRefusalDoesNotAskForAToken(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "Docker is not running.", IsError: true}}, true, "")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"local", "start"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if diagnostics.String() != "Docker is not running.\n" {
		t.Fatalf("diagnostics %q", &diagnostics)
	}
}

func TestEmptyValuesAreAnsweredWithTheCommandsFlags(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "These values of the run are empty: secrets.A. Save them.", IsError: true}}, true, "")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"local", "start"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if !strings.Contains(diagnostics.String(), "--secret-file FILE") || !strings.Contains(diagnostics.String(), "--allow-missing-values") {
		t.Fatalf("diagnostics %q", &diagnostics)
	}
}

func TestRefusalsNameCommandsNotTools(t *testing.T) {
	got := inCommands("Wait for it with runnir_get_local_run, or stop it with runnir_stop_local_run.")
	if got != "Wait for it with `runnir local get`, or stop it with `runnir local stop`." {
		t.Fatal(got)
	}
}

func TestAnAnswerWithoutGitHubsPartSaysHowToGiveAToken(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "0 runs",
		StructuredJson: `{"runs":[],"github_problem":"Runnir is not signed in to GitHub."}`}}, true, "")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 ||
		!strings.Contains(diagnostics.String(), "GH_TOKEN") {
		t.Fatalf("exit %d: %q", code, &diagnostics)
	}
}
