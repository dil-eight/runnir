package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"runnir/core/internal/buildinfo"
	"runnir/core/internal/cli"
	"runnir/core/internal/headless"
	"runnir/core/internal/ipc"
	"runnir/core/internal/licenses"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, input io.Reader, output, diagnostics io.Writer) int {
	if len(args) > 0 && args[0] == "serve" {
		return serve(args[1:], input, diagnostics)
	}
	if len(args) > 0 && args[0] == "mcp" {
		return serveMcp(args[1:], input, output, diagnostics)
	}
	if len(args) == 1 {
		switch args[0] {
		case "version", "licenses", "rpc":
			return internal(args[0], input, output, diagnostics)
		}
	}
	return userCommand(args, output, diagnostics)
}

// internal runs a command the app and scripts use.
func internal(name string, input io.Reader, output, diagnostics io.Writer) int {
	var err error
	switch name {
	case "version":
		err = json.NewEncoder(output).Encode(buildinfo.Current())
	case "licenses":
		// Runnir's license and the third-party notices the binary must carry (B49).
		_, err = io.WriteString(output, licenses.Text())
	case "rpc":
		err = ipc.Serve(input, output, handle)
	}
	if err != nil {
		// Diagnostics never echo request bodies or credentials.
		fmt.Fprintln(diagnostics, "runnir: command failed")
		return 1
	}
	return 0
}

// userCommand runs a command of the CLI in the current folder: through the
// app's Core when the app runs, in this process otherwise
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
func userCommand(args []string, output, diagnostics io.Writer) int {
	dataDir, err := mcpDataDir("")
	folder, folderErr := os.Getwd()
	if err != nil || folderErr != nil {
		fmt.Fprintln(diagnostics, "runnir: the data folder or the current folder could not be found")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	// Ctrl-C goes to the command: it ends it, or first stops a local run
	// the command follows.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)
	interrupt := make(chan struct{}, 2)
	go func() {
		for range signals {
			select {
			case interrupt <- struct{}{}:
			default:
			}
		}
	}()
	return cli.Run(ctx, args, output, diagnostics, cli.Settings{DataDir: dataDir, Folder: folder, BundledAct: bundledAct(),
		Terminal: terminal(), Interrupt: interrupt})
}

// terminal is the person's terminal, when the command has one to ask in.
func terminal() *cli.Terminal {
	for _, file := range []*os.File{os.Stdin, os.Stderr} {
		info, err := file.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return nil
		}
	}
	return &cli.Terminal{In: os.Stdin, Out: os.Stderr}
}

// serveMcp serves Runnir's MCP tools over stdin and stdout for an MCP
// client (Claude Code, Codex). --data-dir is the folder of the Runnir app
// whose Core answers; without it, this build's own folder, so the Runnir
// plugin's command is the same for every user. The Core listens on mcp.sock
// there while the app runs; when it does not, or with --standalone, the
// tools run in this process for the repository of the current folder. The
// choice is made once, when the server starts.
func serveMcp(args []string, input io.Reader, output, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	given := flags.String("data-dir", "", "the Runnir app's support folder")
	standalone := flags.Bool("standalone", false, "never ask the Runnir app")
	unsandboxed := flags.Bool("allow-unsandboxed-macos", false, "without the app, run macOS jobs without the sandbox when a client asks")
	allowValues := flags.Bool("allow-values", false, "without the app, save values when a client asks")
	err := flags.Parse(args)
	dataDir, folderErr := mcpDataDir(*given)
	if err != nil || flags.NArg() != 0 || folderErr != nil || (*given != "" && !filepath.IsAbs(*given)) {
		fmt.Fprintln(diagnostics, "usage: runnir mcp [--data-dir PATH] [--standalone] [--allow-unsandboxed-macos] [--allow-values]")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	folder, _ := os.Getwd()
	// A server has no terminal to ask in: without the app, macOS jobs run
	// without the sandbox, and values are saved, only when the server was
	// started to allow each.
	settings := cli.Settings{DataDir: dataDir, Folder: folder, Standalone: *standalone, BundledAct: bundledAct(), Log: diagnostics,
		Yes: *unsandboxed || *allowValues}
	if !*unsandboxed {
		settings.NoUnsandboxed = "Running macOS jobs without the sandbox is off for this MCP server. " +
			"Start it with `runnir mcp --allow-unsandboxed-macos`, or use the Runnir app, which asks in its window."
	}
	if !*allowValues {
		settings.NoSave = "Saving values is off for this MCP server. " +
			"Start it with `runnir mcp --allow-values`, save them with `runnir values set` in a terminal, or use the Runnir app, which asks in its window."
	}
	connection, err := cli.Connect(ctx, settings)
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the Core could not start")
		return 1
	}
	defer connection.Close()
	if err := mcp.Serve(ctx, input, output, connection.Bridge); err != nil {
		fmt.Fprintln(diagnostics, "runnir: mcp input failed")
		return 1
	}
	return 0
}

// mcpDataDir is the folder given, or this build's folder in Application
// Support (~/Library/Application Support/Runnir on a Mac).
func mcpDataDir(given string) (string, error) {
	if given != "" {
		return given, nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, buildinfo.SupportFolder()), nil
}

