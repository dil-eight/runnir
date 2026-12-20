// Package permissions works out the GITHUB_TOKEN permissions a job gets
// from its workflow file, and what a called reusable workflow of the same
// repository asks for beyond them. It reads YAML nodes only; it never
// reads GitHub, so the repository's default setting stays unknown.
package permissions

import (
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"runnir/core/internal/yamlnode"
)

// Level is a scope's access; write covers read.
type Level int

const (
	None Level = iota
	Read
	Write
)

func (l Level) String() string {
	switch l {
	case Read:
		return "read"
	case Write:
		return "write"
	default:
		return "none"
	}
}

// Scopes are the scopes GitHub's workflow syntax lists, for read-all and
// write-all.
var Scopes = []string{
	"actions", "artifact-metadata", "attestations", "checks", "code-quality", "contents", "copilot-requests",
	"deployments", "discussions", "id-token", "issues", "packages", "pages", "pull-requests", "security-events",
	"statuses", "vulnerability-alerts",
}

// allLevel is what read-all or write-all gives a scope: id-token and
// copilot-requests are write or none, so read-all gives them none;
// vulnerability-alerts is read or none, so write-all gives it read.
func allLevel(all Level, scope string) Level {
	switch scope {
	case "id-token", "copilot-requests":
		if all == Read {
			return None
		}
	case "vulnerability-alerts":
		return Read
	}
	return all
}

// Block is one permissions: block as written.
type Block struct {
	// Set: the block is there.
	Set bool
	// Unknown: an expression, or a value that is not a block.
	Unknown bool
	// All is "read-all", "write-all" or "none" for {}; Scopes is then empty.
	All string
	// Scopes as written, by name; a scope it leaves out is none.
	Scopes map[string]Level
}

// Parse reads a permissions: value; nil is no block.
func Parse(node *yaml.Node) Block {
	if node == nil {
		return Block{}
	}
	node = yamlnode.Resolve(node)
	unknown := Block{Set: true, Unknown: true}
	switch node.Kind {
	case yaml.ScalarNode:
		switch strings.TrimSpace(node.Value) {
		case "read-all", "write-all":
			return Block{Set: true, All: strings.TrimSpace(node.Value)}
		}
		return unknown
	case yaml.MappingNode:
		if len(node.Content) == 0 {
			return Block{Set: true, All: "none"}
		}
		out := Block{Set: true, Scopes: map[string]Level{}}
		for i := 0; i+1 < len(node.Content); i += 2 {
			value := yamlnode.Resolve(node.Content[i+1])
			if value.Kind != yaml.ScalarNode {
				return unknown
			}
			switch strings.TrimSpace(value.Value) {
			case "read":
				out.Scopes[node.Content[i].Value] = Read
			case "write":
				out.Scopes[node.Content[i].Value] = Write
			case "none":
				out.Scopes[node.Content[i].Value] = None
			default:
				return unknown
			}
		}
		return out
	}
	return unknown
}

// Source says where a job's permissions come from.
type Source int

const (
	// SourceDefault: neither the job nor the workflow has a block, so the
	// repository's default on GitHub applies, which is not known here.
	SourceDefault Source = iota
	SourceJob
	SourceWorkflow
	// SourceUnknown: the block that applies is an expression or unreadable.
	SourceUnknown
)

// Effective is what a job gets.
type Effective struct {
	Source Source
	All    string
	Scopes map[string]Level
}

// Resolve applies GitHub's rule: the job's block when it has one, whole and
// not merged; otherwise the workflow's; otherwise the repository's default.
func Resolve(workflow, job Block) Effective {
	block, source := job, SourceJob
	if !job.Set {
		block, source = workflow, SourceWorkflow
	}
	switch {
	case !block.Set:
		return Effective{Source: SourceDefault}
	case block.Unknown:
		return Effective{Source: SourceUnknown}
	}
	return Effective{Source: source, All: block.All, Scopes: block.Scopes}
}

// Known: the permissions are written in the file.
func (e Effective) Known() bool { return e.Source == SourceJob || e.Source == SourceWorkflow }

// Level is the scope's access; known is false for the default and an
// unknown block.
func (e Effective) Level(scope string) (Level, bool) {
	if !e.Known() {
		return None, false
	}
	switch e.All {
	case "read-all":
		return allLevel(Read, scope), true
	case "write-all":
		return allLevel(Write, scope), true
	case "none":
		return None, true
	}
	return e.Scopes[scope], true
}

// CalledState says how much is known of a called workflow.
type CalledState int

const (
	// CalledRead: its file was read.
	CalledRead CalledState = iota + 1
	// CalledRemote: it is in another repository, not read without the network.
	CalledRemote
	// CalledUnreadable: its file is missing or does not parse.
	CalledUnreadable
	// CalledCallerUnknown: its file was read, but the calling job's own
	// permissions are the default or unknown, so nothing can be compared.
	CalledCallerUnknown
)

// Missing is a scope a called workflow asks for above what the caller gives.
type Missing struct {
	Scope        string
	Asked, Given Level
}

// Called is what a called workflow asks for and what the caller lacks.
type Called struct {
	State CalledState
	// Asked: for each scope, the highest level a job of it asks for.
	Asked   map[string]Level
	Missing []Missing
}

// LocalPath is the file of a reusable workflow of the same repository,
// ".github/workflows/x.yml"; "" for one in another repository.
func LocalPath(uses string) string {
	uses = strings.TrimSpace(uses)
	if !strings.HasPrefix(uses, "./") || strings.Contains(uses, "@") {
		return ""
	}
	return strings.TrimPrefix(uses, "./")
}

// Check compares what a called workflow asks for with what the calling job
// gets. callee holds the permissions of each of the called workflow's jobs;
// readable is false when its file is missing or does not parse. A called
// job with the default or an unknown block gets the caller's permissions
// and asks for nothing beyond them. One level: callee's own calls are not
// followed.
func Check(caller Effective, uses string, callee []Effective, readable bool) Called {
	if LocalPath(uses) == "" {
		return Called{State: CalledRemote}
	}
	if !readable {
		return Called{State: CalledUnreadable}
	}
	asked := map[string]Level{}
	for _, job := range callee {
		if !job.Known() {
			continue
		}
		scopes := Scopes
		if job.All == "" {
			scopes = SortedScopes(job.Scopes)
		}
		for _, scope := range scopes {
			if level, _ := job.Level(scope); level > asked[scope] {
				asked[scope] = level
			}
		}
	}
	out := Called{State: CalledRead, Asked: asked}
	if !caller.Known() {
		out.State = CalledCallerUnknown
		return out
	}
	for _, scope := range SortedScopes(asked) {
		if given, _ := caller.Level(scope); asked[scope] > given {
			out.Missing = append(out.Missing, Missing{Scope: scope, Asked: asked[scope], Given: given})
		}
	}
	return out
}

// SortedScopes lists the scopes by name.
func SortedScopes(scopes map[string]Level) []string {
	out := make([]string, 0, len(scopes))
	for scope := range scopes {
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}
