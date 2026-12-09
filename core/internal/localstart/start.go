package localstart

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

type Workflow struct {
	Workflow string
	Jobs     []string
}

type Request struct {
	Client              string // who starts it ("claude-code", "runnir CLI")
	RepositoryID        string
	Workspace           string // the workspace's name, for sentences
	Scenario            *corev1.Scenario
	Workflows           []Workflow
	Environment         string
	AllowMissingValues  bool
	MacosWithoutSandbox bool
	UseInstalledAct     bool
	// Values for this run only, by name in any case; they win over saved ones.
	Secrets, Variables map[string]string
}

type Started struct {
	ExecutionID string
	Environment string
	// "secrets.API_KEY", "vars.REGION".
	Passed, Empty []string
	// Given names the run does not read.
	Unused []string
}

type Core interface {
	PrepareLocalRun(context.Context, *corev1.PrepareLocalRunRequest) (*corev1.PrepareLocalRunResponse, error)
	ConfirmLocalRun(context.Context, *corev1.ConfirmLocalRunRequest) (*corev1.ConfirmLocalRunResponse, error)
	// GoingLocalRun is a local run of the repository that has not finished.
	GoingLocalRun(repositoryID string) (executionID string, going bool)
}

type Asker interface {
	RunValues(ctx context.Context, keys []*corev1.McpValueKey) (*corev1.McpRunValues, error)
	// ConfirmUnsandboxed is nil for a yes, and why not otherwise.
	ConfirmUnsandboxed(ctx context.Context, jobs []string) error
}

const notPlanned = "Runnir Core did not plan the run."

type starter struct {
	ctx         context.Context
	core        Core
	request     Request
	ticks       map[string][]string // nil: the scenario's
	unsandboxed bool
}

func (s *starter) prepare() (*corev1.PrepareLocalRunResponse, error) {
	asked := &corev1.PrepareLocalRunRequest{RepositoryId: s.request.RepositoryID, Scenario: s.request.Scenario,
		UseInstalledAct: s.request.UseInstalledAct, HostUnsandboxed: s.unsandboxed}
	workflows := slices.Sorted(maps.Keys(s.ticks))
	for _, workflow := range workflows {
		asked.Selection = append(asked.Selection, &corev1.LocalRunSelection{WorkflowId: workflow, JobIds: s.ticks[workflow]})
	}
	prepared, err := s.core.PrepareLocalRun(s.ctx, asked)
	if err != nil {
		return nil, err
	}
	if prepared.GetPlan() == nil {
		return nil, refuse(notPlanned)
	}
	return prepared, nil
}

func name(key *corev1.McpValueKey) string {
	if key.GetSecret() {
		return "secrets." + key.GetName()
	}
	return "vars." + key.GetName()
}

func upper(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for name, value := range values {
		out[strings.ToUpper(name)] = value
	}
	return out
}

// EmptyValues begins the refusal of a run whose values are empty.
const EmptyValues = "These values of the run are empty: "

