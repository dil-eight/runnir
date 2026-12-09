//go:build !windows

package server

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcptools"
)

func headlessDir(t *testing.T) string {
	t.Helper()
	// Not t.TempDir: with the test's name in it the path is too long for
	// a socket.
	dataDir, err := os.MkdirTemp("", "rn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dataDir) })
	if len(filepath.Join(dataDir, CLISocketName)) > MaxSocketPathBytes {
		t.Skip("the temporary folder's path is too long for a socket")
	}
	return dataDir
}

func noApp(*Standalone) mcptools.App { return nil }

func TestServeHeadlessEndsWhenIdle(t *testing.T) {
	dataDir := headlessDir(t)
	done := make(chan error, 1)
	go func() {
		done <- ServeHeadless(context.Background(), Options{DataDir: dataDir}, noApp, 300*time.Millisecond, time.Second, io.Discard)
	}()
	socket := filepath.Join(dataDir, CLISocketName)
	waitForSocket(t, socket, done)
	// It answers while it lives: the tool is unknown to nobody.
	answer, err := mcp.DialBridge(socket).CallTool(context.Background(),
		&corev1.McpBridgeCallToolRequest{Client: "test", Tool: mcptools.ListLocalRuns, ArgumentsJson: `{}`})
	if err != nil || !answer.GetIsError() {
		t.Fatalf("answer %v, %v", answer, err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a Core without a run did not exit")
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the socket was left behind")
	}
}

func TestASecondHeadlessCoreIsRefused(t *testing.T) {
	dataDir := headlessDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ServeHeadless(ctx, Options{DataDir: dataDir}, noApp, time.Minute, time.Minute, io.Discard)
	}()
	waitForSocket(t, filepath.Join(dataDir, CLISocketName), done)
	if err := ServeHeadless(context.Background(), Options{DataDir: dataDir}, noApp, time.Minute, time.Minute, io.Discard); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("the second Core: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
