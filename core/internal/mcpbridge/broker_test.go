package mcpbridge

import (
	"context"
	"errors"
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

// app answers every request it receives with answer(request).
func app(t *testing.T, b *Broker, answer func(*corev1.McpRequest) *corev1.AnswerMcpRequestRequest) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	requests, stop := b.Subscribe(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for request := range requests {
			if request.Withdrawn {
				continue
			}
			if a := answer(request); a != nil {
				a.Id = request.Id
				if err := b.Answer(a); err != nil {
					t.Errorf("answer: %v", err)
				}
			}
		}
	}()
	return func() { stop(); cancel(); <-done }
}

func setRequest() *corev1.McpRequest {
	return &corev1.McpRequest{Client: "claude-code", Repository: "/Users/me/r", Set: "production",
		Secrets: values("API_KEY", "s3cr3t-VALUE"), Variables: values("REGION", "eu-west-1")}
}

func TestAListIsAnsweredByTheApp(t *testing.T) {
	b := NewBroker(time.Second)
	var seen *corev1.McpRequest
	defer app(t, b, func(r *corev1.McpRequest) *corev1.AnswerMcpRequestRequest {
		seen = r
		return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Sets{Sets: &corev1.McpValueSets{Workspace: "r"}}}
	})()
	sets, err := b.List(context.Background(), "codex", "/Users/me/r")
	if err != nil || sets.Workspace != "r" {
		t.Fatalf("sets = %v, %v", sets, err)
	}
	if seen.Tool != corev1.McpTool_MCP_TOOL_LIST_VALUE_SETS || seen.Client != "codex" || seen.Repository != "/Users/me/r" || seen.Id == "" {
		t.Fatalf("request = %v", seen)
	}
}

func TestASetIsAnsweredByTheApp(t *testing.T) {
	b := NewBroker(time.Second)
	var seen *corev1.McpRequest
	defer app(t, b, func(r *corev1.McpRequest) *corev1.AnswerMcpRequestRequest {
		seen = r
		return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Saved{Saved: &corev1.McpSavedValues{
			Workspace: "r", Set: "production", Secrets: []string{"API_KEY"}, Variables: []string{"REGION"}}}}
	})()
	saved, err := b.Set(context.Background(), setRequest())
	if err != nil || saved.Secrets[0] != "API_KEY" {
		t.Fatalf("saved = %v, %v", saved, err)
	}
	if seen.Tool != corev1.McpTool_MCP_TOOL_SET_VALUES || seen.Set != "production" || seen.Secrets[0].Value != "s3cr3t-VALUE" || !seen.Action {
		t.Fatalf("request = %v", seen)
	}
}

func TestARefusalReachesTheCaller(t *testing.T) {
	b := NewBroker(time.Second)
	defer app(t, b, func(*corev1.McpRequest) *corev1.AnswerMcpRequestRequest {
		return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Refusal{Refusal: "Cancelled in Runnir."}}
	})()
	_, err := b.Set(context.Background(), setRequest())
	var refusal Refusal
	if !errors.As(err, &refusal) || string(refusal) != "Cancelled in Runnir." {
		t.Fatalf("err = %v", err)
	}
}

func TestACheckFailsBeforeTheAppIsAsked(t *testing.T) {
	b := NewBroker(time.Second)
	asked := false
	defer app(t, b, func(*corev1.McpRequest) *corev1.AnswerMcpRequestRequest { asked = true; return nil })()
	request := setRequest()
	request.Secrets = values("GITHUB_SHA", "x")
	if _, err := b.Set(context.Background(), request); err == nil {
		t.Fatal("no refusal")
	}
	if asked {
		t.Fatal("the app was asked")
	}
}

func TestWithoutTheAppNothingWaits(t *testing.T) {
	b := NewBroker(time.Minute)
	if _, err := b.List(context.Background(), "c", "/r"); !errors.Is(err, ErrNoApp) {
		t.Fatalf("err = %v", err)
	}
}

func TestAnUnansweredRequestTimesOut(t *testing.T) {
	b := NewBroker(50 * time.Millisecond)
	defer app(t, b, func(*corev1.McpRequest) *corev1.AnswerMcpRequestRequest { return nil })()
	if _, err := b.Set(context.Background(), setRequest()); !errors.Is(err, ErrSetTimeout) {
		t.Fatalf("err = %v", err)
	}
}

