package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"runnir/core/internal/analytics"
	"runnir/core/internal/approval"
	"runnir/core/internal/buildinfo"
	"runnir/core/internal/dispatch"
	"runnir/core/internal/events"
	"runnir/core/internal/execution"
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/localrun"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/repository"
	"runnir/core/internal/store"
	"runnir/core/internal/validate"
	"runnir/core/internal/watch"
	"runnir/core/internal/workspace"
)

// service implements the RunnirCore RPCs. Unimplemented methods return
// codes.Unimplemented until their phase lands.
type service struct {
	corev1.UnimplementedRunnirCoreServer
	repositories *repository.Manager
	events       *events.Bus
	executions   *execution.Coordinator
	// workspaces holds one runtime per open workspace: its database and sync.
	workspaces *workspace.Runtimes
	// folders is the data folder's index of folder to workspace id, shared
	// with the CLI.
	folders *workspace.Index
	// accounts holds github.com and the Enterprise servers, each with its
	// own token and client.
	accounts *github.Accounts
	// watcher reads the user's runs of the repositories the menu bar
	// watches (B39).
	watcher    *watch.Watcher
	dispatches *dispatch.Store
	runActions *approval.Store[runAction]
	tools      toolChecker
	localRuns  *approval.Store[localRunApproval]
	// localStart makes the check for a run still going and the start one step.
	localStart   sync.Mutex
	localOutputs *localrun.Outputs
	// analytics is this Mac's ledger; nil only in tests that build a
	// service by hand. analyticsSending: this build sends it.
	analytics        *analytics.Ledger
	analyticsSending bool
	// ciCounted keeps the other-CI counts to one per repository and run.
	ciCounted ciCounted
	// ciRoots remembers what a repository's root showed for a while, so a
	// screen that is read often does not read the root each time.
	ciRoots ciRoots
	// mcp holds the calls of MCP clients until the app answers them; nil
	// only in tests that build a service by hand.
	mcp *mcpbridge.Broker
	// home is the user's home directory and ionsCache ions's cache of
	// actions, Node.js and tools, kept between runs.
	home      string
	ionsCache string
	// saveMu serializes workflow file saves.
	saveMu sync.Mutex
	// workflowFiles keeps the workflow files read at a run's commit, and
	// workflowReads shares a read between requests made at once.
	workflowFiles workflowFileCache
	workflowReads singleflight.Group
	// gitPath is the git binary scenarios read changed files with, found on first use.
	gitOnce sync.Once
	gitPath string
	// gitHubEnvironments keeps each repository's environments on GitHub
	// for a while, so planning a local run again does not ask each time.
	gitHubEnvironments environmentCache
	// deployments and deploymentPages keep GitHub's answers for the
	// Deployments section a minute, in memory only.
	deployments     answerCache[*corev1.ListDeploymentsResponse]
	deploymentPages answerCache[*corev1.ListEnvironmentDeploymentsResponse]
	// statusPage reads GitHub Actions' state from githubstatus.com for the
	// runs that wait (B36); nil only in tests that build a service by hand.
	statusPage *github.StatusPage
}

func (s *service) HealthCheck(context.Context, *corev1.HealthCheckRequest) (*corev1.HealthCheckResponse, error) {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	return &corev1.HealthCheckResponse{
		CoreVersion:         buildinfo.Version,
		ProtocolVersion:     buildinfo.ProtocolVersion,
		OpenRepositoryCount: uint32(s.repositories.Count()),
		ProcessId:           uint32(os.Getpid()),
		GithubCredentialSet: s.hasCredential(),
		// Go runtime's total memory obtained from the OS; a coarse stand-in
		// for resident size until the diagnostics phase.
		ResidentMemoryBytes: memory.Sys,
	}, nil
}

// hasCredential reports github.com's token, as before Enterprise servers.
func (s *service) hasCredential() bool {
	dotcom, _ := s.accounts.Get("")
	_, ok := dotcom.Credential.Token()
	return ok
}

// serverFrom reads a request's server; nil or an empty id is github.com.
func serverFrom(message *corev1.GithubServer) github.Server {
	if message.GetId() == "" {
		return github.Server{}
	}
	return github.Server{ID: message.GetId(), APIURL: message.GetApiUrl(), WebHost: message.GetWebHost()}
}

