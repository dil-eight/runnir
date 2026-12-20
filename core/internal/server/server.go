// Package server hosts the local gRPC API of the single Runnir Core process.
package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/grpc"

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
	"runnir/core/internal/mcptools"
	"runnir/core/internal/repository"
	"runnir/core/internal/scanner"
	"runnir/core/internal/tools"
	"runnir/core/internal/watch"
	"runnir/core/internal/workspace"
)

// MaxSocketPathBytes is the portable sockaddr_un.sun_path limit on macOS
// (104 bytes including the terminating NUL).
const MaxSocketPathBytes = 103

const shutdownGrace = 5 * time.Second

// executionShutdownGrace lets a local run stop ions and remove its
// containers before the Core exits.
const executionShutdownGrace = 20 * time.Second

// Options tunes a server; the zero value uses production defaults.
type Options struct {
	// ClientSecret, when set, is required on every call except HealthCheck.
	ClientSecret []byte
	// GitHubBaseURL overrides https://api.github.com, for tests.
	GitHubBaseURL string
	// GitHubStatusURL overrides githubstatus.com's summary, for tests.
	GitHubStatusURL string
	// EventBuffer is the per-subscriber event queue length.
	EventBuffer int
	// MaxExecutions is the number of concurrent workflow executions. The
	// default is 1: local runs share the container engine and the cache of
	// actions, and one at a time keeps each run's limits its own.
	MaxExecutions int
	// Runner executes workflows; nil uses ions for approved local runs.
	Runner execution.Runner
	// Ions is the ions shipped with the app; empty when there is none.
	Ions string
	// Home is the user's home directory; empty uses os.UserHomeDir.
	Home string
	// Cache keeps the actions ions downloads, Node.js and the tool cache;
	// empty uses the user cache directory.
	Cache string
	// Tools overrides the tool detector, for tests.
	Tools toolChecker
	// DataDir is the app's support folder; each workspace keeps its database
	// in DataDir/repositories/<workspaceId>. Empty keeps everything in memory.
	DataDir string
	// PostHogHost and PostHogProjectToken replace buildinfo's, for tests.
	// An empty token sends no analytics.
	PostHogHost         string
	PostHogProjectToken string
	// AnalyticsFirstSend is how long after start the first send waits;
	// 0 is one minute.
	AnalyticsFirstSend time.Duration
	// McpWait is how long an MCP client's call waits for the app; 0 is
	// five minutes.
	McpWait time.Duration
	// NoAnalytics opens no analytics ledger and sends nothing. The
	// standalone Core sets it: the consent question and the switch are the
	// app's (docs/product/analytics-and-crash-reporting.md), and the CLI
	// has neither.
	NoAnalytics bool
}

// parts is a Core's services without a transport.
type parts struct {
	core        *service
	bus         *events.Bus
	executions  *execution.Coordinator
	mcpRequests *mcpbridge.Broker
	// close releases what build opened, last first.
	close func()
}

