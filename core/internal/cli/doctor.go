package cli

import (
	"context"
	"fmt"
	"io"

	"runnir/core/internal/headless"
)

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
			fmt.Fprintln(out, "GitHub token: none found; set GH_TOKEN or sign in with `gh auth login`")
		} else {
			fmt.Fprintln(out, "GitHub token: from "+connection.TokenSource)
		}
	} else {
		fmt.Fprintln(out, "Core: the Runnir app's")
		fmt.Fprintln(out, "GitHub token: the app's sign-in")
	}
	fmt.Fprintln(out, "Data folder: "+settings.DataDir)
	if root, err := headless.WorkingTree(settings.Folder); err == nil {
		fmt.Fprintln(out, "Repository: "+root)
	} else {
		fmt.Fprintln(out, "Repository: this folder is not inside a Git working tree")
	}
	return 0
}
