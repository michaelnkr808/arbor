package selfupdate

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

func newRelease(t *testing.T, latest string) (*Updater, *testkit.Release) {
	t.Helper()
	r := testkit.NewRelease(t, latest, []byte(testkit.ReleaseScript(latest)))
	bin := filepath.Join(t.TempDir(), "arbor")
	if err := os.WriteFile(bin, []byte(testkit.ReleaseScript("0.1.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	in := Detect("0.1.0", Mark, "0.1.0", false, bin)
	if in.Kind != Download {
		t.Fatalf("kind %v, want Download", in.Kind)
	}
	return &Updater{Install: in, Home: t.TempDir(), From: r.Server.URL, Client: r.Server.Client()}, r
}

func onlyTheOldArbor(t *testing.T, u *Updater) {
	t.Helper()
	got, err := os.ReadFile(u.Install.Path)
	if err != nil || string(got) != testkit.ReleaseScript("0.1.0") {
		t.Errorf("the old arbor changed: %q, %v", got, err)
	}
	nothingLeft(t, u)
}

func nothingLeft(t *testing.T, u *Updater) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(u.Install.Path))
	if err != nil || len(entries) != 1 {
		t.Errorf("beside arbor: %v, %v", entries, err)
	}
}

func TestOnlyPlainReleaseNumbersCount(t *testing.T) {
	for _, s := range []string{"", "v", "1", "1.2", "1.2.3.4", "1.2.3-rc1", "1.2.3+meta", "01.2.3", "1.2.x", "1..3", "vv1.2.3", " 1.2.3", "1.2.3\n", "1.2.\x1b[31m3", "dev", "9999999.0.0", "-1.0.0"} {
		if n, ok := parse(s); ok {
			t.Errorf("%q read as %v", s, n)
		}
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.2.0", "0.1.9", true}, {"v0.10.0", "0.9.0", true}, {"1.0.0", "0.99.99", true}, {"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false}, {"0.2.0-rc1", "0.1.0", false}, {"0.2.0", "dev", false}} {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, !c.want)
		}
	}
}

func TestHowArborWasInstalledIsToldApart(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cellar := filepath.Join(dir, "Cellar", "arbor", "0.1.0", "bin")
	if err := os.MkdirAll(cellar, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, "arbor"), filepath.Join(cellar, "arbor")} {
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link, brew := filepath.Join(dir, "link"), filepath.Join(dir, "brew")
	if err := errors.Join(os.Symlink(filepath.Join(dir, "arbor"), link), os.Symlink(filepath.Join(cellar, "arbor"), brew)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what, built, mark, shown, exe string
		cloned                        bool
		want                          Kind
		command                       string
	}{
		{"a clone", "", "", "dev", "arbor", true, Source, ""},
		{"a clone built with the mark", "", Mark, "dev", "arbor", true, Source, ""},
		{"a clone on a release's tag", "", "", "v0.2.0", "arbor", true, Source, ""},
		{"a pre-release", "0.2.0-rc1", Mark, "0.2.0-rc1", "arbor", false, Source, ""},
		{"go install", "", "", "v0.1.0", "arbor", false, GoInstall, "go install github.com/michaelnkr808/arbor/cmd/arbor@latest"},
		{"a download", "0.1.0", Mark, "0.1.0", "arbor", false, Download, ""},
		{"a download through a link", "0.1.0", Mark, "0.1.0", "link", false, Download, ""},
		{"Homebrew", "0.1.0", "", "0.1.0", "brew", false, Homebrew, "brew upgrade arbor"},
		{"a marked one in Homebrew's folder", "0.1.0", Mark, "0.1.0", "brew", false, Homebrew, "brew upgrade arbor"},
		{"someone else's package", "0.1.0", "", "0.1.0", "arbor", false, Other, ""},
		{"a file that is not there", "0.1.0", Mark, "0.1.0", "gone", false, Other, ""},
	} {
		in := Detect(c.built, c.mark, c.shown, c.cloned, filepath.Join(dir, c.exe))
		if in.Kind != c.want || in.Command() != c.command {
			t.Errorf("%s: kind %v, command %q", c.what, in.Kind, in.Command())
		}
	}
}