// build makes a Core's services; the caller serves them (RunWithOptions)
// or uses them in its own process (Standalone).
func build(options Options) (*parts, error) {
	var closers []func()
	// Opened before the workspaces, so it closes after them: their
	// recorder may still add counts while shutting down. NoAnalytics leaves
	// the ledger closed: nothing is counted and nothing is sent.
	var ledger *analytics.Ledger
	count := func(time.Time, analytics.Counts) {}
	if !options.NoAnalytics {
		opened, err := analytics.Open(options.DataDir, analytics.Options{})
		if err != nil {
			return nil, fmt.Errorf("analytics: %w", err)
		}
		ledger = opened
		closers = append(closers, func() { _ = ledger.Close() })
		count = func(at time.Time, counts analytics.Counts) { _ = ledger.Add(at, counts) }
	}

	bus := events.New(options.EventBuffer)
	outputs := localrun.NewOutputs()
	workspaces := workspace.New(workspace.Options{DataDir: options.DataDir, Publish: bus.Publish, BilledMinutes: outputs.BilledMinutes,
		RunSummary: outputs.Summary, Analytics: count})
	// Registered before repositories.Shutdown, so it runs after it: closing
	// the repositories detaches their runtimes first.
	closers = append(closers, workspaces.Shutdown)
	sending := false
	if ledger != nil {
		host, token := options.PostHogHost, options.PostHogProjectToken
		if host == "" && token == "" {
			host, token = buildinfo.PostHogHost, buildinfo.PostHogProjectToken
		}
		sender := &analytics.Sender{Ledger: ledger, Host: host, Token: token,
			Env: analytics.CurrentEnv(buildinfo.Version), Log: os.Stderr}
		sending = sender.Enabled()
		firstSend := options.AnalyticsFirstSend
		if firstSend <= 0 {
			firstSend = time.Minute
		}
		senderCtx, stopSender := context.WithCancel(context.Background())
		senderDone := make(chan struct{})
		go func() { defer close(senderDone); sender.Run(senderCtx, firstSend, 6*time.Hour) }()
		closers = append(closers, func() { stopSender(); <-senderDone })
	}
	runner := options.Runner
	if runner == nil {
		runner = localrun.NewRunner(outputs)
	}
	limit := options.MaxExecutions
	if limit <= 0 {
		limit = 1
	}
	executions := execution.New(runner, execution.Options{Limit: limit}, func(e events.Event) {
		outputs.Observe(e)
		workspaces.ObserveExecution(e)
		bus.Publish(e)
	})
	home := options.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	ionsCache := options.Cache
	if ionsCache == "" {
		if cache, err := os.UserCacheDir(); err == nil {
			ionsCache = filepath.Join(cache, "Runnir", "ions")
		}
	}
	checker := options.Tools
	if checker == nil {
		checker = tools.NewDetector(home, options.Ions, os.Getenv("PATH"))
	}
	repositories := repository.New(scanner.New(), func(e repository.Event) {
		if e.Type == repository.RepositoryClosed {
			executions.CancelRepository(e.RepositoryID)
			workspaces.Detach(e.RepositoryID)
		}
		bus.Publish(fromRepository(e))
	})
	closers = append(closers, repositories.Shutdown)
	accounts := github.NewAccounts(options.GitHubBaseURL, buildinfo.Version)
	// MCP clients reach the app's Core on mcp.sock (`runnir mcp`); the Core
	// asks the app through the broker, on this socket's SubscribeMcpRequests.
	mcpRequests := mcpbridge.NewBroker(options.McpWait)
	core := &service{
		repositories: repositories, events: bus, executions: executions, workspaces: workspaces,
		accounts:         accounts,
		folders:          workspace.OpenIndex(options.DataDir),
		watcher:          watch.New(accounts, workspaces, time.Now),
		dispatches:       dispatch.NewStore(0, nil),
		runActions:       approval.NewStore[runAction]("action_", 0, nil),
		tools:            checker,
		localRuns:        approval.NewStore[localRunApproval]("local_", 0, nil),
		localOutputs:     outputs,
		home:             home,
		ionsCache:        ionsCache,
		analytics:        ledger,
		analyticsSending: sending,
		mcp:              mcpRequests,
		statusPage:       &github.StatusPage{URL: options.GitHubStatusURL},
	}
	return &parts{core: core, bus: bus, executions: executions, mcpRequests: mcpRequests, close: func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
	}}, nil
}

// Run serves gRPC on a Unix domain socket until ctx is cancelled, then stops
// gracefully and removes the socket. It returns ErrAlreadyRunning if another
// Core holds the lock for the same socket path.
func Run(ctx context.Context, socketPath string) error {
	return RunWithOptions(ctx, socketPath, Options{})
}

// RunWithOptions is Run with explicit options.
func RunWithOptions(ctx context.Context, socketPath string, options Options) error {
	if socketPath == "" {
		return errors.New("socket path is required")
	}
	if len(socketPath) > MaxSocketPathBytes {
		return fmt.Errorf("socket path is %d bytes; the limit is %d", len(socketPath), MaxSocketPathBytes)
	}
	lock, err := acquireLock(socketPath + ".lock")
	if err != nil {
		return err
	}
	defer lock.release()

	// Holding the lock proves no live Core owns this socket, so a leftover
	// file is stale and safe to remove.
	if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale socket: %w", err)
	}
	listener, err := listenOwnerOnly(socketPath)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer os.Remove(socketPath)
	// Still restricted explicitly, for platforms without a creation mask.
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = listener.Close()
		return fmt.Errorf("restrict socket: %w", err)
	}

	built, err := build(options)
	if err != nil {
		_ = listener.Close()
		return err
	}
	defer built.close()
	core, bus, executions, mcpRequests := built.core, built.bus, built.executions, built.mcpRequests
	grpcServer := grpc.NewServer(
		grpc.MaxRecvMsgSize(maxMessageBytes),
		grpc.UnaryInterceptor(authUnary(options.ClientSecret)),
		grpc.StreamInterceptor(authStream(options.ClientSecret)),
	)
	corev1.RegisterRunnirCoreServer(grpcServer, core)
	stopMcp := startMcp(options.DataDir, mcptools.New(mcpCore{core}, mcpRequests, os.Stderr), os.Stderr)

	done := make(chan error, 1)
	go func() { done <- grpcServer.Serve(listener) }()

	var serveErr error
	serverEnded := false
	select {
	case serveErr = <-done:
		serverEnded = true
	case <-ctx.Done():
	}
	// Running executions are cancelled first so their final events reach
	// subscribers; then event streams are closed, because they never end on
	// their own and would hold up the graceful stop. This also runs when the
	// server failed on its own.
	stopCtx, stopCancel := context.WithTimeout(context.Background(), executionShutdownGrace)
	executions.Shutdown(stopCtx)
	stopCancel()
	bus.Close()
	stopMcp()
	mcpRequests.Close()
	if serverEnded {
		return serveErr
	}
	stopped := make(chan struct{})
	go func() { grpcServer.GracefulStop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(shutdownGrace):
		grpcServer.Stop()
	}
	<-done
	return nil
}
