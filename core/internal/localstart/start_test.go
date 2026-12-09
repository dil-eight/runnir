package localstart

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
)

// fakeCore answers each prepare with the next plan of its queue (the last
// one repeats) and the confirmation "c<n>".
type fakeCore struct {
	plans     []*corev1.LocalRunPlan
	prepared  []*corev1.PrepareLocalRunRequest
	confirmed *corev1.ConfirmLocalRunRequest
	going     string
}

func (c *fakeCore) PrepareLocalRun(_ context.Context, r *corev1.PrepareLocalRunRequest) (*corev1.PrepareLocalRunResponse, error) {
	c.prepared = append(c.prepared, r)
	plan := c.plans[min(len(c.prepared), len(c.plans))-1]
	return &corev1.PrepareLocalRunResponse{Plan: plan, ConfirmationId: "c" + string(rune('0'+len(c.prepared)))}, nil
}

func (c *fakeCore) ConfirmLocalRun(_ context.Context, r *corev1.ConfirmLocalRunRequest) (*corev1.ConfirmLocalRunResponse, error) {
	c.confirmed = r
	return &corev1.ConfirmLocalRunResponse{Execution: &corev1.ExecutionResponse{ExecutionId: "exec_1"}}, nil
}

func (c *fakeCore) GoingLocalRun(string) (string, bool) { return c.going, c.going != "" }

type fakeAsker struct {
	values    *corev1.McpRunValues
	asked     [][]*corev1.McpValueKey
	confirm   error
	confirmed [][]string
	// onValues runs when values are asked, for example to cancel the call.
	onValues func()
}

func (a *fakeAsker) RunValues(_ context.Context, keys []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	a.asked = append(a.asked, keys)
	if a.onValues != nil {
		a.onValues()
	}
	if a.values == nil {
		return &corev1.McpRunValues{}, nil
	}
	return a.values, nil
}

func (a *fakeAsker) ConfirmUnsandboxed(_ context.Context, jobs []string) error {
	a.confirmed = append(a.confirmed, jobs)
	return a.confirm
}

func plan(change func(*corev1.LocalRunPlan)) *corev1.LocalRunPlan {
	p := &corev1.LocalRunPlan{
		Secrets: []string{"API_KEY"}, Variables: []string{"REGION"},
		Lanes: []*corev1.LocalRunLane{{WorkflowId: ci, WorkflowName: "CI", Selected: true, Jobs: []*corev1.LocalRunJob{
			{Id: "test", Support: contained, Selected: true}, {Id: "mac", Support: host}}}},
	}
	if change != nil {
		change(p)
	}
	return p
}

func stored(name string, secret bool, environment, value string) *corev1.McpStoredValue {
	return &corev1.McpStoredValue{Key: &corev1.McpValueKey{Name: name, Secret: secret, Environment: environment}, Value: value}
}

var shop = Request{Client: "claude-code", RepositoryID: "repo_1", Workspace: "shop"}

func refusal(t *testing.T, err error, want string) {
	t.Helper()
	var refused mcpbridge.Refusal
	if !errors.As(err, &refused) || string(refused) != want {
		t.Fatalf("got %v, want the refusal %q", err, want)
	}
}

func TestMissingValuesAreRefusedUnlessAllowed(t *testing.T) {
	core, asker := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}, &fakeAsker{}
	request := shop
	_, err := Start(context.Background(), core, asker, request)
	refusal(t, err, "These values of the run are empty: secrets.API_KEY, vars.REGION. Save them into the Repository with runnir_set_values, "+
		"pass them for this run (secrets, variables), or pass allow_missing_values to run without them.")
	if core.confirmed != nil {
		t.Fatalf("confirmed %v", core.confirmed)
	}
	request.AllowMissingValues = true
	started, err := Start(context.Background(), core, asker, request)
	if err != nil {
		t.Fatal(err)
	}
	if started.ExecutionID != "exec_1" || len(started.Passed) != 0 || strings.Join(started.Empty, ",") != "secrets.API_KEY,vars.REGION" {
		t.Fatalf("%+v", started)
	}
	if c := core.confirmed; c.GetConfirmationId() != "c2" || c.GetStartedBy() != "claude-code" || len(c.GetSecrets())+len(c.GetVariables()) != 0 {
		t.Fatalf("%v", c)
	}
}

