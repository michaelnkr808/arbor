package modellist

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func fake(t *testing.T, program, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, program), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func TestGrokBuildAndMuseCodeListTheirModels(t *testing.T) {
	for _, c := range []struct {
		id, args, out string
		want          []string
	}{
		{programs.IDGrok, "models", "You are logged in with cursor.com.\n\nDefault model: grok-4.7\n\nAvailable models:\n  * grok-4.7 (default)\n", []string{"grok-4.7"}},
		{programs.IDGrok, "models", "Default model: b\n\nAvailable models:\n  - a-1\n  * b (default)\n", []string{"a-1", "b"}},
		{programs.IDMuse, "exec --list-models", "muse-spark-1.3\nmuse-ember-1.0\n", []string{"muse-spark-1.3", "muse-ember-1.0"}},
	} {
		k := programs.ByID(c.id)
		fake(t, k.Program, "[ \"$*\" = '"+c.args+"' ] || exit 9\nprintf '"+c.out+"'")
		res, err := Fresh(context.Background(), k)
		if err != nil || !slices.Equal(res.Names, c.want) {
			t.Errorf("%s: %q %v, want %q", k.Name, res.Names, err, c.want)
		}
	}
}

func TestASignedOutProgramSaysHowToSignIn(t *testing.T) {
	for id, c := range map[string][2]string{
		programs.IDGrok: {"printf 'You are not authenticated.\\n\\nDefault model: default\\n\\nAvailable models:\\n  * default (default)\\n'",
			`Grok Build is signed out: sign in with "grok login" to see its models`},
		programs.IDMuse: {"echo 'muse: local session messaging disabled: session logging is required' >&2\necho 'missing meta credentials: run `muse login` or set META_API_KEY' >&2\nexit 1",
			`Muse Code is signed out: sign in with "muse login" to see its models`},
	} {
		k := programs.ByID(id)
		fake(t, k.Program, c[0])
		res, err := Fresh(context.Background(), k)
		if err == nil || err.Error() != c[1] || len(res.Names) != 0 {
			t.Errorf("%s: %q %v", k.Name, res.Names, err)
		}
	}
}

func TestAMuseCodeFailureShowsItsOwnError(t *testing.T) {
	k := programs.ByID(programs.IDMuse)
	fake(t, k.Program, "echo 'muse: local session messaging disabled: session logging is required' >&2\necho 'network down' >&2\nexit 1")
	_, err := Fresh(context.Background(), k)
	if err == nil || err.Error() != "the program failed (exit 1): network down" {
		t.Errorf("%v", err)
	}
}
