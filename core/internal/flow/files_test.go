package flow

import (
	"os"
	"path/filepath"
	"testing"
)

const filesTestWorkflow = "name: Real\non: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo a\n"

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadWorkflowsReadsRegularFilesOfTheRepository(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".github", "workflows", "b.yml"), filesTestWorkflow)
	writeFile(t, filepath.Join(root, ".github", "workflows", "a.yaml"), filesTestWorkflow)
	writeFile(t, filepath.Join(root, ".github", "workflows", "notes.txt"), "x")
	outside := filepath.Join(t.TempDir(), "outside.yml")
	writeFile(t, outside, "name: Outside\non: push\njobs: {}\n")
	if err := os.Symlink(outside, filepath.Join(root, ".github", "workflows", "link.yml")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWorkflows(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Path != ".github/workflows/a.yaml" || got[1].Path != ".github/workflows/b.yml" {
		t.Fatalf("workflows = %+v", got)
	}
}

func TestReadWorkflowsWithoutTheFolderFindsNone(t *testing.T) {
	root := t.TempDir()
	if got, err := ReadWorkflows(root); err != nil || len(got) != 0 {
		t.Fatalf("no .github: %v, %v", got, err)
	}
	if err := os.Mkdir(filepath.Join(root, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadWorkflows(root); err != nil || len(got) != 0 {
		t.Fatalf("no workflows: %v, %v", got, err)
	}
}

// A symlink in a parent folder must not show another folder's workflows,
// whether it replaces .github or .github/workflows.
func TestReadWorkflowsIgnoresSymlinkedParents(t *testing.T) {
	external := t.TempDir()
	writeFile(t, filepath.Join(external, "workflows", "secret.yml"), "name: External\non: push\njobs: {}\n")

	atGitHub := t.TempDir()
	if err := os.Symlink(external, filepath.Join(atGitHub, ".github")); err != nil {
		t.Fatal(err)
	}
	atWorkflows := t.TempDir()
	if err := os.Mkdir(filepath.Join(atWorkflows, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, "workflows"), filepath.Join(atWorkflows, ".github", "workflows")); err != nil {
		t.Fatal(err)
	}
	for name, root := range map[string]string{".github": atGitHub, ".github/workflows": atWorkflows} {
		got, err := ReadWorkflows(root)
		if err != nil || len(got) != 0 {
			t.Errorf("a symlink at %s showed %+v (%v)", name, got, err)
		}
	}
}

// "**/" is any number of folders, none included.
func TestDoubleStarSlashMatchesZeroFolders(t *testing.T) {
	cases := []struct {
		pattern, value string
		want           bool
	}{
		{"**/README.md", "README.md", true},
		{"**/README.md", "docs/README.md", true},
		{"**/README.md", "docs/a/b/README.md", true},
		{"**/README.md", "docs/NOTREADME.md", false},
		{"**/README.md", "README.md.bak", false},
		{"docs/**/*.md", "docs/README.md", true},
		{"docs/**/*.md", "docs/a/README.md", true},
		{"docs/**/*.md", "docs/a/b/c.md", true},
		{"docs/**/*.md", "docs/a.txt", false},
		{"docs/**/*.md", "other/README.md", false},
		{"**/*.md", "README.md", true},
		{"**/*.md", "docs/a/README.md", true},
		{"**/*.md", "README.txt", false},
		{"**/*.md", ".md", true},
		{"a/**/b/**/c", "a/b/c", true},
		{"a/**/b/**/c", "a/x/b/y/z/c", true},
		{"a/**/b/**/c", "a/c", false},
		// "**" inside a name keeps meaning any characters, slashes too.
		{"a**/b", "a/b", true},
		{"a**/b", "ax/y/b", true},
		{"a**/b", "ab", false},
		{`\**/b`, "*/b", true},
		{`\**/b`, "x/b", false},
		// What the single star leaves alone.
		{"*/README.md", "README.md", false},
		{"*/README.md", "docs/README.md", true},
	}
	for _, c := range cases {
		if got := globMatch(c.pattern, c.value); got != c.want {
			t.Errorf("%q ~ %q = %v, want %v", c.pattern, c.value, got, c.want)
		}
	}
}

// The path filter Runnir's own CI uses: everything but documentation, with
// the bundled design assets back in.
func TestRunnirCIPathFilter(t *testing.T) {
	filter := []string{"**", "!docs/**", "!**/*.md", "!**/*.pen", "docs/design/assets/**"}
	for file, want := range map[string]bool{
		"core/main.go":                    true,
		"apps/macos/Runnir/App.swift":     true,
		"Makefile":                        true,
		"README.md":                       false,
		"core/README.md":                  false,
		"apps/macos/Runnir/NOTES.md":      false,
		"docs/product/brief.md":           false,
		"docs/design/runnir.pen":          false,
		"design.pen":                      false,
		"apps/mock/screen.pen":            false,
		"docs/design/assets/icon.png":     true,
		"docs/design/assets/notes/hi.md":  true,
		"docs/design/other/notes/hi.png":  false,
		".github/workflows/ci.yml":        true,
		"core/internal/flow/README.md.go": true,
	} {
		if in, _ := decide(filter, file); in != want {
			t.Errorf("%s: in = %v, want %v", file, in, want)
		}
	}
	ok, _ := pathFilter(filter, nil, []string{"README.md", "docs/a.md"})
	if ok {
		t.Error("a change to documentation only started the workflow")
	}
	if ok, _ := pathFilter(filter, nil, []string{"README.md", "core/x.go"}); !ok {
		t.Error("a change to code did not start the workflow")
	}
}