func TestSavedValuesArePassedTheEnvironmentsFirst(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(func(p *corev1.LocalRunPlan) { p.Environment = "production" })}}
	asker := &fakeAsker{values: &corev1.McpRunValues{Values: []*corev1.McpStoredValue{
		stored("API_KEY", true, "production", "prod"), stored("API_KEY", true, "", "repo"), stored("REGION", false, "", "eu")}}}
	started, err := Start(context.Background(), core, asker, shop)
	if err != nil {
		t.Fatal(err)
	}
	want := []*corev1.McpValueKey{{Name: "API_KEY", Secret: true, Environment: "production"}, {Name: "API_KEY", Secret: true},
		{Name: "REGION", Environment: "production"}, {Name: "REGION"}}
	if len(asker.asked) != 1 || !slices.EqualFunc(asker.asked[0], want, func(a, b *corev1.McpValueKey) bool { return proto.Equal(a, b) }) {
		t.Fatalf("asked %v", asker.asked)
	}
	if c := core.confirmed; c.GetSecrets()["API_KEY"] != "prod" || c.GetVariables()["REGION"] != "eu" {
		t.Fatalf("%v", c)
	}
	if started.Environment != "production" || strings.Join(started.Passed, ",") != "secrets.API_KEY,vars.REGION" || len(started.Empty) != 0 {
		t.Fatalf("%+v", started)
	}
}

func TestGivenValuesWinAndUnusedAreNamed(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}
	asker := &fakeAsker{values: &corev1.McpRunValues{Values: []*corev1.McpStoredValue{stored("API_KEY", true, "", "saved"), stored("REGION", false, "", "eu")}}}
	request := shop
	request.Secrets = map[string]string{"api_key": "given", "OTHER": "x"}
	started, err := Start(context.Background(), core, asker, request)
	if err != nil {
		t.Fatal(err)
	}
	if c := core.confirmed; c.GetSecrets()["API_KEY"] != "given" || len(c.GetSecrets()) != 1 || c.GetVariables()["REGION"] != "eu" {
		t.Fatalf("confirmed names %d secrets", len(c.GetSecrets()))
	}
	if len(asker.asked) != 1 || len(asker.asked[0]) != 1 || asker.asked[0][0].GetName() != "REGION" {
		t.Fatalf("asked %v", asker.asked)
	}
	if strings.Join(started.Unused, ",") != "secrets.OTHER" {
		t.Fatalf("unused %v", started.Unused)
	}
}

func TestNothingIsAskedWhenEveryValueIsGiven(t *testing.T) {
	core, asker := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}, &fakeAsker{}
	request := shop
	request.Secrets, request.Variables = map[string]string{"API_KEY": "a"}, map[string]string{"REGION": "eu"}
	if _, err := Start(context.Background(), core, asker, request); err != nil {
		t.Fatal(err)
	}
	if len(asker.asked) != 0 {
		t.Fatalf("asked %v", asker.asked)
	}
}

func TestARefusedValueCountsAsMissing(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}
	asker := &fakeAsker{values: &corev1.McpRunValues{Values: []*corev1.McpStoredValue{stored("REGION", false, "", "eu")},
		Refused: []*corev1.McpValueKey{{Name: "API_KEY", Secret: true}}}}
	request := shop
	request.AllowMissingValues = true
	started, err := Start(context.Background(), core, asker, request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(started.Empty, ",") != "secrets.API_KEY" || strings.Join(started.Passed, ",") != "vars.REGION" {
		t.Fatalf("%+v", started)
	}
}

