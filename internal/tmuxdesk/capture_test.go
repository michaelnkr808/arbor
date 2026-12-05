package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCapturePaneArgs(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_CAPTURE", writeFile(t, "line one\nline two\n"))
	got, err := d.CapturePane(context.Background(), "arbor-live-one", 40)
	if err != nil || got != "line one\nline two\n" {
		t.Fatalf("CapturePane = %q, %v", got, err)
	}
	want := [][]string{{"capture-pane", "-p", "-t", "=arbor-live-one:", "-S", "-40"}}
	if c := calls(t, log); !reflect.DeepEqual(c, want) {
		t.Errorf("calls = %q, want %q", c, want)
	}
}

func TestCapturePaneUsesAPrivateSocket(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.Socket = "arbor-live-7"
	if _, err := d.CapturePane(context.Background(), "arbor-live-one", 10); err != nil {
		t.Fatal(err)
	}
	want := []string{"-L", "arbor-live-7", "-u", "capture-pane", "-p", "-t", "=arbor-live-one:", "-S", "-10"}
	if c := calls(t, log); len(c) != 1 || !reflect.DeepEqual(c[0], want) {
		t.Errorf("calls = %q, want %q", c, want)
	}
}

func TestCapturePaneRefusesBadNamesWithoutCallingTmux(t *testing.T) {
	d, log := fakeDesk(t, false)
	for _, name := range []string{"", "-x", "has space", "a:b", "x\ny", "../x"} {
		if _, err := d.CapturePane(context.Background(), name, 10); err == nil {
			t.Errorf("CapturePane(%q) should fail", name)
		}
	}
	if c := calls(t, log); len(c) != 0 {
		t.Errorf("tmux was called for a bad name: %q", c)
	}
}

func TestCapturePaneClampsTheLineCount(t *testing.T) {
	d, log := fakeDesk(t, false)
	for _, n := range []int{-5, 0, 100000} {
		if _, err := d.CapturePane(context.Background(), "a", n); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, c := range calls(t, log) {
		got = append(got, c[len(c)-1])
	}
	if want := []string{"-1", "-1", "-500"}; !reflect.DeepEqual(got, want) {
		t.Errorf("line counts = %q, want %q", got, want)
	}
}

func TestCapturePaneCapsTheOutputKeepingTheNewestPart(t *testing.T) {
	d, _ := fakeDesk(t, false)
	big := strings.Repeat("é", MaxCaptureBytes) + "THE END"
	path := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_CAPTURE", path)
	got, err := d.CapturePane(context.Background(), "a", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > MaxCaptureBytes {
		t.Errorf("returned %d bytes, cap is %d", len(got), MaxCaptureBytes)
	}
	if !strings.HasSuffix(got, "THE END") || !utf8.ValidString(got) {
		t.Errorf("the cap cut the wrong end or split a character")
	}
}

func TestCapturePaneErrors(t *testing.T) {
	d, _ := fakeDesk(t, false)
	d.TmuxBin = "/no/such/tmux"
	if _, err := d.CapturePane(context.Background(), "a", 10); err != ErrNotInstalled {
		t.Errorf("err = %v, want ErrNotInstalled", err)
	}
	d, _ = fakeDesk(t, false)
	d.Timeout = 100 * time.Millisecond
	t.Setenv("FAKE_TMUX_SLEEP", "5")
	_, err := d.CapturePane(context.Background(), "a", 10)
	if e, ok := err.(*Error); !ok || !e.TimedOut {
		t.Errorf("err = %v, want a timeout", err)
	}
}

func TestCapturePaneEnvironmentHasNoKeys(t *testing.T) {
	d, _ := fakeDesk(t, false)
	dump := filepath.Join(t.TempDir(), "env")
	t.Setenv("FAKE_TMUX_ENVDUMP", dump)
	t.Setenv("ANTHROPIC_API_KEY", "sentinel")
	if _, err := d.CapturePane(context.Background(), "a", 10); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dump)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "ANTHROPIC_API_KEY") {
		t.Error("a key variable reached tmux")
	}
}
