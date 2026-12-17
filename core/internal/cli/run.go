package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/localstart"
	"runnir/core/internal/mcptools"
)

// connect is Connect, replaced in tests.
var connect = Connect

const client = "runnir CLI"

// Usage lists the commands.
func Usage() string {
	var b strings.Builder
	b.WriteString("usage: runnir COMMAND [ARGUMENTS] [--json] [--repo PATH] [--standalone] [--yes]\n\n")
	for _, command := range Commands {
		words := strings.Join(command.Words, " ")
		for _, name := range command.Positional {
			words += " " + strings.ToUpper(name)
		}
		fmt.Fprintf(&b, "  %-28s %s\n", words, command.Summary)
	}
	fmt.Fprintf(&b, "  %-28s %s\n", "doctor", "What this command found: the Core, the token's source, ions and the container engine")
	fmt.Fprintf(&b, "  %-28s %s\n", "mcp", "Serve the same tools to an MCP client over stdin and stdout")
	b.WriteString("\nWith the Runnir app running, commands go through it; otherwise they work on the repository of the current folder.\n")
	b.WriteString("\nlocal start also takes --workflow NAME[:JOB,JOB], --secret-file FILE, --var-file FILE, --secret NAME (read from the\n" +
		"environment), --var NAME=VALUE and --detach; values set takes the same value flags. --yes answers yes to what a\n" +
		"command would ask in the terminal.\n")
	return b.String()
}

// flags are the flags every command takes.
type flags struct {
	asJSON, standalone, help, yes bool
	repo                          string
}

// globals takes --json, --repo, --standalone, --yes and --help out of args.
func globals(args []string) (rest []string, found flags, err error) {
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--json":
			found.asJSON = true
		case arg == "--standalone":
			found.standalone = true
		case arg == "--yes":
			found.yes = true
		case arg == "--help" || arg == "-h":
			found.help = true
		case arg == "--repo":
			if i+1 >= len(args) {
				return nil, flags{}, UsageError("--repo needs a folder.")
			}
			i++
			found.repo = args[i]
		case strings.HasPrefix(arg, "--repo="):
			found.repo = strings.TrimPrefix(arg, "--repo=")
		default:
			rest = append(rest, arg)
		}
	}
	return rest, found, nil
}

// cancelOn cancels when an interrupt arrives, until the returned function
// is called.
func cancelOn(interrupt <-chan struct{}, cancel context.CancelFunc) (stop func()) {
	done := make(chan struct{})
	go func() {
		select {
		case <-interrupt:
			cancel()
		case <-done:
		}
	}()
	return func() { close(done) }
}

