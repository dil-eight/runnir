package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/headless"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

// Connection is where tool calls go.
type Connection struct {
	Bridge      mcp.Bridge
	Standalone  bool
	TokenSource string
	Close       func()
}

// Settings are what Connect needs to know.
type Settings struct {
	DataDir    string
	Folder     string
	Standalone bool
	BundledAct string
	Env        func(string) string
	Gh         func(ctx context.Context, args ...string) (string, error)
	Log        io.Writer
}

// appListens reports a Core of the app accepting connections on mcp.sock.
// A leftover socket file of an app that quit refuses the connection.
func appListens(dataDir string) bool {
	conn, err := net.DialTimeout("unix", filepath.Join(dataDir, server.McpSocketName), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Connect reaches the app's Core when the app runs, and otherwise builds a
// Core in this process for the working tree of settings.Folder.
func Connect(ctx context.Context, settings Settings) (*Connection, error) {
	if !settings.Standalone && appListens(settings.DataDir) {
		return &Connection{Bridge: mcp.DialBridge(filepath.Join(settings.DataDir, server.McpSocketName)), Close: func() {}}, nil
	}
	env, gh := settings.Env, settings.Gh
	if env == nil {
		env = os.Getenv
	}
	if gh == nil {
		gh = github.RunGh
	}
	core, err := server.NewStandalone(server.Options{DataDir: settings.DataDir, BundledAct: settings.BundledAct})
	if err != nil {
		return nil, err
	}
	connection := &Connection{Standalone: true, Close: core.Close}
	if token, source := github.CLIToken(ctx, env, gh); token != "" {
		// A token of a shape GitHub does not issue is left out, and the
		// commands say that no token was found.
		if core.SetGitHubToken(token) == nil {
			connection.TokenSource = source
		}
	}
	connection.Bridge = inProcess{tools: core.Tools(headless.New(core, settings.Folder), settings.Log)}
	return connection, nil
}

// inProcess runs tools in this process behind the bridge's interface.
type inProcess struct{ tools *mcptools.Tools }

func (b inProcess) CallTool(ctx context.Context, request *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	result := b.tools.Call(ctx, request.GetClient(), request.GetTool(), json.RawMessage(request.GetArgumentsJson()))
	out := &corev1.McpBridgeCallToolResponse{Text: result.Text, IsError: result.IsError}
	if result.Structured != nil {
		data, err := json.Marshal(result.Structured)
		if err != nil {
			return nil, err
		}
		out.StructuredJson = string(data)
	}
	return out, nil
}