func handle(method string, params json.RawMessage) (any, *ipc.Error) {
	if method != "core.v1.version" {
		return nil, &ipc.Error{Code: -32601, Message: "Method not found"}
	}
	if len(params) != 0 {
		var object map[string]json.RawMessage
		var array []json.RawMessage
		emptyObject := json.Unmarshal(params, &object) == nil && object != nil && len(object) == 0
		emptyArray := json.Unmarshal(params, &array) == nil && array != nil && len(array) == 0
		if !emptyObject && !emptyArray {
			return nil, &ipc.Error{Code: -32602, Message: "Invalid params"}
		}
	}
	return buildinfo.Current(), nil
}

// serve runs the local gRPC server until SIGINT/SIGTERM or, with
// --exit-on-stdin-eof, until the parent closes our stdin (including by dying).
// With --client-secret-stdin the first stdin line is a per-launch secret that
// every call except HealthCheck must present; it never appears in argv or env.
// --data-dir is the app's support folder, where workspace databases live;
// without it nothing is written to disk. --cache-dir is the app's cache
// folder, where act keeps its clones of actions (B47: Runnir Dev has its own).
func serve(args []string, input io.Reader, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	socket := flags.String("socket", "", "Unix domain socket path")
	exitOnEOF := flags.Bool("exit-on-stdin-eof", false, "stop when stdin closes")
	secretOnStdin := flags.Bool("client-secret-stdin", false, "read the client secret from the first stdin line")
	dataDir := flags.String("data-dir", "", "the app's support folder for workspace databases")
	cacheDir := flags.String("cache-dir", "", "the app's cache folder for act's clones of actions")
	background := flags.Bool("headless", false, "serve the CLI's detached local runs on cli.sock, without the app")
	relative := func(dir string) bool { return dir != "" && !filepath.IsAbs(dir) }
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || (*socket == "") != *background || relative(*dataDir) || relative(*cacheDir) {
		fmt.Fprintln(diagnostics, "usage: runnir serve --socket PATH [--data-dir PATH] [--cache-dir PATH] [--exit-on-stdin-eof] [--client-secret-stdin]\n"+
			"       runnir serve --headless [--data-dir PATH] [--cache-dir PATH]")
		return 2
	}
	if *background {
		return serveHeadless(*dataDir, *cacheDir, diagnostics)
	}
	reader := bufio.NewReaderSize(input, 512)
	options := server.Options{BundledAct: bundledAct(), DataDir: *dataDir, ActCache: actCache(*cacheDir)}
	if *secretOnStdin {
		secret, err := readSecret(reader)
		if err != nil {
			fmt.Fprintln(diagnostics, "runnir: a client secret is required on stdin")
			return 2
		}
		options.ClientSecret = secret
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *exitOnEOF {
		go func() { _, _ = io.Copy(io.Discard, reader); stop() }()
	}
	return finishServe(server.RunWithOptions(ctx, *socket, options), diagnostics)
}

// serveHeadless is the background Core of `runnir local start --detach`:
// it holds the runs after the command returned and exits ten minutes after
// the last one ended, or a minute after its start when none came. It holds
// no GitHub token and has nobody to ask.
func serveHeadless(given, cacheDir string, diagnostics io.Writer) int {
	dataDir, err := mcpDataDir(given)
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the data folder could not be found")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Detached runs read the saved values; nobody can be asked to save one.
	store, noStore := cli.DefaultStore(ctx)
	app := func(core *server.Standalone) mcptools.App {
		return headless.New(core, headless.Options{UseInstalledAct: cli.NoBundledAct(bundledAct()), NoUnsandboxed: "macOS jobs without the sandbox " +
			"cannot start in Runnir's background Core, which holds detached runs and has nobody to ask. Start without --detach " +
			"once its runs have ended (runnir local list), or use the Runnir app.",
			Store: store, NoStore: noStore, NoSave: "Runnir's background Core cannot ask before saving values. Run `runnir values set` in a terminal."})
	}
	options := server.Options{BundledAct: bundledAct(), DataDir: dataDir, ActCache: actCache(cacheDir)}
	return finishServe(server.ServeHeadless(ctx, options, app, time.Minute, 10*time.Minute, diagnostics), diagnostics)
}

// actCache is where act keeps its clones of actions: the act folder of
// --cache-dir, or empty for the server's default in the user cache folder.
func actCache(cacheDir string) string {
	if cacheDir == "" {
		return ""
	}
	return filepath.Join(cacheDir, "act")
}

// bundledAct is where the app ships act: next to the Core. The tool check
// reports it missing when it is not there.
func bundledAct() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	// Through a symlink (a formula's bin/runnir), act lies next to the file
	// the link names, as the Keychain helper does.
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	name := "act"
	if runtime.GOOS == "windows" {
		name = "act.exe"
	}
	return filepath.Join(filepath.Dir(executable), name)
}

// readSecret reads one line of 32 to 128 hex characters.
func readSecret(reader *bufio.Reader) ([]byte, error) {
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	secret := strings.TrimSpace(string(line))
	if len(secret) < 32 || len(secret) > 128 || strings.Trim(secret, "0123456789abcdefABCDEF") != "" {
		return nil, errors.New("malformed client secret")
	}
	return []byte(secret), nil
}

func finishServe(err error, diagnostics io.Writer) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, server.ErrAlreadyRunning):
		fmt.Fprintln(diagnostics, "runnir: another core is already running")
		return 3
	default:
		fmt.Fprintln(diagnostics, "runnir: serve failed:", err)
		return 1
	}
}
