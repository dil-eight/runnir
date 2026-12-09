package cli

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"runnir/core/internal/mcptools"
)

func properties(t *testing.T, tool string) map[string]map[string]any {
	t.Helper()
	for _, entry := range mcptools.Catalog {
		if entry.Name == tool {
			var schema struct {
				Properties map[string]map[string]any `json:"properties"`
			}
			if err := json.Unmarshal(entry.InputSchema, &schema); err != nil {
				t.Fatal(err)
			}
			return schema.Properties
		}
	}
	t.Fatalf("no tool %s", tool)
	return nil
}

// later lists the tools whose commands come with part 3.
var later = map[string]bool{mcptools.ListValueSets: true, mcptools.SetValues: true}

func TestEveryToolHasACommand(t *testing.T) {
	have := map[string]bool{}
	for _, command := range Commands {
		have[command.Tool] = true
	}
	for _, tool := range mcptools.Catalog {
		if !have[tool.Name] && !later[tool.Name] {
			t.Errorf("%s has no command", tool.Name)
		}
		if have[tool.Name] && later[tool.Name] {
			t.Errorf("%s has a command: take it out of later", tool.Name)
		}
	}
}

func TestCommandsNameOnlyRealArguments(t *testing.T) {
	seen := map[string]bool{}
	for _, command := range Commands {
		words := strings.Join(command.Words, " ")
		if seen[words] {
			t.Errorf("%q twice", words)
		}
		seen[words] = true
		props := properties(t, command.Tool)
		for _, name := range command.Positional {
			if _, ok := props[name]; !ok {
				t.Errorf("%q: positional %q is not an argument of %s", words, name, command.Tool)
			}
		}
		for flag, name := range command.Rename {
			if _, ok := props[name]; !ok {
				t.Errorf("%q: --%s names %q, not an argument of %s", words, flag, name, command.Tool)
			}
		}
	}
}

func arguments(t *testing.T, line string) map[string]any {
	t.Helper()
	command, rest, ok := Find(strings.Fields(line))
	if !ok {
		t.Fatalf("no command for %q", line)
	}
	raw, err := command.Arguments(rest, "/repo")
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestArguments(t *testing.T) {
	cases := []struct {
		line string
		want map[string]any
	}{
		{"workflows list", map[string]any{"repository": "/repo"}},
		{"workflows get ci.yml", map[string]any{"repository": "/repo", "workflow": "ci.yml"}},
		{"plan pull_request --target main", map[string]any{"repository": "/repo", "scenario": "pull_request", "target": "main"}},
		{"runs list --status failed --limit 5 --refresh", map[string]any{"repository": "/repo", "status": "failed", "limit": float64(5), "refresh": true}},
		{"runs get 42", map[string]any{"repository": "/repo", "run_id": float64(42)}},
		{"runs rerun 42 --mode job --job-id=7", map[string]any{"repository": "/repo", "run_id": float64(42), "mode": "job", "job_id": float64(7)}},
		{"logs 7 --search error --lines 50", map[string]any{"repository": "/repo", "job_id": float64(7), "search": "error", "lines": float64(50)}},
		{"dispatch ci.yml --ref main --input env=prod --input dry=true", map[string]any{"repository": "/repo", "workflow": "ci.yml", "ref": "main", "inputs": map[string]any{"env": "prod", "dry": "true"}}},
		{"local list", map[string]any{"repository": "/repo"}},
		{"local get exec_1 --wait end --job test", map[string]any{"repository": "/repo", "execution_id": "exec_1", "wait": "end", "job": "test"}},
		{"local stop exec_1", map[string]any{"repository": "/repo", "execution_id": "exec_1"}},
		{"local start pull_request --target main --allow-missing-values", map[string]any{"repository": "/repo", "scenario": "pull_request", "target": "main", "allow_missing_values": true}},
		{"prs", map[string]any{}},
		{"workspaces", map[string]any{}},
	}
	for _, c := range cases {
		if got := arguments(t, c.line); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.line, got, c.want)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	for _, line := range []string{
		"runs get", "runs get 42 43", "runs get abc", "runs list --nope 1", "runs list --limit", "runs list --limit x",
		"dispatch ci.yml --input novalue", "local start --secrets A=b", "local start --workflows ci", "local start --detach=1",
		"local start --secret-file", "local get exec_1 --detach",
	} {
		command, rest, ok := Find(strings.Fields(line))
		if !ok {
			t.Fatalf("no command for %q", line)
		}
		_, err := command.Arguments(rest, "/repo")
		var usage UsageError
		if !errors.As(err, &usage) {
			t.Errorf("%q: got %v, want a usage error", line, err)
		}
	}
}

func TestFindTakesTheLongestMatch(t *testing.T) {
	command, rest, ok := Find([]string{"runs", "get", "5"})
	if !ok || command.Tool != mcptools.GetRun || len(rest) != 1 {
		t.Fatalf("got %v %v %v", command.Words, rest, ok)
	}
	if _, _, ok := Find([]string{"nope"}); ok {
		t.Fatal("found a command for nope")
	}
	var words []string
	for _, c := range Commands {
		words = append(words, strings.Join(c.Words, " "))
	}
	if !sort.StringsAreSorted(words) {
		t.Errorf("keep Commands sorted by words: %v", words)
	}
}
