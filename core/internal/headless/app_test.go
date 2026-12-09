package headless

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/workspace"
)

type fakeCore struct {
	index      *workspace.Index
	path, id   string
	originHost string
	opened     int
}

func (f *fakeCore) OpenRepository(_ context.Context, path, id string) (*corev1.Repository, error) {
	f.path, f.id = path, id
	f.opened++
	return &corev1.Repository{Id: "repo-1", Path: path, Branch: "main"}, nil
}
func (f *fakeCore) Folders() *workspace.Index { return f.index }

func tree(t *testing.T) string {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestWorkingTreeFromInside(t *testing.T) {
	root := tree(t)
	found, err := WorkingTree(filepath.Join(root, "a", "b"))
	if err != nil || found != root {
		t.Fatalf("got %q, %v", found, err)
	}
	if _, err := WorkingTree(t.TempDir()); err == nil {
		t.Fatal("a folder outside Git was a working tree")
	}
}

func TestOpenUsesTheIndexedId(t *testing.T) {
	root := tree(t)
	core := &fakeCore{index: workspace.OpenIndex(t.TempDir())}
	app := New(core, Options{Folder: filepath.Join(root, "a")})
	opened, err := app.Open(context.Background(), "test", root, true)
	if err != nil {
		t.Fatal(err)
	}
	want, _, _ := core.index.Lookup(root)
	if core.path != root || core.id != want || want == "" {
		t.Fatalf("opened %q as %q, index has %q", core.path, core.id, want)
	}
	if opened.GetRepositoryId() != "repo-1" || opened.GetBranch() != "main" || opened.GetWorkspace().GetName() != filepath.Base(root) {
		t.Fatalf("answer: %v", opened)
	}
	if _, err := app.Open(context.Background(), "test", filepath.Join(root, "a", "b"), false); err != nil || core.opened != 2 {
		t.Fatalf("a folder inside the tree: %v", err)
	}
}

func TestOpenRefusesAnotherRepository(t *testing.T) {
	root, other := tree(t), tree(t)
	app := New(&fakeCore{index: workspace.OpenIndex("")}, Options{Folder: root})
	_, err := app.Open(context.Background(), "test", other, false)
	var refusal mcpbridge.Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v", err)
	}
}

func TestWorkspacesIsTheCurrentOne(t *testing.T) {
	root := tree(t)
	app := New(&fakeCore{index: workspace.OpenIndex("")}, Options{Folder: root})
	list, err := app.Workspaces(context.Background(), "test")
	if err != nil || len(list.GetWorkspaces()) != 1 || list.GetWorkspaces()[0].GetPath() != root {
		t.Fatalf("got %v, %v", list, err)
	}
	outside := New(&fakeCore{index: workspace.OpenIndex("")}, Options{Folder: t.TempDir()})
	if list, _ := outside.Workspaces(context.Background(), "test"); len(list.GetWorkspaces()) != 0 {
		t.Fatal("a workspace outside Git")
	}
}

func TestSavedValuesAreRefusedAndARunGetsNone(t *testing.T) {
	app := New(&fakeCore{index: workspace.OpenIndex("")}, Options{Folder: tree(t)})
	var refusal mcpbridge.Refusal
	values, err := app.RunValues(context.Background(), "test", "x", []*corev1.McpValueKey{{Name: "API_KEY", Secret: true}})
	if err != nil || len(values.GetValues())+len(values.GetRefused()) != 0 {
		t.Fatalf("run values: %v, %v", values, err)
	}
	if err := app.ConfirmUnsandboxed(context.Background(), "test", "x", []string{"CI › mac"}); !errors.As(err, &refusal) {
		t.Fatalf("without the sandbox: %v", err)
	}
	if err := app.RunStarted(context.Background(), "test", "x", "exec_1"); err != nil {
		t.Fatalf("started: %v", err)
	}
	if _, err := app.List(context.Background(), "test", "x"); !errors.As(err, &refusal) {
		t.Fatalf("list: %v", err)
	}
	if _, err := app.Set(context.Background(), nil); !errors.As(err, &refusal) {
		t.Fatalf("set: %v", err)
	}
}

func TestWorkingTreeFromARelativeFolder(t *testing.T) {
	root := tree(t)
	t.Chdir(filepath.Join(root, "a", "b"))
	for _, folder := range []string{".", "..", filepath.Join("..", "..")} {
		found, err := WorkingTree(folder)
		if err != nil || found != root {
			t.Errorf("%q: got %q, %v", folder, found, err)
		}
	}
	core := &fakeCore{index: workspace.OpenIndex(t.TempDir())}
	if _, err := New(core, Options{Folder: "."}).Open(context.Background(), "test", ".", false); err != nil || core.path != root {
		t.Fatalf("open with a relative folder: %q, %v", core.path, err)
	}
}

// The background Core serves the commands of every folder: it has no
// folder of its own and opens the working tree of the folder given.
func TestWithoutAFolderAnyWorkingTreeGivenIsOpened(t *testing.T) {
	root := tree(t)
	core := &fakeCore{index: workspace.OpenIndex(t.TempDir())}
	app := New(core, Options{})
	if listed, err := app.Workspaces(context.Background(), "test"); err != nil || len(listed.GetWorkspaces()) != 0 {
		t.Fatalf("workspaces: %v, %v", listed, err)
	}
	opened, err := app.Open(context.Background(), "test", filepath.Join(root, "a"), true)
	if err != nil || core.path != root || opened.GetWorkspace().GetPath() != root {
		t.Fatalf("opened %q: %v", core.path, err)
	}
	var refusal mcpbridge.Refusal
	if _, err := app.Open(context.Background(), "test", filepath.Base(root), true); !errors.As(err, &refusal) || string(refusal) != "Give the repository's folder." {
		t.Fatalf("a name: %v", err)
	}
	if _, err := app.Open(context.Background(), "test", t.TempDir(), true); !errors.As(err, &refusal) {
		t.Fatalf("a folder outside Git: %v", err)
	}
}
