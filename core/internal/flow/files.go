package flow

import (
	"context"

	"runnir/core/internal/scanner"
)

// ReadWorkflows reads the workflow files of a working tree, sorted by name,
// with the scanner's rules: regular files only directly in a real
// .github/workflows folder inside the repository (a symlink at .github,
// workflows or the file reads as no file), at most 200 of 1 MiB each. A
// repository without the folder has none.
func ReadWorkflows(root string) ([]Workflow, error) {
	files, err := scanner.ReadWorkflowFiles(context.Background(), root)
	if err != nil {
		return nil, err
	}
	var out []Workflow
	for _, file := range files {
		if file.Problem != "" {
			out = append(out, Workflow{Path: file.ID, Name: file.ID, ParseError: "could not be read", Events: map[string]Event{}})
			continue
		}
		out = append(out, Parse(file.ID, file.Data))
	}
	return out, nil
}
