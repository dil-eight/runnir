package values

import (
	"os"
	"strings"
	"testing"
)

func files(content map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if text, ok := content[path]; ok {
			return []byte(text), nil
		}
		return nil, os.ErrNotExist
	}
}

func TestGivenReadsFilesTheEnvironmentAndPairs(t *testing.T) {
	sources := Sources{SecretFiles: []string{".secrets", "more"}, VarFiles: []string{".vars"}, SecretNames: []string{"token"}, Vars: []string{"region=eu", "EMPTY="}}
	env := func(name string) string { return map[string]string{"token": "from-env"}[name] }
	secrets, variables, err := sources.Given(env, files(map[string]string{
		".secrets": "API_KEY=one\nTOKEN=file\nOPTIONAL=\n", "more": "api_key='two'\n", ".vars": "REGION=us\nSTAGE=dev\nPLACEHOLDER=\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if secrets["API_KEY"] != "two" || secrets["TOKEN"] != "from-env" || len(secrets) != 2 {
		t.Fatalf("secrets %v", len(secrets))
	}
	if variables["REGION"] != "eu" || variables["STAGE"] != "dev" || len(variables) != 2 {
		t.Fatalf("variables %v", variables)
	}
}

func TestGivenRefusals(t *testing.T) {
	read := files(map[string]string{"bad": "API_KEY=one\nnot a line\n", "sealed": "API_KEY=\"encrypted:BD0abc\"\n"})
	for _, c := range []struct {
		sources Sources
		want    string
	}{
		{Sources{SecretFiles: []string{"gone"}}, "The file gone could not be read."},
		{Sources{SecretFiles: []string{"bad"}}, "bad, line 2: Not a NAME=value line."},
		{Sources{SecretFiles: []string{"sealed"}}, "API_KEY in sealed is encrypted by dotenvx. Run the command under `dotenvx run --` and pass --secret API_KEY."},
		{Sources{SecretNames: []string{"MISSING"}}, "--secret MISSING: the environment has no MISSING."},
		{Sources{SecretNames: []string{"A=b"}}, "--secret takes a name; its value is read from the environment."},
		{Sources{Vars: []string{"REGION"}}, "--var takes NAME=VALUE."},
		{Sources{Vars: []string{"1x=y"}}, "1x is not a name of a variable."},
	} {
		_, _, err := c.sources.Given(func(string) string { return "" }, read)
		if err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v, want %q", c.sources, err, c.want)
		}
	}
}

func TestAFileOverTheLimitIsRefused(t *testing.T) {
	big := strings.Repeat("A", 1<<20+1)
	_, _, err := Sources{VarFiles: []string{"big"}}.Given(nil, files(map[string]string{"big": big}))
	if err == nil || err.Error() != "The file big is larger than 1 MiB." {
		t.Fatal(err)
	}
}
