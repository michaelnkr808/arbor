package tmuxdesk

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cancelOnceStarted(t *testing.T, log string, cancel context.CancelFunc) {
	t.Helper()
	go func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if data, err := os.ReadFile(log); err == nil && len(data) > 0 {
				cancel()
				return
			}
		}
		cancel()
	}()
}

func TestCallErrorOfAnEndedContext(t *testing.T) {
	killed := errors.New("signal: killed")
	var stderr bytes.Buffer

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	err := callError(cancelled, "capture-pane", &stderr, killed)
	if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || err.TimedOut {
		t.Errorf("cancelled: %v, want a cancel only", err)
	}
	if !errors.Is(err, killed) || !strings.Contains(err.Error(), "capture-pane") {
		t.Errorf("cancelled: %v, want the command and the process error kept", err)
	}

	late, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	err = callError(late, "capture-pane", &stderr, killed)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || !err.TimedOut {
		t.Errorf("deadline: %v, want a deadline only", err)
	}

	err = callError(context.Background(), "capture-pane", &stderr, killed)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || err.TimedOut {
		t.Errorf("live context: %v, want neither", err)
	}
	if err.Error() != "tmux capture-pane failed: signal: killed" {
		t.Errorf("live context: %q", err.Error())
	}
}

func TestCancelDuringALiveCallIsACancel(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_SLEEP", "30")
	calls := map[string]func(ctx context.Context) error{
		"plain": func(ctx context.Context) error { _, err := d.CapturePane(ctx, "s", 5); return err },
		"input": func(ctx context.Context) error { return d.tmuxInput(ctx, 60*time.Second, "x", "load-buffer", "-") },
	}
	for name, call := range calls {
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancelOnceStarted(t, log, cancel)
		err := call(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s: err = %v, want a cancel", name, err)
		}
		var e *Error
		if !errors.As(err, &e) || e.Op == "" || !strings.Contains(err.Error(), e.Op) {
			t.Errorf("%s: err = %v, want the tmux command kept", name, err)
		}
	}
}

func TestCancelDuringPsIsACancel(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	script := "#!/bin/sh\necho started > " + marker + "\nexec /bin/sleep 30\n"
	if err := os.WriteFile(filepath.Join(dir, "ps"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	d, _ := fakeDesk(t, false)
	d.Timeout = 60 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	cancelOnceStarted(t, marker, cancel)
	_, err := d.psParentTable(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want a cancel", err)
	}
	if err == nil || !strings.Contains(err.Error(), "ps") {
		t.Errorf("err = %v, want ps kept", err)
	}
}
