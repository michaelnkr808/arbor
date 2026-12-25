package modellist

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAListReadForOneHomeNeverAnswersForAnother(t *testing.T) {
	for _, k := range programs.All() {
		cat, ok := k.ModelCatalog()
		if !ok {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			l := newLister()
			l.serverKeys = func(context.Context) (tmuxServer, []string, bool) { return tmuxServer{}, nil, false }
			l.lookPath = func(string) (string, error) { return "/bin/stand-in", nil }
			runs := 0
			l.runCatalog = func(context.Context, string, []string, []string) (string, error) {
				runs++
				return "", os.ErrInvalid
			}
			l.runCmd = l.runCatalog
			one, two := t.TempDir(), t.TempDir()
			t.Setenv("HOME", one)
			at := placeOf(k, cleanEnv(k))
			l.entries[at] = &entry{res: Result{Names: []string{"only-one"}}, expires: l.now().Add(l.ttl)}
			if res, ok := l.known(k); !ok || res.Names[0] != "only-one" {
				t.Fatalf("its own home: %+v %v", res, ok)
			}
			if res, err := l.lookup(context.Background(), k, cat); err != nil || res.Names[0] != "only-one" || runs != 0 {
				t.Fatalf("its own home asked again: %+v %v, %d runs", res, err, runs)
			}
			t.Setenv("HOME", two)
			if res, ok := l.known(k); ok {
				t.Errorf("another home knows %+v", res)
			}
			if res, err := l.lookup(context.Background(), k, cat); err == nil || runs == 0 {
				t.Errorf("another home was answered %+v, %d runs", res, runs)
			}
			t.Setenv("HOME", one)
			if name := k.Launch().ConfigDirEnv; name != "" {
				t.Setenv(name, filepath.Join(two, "config"))
				if res, ok := l.known(k); ok {
					t.Errorf("another config folder knows %+v", res)
				}
			}
		})
	}
}
