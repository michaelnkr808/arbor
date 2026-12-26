package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const updateRole = "ARBOR_TEST_UPDATE_ROLE"

type updateBox struct {
	t    *testing.T
	r    *testkit.Release
	src  *selfupdate.Updater
	home string
	bin  string
}

func newUpdateBox(t *testing.T, latest string) *updateBox {
	t.Helper()
	r := testkit.NewRelease(t, latest, []byte(testkit.ReleaseScript(latest)))
	bin := filepath.Join(t.TempDir(), "arbor")
	if err := os.WriteFile(bin, []byte(testkit.ReleaseScript("0.1.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	src := selfupdate.New(selfupdate.Detect("0.1.0", selfupdate.Mark, "0.1.0", false, bin), home)
	src.From, src.Client = r.Server.URL, r.Server.Client()
	return &updateBox{t: t, r: r, src: src, home: home, bin: bin}
}

func (b *updateBox) run(ctx context.Context) (code int, out, errOut string) {
	b.t.Helper()
	var stdout, stderr bytes.Buffer
	code = updateNow(ctx, b.src, b.home, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func (b *updateBox) want(code int, out, errOut string) {
	b.t.Helper()
	gotCode, gotOut, gotErr := b.run(b.t.Context())
	if gotCode != code || gotOut != out || gotErr != errOut {
		b.t.Errorf("exit %d, stdout %q, stderr %q\nwant %d, %q, %q", gotCode, gotOut, gotErr, code, out, errOut)
	}
}

func (b *updateBox) installed(version string) {
	b.t.Helper()
	got, err := os.ReadFile(b.bin)
	if err != nil || string(got) != testkit.ReleaseScript(version) {
		b.t.Errorf("the arbor file is %q, %v, want %s", got, err, version)
	}
	if left, err := os.ReadDir(filepath.Dir(b.bin)); err != nil || len(left) != 1 {
		b.t.Errorf("beside arbor: %v, %v", left, err)
	}
}

func (b *updateBox) hold(name string) {
	b.r.Set(func(r *testkit.Release) { r.Hold[name] = true })
}

func (b *updateBox) asked(suffix string) {
	b.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for _, req := range b.r.Requests() {
			if strings.HasSuffix(req.URL.Path, suffix) {
				return
			}
		}
	}
	b.t.Fatalf("nobody asked for %s", suffix)
}

func TestTheUpdateCommandSaysThisIsTheNewest(t *testing.T) {
	b := newUpdateBox(t, "0.1.0")
	b.want(0, "Arbor 0.1.0 is the newest version\n", "")
	b.installed("0.1.0")
}

func TestTheUpdateCommandReplacesTheInstallersCopy(t *testing.T) {
	const said = "Arbor 0.2.0 is out, you have 0.1.0\nGetting it. Ctrl+C stops it\nUpdated to Arbor 0.2.0\n"
	b := newUpdateBox(t, "0.2.0")
	b.want(0, said, "")
	b.installed("0.2.0")

	b = newUpdateBox(t, "0.2.0")
	if err := workspace.WriteWaiting(b.home, workspace.Waiting{WrittenAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	b.want(0, said+"The Arbor that is open runs the old version until you quit it and open it again\n", "")
	b.installed("0.2.0")
}

func TestTheUpdateCommandNamesTheLineForOtherInstalls(t *testing.T) {
	for _, c := range []struct {
		kind selfupdate.Kind
		line string
	}{
		{selfupdate.Homebrew, "To update, run: brew upgrade arbor"},
		{selfupdate.GoInstall, "To update, run: go install github.com/michaelnkr808/arbor/cmd/arbor@latest"},
		{selfupdate.Other, "Arbor can't replace this copy itself: update it the way you installed it"},
	} {
		b := newUpdateBox(t, "0.2.0")
		b.src.Install.Kind = c.kind
		b.want(3, "Arbor 0.2.0 is out, you have 0.1.0\n"+c.line+"\n", "")
		b.installed("0.1.0")
		if n := len(b.r.Requests()); n != 1 {
			t.Errorf("%s: %d requests, want only the look", c.line, n)
		}
	}
}

func TestTheUpdateCommandSaysWhyItCanNot(t *testing.T) {
	for _, c := range []struct {
		what string
		do   func(*updateBox)
		out  string
		err  string
	}{
		{"no network", func(b *updateBox) { b.r.Server.Close() }, "", "GitHub did not say which Arbor is newest: check your connection, then try arbor --update again\n"},
		{"no release", func(b *updateBox) { b.r.Set(func(r *testkit.Release) { r.Status = http.StatusNotFound }) }, "", "There is no Arbor release to update to yet\n"},
		{"--config-dir", func(b *updateBox) { b.src.Off = "Not in this home" }, "", "Not in this home\n"},
		{"a wrong checksum", func(b *updateBox) {
			b.r.Set(func(r *testkit.Release) { r.Files[testkit.ReleaseArchive()] = []byte("something else") })
		}, "Arbor 0.2.0 is out, you have 0.1.0\nGetting it. Ctrl+C stops it\n", "Arbor was not updated: the download does not match its checksum, so it was thrown away. 0.1.0 stays as it was\n"},
	} {
		t.Run(c.what, func(t *testing.T) {
			b := newUpdateBox(t, "0.2.0")
			c.do(b)
			b.want(1, c.out, c.err)
			b.installed("0.1.0")
		})
	}
}

func TestTheUpdateCommandKeepsQuietAboutAnEarlierReleaseGitHubNoLongerNames(t *testing.T) {
	b := newUpdateBox(t, "0.2.0")
	if _, err := b.src.Look(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	b.r.Set(func(r *testkit.Release) { r.Status = http.StatusNotFound })
	b.want(1, "", "GitHub names no release right now, so nothing was changed\n")
	b.installed("0.1.0")
}

func TestTheUpdateCommandLeavesAnUpdateUnderWayAlone(t *testing.T) {
	b := newUpdateBox(t, "0.2.0")
	f, err := os.Create(filepath.Join(b.home, "update-run.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	b.want(1, "Arbor 0.2.0 is out, you have 0.1.0\nGetting it. Ctrl+C stops it\n", "Arbor was not updated: another Arbor window is updating it right now\n")
	b.installed("0.1.0")
}

func TestTheUpdateCommandStopsDuringTheLook(t *testing.T) {
	b := newUpdateBox(t, "0.2.0")
	b.hold("latest")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		b.asked("/releases/latest")
		cancel()
	}()
	if code, out, errOut := b.run(ctx); code != 130 || out != "" || errOut != "Stopped. Arbor 0.1.0 stays as it was\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	b.installed("0.1.0")
}

func TestTheUpdateCommandDoesNotSayTheOldArborStaysWhenTheFileChanged(t *testing.T) {
	b := newUpdateBox(t, "0.2.0")
	if err := os.WriteFile(b.bin, []byte("another arbor"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := b.run(t.Context())
	if code != 1 || !strings.Contains(errOut, "the arbor file changed while it ran") || strings.Contains(errOut, "stays as it was") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestTheUpdateCommandRefusesArgumentsAndASourceBuild(t *testing.T) {
	asRelease(t, "", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, c := range []struct {
		args []string
		code int
		err  string
	}{
		{[]string{"0.2.0"}, 2, "arbor update: takes no arguments\n"},
		{nil, 1, "This Arbor was built from source, not from a release: pull the newest code and build it again\n"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runUpdate(c.args, "", &stdout, &stderr); code != c.code || stdout.Len() != 0 || stderr.String() != c.err {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.args, code, stdout.String(), stderr.String())
		}
	}
}

func TestTheVersionLineNamesASavedNewerVersion(t *testing.T) {
	asRelease(t, "0.1.0", selfupdate.Mark)
	t.Setenv("XDG_CONFIG_HOME", "")
	home, err := arborHome("")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what, saved string
		terminal    bool
		want        string
	}{
		{"nothing saved", "", true, ""},
		{"a newer one", `{"newest":"0.2.0"}`, true, "Arbor 0.2.0 is out: run arbor --update\n"},
		{"a newer one, not on a terminal", `{"newest":"0.2.0"}`, false, ""},
		{"a skipped one", `{"newest":"0.2.0","left":"0.2.0"}`, true, ""},
		{"newer than the skipped one", `{"newest":"0.3.0","left":"0.2.0"}`, true, "Arbor 0.3.0 is out: run arbor --update\n"},
		{"this one", `{"newest":"0.1.0"}`, true, ""},
		{"a damaged file", `{"newest":`, true, ""},
	} {
		file := filepath.Join(home, selfupdate.StateFile)
		if c.saved == "" {
			_ = os.Remove(file)
		} else if err := os.WriteFile(file, []byte(c.saved), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		printVersion("", c.terminal, &stdout, &stderr)
		if stdout.String() != "arbor 0.1.0\n" || stderr.String() != c.want {
			t.Errorf("%s: stdout %q, stderr %q", c.what, stdout.String(), stderr.String())
		}
	}
}

func TestUpdateRole(t *testing.T) {
	role := os.Getenv(updateRole)
	if role == "" {
		t.Skip("run by the update command's own tests")
	}
	os.Setenv("HOME", os.Getenv(updateRole+"_HOME"))
	if tmp := os.Getenv(updateRole + "_TMP"); tmp != "" {
		os.Setenv("TMPDIR", tmp)
	}
	version, channel = "0.1.0", selfupdate.Mark
	updatesForTest = func(u *selfupdate.Updater) {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(os.Getenv(updateRole + "_CERT")))
		u.Install = selfupdate.Detect(version, channel, version, false, os.Getenv(updateRole+"_BIN"))
		u.From = os.Getenv(updateRole + "_FROM")
		u.Client = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
		if os.Getenv(updateRole+"_STOP") != "" {
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
			time.Sleep(200 * time.Millisecond)
		}
	}
	os.Args = append([]string{"arbor"}, strings.Fields(role)...)
	main()
	os.Exit(0)
}

func (b *updateBox) role(ctx context.Context, words string) (cmd *exec.Cmd, home string) {
	b.t.Helper()
	user := b.t.TempDir()
	cmd = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUpdateRole$")
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "TMUX" && name != "TMUX_PANE" && name != "XDG_CONFIG_HOME" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b.r.Server.Certificate().Raw})
	cmd.Env = append(cmd.Env, updateRole+"="+words, updateRole+"_HOME="+user, updateRole+"_CERT="+string(cert), updateRole+"_BIN="+b.bin, updateRole+"_FROM="+b.r.Server.URL)
	b.t.Setenv("HOME", user)
	b.t.Setenv("XDG_CONFIG_HOME", "")
	home, err := arborHome("")
	if err != nil {
		b.t.Fatal(err)
	}
	return cmd, home
}

func TestArborUpdateAsAFlagAndAsAWord(t *testing.T) {
	for _, words := range []string{"--update", "update"} {
		t.Run(words, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			b := newUpdateBox(t, "0.2.0")
			cmd, home := b.role(ctx, words)
			out, err := cmd.CombinedOutput()
			if err != nil || string(out) != "Arbor 0.2.0 is out, you have 0.1.0\nGetting it. Ctrl+C stops it\nUpdated to Arbor 0.2.0\n" {
				t.Errorf("%v: %q", err, out)
			}
			b.installed("0.2.0")
			if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a home nobody opened Arbor in yet was made: %v", err)
			}
		})
	}
}

func TestArborUpdateRefusesConfigDir(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	b := newUpdateBox(t, "0.2.0")
	cmd, _ := b.role(ctx, "--config-dir "+t.TempDir()+" --update")
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState.ExitCode() != 1 || string(out) != "Arbor does not look for new versions while it runs with --config-dir\n" {
		t.Errorf("%v: %q", err, out)
	}
	if n := len(b.r.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
	b.installed("0.1.0")
}

func TestArborUpdateAsksWithTheDailyLookOff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	b := newUpdateBox(t, "0.2.0")
	cmd, home := b.role(ctx, "--update")
	saved, err := json.Marshal(map[string]any{"looked": time.Now(), "newest": "0.1.0"})
	if err := errors.Join(err, os.MkdirAll(home, 0o700),
		os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"update_look_off":true}`), 0o600),
		os.WriteFile(filepath.Join(home, selfupdate.StateFile), saved, 0o600)); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	b.installed("0.2.0")
	if now, err := os.ReadFile(filepath.Join(home, selfupdate.StateFile)); err != nil || !strings.Contains(string(now), `"newest":"0.2.0"`) {
		t.Errorf("the look was saved as %q, %v", now, err)
	}
}

func TestCtrlCStopsArborUpdateAndLeavesTheOldCopy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	b := newUpdateBox(t, "0.2.0")
	b.hold(testkit.ReleaseArchive())
	cmd, _ := b.role(ctx, "--update")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	b.asked("/store/" + testkit.ReleaseArchive())
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || stderr.String() != "Stopped. Arbor 0.1.0 stays as it was\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	b.installed("0.1.0")
}

func TestArborVersionTellsAPersonAndNotAScript(t *testing.T) {
	for _, person := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		b := newUpdateBox(t, "0.2.0")
		cmd, home := b.role(ctx, "--version")
		if err := errors.Join(os.MkdirAll(home, 0o700), os.WriteFile(filepath.Join(home, selfupdate.StateFile), []byte(`{"newest":"0.2.0"}`), 0o600)); err != nil {
			t.Fatal(err)
		}
		master, slave := openPTY(t)
		var piped bytes.Buffer
		cmd.Stdout, cmd.Stderr = &piped, slave
		want, wantPiped := "", "arbor 0.1.0\n"
		if person {
			cmd.Stdout = slave
			want, wantPiped = "arbor 0.1.0\r\nArbor 0.2.0 is out: run arbor --update\r\n", ""
		}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(slave, "END"); err != nil {
			t.Fatal(err)
		}
		var shown strings.Builder
		buf := make([]byte, 4096)
		for !strings.Contains(shown.String(), "END") {
			n, err := master.Read(buf)
			if err != nil {
				t.Fatal(err)
			}
			shown.Write(buf[:n])
		}
		if shown.String() != want+"END" || piped.String() != wantPiped {
			t.Errorf("person %v: terminal %q, pipe %q", person, shown.String(), piped.String())
		}
		if n := len(b.r.Requests()); n != 0 {
			t.Errorf("--version made %d requests", n)
		}
	}
}
