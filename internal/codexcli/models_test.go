package codexcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const catalogJSON = `{"fetched_at":"x","models":[{"slug":"gpt-a","visibility":"list","extra":{"k":[1,2]}},{"slug":"gpt-hidden","visibility":"hide"},{"slug":"gpt-b","visibility":"list"}]}`

func modelsStandIn(t *testing.T, body string) (*Client, string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAND_IN_DIR", dir)
	c := New()
	c.Bin = bin
	return c, dir
}

func TestBundledModelsRunsTheExactCommandWithACleanEnvironment(t *testing.T) {
	for _, name := range keyNames {
		t.Setenv(name, "not-a-real-value")
	}
	t.Setenv("ARBOR_KEEP_ME", "yes")
	c, dir := modelsStandIn(t, "echo \"$*\" > \"$STAND_IN_DIR/args\"\nenv > \"$STAND_IN_DIR/env\"\ncat <<'EOF'\n"+catalogJSON+"\nEOF\n")
	names, err := c.BundledModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"gpt-a", "gpt-b"}) {
		t.Errorf("names %q", names)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if strings.TrimSpace(string(args)) != "debug models --bundled" {
		t.Errorf("args %q", args)
	}
	env, _ := os.ReadFile(filepath.Join(dir, "env"))
	for _, name := range keyNames {
		if strings.Contains(string(env), name) {
			t.Errorf("%s reached the child", name)
		}
	}
	if !strings.Contains(string(env), "ARBOR_KEEP_ME") {
		t.Error("an ordinary variable was removed")
	}
}

type firedContext struct {
	context.Context
	fired atomic.Bool
}

func (c *firedContext) Err() error {
	if c.fired.Load() {
		return context.DeadlineExceeded
	}
	return c.Context.Err()
}

func TestBundledModelsTimeLimitEndsTheStandInAndItsChild(t *testing.T) {
	var limit *firedContext
	var stop context.CancelFunc
	withModelsLimit = func(parent context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		inner, cancel := context.WithCancel(parent)
		limit, stop = &firedContext{Context: inner}, cancel
		return limit, cancel
	}
	t.Cleanup(func() { withModelsLimit = context.WithTimeout })
	s := newStandIn(t)
	ended := make(chan error, 1)
	go func() {
		_, err := s.BundledModels(context.Background())
		ended <- err
	}()
	child := s.waitForChild(t)
	limit.fired.Store(true)
	stop()
	err := <-ended
	var e *Error
	if !errors.As(err, &e) || !e.TimedOut {
		t.Fatalf("err = %v, want a timeout", err)
	}
	waitGone(t, child, "after the models time limit")
}

func TestBundledModelsRefusesAnOversizedOutputAndEndsTheStandIn(t *testing.T) {
	c, dir := modelsStandIn(t, "echo $$ > \"$STAND_IN_DIR/pid.tmp\"\nmv \"$STAND_IN_DIR/pid.tmp\" \"$STAND_IN_DIR/pid\"\nyes aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n")
	c.ModelsTimeout = 30 * time.Second
	_, err := c.BundledModels(context.Background())
	if !errors.Is(err, ErrModelsTooLarge) {
		t.Fatalf("err = %v, want ErrModelsTooLarge", err)
	}
	data, rerr := os.ReadFile(filepath.Join(dir, "pid"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	waitGone(t, pid, "after an oversized output")
}

func TestBundledModelsFailures(t *testing.T) {
	cases := map[string]struct {
		body string
		want error
	}{
		"bad json":       {"echo 'not json {'\n", nil},
		"nothing listed": {"echo '{\"models\":[{\"slug\":\"a\",\"visibility\":\"hide\"}]}'\n", ErrNoModels},
		"no models key":  {"echo '{}'\n", ErrNoModels},
		"exit one":       {"echo boom >&2\nexit 1\n", nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := modelsStandIn(t, tc.body)
			names, err := c.BundledModels(context.Background())
			if err == nil || names != nil {
				t.Fatalf("names %q err %v", names, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
	c := New()
	c.Bin = filepath.Join(t.TempDir(), "nothing")
	if _, err := c.BundledModels(context.Background()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("missing program: %v", err)
	}
}

func TestParseModelsKeepsOnlyListedCleanUniqueNames(t *testing.T) {
	long := strings.Repeat("a", 65)
	ok64 := strings.Repeat("b", 64)
	data := fmt.Sprintf(`{"models":[
		{"slug":"gpt-1.5_x:y/z","visibility":"list"},
		{"slug":"gpt-1.5_x:y/z","visibility":"list"},
		{"slug":"-m","visibility":"list"},
		{"slug":"--config","visibility":"list"},
		{"slug":".hidden","visibility":"list"},
		{"slug":"/abs/path","visibility":"list"},
		{"slug":"org/model","visibility":"list"},
		{"slug":"has space","visibility":"list"},
		{"slug":"esc\u001b[31m","visibility":"list"},
		{"slug":"new\nline","visibility":"list"},
		{"slug":"ünï","visibility":"list"},
		{"slug":"","visibility":"list"},
		{"slug":%q,"visibility":"list"},
		{"slug":%q,"visibility":"list"},
		{"slug":"hidden","visibility":"hide"},
		{"slug":"none","visibility":"none"},
		{"slug":"nov"},
		{"slug":5,"visibility":"list"},
		"junk",
		{"slug":"last","visibility":"list","new_field":{"a":1}}
	],"other":1}`, long, ok64)
	names, err := ParseModels([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gpt-1.5_x:y/z", "org/model", ok64, "last"}; !slices.Equal(names, want) {
		t.Errorf("names %q, want %q", names, want)
	}
}

func TestParseModelsKeepsAtMostFiftyNames(t *testing.T) {
	var entries []string
	for i := 0; i < 80; i++ {
		entries = append(entries, fmt.Sprintf(`{"slug":"m%d","visibility":"list"}`, i))
	}
	names, err := ParseModels([]byte(`{"models":[` + strings.Join(entries, ",") + `]}`))
	if err != nil || len(names) != 50 || names[0] != "m0" || names[49] != "m49" {
		t.Errorf("%d names, err %v", len(names), err)
	}
}

func TestStopAllEndsARunningModelsReadAndItsChild(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	s := newStandIn(t)
	s.ModelsTimeout = time.Minute
	ended := make(chan error, 1)
	go func() {
		_, err := s.BundledModels(context.Background())
		ended <- err
	}()
	child := s.waitForChild(t)
	procgroup.StopAll()
	waitGone(t, child, "after StopAll")
	if err := <-ended; err == nil {
		t.Error("the read ended without an error after StopAll")
	}
	if _, err := s.BundledModels(context.Background()); err == nil {
		t.Error("a models read started after StopAll")
	}
}
