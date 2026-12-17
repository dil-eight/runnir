package server

import (
	"context"
	"io"
	"sync"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/workspace"
)

// Standalone is a Core without a socket, for the CLI's own process
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md). It writes
// to the same data folder as the app's Core; each workspace's lock keeps
// two writers apart (ADR 0007).
type Standalone struct {
	parts *parts
	once  sync.Once
}

// NewStandalone builds the Core's services. Close it. It counts and sends
// no analytics, whatever options say: only the app asks for consent and
// has the switch that turns the anonymous counts off.
func NewStandalone(options Options) (*Standalone, error) {
	options.NoAnalytics = true
	built, err := build(options)
	if err != nil {
		return nil, err
	}
	return &Standalone{parts: built}, nil
}

// Tools runs the catalog's tools with this Core and the given app.
func (s *Standalone) Tools(app mcptools.App, log io.Writer) *mcptools.Tools {
	return mcptools.New(mcpCore{s.parts.core}, app, log)
}

// OpenRepository opens a working tree as the workspace with this id.
func (s *Standalone) OpenRepository(ctx context.Context, path, workspaceID string) (*corev1.Repository, error) {
	response, err := s.parts.core.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: path, WorkspaceId: workspaceID})
	if err != nil {
		return nil, err
	}
	return response.GetRepository(), nil
}

// Workflows are the open repository's workflows.
func (s *Standalone) Workflows(ctx context.Context, repositoryID string) ([]*corev1.Workflow, error) {
	response, err := s.parts.core.ListWorkflows(ctx, &corev1.ListWorkflowsRequest{RepositoryId: repositoryID})
	if err != nil {
		return nil, err
	}
	return response.GetWorkflows(), nil
}

// Environments a local run of the repository can take.
func (s *Standalone) Environments(ctx context.Context, repositoryID string) ([]string, error) {
	response, err := s.parts.core.ListEnvironments(ctx, &corev1.ListEnvironmentsRequest{RepositoryId: repositoryID})
	if err != nil {
		return nil, err
	}
	return response.GetNames(), nil
}

// SetGitHubToken gives the Core github.com's token for this process.
func (s *Standalone) SetGitHubToken(token string) error {
	_, err := s.parts.core.SetGitHubCredential(context.Background(), &corev1.SetGitHubCredentialRequest{Token: token})
	return err
}

// SetGitHubServerToken gives the Core an Enterprise server's token; the
// server is registered with it.
func (s *Standalone) SetGitHubServerToken(token string, server *corev1.GithubServer) error {
	_, err := s.parts.core.SetGitHubCredential(context.Background(), &corev1.SetGitHubCredentialRequest{Token: token, Server: server})
	return err
}

// HasGitHubToken reports github.com's token.
func (s *Standalone) HasGitHubToken() bool { return s.parts.core.hasCredential() }

// ToolReadiness checks ions and the container engine anew.
func (s *Standalone) ToolReadiness(ctx context.Context) *corev1.ToolReadiness {
	response, err := s.parts.core.GetToolReadiness(ctx, &corev1.GetToolReadinessRequest{Refresh: true})
	if err != nil {
		return nil
	}
	return response.GetReadiness()
}

// Folders is the data folder's index of workspace ids.
func (s *Standalone) Folders() *workspace.Index { return s.parts.core.folders }

// Close stops what runs and closes every workspace. Safe to call twice.
func (s *Standalone) Close() {
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), executionShutdownGrace)
		s.parts.executions.Shutdown(ctx)
		cancel()
		s.parts.bus.Close()
		s.parts.mcpRequests.Close()
		s.parts.close()
	})
}