func TestOneSetWaitsAtATime(t *testing.T) {
	b := NewBroker(time.Second)
	arrived := make(chan *corev1.McpRequest, 2)
	defer app(t, b, func(r *corev1.McpRequest) *corev1.AnswerMcpRequestRequest { arrived <- r; return nil })()
	first := make(chan error, 1)
	go func() { _, err := b.Set(context.Background(), setRequest()); first <- err }()
	waiting := <-arrived
	if _, err := b.Set(context.Background(), setRequest()); !errors.Is(err, ErrBusy) {
		t.Fatalf("second = %v", err)
	}
	// A list still goes through while a set waits.
	go func() { _, _ = b.List(context.Background(), "c", "/r") }()
	if r := <-arrived; r.Tool != corev1.McpTool_MCP_TOOL_LIST_VALUE_SETS {
		t.Fatalf("got %v", r)
	}
	if err := b.Answer(&corev1.AnswerMcpRequestRequest{Id: waiting.Id, Answer: &corev1.AnswerMcpRequestRequest_Refusal{Refusal: "no"}}); err != nil {
		t.Fatal(err)
	}
	<-first
	// The first answered, a new set may wait.
	go func() { _, _ = b.Set(context.Background(), setRequest()) }()
	if r := <-arrived; r.Tool != corev1.McpTool_MCP_TOOL_SET_VALUES {
		t.Fatalf("got %v", r)
	}
}

func TestACallerThatLeavesRemovesItsRequest(t *testing.T) {
	b := NewBroker(time.Minute)
	arrived := make(chan *corev1.McpRequest, 1)
	defer app(t, b, func(r *corev1.McpRequest) *corev1.AnswerMcpRequestRequest { arrived <- r; return nil })()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := b.Set(ctx, setRequest()); done <- err }()
	r := <-arrived
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if err := b.Answer(&corev1.AnswerMcpRequestRequest{Id: r.Id, Answer: &corev1.AnswerMcpRequestRequest_Refusal{Refusal: "late"}}); !errors.Is(err, ErrUnknownRequest) {
		t.Fatalf("late answer = %v", err)
	}
}

func TestTheAppLeavingFailsWaitingRequests(t *testing.T) {
	b := NewBroker(time.Minute)
	arrived := make(chan *corev1.McpRequest, 1)
	stop := app(t, b, func(r *corev1.McpRequest) *corev1.AnswerMcpRequestRequest { arrived <- r; return nil })
	done := make(chan error, 1)
	go func() { _, err := b.Set(context.Background(), setRequest()); done <- err }()
	<-arrived
	stop()
	if err := <-done; !errors.Is(err, ErrNoApp) {
		t.Fatalf("err = %v", err)
	}
}

func TestAWrongKindOfAnswerIsARefusal(t *testing.T) {
	b := NewBroker(time.Second)
	defer app(t, b, func(*corev1.McpRequest) *corev1.AnswerMcpRequestRequest {
		return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Saved{Saved: &corev1.McpSavedValues{}}}
	})()
	if _, err := b.List(context.Background(), "c", "/r"); err == nil {
		t.Fatal("no error")
	}
}

func TestClosingEndsTheSubscription(t *testing.T) {
	b := NewBroker(time.Minute)
	requests, _ := b.Subscribe(context.Background())
	b.Close()
	if _, ok := <-requests; ok {
		t.Fatal("still open")
	}
	later, _ := b.Subscribe(context.Background())
	if _, ok := <-later; ok {
		t.Fatal("a later subscription is open")
	}
	if _, err := b.List(context.Background(), "c", "/r"); !errors.Is(err, ErrNoApp) {
		t.Fatalf("err = %v", err)
	}
}

func TestTheAppListsOpensAndAnswersForARun(t *testing.T) {
	b := NewBroker(time.Second)
	var seen []*corev1.McpRequest
	defer app(t, b, func(r *corev1.McpRequest) *corev1.AnswerMcpRequestRequest {
		seen = append(seen, r)
		switch r.Tool {
		case corev1.McpTool_MCP_TOOL_LIST_WORKSPACES:
			return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Workspaces{Workspaces: &corev1.McpWorkspaces{
				Workspaces: []*corev1.McpWorkspace{{Name: "r", Path: "/Users/me/r"}}}}}
		case corev1.McpTool_MCP_TOOL_OPEN_WORKSPACE:
			return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Workspace{Workspace: &corev1.McpOpenedWorkspace{
				Workspace: &corev1.McpWorkspace{Name: "r"}, RepositoryId: "repo_1", Branch: "main"}}}
		case corev1.McpTool_MCP_TOOL_READ_RUN_VALUES:
			return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_RunValues{RunValues: &corev1.McpRunValues{
				Values: []*corev1.McpStoredValue{{Key: r.Keys[0], Value: "v"}}}}}
		case corev1.McpTool_MCP_TOOL_CONFIRM_UNSANDBOXED:
			return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Refusal{Refusal: "Cancelled in Runnir; nothing ran."}}
		default:
			return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Done{Done: true}}
		}
	})()
	workspaces, err := b.Workspaces(context.Background(), "codex")
	if err != nil || workspaces.Workspaces[0].Path != "/Users/me/r" {
		t.Fatalf("workspaces = %v, %v", workspaces, err)
	}
	opened, err := b.Open(context.Background(), "codex", "/Users/me/r/sub", true)
	if err != nil || opened.RepositoryId != "repo_1" {
		t.Fatalf("opened = %v, %v", opened, err)
	}
	values, err := b.RunValues(context.Background(), "codex", "r", []*corev1.McpValueKey{{Name: "API_KEY", Secret: true}})
	if err != nil || len(values.Values) != 1 || values.Values[0].Key.Name != "API_KEY" {
		t.Fatalf("values = %v, %v", values, err)
	}
	var refusal Refusal
	if err := b.ConfirmUnsandboxed(context.Background(), "codex", "r", []string{"CI › mac"}); !errors.As(err, &refusal) || refusal != "Cancelled in Runnir; nothing ran." {
		t.Fatalf("confirm = %v", err)
	}
	if err := b.RunStarted(context.Background(), "codex", "r", "exec_1"); err != nil {
		t.Fatalf("shown = %v", err)
	}
	if !seen[1].Action || seen[1].Repository != "/Users/me/r/sub" || seen[0].Action ||
		!seen[2].Action || seen[2].Keys[0].Name != "API_KEY" || seen[3].Jobs[0] != "CI › mac" || seen[4].ExecutionId != "exec_1" {
		t.Fatalf("requests = %v", seen)
	}
}

