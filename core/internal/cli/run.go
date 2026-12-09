package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcptools"
)

// connect is Connect, replaced in tests.
var connect = Connect

const client = "runnir CLI"

// Usage lists the commands.
func Usage() string {
	var b strings.Builder
	b.WriteString("usage: runnir COMMAND [ARGUMENTS] [--json] [--repo PATH] [--standalone]\n\n")
	for _, command := range Commands {
		words := strings.Join(command.Words, " ")
		for _, name := range command.Positional {
			words += " " + strings.ToUpper(name)
		}
		fmt.Fprintf(&b, "  %-28s %s\n", words, command.Summary)
	}
	fmt.Fprintf(&b, "  %-28s %s\n", "doctor", "What this command found: the Core, the token's source, the data folder")
	fmt.Fprintf(&b, "  %-28s %s\n", "mcp", "Serve the same tools to an MCP client over stdin and stdout")
	b.WriteString("\nWith the Runnir app running, commands go through it; otherwise they work on the repository of the current folder.\n")
	return b.String()
}

// globals takes --json, --repo, --standalone and --help out of args.
func globals(args []string) (rest []string, asJSON, standalone, help bool, repo string, err error) {
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--json":
			asJSON = true
		case arg == "--standalone":
			standalone = true
		case arg == "--help" || arg == "-h":
			help = true
		case arg == "--repo":
			if i+1 >= len(args) {
				return nil, false, false, false, "", UsageError("--repo needs a folder.")
			}
			i++
			repo = args[i]
		case strings.HasPrefix(arg, "--repo="):
			repo = strings.TrimPrefix(arg, "--repo=")
		default:
			rest = append(rest, arg)
		}
	}
	return rest, asJSON, standalone, help, repo, nil
}

// Run runs one command line and returns its exit code: 0, 1 for a refusal
// or failure, 2 for a wrong command line.
func Run(ctx context.Context, args []string, out, diagnostics io.Writer, settings Settings) int {
	rest, asJSON, standalone, help, repo, err := globals(args)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 2
	}
	if help {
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
	settings.Standalone = settings.Standalone || standalone
	if len(rest) == 1 && rest[0] == "doctor" {
		return doctor(ctx, out, diagnostics, settings)
	}
	command, after, ok := Find(rest)
	if !ok {
		fmt.Fprint(diagnostics, Usage())
		return 2
	}
	arguments, err := command.Arguments(after, settings.Folder)
	var usage UsageError
	if errors.As(err, &usage) {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the arguments could not be read")
		return 2
	}
	connection, err := connect(ctx, settings)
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
		fmt.Fprintln(diagnostics, answer.GetText())
		if connection.Standalone && connection.TokenSource == "" {
			fmt.Fprintln(diagnostics, "No GitHub token was found: set GH_TOKEN, or sign in with `gh auth login`.")
		}
		return 1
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
