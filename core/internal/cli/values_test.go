package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/headless"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/mcptools"
)

func TestValuesSetReadsFilesTheEnvironmentAndPairs(t *testing.T) {
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.SetValues: {structured(`{"workspace":"repo","set":"Repository","secrets":["API_KEY","TOKEN"],"variables":["REGION","ZONE"]}`)},
	}}
	got := connectTo(t, bridge)
	dir := t.TempDir()
	secrets, variables := filepath.Join(dir, "secrets.env"), filepath.Join(dir, "vars.env")
	if err := os.WriteFile(secrets, []byte("API_KEY=one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(variables, []byte("ZONE=b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := Run(context.Background(), []string{"values", "set", "Repository", "--secret-file", secrets, "--var-file", variables,
		"--secret", "TOKEN", "--var", "REGION=eu"},
		&out, &diagnostics, Settings{Folder: "/repo", Env: func(name string) string { return map[string]string{"TOKEN": "t"}[name] }})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	args := bridge.args[0]
	s, _ := args["secrets"].(map[string]any)
	v, _ := args["variables"].(map[string]any)
	if s["API_KEY"] != "one" || s["TOKEN"] != "t" || v["REGION"] != "eu" || v["ZONE"] != "b" || args["set"] != "Repository" || args["repository"] != "/repo" {
		t.Fatalf("arguments %v", args)
	}
	if strings.Contains(out.String()+diagnostics.String(), "one") {
		t.Fatal("a value was printed")
	}
	if got.Tool != mcptools.SetValues {
		t.Fatalf("connected for %q", got.Tool)
	}
}

func TestValuesSetNeedsSomethingAndHidesTheToolsArguments(t *testing.T) {
	for _, args := range [][]string{
		{"values", "set", "Repository"},
		{"values", "set"},
		{"values", "set", "Repository", "--secrets", "A=b"},
		{"values", "set", "Repository", "--secret", "A=b"},
	} {
		var out, diagnostics bytes.Buffer
		if code := Run(context.Background(), args, &out, &diagnostics, Settings{Folder: "/repo"}); code != 2 {
			t.Fatalf("%v: exit %d", args, code)
		}
		if strings.Contains(diagnostics.String(), "A=b") {
			t.Fatalf("%v: a value in %q", args, diagnostics.String())
		}
	}
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"values", "set", "Repository"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if !strings.Contains(diagnostics.String(), "--secret-file, --var-file, --secret or --var") {
		t.Fatal(diagnostics.String())
	}
}

func TestValuesListAsksTheTool(t *testing.T) {
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.ListValueSets: {structured(`{"workspace":"repo","sets":[]}`)},
	}}
	connectTo(t, bridge)
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"values", "list"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 ||
		bridge.calls[0] != mcptools.ListValueSets {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
}

func TestTheSaveQuestionNamesNoValue(t *testing.T) {
	var asked bytes.Buffer
	ask, why := saveValues(Settings{Terminal: &Terminal{In: strings.NewReader("y\n"), Out: &asked}})
	if ask == nil || why != "" {
		t.Fatal(why)
	}
	if err := ask(context.Background(), "production", []string{"API_KEY", "TOKEN"}, []string{"REGION"}); err != nil {
		t.Fatal(err)
	}
	if asked.String() != "Save secrets API_KEY, TOKEN and variables REGION into production in Keychain? [y/N] " {
		t.Fatalf("%q", asked.String())
	}
	asked.Reset()
	no, _ := saveValues(Settings{Terminal: &Terminal{In: strings.NewReader("\n"), Out: &asked}})
	var refusal mcpbridge.Refusal
	if err := no(context.Background(), "Repository", nil, []string{"A"}); !errors.As(err, &refusal) ||
		asked.String() != "Save variables A into Repository in Keychain? [y/N] " {
		t.Fatalf("%v %q", err, asked.String())
	}
	if ask, why := saveValues(Settings{}); ask != nil || !strings.Contains(why, "--yes") {
		t.Fatal(why)
	}
	if ask, _ := saveValues(Settings{Yes: true}); ask == nil || ask(context.Background(), "Repository", nil, nil) != nil {
		t.Fatal("--yes")
	}
	// Allowed to run macOS jobs without the sandbox is not allowed to save.
	if ask, why := saveValues(Settings{Yes: true, NoSave: "not here"}); ask != nil || why != "not here" {
		t.Fatal(why)
	}
}

func TestTheStoreIsLookedUpOnlyForValues(t *testing.T) {
	asked := 0
	settings := Settings{Store: func(context.Context) (headless.Store, string) { asked++; return nil, "none" }}
	for _, tool := range []string{mcptools.ListRuns, mcptools.GetWorkflow, mcptools.ListLocalRuns} {
		settings.Tool = tool
		if _, why := storeFor(context.Background(), settings); why != "" || asked != 0 {
			t.Fatalf("%s: looked up", tool)
		}
	}
	for _, tool := range []string{mcptools.StartLocalRun, mcptools.ListValueSets, mcptools.SetValues, ""} {
		settings.Tool = tool
		if _, why := storeFor(context.Background(), settings); why != "none" {
			t.Fatalf("%q: %q", tool, why)
		}
	}
}

func TestValuesListSaysWhySavedValuesWereNotRead(t *testing.T) {
	bridge := &scriptBridge{answers: map[string][]*corev1.McpBridgeCallToolResponse{
		mcptools.ListValueSets: {structured(`{"workspace":"repo","sets":[]}`)},
	}}
	old := connect
	connect = func(context.Context, Settings) (*Connection, error) {
		return &Connection{Bridge: bridge, Standalone: true, NoStore: "The helper refused.", Close: func() {}}, nil
	}
	t.Cleanup(func() { connect = old })
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"values", "list"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 ||
		diagnostics.String() != "Saved values were not read. The helper refused.\n" {
		t.Fatalf("exit %d: %q", code, &diagnostics)
	}
}
