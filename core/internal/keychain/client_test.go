package keychain

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnErrorAnswerIsAProblem(t *testing.T) {
	client := New(func(context.Context, []byte) ([]byte, error) {
		return []byte(`{"error":"Runnir's Keychain helper answers only Runnir's own programs, signed by the same team."}`), nil
	})
	_, err := client.Hello(context.Background())
	var problem Problem
	if !errors.As(err, &problem) || !strings.Contains(string(problem), "signed by the same team") {
		t.Fatal(err)
	}
}

func TestAHelperThatFailsOrBabblesIsUnreachable(t *testing.T) {
	for _, helper := range []Helper{
		func(context.Context, []byte) ([]byte, error) { return nil, errors.New("exit status 9") },
		func(context.Context, []byte) ([]byte, error) { return []byte("garbage"), nil },
	} {
		if _, err := New(helper).Hello(context.Background()); err != unreachable {
			t.Errorf("got %v", err)
		}
	}
}

func TestAnotherVersionIsAProblem(t *testing.T) {
	client := New(func(context.Context, []byte) ([]byte, error) {
		return []byte(`{"version":2,"prefix":"com.runnir.app"}`), nil
	})
	if _, err := client.Hello(context.Background()); err == nil || !strings.Contains(err.Error(), "another version") {
		t.Fatal(err)
	}
}

func TestTheHelperIsFoundNextToTheResolvedExecutable(t *testing.T) {
	// In this system's separators: the helper exists only on a Mac, but the
	// test runs everywhere.
	got := helperPathFor(filepath.FromSlash("/opt/homebrew/Cellar/runnir/1.0.0/libexec/runnir"))
	if got != filepath.FromSlash("/opt/homebrew/Cellar/runnir/1.0.0/libexec/RunnirKeychain.app/Contents/MacOS/RunnirKeychain") {
		t.Fatal(got)
	}
}
