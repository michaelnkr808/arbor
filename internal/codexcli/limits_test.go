package codexcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These tests run the fake codex script's "app-server" mode. It prints canned
// answers; nothing reaches OpenAI.

const (
	limitsNotice = `{"method":"remoteControl/status/changed","params":{"status":"disabled"}}`
	limitsInitOK = `{"id":1,"result":{"userAgent":"fake"}}`
	limitsAnswer = `{"id":2,"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":1,"windowDurationMins":300,"resetsAt":1794290150},"secondary":{"usedPercent":2,"windowDurationMins":10080,"resetsAt":1794456687},"planType":"plus"},"accountId":"x"}}`
)

func TestLimitsReadsBothWindows(t *testing.T) {
	f := newFake(t)
	events(t, limitsNotice, limitsInitOK, limitsNotice, limitsAnswer)
	got, err := f.Limits(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Plan != "plus" || got.Primary == nil || got.Secondary == nil {
		t.Fatalf("got %+v", got)
	}
	if got.Primary.UsedPercent != 1 || got.Primary.Minutes != 300 || got.Primary.Label() != "5 hours" {
		t.Errorf("primary = %+v (%s)", *got.Primary, got.Primary.Label())
	}
	if got.Secondary.UsedPercent != 2 || got.Secondary.Label() != "week" ||
		!got.Secondary.ResetsAt.Equal(time.Unix(1794456687, 0)) {
		t.Errorf("secondary = %+v (%s)", *got.Secondary, got.Secondary.Label())
	}
}

func TestLimitsExactArgsAndRequests(t *testing.T) {
	f := newFake(t)
	events(t, limitsInitOK, limitsAnswer)
	if _, err := f.Limits(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := f.saw(t, "args"), []string{"app-server"}; !reflect.DeepEqual(got, want) {
		t.Errorf("args = %q, want %q", got, want)
	}
	if n := len(f.saw(t, "stdin")); n != 3 {
		t.Errorf("%d lines were sent, want exactly the handshake and the read", n)
	}
	sent := strings.Join(f.saw(t, "stdin"), "\n")
	if !strings.Contains(sent, `"method":"account/rateLimits/read"`) {
		t.Errorf("the read request was not sent: %q", sent)
	}
	// The only methods sent are the handshake and the one read: no turn.
	for _, bad := range []string{"turn/start", "thread/start", "account/login", "account/logout"} {
		if strings.Contains(sent, bad) {
			t.Errorf("sent %q: %q", bad, sent)
		}
	}
}

// A server that exits when its input closes is stopped by closing it, not
// killed: the fake leaves a marker file only if it saw the end of its input.
func TestLimitsStopsTheServerGracefully(t *testing.T) {
	f := newFake(t)
	events(t, limitsInitOK, limitsAnswer)
	if _, err := f.Limits(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "eof")); err != nil {
		t.Errorf("the server did not see its input close: %v", err)
	}
}

// A server that ignores the closed input is killed after the wait delay, and
// the call returns instead of hanging.
func TestLimitsKillsAServerThatIgnoresEOF(t *testing.T) {
	f := newFake(t)
	f.QuickTimeout = 200 * time.Millisecond
	t.Setenv("FAKE_CODEX_SLEEP", "30")
	start := time.Now()
	if _, err := f.Limits(context.Background()); err == nil {
		t.Fatal("want an error")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestLimitsStripsKeys(t *testing.T) {
	t.Setenv("CODEX_API_KEY", "sk-FAKE")
	t.Setenv("OPENAI_API_KEY", "sk-FAKE")
	f := newFake(t)
	events(t, limitsInitOK, limitsAnswer)
	if _, err := f.Limits(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen := strings.Join(f.saw(t, "env"), "\n")
	for _, name := range keyVariables {
		if strings.Contains("\n"+seen+"\n", "\n"+name+"\n") {
			t.Errorf("%s reached the child", name)
		}
	}
}

func TestLimitsOneWindowOnly(t *testing.T) {
	f := newFake(t)
	events(t, `{"id":2,"result":{"rateLimits":{"secondary":{"usedPercent":42.4,"windowDurationMins":10080}}}}`)
	got, err := f.Limits(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Primary != nil || got.Secondary == nil || got.Secondary.UsedPercent != 42 || !got.Secondary.ResetsAt.IsZero() {
		t.Errorf("got %+v", got)
	}
}

func TestLimitsErrors(t *testing.T) {
	t.Run("server error", func(t *testing.T) {
		f := newFake(t)
		t.Setenv("FAKE_CODEX_QUIT", "1")
		events(t, `{"id":2,"error":{"message":"not logged in"}}`)
		_, err := f.Limits(context.Background())
		if err == nil || !strings.Contains(err.Error(), "not logged in") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("initialize refused", func(t *testing.T) {
		f := newFake(t)
		t.Setenv("FAKE_CODEX_QUIT", "1")
		events(t, `{"id":1,"error":{"message":"bad client info"}}`, limitsAnswer)
		_, err := f.Limits(context.Background())
		if err == nil || !strings.Contains(err.Error(), "bad client info") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		f := newFake(t)
		t.Setenv("FAKE_CODEX_QUIT", "1")
		events(t, limitsInitOK)
		if _, err := f.Limits(context.Background()); err == nil {
			t.Error("want an error when the server ends without answering")
		}
	})
	t.Run("timeout", func(t *testing.T) {
		f := newFake(t)
		f.QuickTimeout = 200 * time.Millisecond
		t.Setenv("FAKE_CODEX_SLEEP", "5")
		_, err := f.Limits(context.Background())
		var e *Error
		if !errors.As(err, &e) || !e.TimedOut {
			t.Errorf("err = %v, want a timeout", err)
		}
	})
	t.Run("not installed", func(t *testing.T) {
		c := New()
		c.Bin = "/no/such/codex"
		if _, err := c.Limits(context.Background()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestWindowShort(t *testing.T) {
	for min, want := range map[int]string{10080: "week", 300: "5h", 1440: "1d", 45: "45m", 0: "usage"} {
		if got := (Window{Minutes: min}).Short(); got != want {
			t.Errorf("%d min -> %q, want %q", min, got, want)
		}
	}
}

func TestWindowLabel(t *testing.T) {
	for min, want := range map[int]string{10080: "week", 300: "5 hours", 60: "hour", 1440: "day", 2880: "2 days", 45: "45 min", 0: "usage"} {
		if got := (Window{Minutes: min}).Label(); got != want {
			t.Errorf("%d min -> %q, want %q", min, got, want)
		}
	}
}

func TestLimitsPrefersTheCodexEntry(t *testing.T) {
	f := newFake(t)
	events(t, `{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":90,"windowDurationMins":300}},"rateLimitsByLimitId":{"other":{"primary":{"usedPercent":80,"windowDurationMins":60}},"codex":{"primary":{"usedPercent":7,"windowDurationMins":300},"secondary":{"usedPercent":8,"windowDurationMins":10080},"planType":"pro"}}}}`)
	got, err := f.Limits(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Primary == nil || got.Primary.UsedPercent != 7 || got.Secondary == nil || got.Secondary.UsedPercent != 8 || got.Plan != "pro" {
		t.Errorf("got %+v", got)
	}
}

func TestLimitsFallsBackWithoutTheCodexEntry(t *testing.T) {
	f := newFake(t)
	events(t, `{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":90,"windowDurationMins":300}},"rateLimitsByLimitId":{"other":{"primary":{"usedPercent":80,"windowDurationMins":60}}}}}`)
	got, err := f.Limits(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Primary == nil || got.Primary.UsedPercent != 90 {
		t.Errorf("got %+v", got)
	}
}
