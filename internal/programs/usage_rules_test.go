package programs

import (
	"strings"
	"testing"
)

func TestOpenCodeAndAntigravityReadTheirUsage(t *testing.T) {
	for _, k := range []Kind{ByID(IDOpenCode), ByID(IDAntigravity), ByID(IDGrok)} {
		r := k.Rule(Usage)
		if !r.Allowed || r.Reason != "" || r.Note == "" || r.Ref == "" {
			t.Errorf("%s usage rule %+v", k.Name, r)
		}
		for _, part := range strings.Split(r.Ref, "; ") {
			path, funcs, ok := strings.Cut(part, " ")
			if !ok || !strings.HasSuffix(path, ".go") {
				t.Errorf("%s: reference %q", k.Name, part)
				continue
			}
			src := source(t, path)
			for _, fn := range strings.Split(funcs, ", ") {
				if funcBody(src, fn) == "" {
					t.Errorf("%s: %s has no func %s", k.Name, path, fn)
				}
			}
		}
	}
	if !strings.Contains(ByID(IDAntigravity).Rule(Usage).Note, "worktree of its own") {
		t.Error("Antigravity's usage must say it needs the conversation its record learned")
	}
	for _, id := range []string{IDMuse} {
		if ByID(id).Allows(Usage) {
			t.Errorf("%s reads usage", id)
		}
	}
}