func TestARunStillGoingIsRefused(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}, going: "exec_9"}
	_, err := Start(context.Background(), core, &fakeAsker{}, shop)
	refusal(t, err, "A local run of shop is still going (exec_9). Wait for it with runnir_get_local_run, or stop it with runnir_stop_local_run.")
	if len(core.prepared) != 0 {
		t.Fatal("the run was planned")
	}
}

func TestBlockersRefuse(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(func(p *corev1.LocalRunPlan) { p.Blockers = []string{"Docker is not running."} })}}
	_, err := Start(context.Background(), core, &fakeAsker{}, shop)
	refusal(t, err, "Runnir can't start this run: Docker is not running.")
}

func TestAnUnnamedMacOSJobDoesNotStart(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(func(p *corev1.LocalRunPlan) { p.Lanes[0].Jobs[1].Selected = true })}}
	_, err := Start(context.Background(), core, &fakeAsker{}, shop)
	refusal(t, err, "This run would also run mac on this Mac. macOS jobs run only when named: name them in workflows.")
}

func TestNothingToRun(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(func(p *corev1.LocalRunPlan) { p.Lanes[0].Jobs[0].Selected = false })}}
	_, err := Start(context.Background(), core, &fakeAsker{}, shop)
	refusal(t, err, "Nothing in this scenario can run here. runnir_plan_scenario shows what it starts.")
}

func TestWithoutAMacOSJobThereIsNothingToUnsandbox(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}
	request := shop
	request.MacosWithoutSandbox = true
	_, err := Start(context.Background(), core, &fakeAsker{}, request)
	refusal(t, err, "No macOS job is in this run, so there is nothing to run without the sandbox. Name the macOS jobs in workflows.")
}

// withMac is the plan once test and mac are ticked.
func withMac(unsandboxed bool, hostJobs ...string) *corev1.LocalRunPlan {
	return plan(func(p *corev1.LocalRunPlan) {
		p.Secrets, p.Variables = nil, nil
		p.Lanes[0].Jobs[1].Selected = true
		p.HostJobs, p.HostUnsandboxed = hostJobs, unsandboxed
	})
}

func TestWithoutTheSandboxTheUserDecides(t *testing.T) {
	request := shop
	request.Workflows = []Workflow{{Workflow: "CI", Jobs: []string{"test", "mac"}}}
	request.MacosWithoutSandbox = true
	plans := []*corev1.LocalRunPlan{plan(nil), withMac(false, "CI › mac"), withMac(true, "CI › mac")}

	core, asker := &fakeCore{plans: plans}, &fakeAsker{}
	if _, err := Start(context.Background(), core, asker, request); err != nil {
		t.Fatal(err)
	}
	if len(asker.confirmed) != 1 || strings.Join(asker.confirmed[0], ",") != "CI › mac" {
		t.Fatalf("asked %v", asker.confirmed)
	}
	// The scenario's plan, the named ticks, without the sandbox, and once
	// more after the yes for a fresh confirmation.
	if len(core.prepared) != 4 || core.prepared[1].GetHostUnsandboxed() || !core.prepared[2].GetHostUnsandboxed() || !core.prepared[3].GetHostUnsandboxed() ||
		strings.Join(core.prepared[1].GetSelection()[0].GetJobIds(), ",") != "mac,test" {
		t.Fatalf("prepared %v", core.prepared)
	}
	if core.confirmed.GetConfirmationId() != "c4" {
		t.Fatalf("confirmed %v", core.confirmed)
	}

	core, asker = &fakeCore{plans: plans}, &fakeAsker{confirm: mcpbridge.Refusal("Cancelled in Runnir; nothing ran.")}
	_, err := Start(context.Background(), core, asker, request)
	refusal(t, err, "Cancelled in Runnir; nothing ran.")
	if core.confirmed != nil {
		t.Fatal("a cancelled run started")
	}
}

