package cli

import (
	"context"
	"fmt"
	"io"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/headless"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

func toolLine(kind string, tool *corev1.ToolStatus) string {
	line := kind
	if tool.GetVersion() != "" {
		line += " " + tool.GetVersion()
	}
	if tool.GetPath() != "" {
		line += " (" + tool.GetPath() + ")"
	}
	return line
}

// actLine names the act local runs would use: the bundled one, else the
// one installed on this computer.
func actLine(readiness *corev1.ToolReadiness) string {
	found := corev1.ToolState_TOOL_STATE_FOUND
	bundled, installed := readiness.GetBundledAct(), readiness.GetInstalledAct()
	switch {
	case bundled.GetState() == found:
		return toolLine("bundled", bundled)
	case installed.GetState() == found:
		return toolLine("installed", installed)
	case installed.GetState() == corev1.ToolState_TOOL_STATE_UNSUPPORTED:
		return toolLine("installed", installed) + ", too old for local runs"
	case installed.GetDetail() != "" && installed.GetState() != corev1.ToolState_TOOL_STATE_MISSING:
		return "not usable (" + installed.GetDetail() + ")"
	}
	return "not found; install it (`brew install act`) to run workflows here"
}

func engineLine(engine *corev1.ContainerEngine) string {
	name := engine.GetName()
	if name == "" {
		name = "Docker"
	}
	switch engine.GetState() {
	case corev1.ToolState_TOOL_STATE_FOUND:
		return name + ", running"
	case corev1.ToolState_TOOL_STATE_STOPPED:
		return name + ", not running"
	case corev1.ToolState_TOOL_STATE_UNSUPPORTED:
		return name + ", not usable for local runs" + detail(engine.GetDetail())
	case corev1.ToolState_TOOL_STATE_FAILED:
		return "the check did not finish" + detail(engine.GetDetail())
	}
	return "none found; local runs need Docker or an engine that speaks its API"
}

func detail(text string) string {
	if text == "" {
		return ""
	}
	return " (" + text + ")"
}

// doctor says what the CLI found. It never prints a token.
func doctor(ctx context.Context, out, diagnostics io.Writer, settings Settings) int {
	connection, err := connect(ctx, settings)
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the Core could not start:", err)
		return 1
	}
	defer connection.Close()
	if connection.Standalone {
		fmt.Fprintln(out, "Core: standalone (the Runnir app is not running, or --standalone was given)")
		if connection.TokenSource == "" {
			fmt.Fprintln(out, "GitHub token: none found; set GH_TOKEN, sign in with `gh auth login`, or sign in to the Runnir app")
		} else {
			fmt.Fprintln(out, "GitHub token: from "+connection.TokenSource)
		}
		switch {
		case connection.Enterprise == "":
		case connection.EnterpriseSource != "":
			fmt.Fprintf(out, "GitHub (%s): token from %s\n", connection.Enterprise, connection.EnterpriseSource)
		default:
			fmt.Fprintf(out, "GitHub (%s): no token. %s\n", connection.Enterprise, connection.NoToken)
		}
	} else {
		fmt.Fprintln(out, "Core: the Runnir app's")
		fmt.Fprintln(out, "GitHub token: the app's sign-in")
	}
	if connection.Readiness != nil {
		readiness := connection.Readiness(ctx)
		fmt.Fprintln(out, "act: "+actLine(readiness))
		fmt.Fprintln(out, "Container engine: "+engineLine(readiness.GetEngine()))
		if listens(settings.DataDir, server.CLISocketName) {
			fmt.Fprintln(out, "Background Core: running (it holds the local runs that are going)")
		} else {
			fmt.Fprintln(out, "Background Core: none")
		}
		settings.Tool = mcptools.ListValueSets
		if _, why := storeFor(ctx, settings); why == "" {
			fmt.Fprintln(out, "Keychain helper: answers (saved values are shared with the Runnir app)")
		} else {
			fmt.Fprintln(out, "Keychain helper: "+why)
		}
	}
	fmt.Fprintln(out, "Data folder: "+settings.DataDir)
	if root, err := headless.WorkingTree(settings.Folder); err == nil {
		fmt.Fprintln(out, "Repository: "+root)
	} else {
		fmt.Fprintln(out, "Repository: this folder is not inside a Git working tree")
	}
	return 0
}
