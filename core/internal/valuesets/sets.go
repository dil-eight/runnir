// Package valuesets says, for runnir_list_value_sets without the app, what
// the app's Secrets and Variables pane shows: per set, the names the
// workflows read and whether each is saved, comes from the Repository, is
// missing or not needed. It ports WorkspaceValuesModel.rebuild() and
// McpValueSetsBuilder; contracts/fixtures/value-sets.json holds the two to
// the same answers.
package valuesets

import (
	"slices"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
)

// Repository is the name of the set every job gets.
const Repository = "Repository"

type Input struct {
	Workflows []*corev1.Workflow
	// Environments a local run can take (ListEnvironments); nil: the names
	// the jobs give.
	Environments []string
	Saved        []keychain.Key
	// Values of saved variables, shown in the answer; a secret's is never.
	Variables map[keychain.Key]string
}

type placedJob struct {
	job         *corev1.Job
	environment string
}

// Sets is what runnir_list_value_sets answers: the Repository first, then
// each environment in the picker's order, each with its secrets, then its
// variables, by name.
func Sets(workspace string, in Input) *corev1.McpValueSets {
	saved := map[keychain.Key]bool{}
	savedIn := map[string]bool{}
	for _, key := range in.Saved {
		saved[key] = true
		if key.Environment != "" {
			savedIn[key.Environment] = true
		}
	}
	var jobs []*corev1.Job
	namedByJobs := map[string]bool{}
	for _, workflow := range in.Workflows {
		for _, job := range workflow.GetJobs() {
			jobs = append(jobs, job)
			if job.GetEnvironment() != "" {
				namedByJobs[job.GetEnvironment()] = true
			}
		}
	}
	named := namedByJobs
	if in.Environments != nil {
		named = map[string]bool{}
		for _, e := range in.Environments {
			named[e] = true
		}
	}
	environments := map[string]bool{}
	for e := range named {
		environments[e] = true
	}
	for e := range savedIn {
		environments[e] = true
	}
	// A job whose environment an expression picks may run in any of them.
	var placed []placedJob
	for _, job := range jobs {
		if job.GetEnvironmentExpression() && len(named) > 0 {
			for _, e := range sortedKeys(named) {
				placed = append(placed, placedJob{job, e})
			}
			continue
		}
		placed = append(placed, placedJob{job, job.GetEnvironment()})
	}
	// Who reads each name of a set: in the Repository every workflow that
	// names it, in an environment the jobs that may deploy there.
	readers := func(set string) map[keychain.Key]bool {
		out := map[keychain.Key]bool{}
		add := func(names []string, secret bool) {
			for _, name := range names {
				out[keychain.Key{Name: name, Secret: secret, Environment: set}] = true
			}
		}
		if set != "" {
			for _, p := range placed {
				if p.environment == set {
					add(p.job.GetSecrets(), true)
					add(p.job.GetVariables(), false)
				}
			}
			return out
		}
		for _, workflow := range in.Workflows {
			add(workflow.GetSecrets(), true)
			add(workflow.GetVariables(), false)
		}
		return out
	}
	// A Repository value is needed unless every job reading the name deploys
	// to an environment that sets its own.
	needed := func(key keychain.Key) bool {
		reading := 0
		for _, p := range placed {
			names := p.job.GetVariables()
			if key.Secret {
				names = p.job.GetSecrets()
			}
			if !slices.Contains(names, key.Name) {
				continue
			}
			reading++
			if p.environment == "" || !saved[keychain.Key{Name: key.Name, Secret: key.Secret, Environment: p.environment}] {
				return true
			}
		}
		return reading == 0
	}
	out := &corev1.McpValueSets{Workspace: workspace}
	for _, set := range append([]string{""}, pickerOrder(environments)...) {
		entry := &corev1.McpValueSet{Name: set, Stale: set != "" && savedIn[set] && !named[set]}
		if set == "" {
			entry.Name = Repository
		}
		for _, key := range listOrder(readers(set)) {
			repositoryKey := keychain.Key{Name: key.Name, Secret: key.Secret}
			state := corev1.McpValueState_MCP_VALUE_STATE_MISSING
			switch {
			case saved[key]:
				state = corev1.McpValueState_MCP_VALUE_STATE_SAVED
			case set != "" && saved[repositoryKey]:
				state = corev1.McpValueState_MCP_VALUE_STATE_FROM_REPOSITORY
			case set == "" && !needed(key):
				state = corev1.McpValueState_MCP_VALUE_STATE_NOT_NEEDED
			}
			value := ""
			if !key.Secret && saved[key] {
				value = in.Variables[key]
			}
			entry.Names = append(entry.Names, &corev1.McpValueName{Name: key.Name, Secret: key.Secret, State: state, Value: value})
		}
		out.Sets = append(out.Sets, entry)
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// pickerOrder sorts ignoring case, as the app's environment picker.
func pickerOrder(m map[string]bool) []string {
	out := sortedKeys(m)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// listOrder is McpValueSetsBuilder's: the secrets by name, then the
// variables by name.
func listOrder(m map[keychain.Key]bool) []keychain.Key {
	out := make([]keychain.Key, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Secret != out[j].Secret {
			return out[i].Secret
		}
		return out[i].Name < out[j].Name
	})
	return out
}
