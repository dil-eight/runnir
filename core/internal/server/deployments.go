package server

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

const (
	// maxEnvironments is how many environments the section shows.
	maxEnvironments = 30
	// deploymentsPage is how many deployments a history page holds.
	deploymentsPage = 30
	// deploymentReads is how many GitHub requests run at a time.
	deploymentReads = 4
	// deploymentsKept is how long an answer is reused.
	deploymentsKept = time.Minute
)

// answerCache keeps answers by key for deploymentsKept. Safe for concurrent use.
type answerCache[T any] struct {
	mu      sync.Mutex
	entries map[string]cachedAnswer[T]
}

type cachedAnswer[T any] struct {
	answer T
	read   time.Time
}

func (c *answerCache[T]) get(key string, now time.Time) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || now.Sub(entry.read) > deploymentsKept {
		var zero T
		return zero, false
	}
	return entry.answer, true
}

func (c *answerCache[T]) put(key string, answer T, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]cachedAnswer[T]{}
	}
	for k, entry := range c.entries {
		if now.Sub(entry.read) > deploymentsKept {
			delete(c.entries, k)
		}
	}
	c.entries[key] = cachedAnswer[T]{answer: answer, read: now}
}

// deploymentKey names a repository on its server, and the credential's
// generation, for the caches: an answer read with one token is never given
// after a sign-out or a change of token.
func deploymentKey(target githubRepo) string {
	return target.account.Server.ID + "|" + strconv.FormatUint(target.account.Credential.Generation(), 10) + "|" +
		strings.ToLower(target.owner+"/"+target.name)
}

// ListDeployments lists the repository's environments with the latest
// deployment of each.
func (s *service) ListDeployments(ctx context.Context, request *corev1.ListDeploymentsRequest) (*corev1.ListDeploymentsResponse, error) {
	target, problem, err := s.githubTarget(request.GetRepositoryId(), request.GetGithubServer(), request.GetGithubRepository())
	if err != nil || problem != nil {
		return &corev1.ListDeploymentsResponse{Status: problem}, err
	}
	key, now := deploymentKey(target), time.Now()
	if cached, ok := s.deployments.get(key, now); ok {
		return cached, nil
	}
	environments, more, fetchErr := latestDeployments(ctx, target)
	result, err := s.githubStatus(target.account, fetchErr)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListDeploymentsResponse{Status: result}
	if fetchErr != nil {
		return out, nil
	}
	out.Environments, out.MoreEnvironments = environments, more
	s.deployments.put(key, out, now)
	return out, nil
}

// ListEnvironmentDeployments lists one page of an environment's deployments.
func (s *service) ListEnvironmentDeployments(ctx context.Context, request *corev1.ListEnvironmentDeploymentsRequest) (*corev1.ListEnvironmentDeploymentsResponse, error) {
	environment := request.GetEnvironment()
	if environment == "" {
		return nil, status.Error(codes.InvalidArgument, "environment is required")
	}
	page := max(int(request.GetPage()), 1)
	target, problem, err := s.githubTarget(request.GetRepositoryId(), request.GetGithubServer(), request.GetGithubRepository())
	if err != nil || problem != nil {
		return &corev1.ListEnvironmentDeploymentsResponse{Status: problem}, err
	}
	key, now := deploymentKey(target)+"|"+environment+"|"+strconv.Itoa(page), time.Now()
	if cached, ok := s.deploymentPages.get(key, now); ok {
		return cached, nil
	}
	deployments, fetchErr := deploymentPageOf(ctx, target, environment, page)
	result, err := s.githubStatus(target.account, fetchErr)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListEnvironmentDeploymentsResponse{Status: result}
	if fetchErr != nil {
		return out, nil
	}
	out.Deployments, out.More = deployments, len(deployments) == deploymentsPage
	s.deploymentPages.put(key, out, now)
	return out, nil
}

// latestDeployments reads the environments and the latest deployment of
// the first maxEnvironments, deploymentReads requests at a time; more says
// GitHub has others. The first error stops it.
func latestDeployments(ctx context.Context, target githubRepo) ([]*corev1.EnvironmentDeployment, bool, error) {
	client := target.account.Client
	names, err := client.Environments(ctx, target.owner, target.name)
	if err != nil {
		return nil, false, err
	}
	more := len(names) > maxEnvironments
	if more {
		names = names[:maxEnvironments]
	}
	out := make([]*corev1.EnvironmentDeployment, len(names))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(deploymentReads)
	for i, name := range names {
		out[i] = &corev1.EnvironmentDeployment{Name: name}
		group.Go(func() error {
			deployments, err := client.Deployments(groupCtx, target.owner, target.name, name, 1, 1)
			if err != nil || len(deployments) == 0 {
				return err
			}
			latest, err := deploymentMessage(groupCtx, target, deployments[0])
			out[i].Latest = latest
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, false, err
	}
	return out, more, nil
}

// deploymentPageOf reads one page of an environment's deployments with the
// latest status of each.
func deploymentPageOf(ctx context.Context, target githubRepo, environment string, page int) ([]*corev1.Deployment, error) {
	deployments, err := target.account.Client.Deployments(ctx, target.owner, target.name, environment, page, deploymentsPage)
	if err != nil {
		return nil, err
	}
	out := make([]*corev1.Deployment, len(deployments))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(deploymentReads)
	for i, d := range deployments {
		group.Go(func() error {
			message, err := deploymentMessage(groupCtx, target, d)
			out[i] = message
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// deploymentMessage is a deployment with its latest status and the run
// that status links to on the repository's own server: log_url first,
// then target_url.
func deploymentMessage(ctx context.Context, target githubRepo, d github.Deployment) (*corev1.Deployment, error) {
	statuses, err := target.account.Client.DeploymentStatuses(ctx, target.owner, target.name, d.ID, 1)
	if err != nil {
		return nil, err
	}
	out := &corev1.Deployment{Id: d.ID, Sha: d.SHA, Ref: d.Ref, Creator: d.Creator, CreatedAt: timestamp(d.CreatedAt)}
	if len(statuses) == 0 {
		return out, nil
	}
	latest := statuses[0]
	out.State = deploymentState(latest.State)
	out.StateAt = timestamp(latest.CreatedAt)
	out.Description = latest.Description
	out.Url = latest.EnvironmentURL
	server := target.account.Server
	for _, link := range []string{latest.LogURL, latest.TargetURL} {
		if id := github.RunIDFromURL(server, target.owner, target.name, link); id > 0 {
			out.RunId = id
			out.RunUrl = fmt.Sprintf("%s/%s/%s/actions/runs/%d", server.WebURL(), target.owner, target.name, id)
			break
		}
	}
	return out, nil
}

func deploymentState(state string) corev1.DeploymentState {
	switch state {
	case "success":
		return corev1.DeploymentState_DEPLOYMENT_STATE_SUCCESS
	case "failure":
		return corev1.DeploymentState_DEPLOYMENT_STATE_FAILURE
	case "error":
		return corev1.DeploymentState_DEPLOYMENT_STATE_ERROR
	case "in_progress":
		return corev1.DeploymentState_DEPLOYMENT_STATE_IN_PROGRESS
	case "queued":
		return corev1.DeploymentState_DEPLOYMENT_STATE_QUEUED
	case "pending":
		return corev1.DeploymentState_DEPLOYMENT_STATE_PENDING
	case "inactive":
		return corev1.DeploymentState_DEPLOYMENT_STATE_INACTIVE
	default:
		return corev1.DeploymentState_DEPLOYMENT_STATE_UNSPECIFIED
	}
}