func TestARunThatChangedWhileAskingDoesNotStart(t *testing.T) {
	request := shop
	request.Workflows = []Workflow{{Workflow: "CI", Jobs: []string{"test", "mac"}}}
	request.MacosWithoutSandbox = true
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil), withMac(false, "CI › mac"), withMac(true, "CI › mac"), withMac(true, "CI › mac", "CI › ios")}}
	_, err := Start(context.Background(), core, &fakeAsker{}, request)
	refusal(t, err, "The run changed while Runnir asked about it, so nothing ran. Ask again.")
	if core.confirmed != nil {
		t.Fatal("a changed run started")
	}

	// The same jobs, but they now take another environment's values.
	moved := withMac(true, "CI › mac")
	moved.Environment = "production"
	core = &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil), withMac(false, "CI › mac"), withMac(true, "CI › mac"), moved}}
	_, err = Start(context.Background(), core, &fakeAsker{}, request)
	refusal(t, err, "The run changed while Runnir asked about it, so nothing ran. Ask again.")
	if core.confirmed != nil {
		t.Fatal("a run started with the values of another environment")
	}
}

func TestAnUnknownEnvironmentIsRefused(t *testing.T) {
	choice := plan(func(p *corev1.LocalRunPlan) { p.Environments = []string{"staging", "production"} })
	request := shop
	request.AllowMissingValues, request.Environment = true, "qa"
	_, err := Start(context.Background(), &fakeCore{plans: []*corev1.LocalRunPlan{choice}}, &fakeAsker{}, request)
	refusal(t, err, "This run can take the values of staging, production or the Repository's, not qa.")

	request.Environment = "Production"
	asker := &fakeAsker{}
	started, err := Start(context.Background(), &fakeCore{plans: []*corev1.LocalRunPlan{choice}}, asker, request)
	if err != nil || started.Environment != "production" || asker.asked[0][0].GetEnvironment() != "production" {
		t.Fatalf("%+v, %v", started, err)
	}
}

func TestACallThatStoppedWaitingStartsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	core, asker := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}, &fakeAsker{onValues: cancel}
	request := shop
	request.AllowMissingValues = true
	if _, err := Start(ctx, core, asker, request); !errors.Is(err, context.Canceled) || core.confirmed != nil {
		t.Fatalf("%v, confirmed %v", err, core.confirmed)
	}
}

// Keychain refused the environment's value: the Repository's is not
// taken in its place, and the name is empty.
func TestARefusedEnvironmentValueIsNotReplaced(t *testing.T) {
	core := &fakeCore{plans: []*corev1.LocalRunPlan{plan(func(p *corev1.LocalRunPlan) { p.Environment = "production" })}}
	asker := &fakeAsker{values: &corev1.McpRunValues{
		Values:  []*corev1.McpStoredValue{stored("API_KEY", true, "", "repo"), stored("REGION", false, "", "eu")},
		Refused: []*corev1.McpValueKey{{Name: "API_KEY", Secret: true, Environment: "production"}},
	}}
	_, err := Start(context.Background(), core, asker, shop)
	if err == nil || !strings.HasPrefix(err.Error(), EmptyValues+"secrets.API_KEY.") {
		t.Fatalf("got %v", err)
	}
	if core.confirmed != nil {
		t.Fatal("started with the Repository's value")
	}
	request := shop
	request.AllowMissingValues = true
	started, err := Start(context.Background(), core, asker, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, passed := core.confirmed.GetSecrets()["API_KEY"]; passed || strings.Join(started.Empty, ",") != "secrets.API_KEY" {
		t.Fatalf("%v, %+v", core.confirmed, started)
	}
	// A refused Repository value leaves the environment's in place.
	asker.values = &corev1.McpRunValues{
		Values:  []*corev1.McpStoredValue{stored("API_KEY", true, "production", "prod"), stored("REGION", false, "", "eu")},
		Refused: []*corev1.McpValueKey{{Name: "API_KEY", Secret: true}},
	}
	if _, err := Start(context.Background(), core, asker, shop); err != nil || core.confirmed.GetSecrets()["API_KEY"] != "prod" {
		t.Fatalf("%v, %v", err, core.confirmed)
	}
}