// Start plans the run as asked, checks what Run Locally's review shows a
// person, and starts it. Every refusal says what to do next.
func Start(ctx context.Context, core Core, asker Asker, r Request) (Started, error) {
	if id, going := core.GoingLocalRun(r.RepositoryID); going {
		return Started{}, refuse("A local run of " + r.Workspace + " is still going (" + id + "). " +
			"Wait for it with runnir_get_local_run, or stop it with runnir_stop_local_run.")
	}
	s := &starter{ctx: ctx, core: core, request: r}
	prepared, err := s.prepare()
	if err != nil {
		return Started{}, err
	}
	named := map[string]bool{}
	if len(r.Workflows) > 0 {
		if s.ticks, named, err = selection(r.Workflows, prepared.GetPlan().GetLanes()); err != nil {
			return Started{}, err
		}
		if prepared, err = s.prepare(); err != nil {
			return Started{}, err
		}
	}
	if r.MacosWithoutSandbox {
		if len(prepared.GetPlan().GetHostJobs()) == 0 {
			return Started{}, refuse("No macOS job is in this run, so there is nothing to run without the sandbox. Name the macOS jobs in workflows.")
		}
		s.unsandboxed = true
		if prepared, err = s.prepare(); err != nil {
			return Started{}, err
		}
	}
	plan := prepared.GetPlan()
	if len(plan.GetBlockers()) > 0 {
		return Started{}, refuse("Runnir can't start this run: " + strings.Join(plan.GetBlockers(), " "))
	}
	var unnamed []string
	selected := false
	for _, lane := range plan.GetLanes() {
		for _, job := range lane.GetJobs() {
			if !job.GetSelected() {
				continue
			}
			selected = true
			if isHost(job) && !named[key(lane.GetWorkflowId(), job.GetId())] {
				unnamed = append(unnamed, job.GetId())
			}
		}
	}
	if len(unnamed) > 0 {
		return Started{}, refuse("This run would also run " + strings.Join(unnamed, ", ") + " on this Mac. macOS jobs run only when named: name them in workflows.")
	}
	if !selected {
		return Started{}, refuse("Nothing in this scenario can run here. runnir_plan_scenario shows what it starts.")
	}
	environment := plan.GetEnvironment()
	if len(plan.GetEnvironments()) > 0 && r.Environment != "" {
		index := slices.IndexFunc(plan.GetEnvironments(), func(known string) bool { return strings.EqualFold(known, r.Environment) })
		if index < 0 {
			return Started{}, refuse("This run can take the values of " + strings.Join(plan.GetEnvironments(), ", ") + " or the Repository's, not " + r.Environment + ".")
		}
		environment = plan.GetEnvironments()[index]
	}

	secrets, variables, started, err := values(ctx, asker, plan, environment, r)
	if err != nil {
		return Started{}, err
	}
	started.Environment = environment
	if len(started.Empty) > 0 && !r.AllowMissingValues {
		set := "the Repository"
		if environment != "" {
			set = environment + " (or the Repository)"
		}
		return Started{}, refuse(EmptyValues + strings.Join(started.Empty, ", ") + ". Save them into " + set +
			" with runnir_set_values, pass them for this run (secrets, variables), or pass allow_missing_values to run without them.")
	}
	if plan.GetHostUnsandboxed() {
		if err := asker.ConfirmUnsandboxed(ctx, plan.GetHostJobs()); err != nil {
			return Started{}, err
		}
		// The Core keeps a confirmation two minutes and the question may
		// wait five: plan again for a fresh one, and run only the jobs the
		// user said yes to.
		fresh, err := s.prepare()
		if err != nil {
			return Started{}, err
		}
		// The values were gathered for the first plan's environment and
		// names, so a fresh plan that reads others runs nothing.
		if p := fresh.GetPlan(); len(p.GetBlockers()) > 0 || !p.GetHostUnsandboxed() || !slices.Equal(p.GetHostJobs(), plan.GetHostJobs()) ||
			!maps.EqualFunc(ticksOf(p.GetLanes()), ticksOf(plan.GetLanes()), slices.Equal[[]string]) ||
			p.GetEnvironment() != plan.GetEnvironment() || !slices.Equal(p.GetEnvironments(), plan.GetEnvironments()) ||
			!slices.Equal(p.GetSecrets(), plan.GetSecrets()) || !slices.Equal(p.GetVariables(), plan.GetVariables()) {
			return Started{}, refuse("The run changed while Runnir asked about it, so nothing ran. Ask again.")
		}
		prepared = fresh
	}
	// A caller that stopped waiting was told nothing ran.
	if err := ctx.Err(); err != nil {
		return Started{}, err
	}
	confirmed, err := core.ConfirmLocalRun(ctx, &corev1.ConfirmLocalRunRequest{ConfirmationId: prepared.GetConfirmationId(),
		Secrets: secrets, Variables: variables, StartedBy: r.Client})
	if err != nil {
		return Started{}, err
	}
	started.ExecutionID = confirmed.GetExecution().GetExecutionId()
	return started, nil
}

// values gathers a value for each name the plan reads: the one given for
// this run, else the saved one of the run's environment, else the
// Repository's. Only names without a given value are read from the store.
// A name whose environment value Keychain refused stays empty: the
// Repository's value is not the one the run should take.
func values(ctx context.Context, asker Asker, plan *corev1.LocalRunPlan, environment string, r Request) (secrets, variables map[string]string, out Started, err error) {
	given := map[bool]map[string]string{true: upper(r.Secrets), false: upper(r.Variables)}
	found := map[bool]map[string]string{true: {}, false: {}}
	var keys, ask []*corev1.McpValueKey
	for _, secret := range plan.GetSecrets() {
		keys = append(keys, &corev1.McpValueKey{Name: secret, Secret: true})
	}
	for _, variable := range plan.GetVariables() {
		keys = append(keys, &corev1.McpValueKey{Name: variable})
	}
	read := map[string]bool{}
	for _, k := range keys {
		read[name(k)] = true
		if value, ok := given[k.GetSecret()][k.GetName()]; ok {
			found[k.GetSecret()][k.GetName()] = value
			continue
		}
		if environment != "" {
			ask = append(ask, &corev1.McpValueKey{Name: k.GetName(), Secret: k.GetSecret(), Environment: environment})
		}
		ask = append(ask, k)
	}
	if len(ask) > 0 {
		stored, err := asker.RunValues(ctx, ask)
		if err != nil {
			return nil, nil, Started{}, err
		}
		refused := map[bool]map[string]bool{true: {}, false: {}}
		for _, k := range stored.GetRefused() {
			if environment != "" && k.GetEnvironment() == environment {
				refused[k.GetSecret()][k.GetName()] = true
			}
		}
		// The environment's value wins: the Repository's is set first and
		// the environment's over it.
		for _, own := range []bool{false, true} {
			for _, v := range stored.GetValues() {
				k := v.GetKey()
				if _, given := given[k.GetSecret()][k.GetName()]; given {
					continue
				}
				if refused[k.GetSecret()][k.GetName()] {
					continue
				}
				if (k.GetEnvironment() != "") == own && (!own || k.GetEnvironment() == environment) {
					found[k.GetSecret()][k.GetName()] = v.GetValue()
				}
			}
		}
	}
	for _, k := range keys {
		if _, ok := found[k.GetSecret()][k.GetName()]; ok {
			out.Passed = append(out.Passed, name(k))
		} else {
			out.Empty = append(out.Empty, name(k))
		}
	}
	for secret, kind := range map[bool]string{true: "secrets.", false: "vars."} {
		for givenName := range given[secret] {
			if !read[kind+givenName] {
				out.Unused = append(out.Unused, kind+givenName)
			}
		}
	}
	sort.Strings(out.Unused)
	return found[true], found[false], out, nil
}
