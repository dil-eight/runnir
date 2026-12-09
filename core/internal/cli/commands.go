// Package cli is Runnir's command line: one command per tool of
// mcptools.Catalog, with the tool's arguments as flags
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"runnir/core/internal/mcptools"
)

// Command is one command line form of a tool.
type Command struct {
	Words      []string
	Tool       string
	Positional []string
	Rename     map[string]string
	Summary    string
}

// Commands, sorted by their words.
var Commands = []Command{
	{Words: []string{"dispatch"}, Tool: mcptools.DispatchWorkflow, Positional: []string{"workflow"}, Rename: map[string]string{"input": "inputs"}, Summary: "Start a workflow on GitHub"},
	{Words: []string{"logs"}, Tool: mcptools.GetJobLog, Positional: []string{"job_id"}, Summary: "Read a job's log"},
	{Words: []string{"plan"}, Tool: mcptools.PlanScenario, Positional: []string{"scenario"}, Summary: "What a pull request, push, merge or tag starts"},
	{Words: []string{"prs"}, Tool: mcptools.ListPullRequests, Summary: "Your pull requests with their CI"},
	{Words: []string{"runs", "cancel"}, Tool: mcptools.CancelRun, Positional: []string{"run_id"}, Summary: "Cancel a run on GitHub"},
	{Words: []string{"runs", "get"}, Tool: mcptools.GetRun, Positional: []string{"run_id"}, Summary: "A run and its jobs"},
	{Words: []string{"runs", "list"}, Tool: mcptools.ListRuns, Summary: "Runs on GitHub, newest first"},
	{Words: []string{"runs", "rerun"}, Tool: mcptools.RerunRun, Positional: []string{"run_id"}, Summary: "Re-run on GitHub"},
	{Words: []string{"workflows", "get"}, Tool: mcptools.GetWorkflow, Positional: []string{"workflow"}, Summary: "One workflow with actionlint's problems"},
	{Words: []string{"workflows", "list"}, Tool: mcptools.ListWorkflows, Summary: "The repository's workflows"},
	{Words: []string{"workspaces"}, Tool: mcptools.ListWorkspaces, Summary: "The workspaces Runnir knows"},
}

// UsageError is a wrong command line; the CLI exits 2 for it.
type UsageError string

func (e UsageError) Error() string { return string(e) }

func usagef(format string, args ...any) error { return UsageError(fmt.Sprintf(format, args...)) }

// Find is the command whose words start args, the longest first, and what
// follows them.
func Find(args []string) (Command, []string, bool) {
	best := -1
	for i, command := range Commands {
		if len(command.Words) > len(args) {
			continue
		}
		match := true
		for j, word := range command.Words {
			if args[j] != word {
				match = false
				break
			}
		}
		if match && (best < 0 || len(command.Words) > len(Commands[best].Words)) {
			best = i
		}
	}
	if best < 0 {
		return Command{}, nil, false
	}
	return Commands[best], args[len(Commands[best].Words):], true
}

type property struct {
	Type any `json:"type"`
}

func (p property) kind() string {
	if s, ok := p.Type.(string); ok {
		return s
	}
	return "string"
}

// schema reads the argument names and kinds of the command's tool, and
// which of them it requires.
func (c Command) schema() (map[string]property, []string) {
	for _, tool := range mcptools.Catalog {
		if tool.Name == c.Tool {
			var parsed struct {
				Properties map[string]property `json:"properties"`
				Required   []string            `json:"required"`
			}
			_ = json.Unmarshal(tool.InputSchema, &parsed)
			return parsed.Properties, parsed.Required
		}
	}
	return nil, nil
}

// scalar reads text as the JSON kind an argument has.
func scalar(name, kind, text string) (any, error) {
	switch kind {
	case "integer":
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, usagef("%s must be a whole number.", name)
		}
		return n, nil
	case "number":
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, usagef("%s must be a number.", name)
		}
		return n, nil
	case "boolean":
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, usagef("%s must be true or false.", name)
		}
		return b, nil
	default:
		return text, nil
	}
}

// Arguments turns what follows a command's words into its tool's
// arguments. Unknown flags and missing values are usage errors; whether a
// value is allowed is the tool's own check.
func (c Command) Arguments(args []string, repository string) (json.RawMessage, error) {
	props, required := c.schema()
	out := map[string]any{}
	if _, takes := props["repository"]; takes {
		out["repository"] = repository
	}
	position := 0
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			if position >= len(c.Positional) {
				return nil, usagef("Unexpected argument %q.", arg)
			}
			name := c.Positional[position]
			value, err := scalar(name, props[name].kind(), arg)
			if err != nil {
				return nil, err
			}
			out[name] = value
			position++
			continue
		}
		flag, inline, hasInline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		name := strings.ReplaceAll(flag, "-", "_")
		if renamed, ok := c.Rename[flag]; ok {
			name = renamed
		}
		prop, known := props[name]
		if !known || name == "repository" {
			return nil, usagef("--%s is not a flag of this command.", flag)
		}
		kind := prop.kind()
		if kind == "boolean" && !hasInline {
			out[name] = true
			continue
		}
		text := inline
		if !hasInline {
			if i+1 >= len(args) {
				return nil, usagef("--%s needs a value.", flag)
			}
			i++
			text = args[i]
		}
		switch kind {
		case "object":
			key, value, ok := strings.Cut(text, "=")
			if !ok || key == "" {
				return nil, usagef("--%s takes NAME=VALUE.", flag)
			}
			object, _ := out[name].(map[string]any)
			if object == nil {
				object = map[string]any{}
			}
			object[key] = value
			out[name] = object
		case "array":
			list, _ := out[name].([]any)
			out[name] = append(list, text)
		default:
			value, err := scalar("--"+flag, kind, text)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
	}
	for _, name := range c.Positional {
		if _, given := out[name]; !given && slices.Contains(required, name) {
			return nil, usagef("Give the %s.", strings.ReplaceAll(name, "_", " "))
		}
	}
	return json.Marshal(out)
}
