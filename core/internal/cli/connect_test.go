package cli

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"runnir/core/internal/server"
)

func noGh(context.Context, ...string) (string, error) { return "", os.ErrNotExist }

func TestConnectStandaloneWithoutASocket(t *testing.T) {
	connection, err := Connect(context.Background(), Settings{DataDir: t.TempDir(), Folder: t.TempDir(),
		Env: func(string) string { return "" }, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if !connection.Standalone || connection.TokenSource != "" {
		t.Fatalf("got %+v", connection)
	}
}

func TestConnectNamesTheTokenSource(t *testing.T) {
	env := func(name string) string {
		if name == "GITHUB_TOKEN" {
			return "ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"
		}
		return ""
	}
	connection, err := Connect(context.Background(), Settings{DataDir: t.TempDir(), Folder: t.TempDir(), Env: env, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.TokenSource != "GITHUB_TOKEN" {
		t.Fatalf("source %q", connection.TokenSource)
	}
}

func TestConnectPrefersTheAppsSocket(t *testing.T) {
	// Not t.TempDir: with the test's name in it the path is too long for a
	// socket, whose path is limited to about 100 bytes.
	data, err := os.MkdirTemp("", "rn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	if len(filepath.Join(data, server.McpSocketName)) > server.MaxSocketPathBytes {
		t.Skip("the temporary folder's path is too long for a socket")
	}
	listener, err := net.Listen("unix", filepath.Join(data, server.McpSocketName))
	if err != nil {
		t.Skip("no Unix sockets here")
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	connection, err := Connect(context.Background(), Settings{DataDir: data, Folder: t.TempDir(), Env: func(string) string { return "" }, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.Standalone {
		t.Fatal("went standalone with the app's socket there")
	}
	forced, err := Connect(context.Background(), Settings{DataDir: data, Folder: t.TempDir(), Standalone: true, Env: func(string) string { return "" }, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer forced.Close()
	if !forced.Standalone {
		t.Fatal("--standalone asked the app")
	}
}
