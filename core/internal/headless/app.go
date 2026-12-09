// Package headless answers what the tools ask the app when there is no
// app: the workspace is the Git working tree the command runs in
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
package headless

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/workspace"
)

const (
	noUnsandboxed = "Running macOS jobs without the sandbox needs a yes, and nobody can be asked here."
	noValues      = "Saved values without the Runnir app come in a later version of this command. Pass values for one run with --secret-file, --var-file, --secret or --var."
)

// Core is what the headless app needs of a standalone Core.
type Core interface {
	OpenRepository(ctx context.Context, path, workspaceID string) (*corev1.Repository, error)
	Folders() *workspace.Index
}

// Options are what a command knows that the app would know.
type Options struct {
	// Folder is a folder of the working tree the app answers for.
	Folder string
	// UseInstalledAct: local runs use the act installed on this computer;
	// set when no bundled act lies next to the command.
	UseInstalledAct bool
	// Unsandboxed answers before macOS jobs run without the macOS sandbox:
	// nil for a yes. Without it the answer is NoUnsandboxed.
	Unsandboxed   func(ctx context.Context, jobs []string) error
	NoUnsandboxed string
}

// App implements mcptools.App for one working tree.
type App struct {
	core    Core
	folder  string
	options Options
}

// New answers for the working tree that holds options.Folder.
func New(core Core, options Options) *App {
	return &App{core: core, folder: options.Folder, options: options}
}

// WorkingTree is the nearest folder at or above folder that holds .git (a
// directory, or a file in a linked working tree).
func WorkingTree(folder string) (string, error) {
	// A relative folder (--repo .) is taken from the current directory:
	// the walk up and the folder index both need an absolute path.
	absolute, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	current, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			return current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", errors.New("not inside a Git working tree")
		}
		current = parent
	}
}

func (a *App) own() (*corev1.McpWorkspace, error) {
	root, err := WorkingTree(a.folder)
	if err != nil {
		return nil, mcpbridge.Refusal("This folder is not inside a Git working tree. Run the command in a repository, or pass --repo.")
	}
	return &corev1.McpWorkspace{Name: filepath.Base(root), Path: root}, nil
}

// Workspaces is the current working tree, or none outside Git and for an
// app without a folder of its own.
func (a *App) Workspaces(context.Context, string) (*corev1.McpWorkspaces, error) {
	if a.folder == "" {
		return &corev1.McpWorkspaces{}, nil
	}
	own, err := a.own()
	if err != nil {
		return &corev1.McpWorkspaces{}, nil
	}
	if id, ok, _ := a.core.Folders().Lookup(own.GetPath()); ok {
		own.WorkspaceId = id
	}
	return &corev1.McpWorkspaces{Workspaces: []*corev1.McpWorkspace{own}}, nil
}

// Open opens the current working tree when repository names it: its
// folder, a folder inside it, or its name. The user ran the command, so
// actions are allowed. An app without a folder of its own (the background
// Core, which serves the commands of every folder) opens the working tree
// of the folder given.
func (a *App) Open(ctx context.Context, _ string, repository string, _ bool) (*corev1.McpOpenedWorkspace, error) {
	var own *corev1.McpWorkspace
	if a.folder == "" {
		if !filepath.IsAbs(repository) {
			return nil, mcpbridge.Refusal("Give the repository's folder.")
		}
		root, err := WorkingTree(repository)
		if err != nil {
			return nil, mcpbridge.Refusal(repository + " is not inside a Git working tree.")
		}
		own = &corev1.McpWorkspace{Name: filepath.Base(root), Path: root}
	} else {
		var err error
		if own, err = a.own(); err != nil {
			return nil, err
		}
		if repository != own.GetName() {
			named, err := WorkingTree(repository)
			if err != nil || named != own.GetPath() {
				return nil, mcpbridge.Refusal("Without the Runnir app this command works in one repository: " + own.GetPath() + ". Run it there, or pass --repo.")
			}
		}
	}
	id, err := a.core.Folders().Assign(own.GetPath())
	if err != nil {
		return nil, mcpbridge.Refusal("Runnir's data folder could not be written: " + strings.TrimSpace(err.Error()) + ".")
	}
	opened, err := a.core.OpenRepository(ctx, own.GetPath(), id)
	if err != nil {
		return nil, err
	}
	own.WorkspaceId = id
	return &corev1.McpOpenedWorkspace{Workspace: own, RepositoryId: opened.GetId(), Branch: opened.GetBranch(),
		UseInstalledAct: a.options.UseInstalledAct}, nil
}

// RunValues: nothing is saved without the app until the Keychain helper;
// values come with the command (--secret-file and the like).
func (a *App) RunValues(context.Context, string, string, []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	return &corev1.McpRunValues{}, nil
}

// ConfirmUnsandboxed asks whoever runs the command: its terminal, or
// --yes.
func (a *App) ConfirmUnsandboxed(ctx context.Context, _, _ string, jobs []string) error {
	if a.options.Unsandboxed != nil {
		return a.options.Unsandboxed(ctx, jobs)
	}
	if a.options.NoUnsandboxed != "" {
		return mcpbridge.Refusal(a.options.NoUnsandboxed)
	}
	return mcpbridge.Refusal(noUnsandboxed)
}

// RunStarted: there is no window to show it in.
func (a *App) RunStarted(context.Context, string, string, string) error { return nil }

func (a *App) List(context.Context, string, string) (*corev1.McpValueSets, error) {
	return nil, mcpbridge.Refusal(noValues)
}

func (a *App) Set(context.Context, *corev1.McpRequest) (*corev1.McpSavedValues, error) {
	return nil, mcpbridge.Refusal(noValues)
}
