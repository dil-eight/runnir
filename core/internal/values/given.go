// Package values reads the values a command line gives one local run:
// dotenv files, names taken from the environment and NAME=VALUE pairs.
// Nothing here stores a value.
package values

import (
	"fmt"
	"regexp"
	"strings"

	"runnir/core/internal/dotenv"
)

// Sources are a command line's values for one run.
type Sources struct {
	SecretFiles, VarFiles []string
	// SecretNames are read from the environment.
	SecretNames []string
	// Vars are NAME=VALUE.
	Vars []string
}

// Problem is a sentence for the user about a value source.
type Problem string

func (p Problem) Error() string { return string(p) }

func problemf(format string, args ...any) error { return Problem(fmt.Sprintf(format, args...)) }

var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func readFiles(paths []string, readFile func(string) ([]byte, error), into map[string]string) error {
	for _, path := range paths {
		data, err := readFile(path)
		if err != nil {
			return problemf("The file %s could not be read.", path)
		}
		if len(data) > dotenv.MaxSize {
			return problemf("The file %s is larger than 1 MiB.", path)
		}
		entries, problems := dotenv.Parse(data)
		if len(problems) > 0 {
			return problemf("%s, line %d: %s", path, problems[0].Line, problems[0].Message)
		}
		for _, entry := range entries {
			if entry.Encrypted {
				return problemf("%s in %s is encrypted by dotenvx. Run the command under `dotenvx run --` and pass --secret %s.", entry.Name, path, entry.Name)
			}
			// An empty entry is a missing value, as --var NAME= is.
			if entry.Value == "" {
				continue
			}
			into[entry.Name] = entry.Value
		}
	}
	return nil
}

// Given reads them. Later sources win: files in order, then names and
// pairs. An error is a Problem: a sentence for the user that never holds a
// value.
func (s Sources) Given(env func(string) string, readFile func(string) ([]byte, error)) (secrets, variables map[string]string, err error) {
	secrets, variables = map[string]string{}, map[string]string{}
	if err := readFiles(s.SecretFiles, readFile, secrets); err != nil {
		return nil, nil, err
	}
	if err := readFiles(s.VarFiles, readFile, variables); err != nil {
		return nil, nil, err
	}
	for _, name := range s.SecretNames {
		if strings.Contains(name, "=") {
			return nil, nil, problemf("--secret takes a name; its value is read from the environment.")
		}
		if !namePattern.MatchString(name) {
			return nil, nil, problemf("%s is not a name of a secret.", name)
		}
		value := env(name)
		if value == "" {
			return nil, nil, problemf("--secret %s: the environment has no %s.", name, name)
		}
		secrets[strings.ToUpper(name)] = value
	}
	for _, pair := range s.Vars {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, nil, problemf("--var takes NAME=VALUE.")
		}
		if !namePattern.MatchString(name) {
			return nil, nil, problemf("%s is not a name of a variable.", name)
		}
		if value == "" {
			continue
		}
		variables[strings.ToUpper(name)] = value
	}
	return secrets, variables, nil
}