// Run runs one command line and returns its exit code: 0, 1 for a refusal
// or failure, 2 for a wrong command line.
func Run(ctx context.Context, args []string, out, diagnostics io.Writer, settings Settings) int {
	rest, given, err := globals(args)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 2
	}
	asJSON, repo := given.asJSON, given.repo
	settings.Yes = settings.Yes || given.yes
	if given.help {
		fmt.Fprint(out, Usage())
		return 0
	}
	if repo != "" {
		// Relative to the current folder, wherever the call goes: the app
		// reads anything but an absolute path as a workspace's name.
		absolute, err := filepath.Abs(repo)
		if err != nil {
			fmt.Fprintln(diagnostics, "runnir: --repo could not be read as a folder")
			return 2
		}
		settings.Folder = absolute
	}
	settings.Standalone = settings.Standalone || given.standalone
	if len(rest) == 1 && rest[0] == "doctor" {
		return doctor(ctx, out, diagnostics, settings)
	}
	command, after, ok := Find(rest)
	if !ok {
		fmt.Fprint(diagnostics, Usage())
		return 2
	}
	parsed, err := command.Parse(after, settings.Folder)
	_, detach := parsed.Own["detach"]
	env := settings.Env
	if env == nil {
		env = os.Getenv
	}
	if err == nil && command.Tool == mcptools.StartLocalRun {
		parsed.Arguments, err = startArguments(parsed, env, os.ReadFile)
	}
	if err == nil && command.Tool == mcptools.SetValues {
		parsed.Arguments, err = setArguments(parsed, env, os.ReadFile)
	}
	var arguments json.RawMessage
	if err == nil {
		arguments, err = json.Marshal(parsed.Arguments)
	}
	var usage UsageError
	if errors.As(err, &usage) {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the arguments could not be read")
		return 2
	}
	// SIGTERM (the caller's context) ends a followed run's command too.
	terminated := ctx.Done()
	// Ctrl-C ends a command; a run that is followed it stops first.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	unwatch := cancelOn(settings.Interrupt, cancel)
	defer func() { unwatch() }()
	settings.Tool, settings.Detach = command.Tool, detach
	connection, err := connect(ctx, settings)
	var background backgroundError
	if errors.As(err, &background) {
		fmt.Fprintln(diagnostics, "runnir:", background)
		return 1
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the Core could not start:", err)
		return 1
	}
	defer connection.Close()
	if connection.Standalone {
		arguments = fresh(command.Tool, arguments)
	}
	answer, err := connection.Bridge.CallTool(ctx, &corev1.McpBridgeCallToolRequest{Client: client, Tool: command.Tool, ArgumentsJson: string(arguments)})
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: Runnir could not answer. If the app is starting, try again, or pass --standalone.")
		return 1
	}
	if answer.GetIsError() {
		fmt.Fprintln(diagnostics, inCommands(answer.GetText()))
		// The refusal names the tools' arguments; the command's flags differ.
		if command.Tool == mcptools.StartLocalRun && strings.HasPrefix(answer.GetText(), localstart.EmptyValues) {
			fmt.Fprintln(diagnostics, "On the command line: --secret-file FILE, --var-file FILE, --secret NAME (from the environment), "+
				"--var NAME=VALUE, or --allow-missing-values.")
		}
		// Local runs and their values need no token, so their refusals are
		// not about one.
		if connection.Standalone && connection.NoToken != "" && !localTools[command.Tool] && !valueTools[command.Tool] {
			fmt.Fprintln(diagnostics, connection.NoToken)
		}
		return 1
	}
	if command.Tool == mcptools.StartLocalRun {
		var started struct {
			ExecutionID string `json:"execution_id"`
			Workspace   string `json:"workspace"`
		}
		_ = json.Unmarshal([]byte(answer.GetStructuredJson()), &started)
		if !detach && started.ExecutionID != "" {
			if !asJSON {
				fmt.Fprintf(out, "Started local run %s in %s.\n", started.ExecutionID, started.Workspace)
			}
			// From here an interrupt stops the run instead of the command.
			unwatch()
			unwatch = func() {}
			interrupted := ctx.Err() != nil
			f := follower{bridge: connection.Bridge, repository: settings.Folder, executionID: started.ExecutionID,
				asJSON: asJSON, out: out, diagnostics: diagnostics, interrupt: settings.Interrupt, terminate: terminated}
			return f.follow(context.WithoutCancel(ctx), interrupted)
		}
		if !asJSON {
			fmt.Fprintf(out, "Started local run %s in %s. Follow it with `runnir local get %s --wait end`.\n%s\n",
				started.ExecutionID, started.Workspace, started.ExecutionID, answer.GetStructuredJson())
			return 0
		}
	}
	// A list without GitHub's part answers, and says why in github_problem:
	// standalone, that is most often a missing token.
	if connection.Standalone && connection.NoToken != "" && strings.Contains(answer.GetStructuredJson(), `"github_problem"`) {
		fmt.Fprintln(diagnostics, connection.NoToken)
	}
	// Without the store every name looks missing: say why.
	if command.Tool == mcptools.ListValueSets && connection.NoStore != "" {
		fmt.Fprintln(diagnostics, "Saved values were not read. "+connection.NoStore)
	}
	text := answer.GetText()
	if asJSON {
		if text = answer.GetStructuredJson(); text == "" {
			text = "{}"
		}
	}
	fmt.Fprintln(out, strings.TrimRight(text, "\n"))
	return 0
}

// inCommands names commands where a refusal names tools: the tools'
// sentences are written for MCP clients.
func inCommands(text string) string {
	for _, command := range Commands {
		text = strings.ReplaceAll(text, command.Tool, "`runnir "+strings.Join(command.Words, " ")+"`")
	}
	return text
}

// fresh makes a standalone list of runs ask GitHub first, unless the
// command line said whether to: a Core that lives for one command has no
// sync in the background to fill its cache.
func fresh(tool string, arguments json.RawMessage) json.RawMessage {
	if tool != mcptools.ListRuns {
		return arguments
	}
	var object map[string]any
	if json.Unmarshal(arguments, &object) != nil {
		return arguments
	}
	if _, said := object["refresh"]; said {
		return arguments
	}
	object["refresh"] = true
	out, err := json.Marshal(object)
	if err != nil {
		return arguments
	}
	return out
}