func (s *service) SetGitHubCredential(_ context.Context, request *corev1.SetGitHubCredentialRequest) (*corev1.SetGitHubCredentialResponse, error) {
	account, err := s.accounts.Set(serverFrom(request.GetServer()), request.GetToken())
	switch {
	case errors.Is(err, github.ErrInvalidServer):
		return nil, status.Error(codes.InvalidArgument, "not a valid GitHub server")
	case errors.Is(err, github.ErrTooManyServers):
		return nil, status.Errorf(codes.ResourceExhausted, "at most %d Enterprise servers", github.MaxEnterpriseServers)
	case err != nil:
		return nil, status.Error(codes.InvalidArgument, "not a valid GitHub token")
	}
	s.workspaces.CredentialChanged(account.Server.ID)
	return &corev1.SetGitHubCredentialResponse{Kind: credentialKind(account.Credential.Kind())}, nil
}

func (s *service) ClearGitHubCredential(_ context.Context, request *corev1.ClearGitHubCredentialRequest) (*corev1.ClearGitHubCredentialResponse, error) {
	s.accounts.Clear(request.GetServerId())
	s.workspaces.CredentialChanged(request.GetServerId())
	return &corev1.ClearGitHubCredentialResponse{}, nil
}

func (s *service) OpenRepository(ctx context.Context, request *corev1.OpenRepositoryRequest) (*corev1.RepositoryResponse, error) {
	workspaceID := request.GetWorkspaceId()
	if _, ok := store.NormalizeWorkspaceID(workspaceID); workspaceID != "" && !ok {
		return nil, status.Error(codes.InvalidArgument, "workspace_id must be a UUID")
	}
	info, err := s.repositories.Open(ctx, request.GetPath())
	if err != nil {
		return nil, rpcError(err)
	}
	if workspaceID != "" {
		if _, err := s.workspaces.Attach(workspaceID, info.ID, s.workspaceResolver(info.ID)); errors.Is(err, workspace.ErrMismatch) {
			return nil, status.Error(codes.FailedPrecondition, "this folder is open for another workspace")
		} else if err != nil {
			return nil, status.Error(codes.Internal, "the workspace could not be opened")
		}
		// Best effort: an index that cannot be written costs only the
		// CLI's reuse of this database.
		_ = s.folders.Record(info.Path, workspaceID)
	}
	return &corev1.RepositoryResponse{Repository: s.repositoryMessage(info)}, nil
}

func (s *service) RefreshRepository(ctx context.Context, request *corev1.RefreshRepositoryRequest) (*corev1.RepositoryResponse, error) {
	info, err := s.repositories.Refresh(ctx, request.GetRepositoryId())
	if err != nil {
		return nil, rpcError(err)
	}
	// The origin may have changed, and a refresh means "read again".
	if rt, ok := s.workspaces.ForRepository(info.ID); ok {
		_ = rt.Refresh(ctx, false)
	}
	return &corev1.RepositoryResponse{Repository: s.repositoryMessage(info)}, nil
}

// GetFolderWorkspaceId answers the id the index has for a folder, so the
// app adopts the database the CLI made for it.
func (s *service) GetFolderWorkspaceId(_ context.Context, request *corev1.GetFolderWorkspaceIdRequest) (*corev1.GetFolderWorkspaceIdResponse, error) {
	if !filepath.IsAbs(request.GetPath()) {
		return nil, status.Error(codes.InvalidArgument, "path must be absolute")
	}
	id, _, err := s.folders.Lookup(request.GetPath())
	if err != nil {
		return nil, status.Error(codes.Internal, "the folder index could not be read")
	}
	return &corev1.GetFolderWorkspaceIdResponse{WorkspaceId: id}, nil
}

func (s *service) CloseRepository(_ context.Context, request *corev1.CloseRepositoryRequest) (*corev1.CloseRepositoryResponse, error) {
	if err := s.repositories.Close(request.GetRepositoryId()); err != nil {
		return nil, rpcError(err)
	}
	return &corev1.CloseRepositoryResponse{}, nil
}

