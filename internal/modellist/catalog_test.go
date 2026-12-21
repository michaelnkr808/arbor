package modellist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func codexStandIn(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func codex() programs.Kind { return programs.ByID(programs.IDCodex) }

const codexCatalogJSON = "printf '%s' '{\"models\":[{\"slug\":\"gpt-5.5\",\"visibility\":\"list\"},{\"slug\":\"gpt-5.5-mini\",\"visibility\":\"list\"},{\"slug\":\"old-one\",\"visibility\":\"hide\"}]}'"

func TestListedReadsCodexsOwnCatalog(t *testing.T) {
	codexStandIn(t, "[ \"$1 $2 $3\" = \"debug models --bundled\" ] || exit 9\n"+codexCatalogJSON)
	l := fresh()
	res, err := l.lookup(context.Background(), codex(), mustCatalog(t))
	if err != nil || !slices.Equal(res.Names, []string{"gpt-5.5", "gpt-5.5-mini"}) {
		t.Fatalf("names %v err %v", res.Names, err)
	}
}

func mustCatalog(t *testing.T) programs.ModelCatalog {
	t.Helper()
	cat, ok := codex().ModelCatalog()
	if !ok {
		t.Fatal("Codex has no catalog")
	}
	return cat
}

func TestListedKeepsTheOtherAnswersApart(t *testing.T) {
	cases := map[string]struct {
		body string
		is   func(error) bool
	}{
		"empty": {"printf '%s' '{\"models\":[{\"slug\":\"x\",\"visibility\":\"hide\"}]}'", func(err error) bool { return errors.Is(err, ErrNoModels) }},
		"failed": {"echo 'not logged in' >&2; exit 2", func(err error) bool {
			var ee *ExitError
			return errors.As(err, &ee) && ee.Code == 2 && ee.Stderr == "not logged in"
		}},
		"junk":  {"echo 'not json'", func(err error) bool { return err != nil && !errors.Is(err, ErrNoModels) }},
		"large": {"head -c 3000000 /dev/zero", func(err error) bool { return errors.Is(err, ErrTooLarge) }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			codexStandIn(t, tc.body)
			_, err := fresh().lookup(context.Background(), codex(), mustCatalog(t))
			if !tc.is(err) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestListedNeverRunsAnUnknownRow(t *testing.T) {
	for _, k := range []programs.Kind{programs.ByID(programs.IDClaudeCode), programs.ByID("nope"), {}} {
		if _, err := Listed(context.Background(), k); !errors.Is(err, ErrNoCommand) {
			t.Errorf("%q: %v", k.ID, err)
		}
	}
	if _, err := Get(context.Background(), codex()); !errors.Is(err, ErrNoCommand) {
		t.Errorf("Get on Codex: %v", err)
	}
}

func TestListedKeepsOpenCodeOnItsGuardedCommand(t *testing.T) {
	standIn(t, "[ \"$1 $2\" = \"models --standalone\" ] || exit 9\nprintf 'opencode/big-pickle\\n'")
	res, err := Listed(context.Background(), openCode())
	if err != nil || !slices.Equal(res.Names, []string{"opencode/big-pickle"}) {
		t.Fatalf("%v %v", res.Names, err)
	}
}

func TestACodexListGetsItsOwnTimeLimit(t *testing.T) {
	codexStandIn(t, "sleep 1\n"+codexCatalogJSON)
	l := fresh()
	l.timeout = 50 * time.Millisecond
	res, err := l.lookup(context.Background(), codex(), mustCatalog(t))
	if err != nil || len(res.Names) != 2 {
		t.Fatalf("%v %v", res.Names, err)
	}
	codexStandIn(t, "sleep 30")
	l = fresh()
	l.timeout = 50 * time.Millisecond
	start := time.Now()
	cat := mustCatalog(t)
	cat.Timeout = 300 * time.Millisecond
	_, err = l.lookup(context.Background(), codex(), cat)
	if !errors.Is(err, ErrTimedOut) || time.Since(start) > 3*time.Second || strings.Contains(err.Error(), "exit") {
		t.Errorf("err %v after %v", err, time.Since(start))
	}
}