func TestAnEmptyAnswerIsARefusal(t *testing.T) {
	b := NewBroker(time.Second)
	defer app(t, b, func(*corev1.McpRequest) *corev1.AnswerMcpRequestRequest {
		return &corev1.AnswerMcpRequestRequest{Answer: &corev1.AnswerMcpRequestRequest_Workspace{}}
	})()
	var refusal Refusal
	if _, err := b.Open(context.Background(), "c", "/r", false); !errors.As(err, &refusal) {
		t.Fatalf("err = %v", err)
	}
}

// A request carries when its call stops waiting; a request whose call ends
// unanswered is withdrawn from the app, and a late claim or answer finds it
// gone.
func TestARequestThatStopsWaitingIsWithdrawn(t *testing.T) {
	for _, c := range []struct {
		name string
		wait time.Duration
		end  func(cancel context.CancelFunc)
		err  error
	}{
		{"expired", 80 * time.Millisecond, func(context.CancelFunc) {}, ErrSetTimeout},
		{"the caller left", time.Minute, func(cancel context.CancelFunc) { cancel() }, context.Canceled},
	} {
		b := NewBroker(c.wait)
		ctx, cancel := context.WithCancel(context.Background())
		requests, stop := b.Subscribe(ctx)
		callCtx, leave := context.WithCancel(context.Background())
		done := make(chan error, 1)
		before := time.Now()
		go func() { _, err := b.Set(callCtx, setRequest()); done <- err }()
		asked := <-requests
		if expires := asked.GetExpiresAt().AsTime(); asked.Withdrawn || expires.Before(before.Add(c.wait)) || expires.After(time.Now().Add(c.wait)) {
			t.Fatalf("%s: asked = %v", c.name, asked)
		}
		c.end(leave)
		if err := <-done; !errors.Is(err, c.err) {
			t.Fatalf("%s: err = %v", c.name, err)
		}
		if withdrawn := <-requests; !withdrawn.Withdrawn || withdrawn.Id != asked.Id {
			t.Fatalf("%s: then = %v", c.name, withdrawn)
		}
		if err := b.Claim(asked.Id); !errors.Is(err, ErrUnknownRequest) {
			t.Fatalf("%s: late claim = %v", c.name, err)
		}
		stop()
		cancel()
		leave()
	}
}

// Once claimed, a request no longer expires: the call waits for the answer
// the app gives after acting, and nothing is withdrawn.
func TestAClaimedRequestWaitsForItsAnswer(t *testing.T) {
	// Long enough for the claim to come first on a busy machine.
	b := NewBroker(300 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	requests, stop := b.Subscribe(ctx)
	defer stop()
	done := make(chan error, 1)
	var saved *corev1.McpSavedValues
	go func() {
		var err error
		saved, err = b.Set(context.Background(), setRequest())
		done <- err
	}()
	asked := <-requests
	if err := b.Claim(asked.Id); err != nil {
		t.Fatal(err)
	}
	if err := b.Claim(asked.Id); err != nil {
		t.Fatalf("a second claim = %v", err)
	}
	time.Sleep(500 * time.Millisecond) // past the request's own wait
	if err := b.Answer(&corev1.AnswerMcpRequestRequest{Id: asked.Id, Answer: &corev1.AnswerMcpRequestRequest_Saved{Saved: &corev1.McpSavedValues{Secrets: []string{"API_KEY"}}}}); err != nil {
		t.Fatalf("answer after the wait = %v", err)
	}
	if err := <-done; err != nil || len(saved.GetSecrets()) != 1 {
		t.Fatalf("saved = %v, %v", saved, err)
	}
	select {
	case extra := <-requests:
		t.Fatalf("a claimed request was withdrawn: %v", extra)
	default:
	}

	// A claimed request the app never answers ends after the claimed wait.
	b.claimedWait = 50 * time.Millisecond
	go func() { _, err := b.Set(context.Background(), setRequest()); done <- err }()
	asked = <-requests
	if err := b.Claim(asked.Id); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrUnfinished) {
		t.Fatalf("err = %v", err)
	}
}