func (s *service) ListWorkflows(_ context.Context, request *corev1.ListWorkflowsRequest) (*corev1.ListWorkflowsResponse, error) {
	workflows, err := s.repositories.Workflows(request.GetRepositoryId())
	if err != nil {
		return nil, rpcError(err)
	}
	out := &corev1.ListWorkflowsResponse{Workflows: make([]*corev1.Workflow, 0, len(workflows))}
	for _, w := range workflows {
		item := &corev1.Workflow{Id: w.ID, Name: w.Name, Triggers: w.Triggers, ParseError: w.ParseError, Concurrency: w.Concurrency,
			Secrets: w.Secrets, Variables: w.Variables}
		for _, j := range w.Jobs {
			item.Jobs = append(item.Jobs, &corev1.Job{Id: j.ID, Name: j.Name, Needs: j.Needs, Manual: j.Manual, ManualInputs: j.ManualInputs,
				Environment: j.Environment, EnvironmentExpression: j.EnvironmentExpression, Secrets: j.Secrets, Variables: j.Variables})
		}
		for _, input := range w.DispatchInputs {
			item.DispatchInputs = append(item.DispatchInputs, dispatchInputMessage(input))
		}
		out.Workflows = append(out.Workflows, item)
	}
	return out, nil
}

// ListLaunchPresets returns the .runnir/launches presets of the latest scan.
func (s *service) ListLaunchPresets(_ context.Context, request *corev1.ListLaunchPresetsRequest) (*corev1.ListLaunchPresetsResponse, error) {
	presets, err := s.repositories.LaunchPresets(request.GetRepositoryId())
	if err != nil {
		return nil, rpcError(err)
	}
	out := &corev1.ListLaunchPresetsResponse{Presets: make([]*corev1.LaunchPreset, 0, len(presets))}
	for _, p := range presets {
		out.Presets = append(out.Presets, &corev1.LaunchPreset{
			Path: p.Path, Name: p.Name, WorkflowPath: p.WorkflowPath, Ref: p.Ref, Inputs: p.Inputs, Problem: p.Problem,
		})
	}
	return out, nil
}

// ValidateWorkflows checks workflow files with the built-in actionlint.
func (s *service) ValidateWorkflows(ctx context.Context, request *corev1.ValidateWorkflowsRequest) (*corev1.ValidateWorkflowsResponse, error) {
	info, err := s.repositories.Get(request.GetRepositoryId())
	if err != nil {
		return nil, rpcError(err)
	}
	report, err := validate.Workflows(ctx, info.Path, request.GetWorkflowId())
	switch {
	case errors.Is(err, validate.ErrUnknownWorkflow):
		return nil, status.Error(codes.NotFound, "workflow not found")
	case errors.Is(err, validate.ErrPrepare):
		return nil, status.Error(codes.Internal, "the check could not be prepared in the Core's temporary directory")
	case err != nil:
		return nil, rpcError(err)
	}
	out := &corev1.ValidateWorkflowsResponse{Validator: report.Validator, ConfigProblem: report.ConfigProblem}
	for _, result := range report.Results {
		item := &corev1.WorkflowValidation{WorkflowId: result.WorkflowID, Problem: result.Problem, Truncated: result.Truncated}
		for _, d := range result.Diagnostics {
			item.Diagnostics = append(item.Diagnostics, &corev1.WorkflowDiagnostic{
				Line: int32(d.Line), Column: int32(d.Column), Kind: d.Kind, Message: d.Message,
			})
		}
		out.Workflows = append(out.Workflows, item)
	}
	return out, nil
}

// StartWorkflow starts or queues an execution of the latest scanned workflow.
// The execution works on a copy taken now; refreshes do not change it.
func (s *service) StartWorkflow(_ context.Context, request *corev1.StartWorkflowRequest) (*corev1.ExecutionResponse, error) {
	info, err := s.repositories.Get(request.GetRepositoryId())
	if err != nil {
		return nil, rpcError(err)
	}
	workflows, err := s.repositories.Workflows(info.ID)
	if err != nil {
		return nil, rpcError(err)
	}
	for _, w := range workflows {
		if w.ID != request.GetWorkflowId() {
			continue
		}
		if w.ParseError != "" {
			return nil, status.Error(codes.FailedPrecondition, "workflow has a parse error and cannot run")
		}
		started, err := s.executions.Start(info.ID, info.Path, w, request.GetRef())
		if err != nil {
			return nil, rpcError(err)
		}
		return &corev1.ExecutionResponse{ExecutionId: started.ID, RepositoryId: started.RepositoryID, State: started.State}, nil
	}
	return nil, status.Error(codes.NotFound, "workflow not found")
}

