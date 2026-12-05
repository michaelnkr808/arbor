package notify

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeOsascript writes a script that records its arguments (one per line)
// and then what it can see of the key variables, ending with a "--" line.
func fakeOsascript(t *testing.T) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	bin = filepath.Join(dir, "osascript")
	body := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> \"" + log + "\"; done\n" +
		"printf 'key=%s\\n--\\n' \"$ANTHROPIC_API_KEY$ANTHROPIC_AUTH_TOKEN$OPENAI_API_KEY$GEMINI_API_KEY$GOOGLE_API_KEY$CODEX_API_KEY$CLAUDE_CODE_USE_BEDROCK$CLAUDE_CODE_USE_VERTEX$CLAUDE_CODE_USE_FOUNDRY\" >> \"" + log + "\"\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func TestEscape(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain", "plain"},
		{`say "hi"`, `say \"hi\"`},
		{`back\slash`, `back\\slash`},
		{`end\"`, `end\\\"`},
		{"two\nlines\r\there", "two lines  here"},
		{"émoji ok", "émoji ok"},
	}
	for _, c := range cases {
		if got := Escape(c.in); got != c.want {
			t.Errorf("Escape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPostRunsOsascriptWithEscapedScript(t *testing.T) {
	bin, log := fakeOsascript(t)
	// The names are written out here on purpose, so the test fails if the
	// package's own list loses one.
	for _, name := range []string{
		"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY",
		"GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
		"CLAUDE_CODE_USE_FOUNDRY",
	} {
		t.Setenv(name, "sk-secret")
	}
	n := &Notifier{Bin: bin, Timeout: 5 * time.Second}
	if err := n.Post(context.Background(), `Ar"bor`, `a "b" needs you`); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	want := []string{"-e", `display notification "a \"b\" needs you" with title "Ar\"bor"`, "key=", "--"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("osascript saw %q, want %q", lines, want)
	}
}

func TestPostReportsFailure(t *testing.T) {
	n := &Notifier{Bin: filepath.Join(t.TempDir(), "missing"), Timeout: time.Second}
	if err := n.Post(context.Background(), "t", "x"); err == nil {
		t.Error("a missing osascript was not an error")
	}
}

func TestAlertRingsOnceAndPostsOnce(t *testing.T) {
	bin, log := fakeOsascript(t)
	var out bytes.Buffer
	n := &Notifier{Bin: bin, Timeout: 5 * time.Second, Out: &out}
	if err := n.Alert(context.Background(), "Arbor", "x needs you"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out.String(), BellString); got != 1 {
		t.Errorf("bell written %d times, want 1", got)
	}
	data, _ := os.ReadFile(log)
	if got := strings.Count(string(data), "-e\n"); got != 1 {
		t.Errorf("osascript called %d times, want 1", got)
	}
}

// fakeNotifySend is fakeOsascript under the name notify-send.
func fakeNotifySend(t *testing.T) (bin, log string) {
	t.Helper()
	osa, log := fakeOsascript(t)
	bin = filepath.Join(filepath.Dir(osa), "notify-send")
	if err := os.Rename(osa, bin); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

// On Linux the title and text are two arguments of notify-send, after "--",
// with markup characters written as entities, no key variable in its
// environment, and no shell in between.
func TestPostRunsNotifySendWithTheTextAsArguments(t *testing.T) {
	bin, log := fakeNotifySend(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret")
	n := &Notifier{Bin: bin, Timeout: 5 * time.Second}
	if err := n.Post(context.Background(), "-Arbor", "a <b> & $(touch pwned) `x`\nneeds you"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	want := []string{"--app-name=Arbor", "--", "-Arbor", "a &lt;b&gt; &amp; $(touch pwned) `x` needs you", "key=", "--"}
	if got := strings.Split(strings.TrimSpace(string(data)), "\n"); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("notify-send saw %q, want %q", got, want)
	}
}

func TestNotifySendIsStoppedAtTheTimeout(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "notify-send")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	n := &Notifier{Bin: bin, Timeout: 200 * time.Millisecond}
	start := time.Now()
	if err := n.Post(context.Background(), "t", "x"); err == nil {
		t.Error("a program that outlived the timeout was not an error")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the timeout did not stop it")
	}
}

// Without notify-send the notification is quietly unavailable, and the bell
// still rings.
func TestMissingNotifySendIsUnavailableAndTheBellStillRings(t *testing.T) {
	var out bytes.Buffer
	n := &Notifier{Bin: filepath.Join(t.TempDir(), "notify-send"), Timeout: time.Second, Out: &out}
	if n.Available() {
		t.Error("a missing notify-send was reported as available")
	}
	_ = n.Alert(context.Background(), "Arbor", "x needs you")
	if out.String() != BellString {
		t.Errorf("bell output %q", out.String())
	}
}

func TestProgramForPicksByOperatingSystem(t *testing.T) {
	if programFor("darwin") != "osascript" || programFor("linux") != "notify-send" {
		t.Error("wrong program for an operating system")
	}
}