func TestTheLookSaysNothingAboutThePerson(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	got, err := u.Look(t.Context(), false)
	if err != nil || got.Version != "0.2.0" || got.Left || got.Told {
		t.Fatalf("%+v, %v", got, err)
	}
	asked := r.Requests()
	if len(asked) != 1 {
		t.Fatalf("%d requests, want one", len(asked))
	}
	req := asked[0]
	if req.Method != http.MethodHead || req.RequestURI != "/releases/latest" || req.ContentLength != 0 {
		t.Errorf("asked %s %s with %d bytes", req.Method, req.RequestURI, req.ContentLength)
	}
	if want := (http.Header{"User-Agent": {"arbor"}}); !maps.EqualFunc(req.Header, want, slices.Equal) {
		t.Errorf("headers %v, want only %v", req.Header, want)
	}
}

func TestTheRealAddressAndClient(t *testing.T) {
	u := New(Install{Kind: Download, Version: "0.1.0"}, t.TempDir())
	if u.From != "https://github.com/michaelnkr808/arbor" || u.Client.Jar != nil || !u.Client.Transport.(*http.Transport).DisableCompression {
		t.Errorf("%q %+v", u.From, u.Client)
	}
}

func TestItLooksOnceADay(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	u.Now = func() time.Time { return now }
	look := func(byHand bool) Found {
		t.Helper()
		got, err := u.Look(t.Context(), byHand)
		if err != nil || got.Version != "0.2.0" {
			t.Fatalf("%+v, %v", got, err)
		}
		return got
	}
	first := look(false)
	if !first.Next.Equal(now.Add(24 * time.Hour)) {
		t.Errorf("next look %v", first.Next)
	}
	other := *u
	if _, err := other.Look(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24*time.Hour - time.Second)
	look(false)
	if n := len(r.Requests()); n != 1 {
		t.Errorf("%d requests within a day, want one", n)
	}
	now = now.Add(time.Second)
	look(false)
	look(true)
	if n := len(r.Requests()); n != 3 {
		t.Errorf("%d requests, want one more a day later and one by hand", n)
	}
	now = now.Add(-365 * 24 * time.Hour)
	look(false)
	if n := len(r.Requests()); n != 4 {
		t.Errorf("a last look in the future stopped it: %d requests", n)
	}
}

func TestAFailedLookIsNotRepeatedThatDay(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	r.Server.CloseClientConnections()
	r.Server.Close()
	for range 3 {
		if got, _ := u.Look(t.Context(), false); got.Version != "" {
			t.Errorf("offline offered %+v", got)
		}
	}
	if u.read().Looked.IsZero() {
		t.Error("the failed look was not written down")
	}
}

func TestAnAnswerThatIsNotAReleaseIsIgnored(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	from := r.Server.URL
	for _, c := range []struct {
		location string
		status   int
	}{
		{from + "/releases", 302},
		{from + "/releases/tag/v0.3.0-rc1", 302},
		{from + "/releases/tag/0.3.0", 302},
		{from + "/releases/tag/v0.3.0/", 302},
		{from + "/releases/tag/v0.3.0?x=1", 302},
		{from + "/releases/tag/v0.3.0%1b[31m", 302},
		{"https://example.invalid/releases/tag/v0.3.0", 302},
		{"/releases/tag/v0.3.0", 302},
		{from + "/releases/tag/v0.3.0", 200},
		{from + "/releases/tag/v0.3.0", 404},
		{from + "/releases/tag/v0.3.0", 503},
	} {
		r.Set(func(r *testkit.Release) { r.Location, r.Status = c.location, c.status })
		if got, err := u.Look(t.Context(), true); !errors.Is(err, errNoAnswer) || got.Version != "" {
			t.Errorf("%d to %q: %+v, %v", c.status, c.location, got, err)
		}
	}
}