// SubscribeEvents streams events until the client goes away, the Core shuts
// down (Unavailable) or the client falls behind (ResourceExhausted). The first
// message is CORE_READY carrying the baseline sequence; a client that sees
// ResourceExhausted or a gap in sequences should resubscribe and reload state.
// A client that stops reading keeps this goroutine blocked in Send until it
// disconnects, but the queue behind it stays bounded.
func (s *service) SubscribeEvents(request *corev1.SubscribeEventsRequest, stream corev1.RunnirCore_SubscribeEventsServer) error {
	subscription := s.events.Subscribe(request.GetRepositoryIds())
	defer subscription.Close()

	ready := events.Event{Sequence: subscription.Baseline, Type: corev1.CoreEventType_CORE_EVENT_TYPE_CORE_READY, At: time.Now()}
	if err := stream.Send(eventToProto(ready)); err != nil {
		return err
	}
	for {
		select {
		case <-stream.Context().Done():
			return status.FromContextError(stream.Context().Err()).Err()
		case e, ok := <-subscription.C:
			if !ok {
				if errors.Is(subscription.Err(), events.ErrOverflow) {
					return status.Error(codes.ResourceExhausted, "subscriber fell behind; resubscribe and reload state")
				}
				return status.Error(codes.Unavailable, "core is shutting down")
			}
			if err := stream.Send(eventToProto(e)); err != nil {
				return err
			}
		}
	}
}

func eventToProto(e events.Event) *corev1.CoreEvent {
	return &corev1.CoreEvent{
		Sequence:       e.Sequence,
		Type:           e.Type,
		RepositoryId:   e.RepositoryID,
		ExecutionId:    e.ExecutionID,
		ExecutionState: e.ExecutionState,
		Message:        e.Message,
		OccurredAt:     timestamppb.New(e.At),
	}
}

func fromRepository(e repository.Event) events.Event {
	out := events.Event{RepositoryID: e.RepositoryID}
	switch e.Type {
	case repository.RepositoryOpened:
		out.Type = corev1.CoreEventType_CORE_EVENT_TYPE_REPOSITORY_OPENED
	case repository.RepositoryRefreshed:
		out.Type = corev1.CoreEventType_CORE_EVENT_TYPE_REPOSITORY_REFRESHED
	case repository.RepositoryClosed:
		out.Type = corev1.CoreEventType_CORE_EVENT_TYPE_REPOSITORY_CLOSED
	}
	return out
}

// repositoryMessage is a repository as the app sees it. github_repository
// is set only for an origin on a GitHub server the Core knows.
func (s *service) repositoryMessage(info repository.Info) *corev1.Repository {
	out := &corev1.Repository{
		Id: info.ID, Path: info.Path, Branch: info.Branch, WorkflowCount: uint32(info.WorkflowCount),
		OriginHost: info.OriginHost,
	}
	if account, ok := s.accounts.ForHost(info.OriginHost); ok && info.OriginRepository != "" {
		out.GithubRepository = info.OriginRepository
		out.GithubServerId = account.Server.ID
	}
	if !info.LastRefresh.IsZero() {
		out.LastRefresh = timestamppb.New(info.LastRefresh)
	}
	return out
}

// rpcError maps domain errors to gRPC codes. Messages never echo scan
// internals, only the caller's own input.
func rpcError(err error) error {
	switch {
	case errors.Is(err, repository.ErrInvalidPath):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, repository.ErrAccessDenied):
		return status.Error(codes.PermissionDenied, "the Core cannot read this folder")
	case errors.Is(err, repository.ErrNotFound):
		return status.Error(codes.NotFound, "repository not found")
	case errors.Is(err, execution.ErrQueueFull):
		return status.Error(codes.ResourceExhausted, "execution queue is full")
	case errors.Is(err, execution.ErrShutdown):
		return status.Error(codes.Unavailable, "core is shutting down")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	default:
		return status.Error(codes.Internal, "repository operation failed")
	}
}

// timestamp leaves zero times unset rather than sending the Unix epoch.
func timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
