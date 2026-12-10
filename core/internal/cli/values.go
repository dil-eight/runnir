package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"runnir/core/internal/headless"
	"runnir/core/internal/keychain"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/values"
)

// valuesSetFlags are `runnir values set`'s own flags, as `local start`'s:
// values from dotenv files, from the environment by name, and NAME=VALUE.
var valuesSetFlags = map[string]bool{"secret-file": true, "var-file": true, "secret": true, "var": true}

// valueTools read or save the values of local runs: only they need the
// Keychain helper.
var valueTools = map[string]bool{mcptools.StartLocalRun: true, mcptools.ListValueSets: true, mcptools.SetValues: true}

// setArguments fills runnir_set_values' secrets and variables from
// `values set`'s own flags.
func setArguments(parsed Parsed, env func(string) string, readFile func(string) ([]byte, error)) (map[string]any, error) {
	sources := values.Sources{SecretFiles: parsed.Own["secret-file"], VarFiles: parsed.Own["var-file"],
		SecretNames: parsed.Own["secret"], Vars: parsed.Own["var"]}
	secrets, variables, err := sources.Given(env, readFile)
	var problem values.Problem
	if errors.As(err, &problem) {
		return nil, UsageError(problem)
	}
	if err != nil {
		return nil, err
	}
	if len(secrets)+len(variables) == 0 {
		return nil, UsageError("Give the values to save with --secret-file, --var-file, --secret or --var.")
	}
	out := parsed.Arguments
	if len(secrets) > 0 {
		out["secrets"] = secrets
	}
	if len(variables) > 0 {
		out["variables"] = variables
	}
	return out, nil
}

// saveValues is the standalone command's answer before values are saved:
// --yes, else a question in the terminal that names the set and the
// names, never a value; or nil and why nobody can be asked.
func saveValues(settings Settings) (func(context.Context, string, []string, []string) error, string) {
	switch {
	case settings.NoSave != "":
		return nil, settings.NoSave
	case settings.Yes:
		return func(context.Context, string, []string, []string) error { return nil }, ""
	case settings.Terminal == nil:
		return nil, "Saving values needs a yes: run the command in a terminal, or pass --yes."
	}
	terminal := settings.Terminal
	return func(ctx context.Context, set string, secrets, variables []string) error {
		var parts []string
		if len(secrets) > 0 {
			parts = append(parts, "secrets "+strings.Join(secrets, ", "))
		}
		if len(variables) > 0 {
			parts = append(parts, "variables "+strings.Join(variables, ", "))
		}
		fmt.Fprintf(terminal.Out, "Save %s into %s in Keychain? [y/N] ", strings.Join(parts, " and "), set)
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
			return mcpbridge.Refusal("Cancelled; nothing was saved.")
		case line := <-answered:
			if answer := strings.ToLower(strings.TrimSpace(line)); answer == "y" || answer == "yes" {
				return nil
			}
			return mcpbridge.Refusal("Not confirmed; nothing was saved.")
		}
	}, ""
}

// DefaultStore is the Keychain helper next to runnir, or why there is
// none.
func DefaultStore(ctx context.Context) (headless.Store, string) {
	helper := keychain.Find()
	if helper == nil {
		return nil, "Saved values need Runnir's Keychain helper, which comes with runnir on a Mac. " +
			"Pass values for one run with --secret-file, --var-file, --secret or --var."
	}
	values, err := keychain.NewValues(ctx, keychain.New(helper))
	if err != nil {
		var problem keychain.Problem
		if errors.As(err, &problem) {
			return nil, string(problem)
		}
		return nil, "Runnir's Keychain helper did not answer."
	}
	return values, ""
}

// storeFor is the store of the command's tool: only the tools of values,
// and the MCP server (no tool), start the helper.
func storeFor(ctx context.Context, settings Settings) (headless.Store, string) {
	if settings.Tool != "" && !valueTools[settings.Tool] {
		return nil, ""
	}
	if settings.Store != nil {
		return settings.Store(ctx)
	}
	return DefaultStore(ctx)
}
