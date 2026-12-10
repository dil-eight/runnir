package headless

import (
	"context"
	"errors"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/valuesets"
)

// Store keeps the saved values of local runs: the app's, through the
// Keychain helper (keychain.Values).
type Store interface {
	Keys(ctx context.Context, workspaceID string) ([]keychain.Key, error)
	Read(ctx context.Context, workspaceID string, keys []keychain.Key) (map[keychain.Key]string, []keychain.Key, error)
	Save(ctx context.Context, workspaceID string, key keychain.Key, value string) error
}

const (
	noStore = "Saved values need Runnir's Keychain helper, which is not here. Pass values for one run with --secret-file, --var-file, --secret or --var."
	noSave  = "Saving values needs a yes, and nobody can be asked here."
)

func keyOf(k *corev1.McpValueKey) keychain.Key {
	return keychain.Key{Name: k.GetName(), Secret: k.GetSecret(), Environment: k.GetEnvironment()}
}

// RunValues reads the saved values of keys; without a store none is saved.
func (a *App) RunValues(ctx context.Context, _, repository string, asked []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	if a.options.Store == nil || len(asked) == 0 {
		return &corev1.McpRunValues{}, nil
	}
	opened, err := a.Open(ctx, "", repository, false)
	if err != nil {
		return nil, err
	}
	keys := make([]keychain.Key, 0, len(asked))
	for _, k := range asked {
		keys = append(keys, keyOf(k))
	}
	values, refused, err := a.options.Store.Read(ctx, opened.GetWorkspace().GetWorkspaceId(), keys)
	if err != nil {
		return nil, mcpbridge.Refusal(storeSentence(err))
	}
	out := &corev1.McpRunValues{}
	for _, k := range asked {
		if value, ok := values[keyOf(k)]; ok {
			out.Values = append(out.Values, &corev1.McpStoredValue{Key: k, Value: value})
		}
	}
	for _, k := range refused {
		out.Refused = append(out.Refused, &corev1.McpValueKey{Name: k.Name, Secret: k.Secret, Environment: k.Environment})
	}
	return out, nil
}

// storeSentence is the helper's own sentence, which never holds a value,
// or a general one.
func storeSentence(err error) string {
	var problem keychain.Problem
	if errors.As(err, &problem) {
		return string(problem)
	}
	return "Keychain did not answer."
}

// inputs are what the value sets are made of: the workflows, the
// environments a run can take, and the saved names with the values of
// saved variables.
func (a *App) inputs(ctx context.Context, repository string) (*corev1.McpOpenedWorkspace, valuesets.Input, error) {
	opened, err := a.Open(ctx, "", repository, false)
	if err != nil {
		return nil, valuesets.Input{}, err
	}
	in := valuesets.Input{}
	if in.Workflows, err = a.core.Workflows(ctx, opened.GetRepositoryId()); err != nil {
		return nil, in, err
	}
	// Without an answer from GitHub, the names the jobs give stand in, as
	// in the app.
	if in.Environments, err = a.core.Environments(ctx, opened.GetRepositoryId()); err != nil {
		in.Environments = nil
	}
	if a.options.Store == nil {
		return opened, in, nil
	}
	id := opened.GetWorkspace().GetWorkspaceId()
	if in.Saved, err = a.options.Store.Keys(ctx, id); err != nil {
		return nil, in, mcpbridge.Refusal(storeSentence(err))
	}
	var variables []keychain.Key
	for _, key := range in.Saved {
		if !key.Secret {
			variables = append(variables, key)
		}
	}
	if len(variables) > 0 {
		in.Variables, _, _ = a.options.Store.Read(ctx, id, variables)
	}
	return opened, in, nil
}

// List is runnir_list_value_sets: without a store, the names the
// workflows read, none saved.
func (a *App) List(ctx context.Context, _, repository string) (*corev1.McpValueSets, error) {
	opened, in, err := a.inputs(ctx, repository)
	if err != nil {
		return nil, err
	}
	return valuesets.Sets(opened.GetWorkspace().GetName(), in), nil
}

// Set is runnir_set_values: the set must be one List answers, names are
// upper-cased as GitHub keeps them, and nothing is saved before a yes,
// which is asked with the names and never a value.
func (a *App) Set(ctx context.Context, request *corev1.McpRequest) (*corev1.McpSavedValues, error) {
	if a.options.Store == nil {
		return nil, mcpbridge.Refusal(firstOf(a.options.NoStore, noStore))
	}
	opened, in, err := a.inputs(ctx, request.GetRepository())
	if err != nil {
		return nil, err
	}
	sets := valuesets.Sets(opened.GetWorkspace().GetName(), in)
	asked := strings.TrimSpace(request.GetSet())
	environment, found := "", false
	var names []string
	for _, set := range sets.GetSets() {
		names = append(names, set.GetName())
		if !found && strings.EqualFold(set.GetName(), asked) {
			found = true
			if set.GetName() != valuesets.Repository {
				environment = set.GetName()
			}
		}
	}
	if !found {
		return nil, mcpbridge.Refusal(opened.GetWorkspace().GetName() + " has no set named " + asked + ". Its sets: " + strings.Join(names, ", ") + ".")
	}
	type entry struct {
		key   keychain.Key
		value string
	}
	var entries []entry
	var secrets, variables []string
	seen := map[string]bool{}
	for _, list := range []struct {
		values []*corev1.McpValue
		secret bool
	}{{request.GetSecrets(), true}, {request.GetVariables(), false}} {
		for _, v := range list.values {
			name := strings.ToUpper(v.GetName())
			if seen[name] {
				return nil, mcpbridge.Refusal(name + " is given more than once (names are not case-sensitive).")
			}
			seen[name] = true
			entries = append(entries, entry{keychain.Key{Name: name, Secret: list.secret, Environment: environment}, v.GetValue()})
			if list.secret {
				secrets = append(secrets, name)
			} else {
				variables = append(variables, name)
			}
		}
	}
	sort.Strings(secrets)
	sort.Strings(variables)
	setName := firstOf(environment, valuesets.Repository)
	if a.options.SaveValues == nil {
		return nil, mcpbridge.Refusal(firstOf(a.options.NoSave, noSave))
	}
	if err := a.options.SaveValues(ctx, setName, secrets, variables); err != nil {
		return nil, err
	}
	id := opened.GetWorkspace().GetWorkspaceId()
	var done []string
	for _, e := range entries {
		if err := a.options.Store.Save(ctx, id, e.key, e.value); err != nil {
			why := "Keychain did not save " + e.key.Name + " (" + strings.TrimSuffix(storeSentence(err), ".") + "); "
			if len(done) == 0 {
				return nil, mcpbridge.Refusal(why + "nothing was saved.")
			}
			return nil, mcpbridge.Refusal(why + "saved before it: " + strings.Join(done, ", ") + ".")
		}
		done = append(done, e.key.Name)
	}
	return &corev1.McpSavedValues{Workspace: opened.GetWorkspace().GetName(), Set: setName, Secrets: secrets, Variables: variables}, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
