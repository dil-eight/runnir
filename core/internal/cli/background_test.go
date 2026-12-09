//go:build !windows

package cli

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/grpc"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

type bridgeServer struct {
	corev1.UnimplementedMcpBridgeServer
	name  string
	calls atomic.Int64
}

func (b *bridgeServer) CallTool(_ context.Context, r *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	b.calls.Add(1)
	return &corev1.McpBridgeCallToolResponse{Text: b.name, StructuredJson: `{"execution_id":"exec_1","workspace":"repo"}`}, nil
}

func dataFolder(t *testing.T) string {
	t.Helper()
	data, err := os.MkdirTemp("", "rn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(data) })
	if len(filepath.Join(data, server.McpSocketName)) > server.MaxSocketPathBytes {
		t.Skip("the temporary folder's path is too long for a socket")
	}
	return data
}

// listen serves a bridge that answers with its name on a socket of data.
func listen(t *testing.T, data, socket string) *bridgeServer {
	t.Helper()
	listener, err := net.Listen("unix", filepath.Join(data, socket))
	if err != nil {
		t.Skip("no Unix sockets here")
	}
	bridge := &bridgeServer{name: socket}
	grpcServer := grpc.NewServer()
	corev1.RegisterMcpBridgeServer(grpcServer, bridge)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	return bridge
}

func quiet(data string) Settings {
	return Settings{DataDir: data, Folder: data, Env: func(string) string { return "" }, Gh: noGh}
}

func answeredBy(t *testing.T, connection *Connection) string {
	t.Helper()
	answer, err := connection.Bridge.CallTool(context.Background(), &corev1.McpBridgeCallToolRequest{Tool: "x", ArgumentsJson: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	return answer.GetText()
}

func TestLocalCommandsReachTheBackgroundCore(t *testing.T) {
	data := dataFolder(t)
	listen(t, data, server.CLISocketName)
	settings := quiet(data)
	settings.Tool = mcptools.GetLocalRun
	local, err := Connect(context.Background(), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	if !local.Background || !local.Standalone || answeredBy(t, local) != server.CLISocketName {
		t.Fatalf("a local command: %+v", local)
	}
	settings.Tool = mcptools.ListRuns
	other, err := Connect(context.Background(), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if other.Background {
		t.Fatal("a command about GitHub went to the background Core, which holds no token")
	}
}

func TestTheAppComesFirst(t *testing.T) {
	data := dataFolder(t)
	listen(t, data, server.CLISocketName)
	listen(t, data, server.McpSocketName)
	for _, tool := range []string{mcptools.GetLocalRun, mcptools.StartLocalRun, mcptools.ListRuns} {
		settings := quiet(data)
		settings.Tool, settings.Detach = tool, true
		settings.Spawn = func(string) error { t.Error("started a background Core beside the app"); return nil }
		connection, err := Connect(context.Background(), settings)
		if err != nil {
			t.Fatal(err)
		}
		_, both := connection.Bridge.(bothCores)
		if connection.Background || connection.Standalone || both != localTools[tool] {
			t.Fatalf("%s: %+v", tool, connection)
		}
		connection.Close()
	}
}

// named answers with its name, and refuses what refuse names.
type named struct {
	name   string
	list   string
	refuse map[string]bool
}

func (n named) CallTool(_ context.Context, r *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	if r.GetTool() == mcptools.ListLocalRuns && n.list != "" {
		return &corev1.McpBridgeCallToolResponse{Text: n.name, StructuredJson: n.list}, nil
	}
	return &corev1.McpBridgeCallToolResponse{Text: n.name, IsError: n.refuse[r.GetTool()]}, nil
}

// A run started without the app stays reachable after the app opens.
func TestTheRunGoesToTheCoreThatHoldsIt(t *testing.T) {
	app := named{name: "app"}
	ask := func(b bothCores, tool string) string {
		answer, err := b.CallTool(context.Background(), &corev1.McpBridgeCallToolRequest{Tool: tool, ArgumentsJson: `{"repository":"/repo"}`})
		if err != nil {
			t.Fatal(err)
		}
		return answer.GetText()
	}
	going := bothCores{background: named{name: "background", list: `{"runs":[{"execution_id":"e1","started_at":"x"}]}`}, app: app}
	for _, tool := range []string{mcptools.GetLocalRun, mcptools.StopLocalRun, mcptools.ListLocalRuns, mcptools.StartLocalRun} {
		if got := ask(going, tool); got != "background" {
			t.Fatalf("%s with a run going in the background: %s", tool, got)
		}
	}
	over := bothCores{background: named{name: "background", list: `{"runs":[{"execution_id":"e1","finished_at":"y"}]}`,
		refuse: map[string]bool{mcptools.GetLocalRun: true, mcptools.StopLocalRun: true}}, app: app}
	for _, tool := range []string{mcptools.GetLocalRun, mcptools.StopLocalRun, mcptools.ListLocalRuns, mcptools.StartLocalRun} {
		if got := ask(over, tool); got != "app" {
			t.Fatalf("%s of a run the background Core does not hold: %s", tool, got)
		}
	}
}

func TestDetachStartsTheBackgroundCore(t *testing.T) {
	data := dataFolder(t)
	var spawned atomic.Int64
	var bridge atomic.Pointer[bridgeServer]
	var out, diagnostics bytes.Buffer
	code := Run(context.Background(), []string{"local", "start", "--detach"}, &out, &diagnostics, Settings{DataDir: data, Folder: data,
		Env: func(string) string { return "" }, Gh: noGh, Spawn: func(dir string) error {
			spawned.Add(1)
			bridge.Store(listen(t, dir, server.CLISocketName))
			return nil
		}})
	if code != 0 || spawned.Load() != 1 || bridge.Load().calls.Load() != 1 {
		t.Fatalf("exit %d, spawned %d: %s", code, spawned.Load(), &diagnostics)
	}
	if !strings.Contains(out.String(), "Started local run exec_1") {
		t.Fatalf("out %q", &out)
	}
}

func TestDetachSaysWhenTheCoreDoesNotComeUp(t *testing.T) {
	data := dataFolder(t)
	var out, diagnostics bytes.Buffer
	code := Run(context.Background(), []string{"local", "start", "--detach"}, &out, &diagnostics, Settings{DataDir: data, Folder: data,
		Env: func(string) string { return "" }, Gh: noGh, Spawn: func(string) error { return nil }})
	want := "runnir: the background Core did not start; its log is " + filepath.Join(data, "cli-core.log") + "\n"
	if code != 1 || diagnostics.String() != want {
		t.Fatalf("exit %d: %q", code, &diagnostics)
	}
}

func TestAttachedStartStaysInProcess(t *testing.T) {
	data := dataFolder(t)
	settings := quiet(data)
	settings.Tool = mcptools.StartLocalRun
	settings.Spawn = func(string) error { t.Error("an attached start started a background Core"); return nil }
	connection, err := Connect(context.Background(), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.Background {
		t.Fatal("went to a background Core that is not there")
	}
}

func TestTheBackgroundCoreGetsNoToken(t *testing.T) {
	got := withoutTokens([]string{"PATH=/bin", "GH_TOKEN=a", "GITHUB_TOKEN=b", "gh_enterprise_token=c", "GITHUB_ENTERPRISE_TOKEN=d", "GH_HOST=x", "HOME=/h"})
	if strings.Join(got, " ") != "PATH=/bin GH_HOST=x HOME=/h" {
		t.Fatal(got)
	}
}

func TestAnAttachedStartIsReachableFromOtherCommands(t *testing.T) {
	data := dataFolder(t)
	settings := quiet(data)
	settings.Tool = mcptools.StartLocalRun
	attached, err := Connect(context.Background(), settings)
	if err != nil {
		t.Fatal(err)
	}
	if !listens(data, server.CLISocketName) {
		attached.Close()
		t.Fatal("the attached start's Core serves no socket")
	}
	other := quiet(data)
	other.Tool = mcptools.ListLocalRuns
	list, err := Connect(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Background {
		t.Fatal("another command built a Core of its own")
	}
	answer, err := list.Bridge.CallTool(context.Background(), &corev1.McpBridgeCallToolRequest{Tool: mcptools.StartLocalRun, ArgumentsJson: `{}`})
	if err != nil || !answer.GetIsError() || !strings.Contains(answer.GetText(), "runnir local stop") {
		t.Fatalf("a start from another command: %v %v", answer, err)
	}
	attached.Close()
	if listens(data, server.CLISocketName) {
		t.Fatal("the socket outlived the command")
	}
}
