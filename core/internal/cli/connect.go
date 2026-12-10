package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/headless"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

// Connection is where tool calls go.
type Connection struct {
	Bridge     mcp.Bridge
	Standalone bool
	// TokenSource names where github.com's token came from; "" when none.
	TokenSource string
	// Enterprise is the origin's host when it is not github.com, and
	// EnterpriseSource where its token came from.
	Enterprise, EnterpriseSource string
	// NoStore is why saved values cannot be read here; "" when they can,
	// or the command does not read them.
	NoStore string
	// NoToken is what a refusal adds when the repository's server has no
	// token: how to give one.
	NoToken string
	// Background: the tools run in the background Core, which holds the
	// local runs started with --detach.
	Background bool
	// Readiness checks what local runs need on this computer; nil through
	// the app, whose Tools settings show the same.
	Readiness func(context.Context) *corev1.ToolReadiness
	Close     func()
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
	// Yes answers yes to what the command would ask (--yes).
	Yes bool
	// Terminal is where the command asks; nil when there is none.
	Terminal *Terminal
	// NoUnsandboxed, when set, is why macOS jobs never run without the
	// sandbox here, whatever Yes and Terminal say.
	NoUnsandboxed string
	// NoSave, when set, is why values are never saved here, whatever Yes
	// and Terminal say.
	NoSave string
	// Store is the saved values' store and why there is none; nil: the
	// Keychain helper next to runnir (DefaultStore).
	Store func(ctx context.Context) (headless.Store, string)
	// Interrupt gets each Ctrl-C.
	Interrupt <-chan struct{}
	// Tool is the tool the command calls, and Detach that a local run it
	// starts outlives the command.
	Tool   string
	Detach bool
	// SignIn is the app's sign-in for a server id ("" is github.com) and
	// why it cannot be taken; nil: read through the Keychain helper.
	SignIn func(ctx context.Context, serverID string) (token, why string)
	// Spawn starts the background Core for a data folder; nil: this
	// executable's `serve --headless`.
	Spawn func(dataDir string) error
}

// Terminal is a person's terminal: questions go to Out, answers come from In.
type Terminal struct {
	In  io.Reader
	Out io.Writer
}

// unsandboxed is the standalone command's answer before macOS jobs run
// without the macOS sandbox: --yes, else a question in the terminal; or
// nil and why nobody can be asked.
func unsandboxed(settings Settings) (func(context.Context, []string) error, string) {
	switch {
	case settings.NoUnsandboxed != "":
		return nil, settings.NoUnsandboxed
	case settings.Yes:
		return func(context.Context, []string) error { return nil }, ""
	case settings.Terminal == nil:
		return nil, "Running macOS jobs without the sandbox needs a yes: run the command in a terminal, or pass --yes."
	}
	terminal := settings.Terminal
	return func(ctx context.Context, jobs []string) error {
		fmt.Fprintf(terminal.Out, "Run %s on this Mac without the macOS sandbox? Their steps reach everything you can. [y/N] ", strings.Join(jobs, ", "))
		// The read cannot be interrupted, so it waits in its own goroutine
		// and Ctrl-C (the context's end) answers no at once.
		answered := make(chan string, 1)
		go func() {
			line, _ := bufio.NewReader(terminal.In).ReadString('\n')
			answered <- line
		}()
		select {
		case <-ctx.Done():
			fmt.Fprintln(terminal.Out)
			return mcpbridge.Refusal("Cancelled; nothing ran.")
		case line := <-answered:
			if answer := strings.ToLower(strings.TrimSpace(line)); answer == "y" || answer == "yes" {
				return nil
			}
			return mcpbridge.Refusal("Not confirmed; nothing ran.")
		}
	}, ""
}

// NoBundledAct reports that no act lies at the path the app ships it at:
// a command installed without the app uses the act installed on this
// computer.
func NoBundledAct(path string) bool {
	if path == "" {
		return true
	}
	_, err := os.Stat(path)
	return err != nil
}

// appListens reports a Core of the app accepting connections on mcp.sock.
func appListens(dataDir string) bool { return listens(dataDir, server.McpSocketName) }

// listens reports a Core accepting connections on a socket of the data
// folder. A leftover socket file of a Core that quit refuses the
// connection.
func listens(dataDir, name string) bool {
	conn, err := net.DialTimeout("unix", filepath.Join(dataDir, name), 300*time.Millisecond)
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
		app := mcp.DialBridge(filepath.Join(settings.DataDir, server.McpSocketName))
		if localTools[settings.Tool] && listens(settings.DataDir, server.CLISocketName) {
			return &Connection{Bridge: bothCores{background: mcp.DialBridge(filepath.Join(settings.DataDir, server.CLISocketName)), app: app},
				Close: func() {}}, nil
		}
		return &Connection{Bridge: app, Close: func() {}}, nil
	}
	// A local run that outlives its command lives in a background Core;
	// while one runs, the local commands of every folder go to it, so it
	// keeps a workspace to one run.
	if localTools[settings.Tool] {
		if settings.Detach && !listens(settings.DataDir, server.CLISocketName) {
			if err := startBackground(ctx, settings); err != nil {
				return nil, err
			}
		}
		if listens(settings.DataDir, server.CLISocketName) {
			return &Connection{Bridge: mcp.DialBridge(filepath.Join(settings.DataDir, server.CLISocketName)),
				Standalone: true, Background: true, Close: func() {}}, nil
		}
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
	connection := &Connection{Standalone: true, Close: core.Close, Readiness: core.ToolReadiness}
	tokens(ctx, settings, core, connection, env, gh)
	ask, refusal := unsandboxed(settings)
	store, noStore := storeFor(ctx, settings)
	connection.NoStore = noStore
	save, noSave := saveValues(settings)
	app := headless.New(core, headless.Options{Folder: settings.Folder, UseInstalledAct: NoBundledAct(settings.BundledAct),
		Unsandboxed: ask, NoUnsandboxed: refusal, Store: store, NoStore: noStore, SaveValues: save, NoSave: noSave})
	connection.Bridge = inProcess{tools: core.Tools(app, settings.Log)}
	// The run this command starts and follows can be seen and stopped from
	// other terminals, and keeps its workspace to one run, while it goes.
	if settings.Tool == mcptools.StartLocalRun {
		others := headless.New(core, headless.Options{UseInstalledAct: NoBundledAct(settings.BundledAct),
			NoUnsandboxed: "macOS jobs without the sandbox start only from the terminal that runs `runnir local start`.",
			Store:         store, NoStore: noStore, NoSave: "Values are saved only from a terminal, with `runnir values set`."})
		stop, ok := core.ServeLocalRuns(settings.DataDir, others, io.Discard)
		if !ok && listens(settings.DataDir, server.CLISocketName) {
			// Another command's Core took the socket first: the run goes there.
			core.Close()
			return &Connection{Bridge: mcp.DialBridge(filepath.Join(settings.DataDir, server.CLISocketName)),
				Standalone: true, Background: true, Close: func() {}}, nil
		}
		connection.Close = func() { stop(); core.Close() }
	}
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
