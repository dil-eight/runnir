package valuesets

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
)

// The shape of contracts/fixtures/value-sets.json, which the app's
// ValueSetsFixtureTests answers too.
type fixture struct {
	Cases []struct {
		Name      string `json:"name"`
		Workflows []struct {
			ID        string   `json:"id"`
			Secrets   []string `json:"secrets"`
			Variables []string `json:"variables"`
			Jobs      []struct {
				ID                    string   `json:"id"`
				Environment           string   `json:"environment"`
				EnvironmentExpression bool     `json:"environment_expression"`
				Secrets               []string `json:"secrets"`
				Variables             []string `json:"variables"`
			} `json:"jobs"`
		} `json:"workflows"`
		Environments []string `json:"environments"`
		Saved        []struct {
			Name        string `json:"name"`
			Secret      bool   `json:"secret"`
			Environment string `json:"environment"`
			Value       string `json:"value"`
		} `json:"saved"`
		Want []set `json:"want"`
	} `json:"cases"`
}

type set struct {
	Name  string `json:"name"`
	Stale bool   `json:"stale"`
	Names []name `json:"names"`
}

type name struct {
	Name   string `json:"name"`
	Secret bool   `json:"secret"`
	State  string `json:"state"`
	Value  string `json:"value"`
}

var states = map[corev1.McpValueState]string{
	corev1.McpValueState_MCP_VALUE_STATE_SAVED:           "saved",
	corev1.McpValueState_MCP_VALUE_STATE_FROM_REPOSITORY: "from_repository",
	corev1.McpValueState_MCP_VALUE_STATE_MISSING:         "missing",
	corev1.McpValueState_MCP_VALUE_STATE_NOT_NEEDED:      "not_needed",
}

func TestTheFixtureMatches(t *testing.T) {
	data, err := os.ReadFile("../../../contracts/fixtures/value-sets.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) < 8 {
		t.Fatalf("%d cases", len(f.Cases))
	}
	for _, c := range f.Cases {
		in := Input{Environments: c.Environments, Variables: map[keychain.Key]string{}}
		for _, w := range c.Workflows {
			workflow := &corev1.Workflow{Id: w.ID, Secrets: w.Secrets, Variables: w.Variables}
			for _, j := range w.Jobs {
				workflow.Jobs = append(workflow.Jobs, &corev1.Job{Id: j.ID, Environment: j.Environment,
					EnvironmentExpression: j.EnvironmentExpression, Secrets: j.Secrets, Variables: j.Variables})
			}
			in.Workflows = append(in.Workflows, workflow)
		}
		for _, s := range c.Saved {
			key := keychain.Key{Name: s.Name, Secret: s.Secret, Environment: s.Environment}
			in.Saved = append(in.Saved, key)
			if !s.Secret {
				in.Variables[key] = s.Value
			}
		}
		answer := Sets("repo", in)
		if answer.GetWorkspace() != "repo" {
			t.Errorf("%s: workspace %q", c.Name, answer.GetWorkspace())
		}
		got := []set{}
		for _, s := range answer.GetSets() {
			entry := set{Name: s.GetName(), Stale: s.GetStale(), Names: []name{}}
			for _, n := range s.GetNames() {
				entry.Names = append(entry.Names, name{Name: n.GetName(), Secret: n.GetSecret(), State: states[n.GetState()], Value: n.GetValue()})
			}
			got = append(got, entry)
		}
		if !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s:\n got %v\nwant %v", c.Name, fmt.Sprint(got), fmt.Sprint(c.Want))
		}
	}
}

func TestASecretsValueIsNeverAnswered(t *testing.T) {
	key := keychain.Key{Name: "TOKEN", Secret: true}
	answer := Sets("repo", Input{
		Workflows: []*corev1.Workflow{{Id: "ci.yml", Secrets: []string{"TOKEN"}}},
		Saved:     []keychain.Key{key},
		Variables: map[keychain.Key]string{key: "s3cret"},
	})
	if got := answer.GetSets()[0].GetNames()[0].GetValue(); got != "" {
		t.Fatalf("a secret's value: %q", got)
	}
}