func TestAnOlderOrTheSameReleaseIsNotOffered(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	if got, _ := u.Look(t.Context(), true); got.Version != "0.2.0" {
		t.Fatalf("%+v", got)
	}
	for _, v := range []string{"0.1.0", "0.0.9"} {
		r.Set(func(r *testkit.Release) { r.Latest = v })
		if got, err := u.Look(t.Context(), true); err != nil || got.Version != "" {
			t.Errorf("newest %s: %+v, %v", v, got, err)
		}
	}
}

func TestAnUpdaterThatIsOffAsksNothing(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	u.Off = "not here"
	if _, err := u.Look(t.Context(), true); err == nil || err.Error() != "not here" {
		t.Errorf("look: %v", err)
	}
	if err := u.Update(t.Context(), "0.2.0"); err == nil || err.Error() != "not here" {
		t.Errorf("update: %v", err)
	}
	u.Off, u.Install.Kind = "", Source
	if _, err := u.Look(t.Context(), true); err == nil {
		t.Error("a source build looked")
	}
	if n := len(r.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
	onlyTheOldArbor(t, u)
}

func TestAVersionLeftAloneIsRemembered(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	if _, err := u.Look(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(u.Leave("0.2.0"), u.Told("0.2.0")); err != nil {
		t.Fatal(err)
	}
	if got := u.Saved(); !got.Left || !got.Told || got.Version != "0.2.0" {
		t.Errorf("%+v", got)
	}
	if got, _ := u.Look(t.Context(), true); got.Left {
		t.Errorf("a look by hand did not bring it back: %+v", got)
	}
	if err := u.Leave("0.2.0"); err != nil {
		t.Fatal(err)
	}
	u.Now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if got, _ := u.Look(t.Context(), false); !got.Left {
		t.Errorf("a day later it asks again: %+v", got)
	}
	r.Set(func(r *testkit.Release) { r.Latest = "0.3.0" })
	u.Now = func() time.Time { return time.Now().Add(50 * time.Hour) }
	if got, _ := u.Look(t.Context(), false); got.Left || got.Told || got.Version != "0.3.0" {
		t.Errorf("a newer one: %+v", got)
	}
}

func TestABrokenStateFileIsAFreshStart(t *testing.T) {
	u, _ := newRelease(t, "0.2.0")
	path := filepath.Join(u.Home, StateFile)
	for _, s := range []string{"", "{", "[]", `{"newest":"9.9.9-rc1"}`, `{"newest":"<b>9.9.9"}`, strings.Repeat(" ", stateMost) + `{"newest":"9.9.9"}`} {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := u.Saved(); got.Version != "" {
			t.Errorf("%q: %+v", s, got)
		}
	}
	if got, err := u.Look(t.Context(), false); err != nil || got.Version != "0.2.0" {
		t.Errorf("%+v, %v", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
}

func TestTheUpdateSwapsInTheNewArbor(t *testing.T) {
	u, _ := newRelease(t, "0.2.0")
	link := filepath.Join(t.TempDir(), "arbor")
	if err := os.Symlink(u.Install.Path, link); err != nil {
		t.Fatal(err)
	}
	u.Install = Detect("0.1.0", Mark, "0.1.0", false, link)
	if err := u.Update(t.Context(), "0.2.0"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(link)
	if err != nil || string(got) != testkit.ReleaseScript("0.2.0") {
		t.Errorf("%q, %v", got, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, %v", info, err)
	}
	if info, err := os.Stat(u.Install.Path); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("%v, %v", info, err)
	}
	nothingLeft(t, u)
	if err := u.Update(t.Context(), "0.2.0"); !errors.Is(err, errMoved) {
		t.Errorf("a second window's update: %v", err)
	}
}

func TestAnUpdateThatGoesWrongLeavesTheOldArbor(t *testing.T) {
	good := func(t *testing.T) []byte {
		return testkit.PackRelease(t, "arbor", tar.TypeReg, testkit.ReleaseScript("0.2.0"))
	}
	for _, c := range []struct {
		what string
		do   func(t *testing.T, u *Updater, r *testkit.Release)
		want string
	}{
		{"a wrong checksum", func(t *testing.T, _ *Updater, r *testkit.Release) {
			r.Files[testkit.ReleaseArchive()] = append(good(t), 'x')
		}, "does not match its checksum"},
		{"no checksum for this computer", func(_ *testing.T, _ *Updater, r *testkit.Release) { r.Files["SHA256SUMS"] = []byte("abc  x\n") }, "lists no checksum"},
		{"a checksum that is not one", func(_ *testing.T, _ *Updater, r *testkit.Release) {
			r.Files["SHA256SUMS"] = []byte("abc  " + testkit.ReleaseArchive() + "\n")
		}, "lists no checksum"},
		{"no checksums at all", func(_ *testing.T, _ *Updater, r *testkit.Release) { delete(r.Files, "SHA256SUMS") }, "has no SHA256SUMS"},
		{"no archive for this computer", func(_ *testing.T, _ *Updater, r *testkit.Release) { delete(r.Files, testkit.ReleaseArchive()) }, "has no arbor-"},
		{"a checksum file without an end", func(_ *testing.T, _ *Updater, r *testkit.Release) {
			r.Files["SHA256SUMS"] = append(r.Files["SHA256SUMS"], bytes.Repeat([]byte("x"), sumsMost)...)
		}, "download failed"},
		{"an archive that is no archive", func(_ *testing.T, _ *Updater, r *testkit.Release) { r.Put([]byte("hello")) }, "could not be unpacked"},
		{"an archive cut short", func(t *testing.T, _ *Updater, r *testkit.Release) { b := good(t); r.Put(b[:len(b)-30]) }, "could not be unpacked"},
		{"an archive without arbor", func(t *testing.T, _ *Updater, r *testkit.Release) {
			r.Put(testkit.PackRelease(t, "../arbor", tar.TypeReg, "x"))
		}, "could not be unpacked"},
		{"an arbor that is a link", func(t *testing.T, _ *Updater, r *testkit.Release) {
			r.Put(testkit.PackRelease(t, "arbor", tar.TypeSymlink, "/bin/sh"))
		}, "holds no arbor program"},
		{"another version inside", func(t *testing.T, _ *Updater, r *testkit.Release) {
			r.Put(testkit.PackRelease(t, "arbor", tar.TypeReg, testkit.ReleaseScript("0.1.9")))
		}, "does not run on this computer"},
		{"a program that does not run", func(t *testing.T, _ *Updater, r *testkit.Release) {
			r.Put(testkit.PackRelease(t, "arbor", tar.TypeReg, "\x00\x01\x02"))
		}, "does not run on this computer"},
		{"a newer release since", func(_ *testing.T, _ *Updater, r *testkit.Release) { r.Latest = "0.3.0" }, "the newest version is 0.3.0 now"},
		{"a release taken back", func(_ *testing.T, _ *Updater, r *testkit.Release) { r.Location = r.Server.URL + "/releases" }, "offers no newer version"},
		{"a full disk", func(_ *testing.T, u *Updater, _ *testkit.Release) {
			u.onDisk = func(io.Writer) io.Writer { return fullDisk{} }
		}, "the disk is full"},
		{"a download that stalls", func(_ *testing.T, u *Updater, r *testkit.Release) {
			u.stall, r.Hold[testkit.ReleaseArchive()] = 100*time.Millisecond, true
		}, "download failed"},
		{"an arbor replaced by hand", func(t *testing.T, u *Updater, _ *testkit.Release) {
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(u.Install.Path, later, later); err != nil {
				t.Fatal(err)
			}
		}, "changed since this window opened"},
		{"a folder that can't be written", func(t *testing.T, u *Updater, _ *testkit.Release) {
			if os.Getuid() == 0 {
				t.Skip("root writes anywhere")
			}
			dir := filepath.Dir(u.Install.Path)
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		}, "you can't write to "},
		{"another window at it", func(t *testing.T, u *Updater, _ *testkit.Release) {
			unlock, err := lock(filepath.Join(u.Home, "update-run.lock"), 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(unlock)
		}, "another Arbor window is updating it"},
	} {
		t.Run(c.what, func(t *testing.T) {
			u, r := newRelease(t, "0.2.0")
			c.do(t, u, r)
			err := u.Update(t.Context(), "0.2.0")
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "\n") {
				t.Errorf("said %v, want %q", err, c.want)
			}
			onlyTheOldArbor(t, u)
		})
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) {
	return 0, &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}
}

func TestStoppingAtAnyStepLeavesTheOldArbor(t *testing.T) {
	for _, step := range []string{"latest", "SHA256SUMS", "archive", "the new arbor's check"} {
		t.Run(step, func(t *testing.T) {
			u, r := newRelease(t, "0.2.0")
			started := filepath.Join(t.TempDir(), "started")
			at := "/store/" + step
			switch step {
			case "latest":
				r.Hold[step], at = true, "/releases/latest"
			case "SHA256SUMS":
				r.Hold[step] = true
			case "archive":
				r.Hold[testkit.ReleaseArchive()], at = true, "/store/"+testkit.ReleaseArchive()
			default:
				r.Put(testkit.PackRelease(t, "arbor", tar.TypeReg, "#!/bin/sh\n: > '"+started+"'\nsleep 60\n"))
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- u.Update(ctx, "0.2.0") }()
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				if _, err := os.Stat(started); err == nil {
					break
				}
				if asked := r.Requests(); len(asked) > 0 && asked[len(asked)-1].URL.Path == at {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("never got to %s", step)
				}
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, ErrStopped) {
					t.Errorf("said %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("it did not stop")
			}
			onlyTheOldArbor(t, u)
		})
	}
}

func TestADownloadNeverLeavesHTTPS(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer plain.Close()
	u, _ := newRelease(t, "0.2.0")
	secure := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/SHA256SUMS", http.StatusFound))
	defer secure.Close()
	u.Client = secure.Client()
	if err := u.get(t.Context(), secure.URL+"/SHA256SUMS", io.Discard, sumsMost); !errors.Is(err, errDownload) {
		t.Errorf("a plain http redirect was followed: %v", err)
	}
}

func TestTheSwitchIsAskedRightBeforeTheRequest(t *testing.T) {
	u, r := newRelease(t, "0.2.0")
	on := false
	u.Allowed = func() bool { return on }
	if got, err := u.Look(t.Context(), false); err != nil || got.Version != "" || len(r.Requests()) != 0 {
		t.Errorf("off: %+v, %v, %d requests", got, err, len(r.Requests()))
	}
	on = true
	if got, err := u.Look(t.Context(), false); err != nil || got.Version != "0.2.0" {
		t.Errorf("on again the same day: %+v, %v", got, err)
	}
	on = false
	if _, err := u.Look(t.Context(), true); err != nil || len(r.Requests()) != 2 {
		t.Errorf("by hand: %v, %d requests", err, len(r.Requests()))
	}
}

type endsWhenGivenUp struct{ http.RoundTripper }

func (e endsWhenGivenUp) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := e.RoundTripper.RoundTrip(req)
	if err == nil && strings.HasSuffix(req.URL.Path, "/store/"+testkit.ReleaseArchive()) {
		resp.Body.Close()
		resp.Body = io.NopCloser(readUntil(func() (int, error) { <-req.Context().Done(); return 0, io.EOF }))
	}
	return resp, err
}

type readUntil func() (int, error)

func (r readUntil) Read([]byte) (int, error) { return r() }

func TestAStalledDownloadThatThenEndsIsNotTakenAsWhole(t *testing.T) {
	u, _ := newRelease(t, "0.2.0")
	c := *u.Client
	c.Transport = endsWhenGivenUp{c.Transport}
	u.Client, u.stall = &c, 100*time.Millisecond
	if err := u.Update(t.Context(), "0.2.0"); !errors.Is(err, errDownload) {
		t.Errorf("said %v, want %v", err, errDownload)
	}
	onlyTheOldArbor(t, u)
}
