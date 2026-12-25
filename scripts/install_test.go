package scripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/pem"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var archiveNames = []string{"arbor-macos-amd64", "arbor-macos-arm64", "arbor-linux-amd64", "arbor-linux-arm64"}

func madeUpArchive(t *testing.T, script string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for name, body := range map[string]string{"arbor": script, "LICENSE": "license", "README.md": "readme"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type installRig struct {
	t      *testing.T
	shell  string
	home   string
	tmp    string
	bin    string
	env    []string
	server *httptest.Server
	mu     sync.Mutex
	files  map[string][]byte
	status map[string]int
	hang   string
	asked  []string
	hung   chan struct{}
}

func newInstallRig(t *testing.T) *installRig {
	t.Helper()
	root := t.TempDir()
	r := &installRig{t: t, shell: "/bin/sh", home: filepath.Join(root, "home"), tmp: filepath.Join(root, "tmp"), bin: filepath.Join(root, "bin"),
		files: map[string][]byte{}, status: map[string]int{}, hung: make(chan struct{}, 1)}
	for _, d := range []string{r.home, r.tmp, r.bin} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.server = httptest.NewTLSServer(http.HandlerFunc(r.serve))
	t.Cleanup(func() {
		r.server.CloseClientConnections()
		r.server.Close()
	})
	cert := filepath.Join(root, "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.server.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	wgetrc := filepath.Join(root, "wgetrc")
	if err := os.WriteFile(wgetrc, []byte("ca_certificate = "+cert+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sh", "uname", "mktemp", "tar", "gzip", "grep", "awk", "mv", "mkdir", "rm", "rmdir", "chmod", "dirname", "sleep", "cat", "env", "curl"} {
		r.link(name)
	}
	hashers := 0
	for _, name := range []string{"sha256sum", "shasum", "openssl"} {
		if _, err := exec.LookPath(name); err == nil {
			r.link(name)
			hashers++
		}
	}
	if hashers == 0 {
		t.Fatal("no program to check a checksum with")
	}
	r.standIn("sudo", "echo used >>'"+filepath.Join(root, "sudo-used")+"'")
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(root, "sudo-used")); err == nil {
			t.Error("the installer used sudo")
		}
	})
	r.env = []string{"HOME=" + r.home, "TMPDIR=" + r.tmp, "PATH=" + r.bin, "SHELL=/bin/zsh", "CURL_CA_BUNDLE=" + cert, "WGETRC=" + wgetrc,
		"ARBOR_INSTALL_FROM=" + r.server.URL + "/latest/download"}
	r.release("arbor 1.0.0")
	return r
}

func (r *installRig) link(name string) {
	r.t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.Symlink(p, filepath.Join(r.bin, name)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *installRig) standIn(name, body string) {
	r.t.Helper()
	p := filepath.Join(r.bin, name)
	if err := os.RemoveAll(p); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func (r *installRig) system(kernel, machine string) {
	r.standIn("uname", "case $1 in -s) echo "+kernel+" ;; -m) echo "+machine+" ;; esac")
}

func (r *installRig) without(names ...string) {
	for _, n := range names {
		if err := os.RemoveAll(filepath.Join(r.bin, n)); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *installRig) release(says string) {
	files := map[string][]byte{}
	for _, name := range archiveNames {
		files[name+".tar.gz"] = madeUpArchive(r.t, "#!/bin/sh\n[ \"$*\" = --version ] && echo '"+says+"' # "+name+"\n")
	}
	r.publish(files)
}

func (r *installRig) publish(files map[string][]byte) {
	var sums strings.Builder
	for name, body := range files {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(body), name)
	}
	files["SHA256SUMS"] = []byte(sums.String())
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files = files
}

func (r *installRig) change(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
}

func (r *installRig) serve(w http.ResponseWriter, req *http.Request) {
	name := filepath.Base(req.URL.Path)
	if strings.HasPrefix(req.URL.Path, "/latest/download/") {
		r.mu.Lock()
		r.asked = append(r.asked, name)
		_, have := r.files[name]
		status := r.status[name]
		r.mu.Unlock()
		switch {
		case status != 0:
			http.Error(w, "no", status)
		case !have:
			http.NotFound(w, req)
		default:
			http.Redirect(w, req, "/stored/"+name, http.StatusFound)
		}
		return
	}
	r.mu.Lock()
	body, hang := r.files[name], r.hang == name
	r.mu.Unlock()
	if !hang {
		w.Write(body)
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.Write(body[:len(body)/2])
	w.(http.Flusher).Flush()
	r.hung <- struct{}{}
	<-req.Context().Done()
}

func (r *installRig) command(args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	r.t.Helper()
	script, err := os.Open("install.sh")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { script.Close() })
	c := exec.Command(r.shell, append([]string{"-s", "--"}, args...)...)
	c.Env, c.Dir, c.Stdin = r.env, r.home, script
	var out, errs bytes.Buffer
	c.Stdout, c.Stderr = &out, &errs
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return c, &out, &errs
}

func (r *installRig) install(args ...string) string {
	r.t.Helper()
	c, out, errs := r.command(args...)
	if err := c.Run(); err != nil || errs.Len() != 0 {
		r.t.Fatalf("install %v: %v\n%s%s", args, err, out, errs)
	}
	r.cleanTmp()
	return out.String()
}

func (r *installRig) cleanTmp() {
	r.t.Helper()
	if left := treeOf(r.t, r.tmp); left != "" {
		r.t.Errorf("left behind in the temporary folder:\n%s", left)
	}
}

func treeOf(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fmt.Fprintf(&b, "%s %s", info.Mode(), rel)
		if info.Mode().IsRegular() {
			body, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " %x", sha256.Sum256(body))
		}
		b.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func (r *installRig) oldArbor() string {
	r.t.Helper()
	p := filepath.Join(r.home, ".local", "bin", "arbor")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho arbor 0.9.0\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	return p
}

func TestInstallPutsArborInTheUsualFolder(t *testing.T) {
	r := newInstallRig(t)
	if err := os.WriteFile(filepath.Join(r.home, ".zshrc"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := r.install()
	for _, want := range []string{"Installed arbor 1.0.0 in " + r.home + "/.local/bin.", "\nexport PATH=\"$HOME/.local/bin:$PATH\"\n", "Arbor needs tmux 3.2 or later, which is not installed here yet. Arbor offers to install it when you start it."} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not say %q:\n%s", want, out)
		}
	}
	lines := strings.Split(strings.TrimSpace(treeOf(t, r.home)), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[2], "-rwxr-xr-x .local/bin/arbor ") || !strings.HasSuffix(lines[3], fmt.Sprintf(" .zshrc %x", sha256.Sum256([]byte("mine\n")))) {
		t.Fatalf("the home folder holds:\n%s", strings.Join(lines, "\n"))
	}
}

func otherShells() []string {
	shells := []string{"/bin/sh"}
	for _, name := range []string{"dash", "bash", "zsh"} {
		if p, err := exec.LookPath(name); err == nil {
			shells = append(shells, p)
		}
	}
	return shells
}

func TestInstallWorksInEveryShell(t *testing.T) {
	for _, shell := range otherShells() {
		t.Run(shell, func(t *testing.T) {
			r := newInstallRig(t)
			r.shell = shell
			r.install()
			r.release("arbor 1.1.0")
			if out := r.install(); !strings.Contains(out, "Updated to arbor 1.1.0") {
				t.Errorf("an update says:\n%s", out)
			}
			r.change(func() { r.files = map[string][]byte{} })
			r.refused("there is no Arbor release to download yet.")
			r.refused("there is no Arbor release to download yet.", "new/folder")
		})
	}
}

func TestTheInstallerWorksInTheTemporaryFolderItIsGiven(t *testing.T) {
	r := newInstallRig(t)
	seen := filepath.Join(filepath.Dir(r.home), "seen")
	real, err := exec.LookPath("tar")
	if err != nil {
		t.Fatal(err)
	}
	r.standIn("tar", "echo \"$2\" >'"+seen+"'\nexec '"+real+"' \"$@\"")
	r.install()
	b, err := os.ReadFile(seen)
	if err != nil || !strings.HasPrefix(string(b), r.tmp+"/") {
		t.Fatalf("the archive was kept in %q (%v), so looking for leftovers in %s proves nothing", b, err, r.tmp)
	}
}

func TestInstallAgainUpdates(t *testing.T) {
	r := newInstallRig(t)
	r.install()
	p := filepath.Join(r.home, ".local", "bin", "arbor")
	running, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(r.home, "running")
	if err := os.Link(p, keep); err != nil {
		t.Fatal(err)
	}
	r.release("arbor 1.1.0")
	if out := r.install(); !strings.Contains(out, "Updated to arbor 1.1.0") || !strings.Contains(out, "quit it and open it again") {
		t.Errorf("an update says:\n%s", out)
	}
	now, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(running, now) {
		t.Error("the update wrote into the old program's file, which breaks a running Arbor and its macOS signature")
	}
	if b, _ := os.ReadFile(keep); !strings.Contains(string(b), "arbor 1.0.0") {
		t.Error("the program that was running changed")
	}
	if n := strings.Count(treeOf(t, filepath.Dir(p)), "\n"); n != 1 {
		t.Errorf("%d files beside arbor, want only arbor", n)
	}
}

func TestInstallIntoANamedFolder(t *testing.T) {
	r := newInstallRig(t)
	dir := filepath.Join(r.home, "my tools", "bin")
	if out := r.install(dir + "/"); !strings.Contains(out, "\nexport PATH='"+dir+"':\"$PATH\"\n") {
		t.Errorf("no line to add:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(r.home, ".local")); err == nil {
		t.Error("the usual folder was made too")
	}
	r.standIn("tmux", "")
	r.env = append(r.env, "PATH="+r.bin+":"+dir)
	if out := r.install("my tools/bin"); strings.Contains(out, "PATH") || strings.Contains(out, "tmux") || strings.Contains(out, "another arbor") {
		t.Errorf("with the folder on PATH and tmux there, it still says:\n%s", out)
	}
	r.env = append(r.env, "SHELL=/usr/bin/fish")
	if out := r.install(); !strings.Contains(out, "\nfish_add_path '"+r.home+"/.local/bin'\n") || !strings.Contains(out, "another arbor at "+dir+"/arbor") {
		t.Errorf("in fish, with another arbor on PATH:\n%s", out)
	}
}

func TestInstallNamesACopyGoInstallMade(t *testing.T) {
	r := newInstallRig(t)
	old := filepath.Join(r.home, "go", "bin", "arbor")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out := r.install(); !strings.Contains(out, "another arbor at "+old) {
		t.Errorf("the other copy is not named:\n%s", out)
	}
	if b, _ := os.ReadFile(old); string(b) != "old" {
		t.Error("the other copy was touched")
	}
}

func TestInstallPicksTheArchiveForTheComputer(t *testing.T) {
	for _, c := range []struct{ kernel, machine, translated, want string }{
		{"Darwin", "arm64", "0", "arbor-macos-arm64"},
		{"Darwin", "x86_64", "0", "arbor-macos-amd64"},
		{"Darwin", "x86_64", "1", "arbor-macos-arm64"},
		{"Linux", "x86_64", "", "arbor-linux-amd64"},
		{"Linux", "aarch64", "", "arbor-linux-arm64"},
	} {
		t.Run(c.kernel+" "+c.machine+" "+c.translated, func(t *testing.T) {
			r := newInstallRig(t)
			r.system(c.kernel, c.machine)
			r.standIn("sysctl", "echo "+c.translated)
			r.install()
			b, err := os.ReadFile(filepath.Join(r.home, ".local", "bin", "arbor"))
			if err != nil || !strings.HasSuffix(string(b), "# "+c.want+"\n") {
				t.Fatalf("installed %q (%v), want the one from %s", b, err, c.want)
			}
		})
	}
}

func TestInstallWithWget(t *testing.T) {
	if _, err := exec.LookPath("wget"); err != nil {
		if runtime.GOOS == "linux" {
			t.Fatal("wget is needed for this test")
		}
		t.Skip("no wget on this Mac")
	}
	r := newInstallRig(t)
	r.without("curl")
	r.link("wget")
	r.install()
	r.publish(map[string][]byte{})
	r.change(func() { delete(r.files, "SHA256SUMS") })
	r.refused("there is no Arbor release to download yet.")
}

func (r *installRig) refused(want string, args ...string) {
	r.t.Helper()
	before := treeOf(r.t, r.home)
	c, out, errs := r.command(args...)
	err := c.Run()
	if err == nil {
		r.t.Fatalf("it did not fail:\n%s", out)
	}
	if got := errs.String(); got != "arbor install: "+want+"\n" {
		r.t.Errorf("it says %q, want the one line %q", got, want)
	}
	if after := treeOf(r.t, r.home); after != before {
		r.t.Errorf("the home folder changed from\n%s\nto\n%s", before, after)
	}
	r.cleanTmp()
}

func TestAFailedInstallSaysOneLineAndLeavesNothing(t *testing.T) {
	everyArchive := func(body []byte) func(r *installRig) {
		return func(r *installRig) {
			files := map[string][]byte{}
			for _, n := range archiveNames {
				files[n+".tar.gz"] = body
			}
			r.publish(files)
		}
	}
	const offline = "the download failed, check your connection and try again."
	for name, c := range map[string]struct {
		set  func(r *installRig)
		want string
	}{
		"unknown system":    {func(r *installRig) { r.system("FreeBSD", "amd64") }, "there is no ready-made Arbor for FreeBSD, only for macOS and Linux."},
		"unknown processor": {func(r *installRig) { r.system("Linux", "armv7l") }, "there is no ready-made Arbor for a armv7l processor, only for 64-bit Intel, AMD and ARM ones."},
		"no curl or wget":   {func(r *installRig) { r.without("curl") }, "curl or wget is needed to download Arbor, and neither is installed."},
		"nothing to check a checksum with": {func(r *installRig) { r.without("sha256sum", "shasum", "openssl") },
			"sha256sum, shasum or openssl is needed to check the download, and none is installed."},
		"no release yet": {func(r *installRig) { r.change(func() { r.files = map[string][]byte{} }) }, "there is no Arbor release to download yet."},
		"no connection":  {func(r *installRig) { r.server.Close() }, offline},
		"not over https": {func(r *installRig) {
			r.env = append(r.env, "ARBOR_INSTALL_FROM=http"+strings.TrimPrefix(r.server.URL, "https"))
		}, "Arbor is only downloaded over https."},
		"the server fails on the checksums": {func(r *installRig) { r.change(func() { r.status["SHA256SUMS"] = 500 }) }, offline},
		"the server fails on the archive": {func(r *installRig) {
			for _, n := range archiveNames {
				r.change(func() { r.status[n+".tar.gz"] = 503 })
			}
		}, offline},
		"wrong checksum": {func(r *installRig) {
			for _, n := range archiveNames {
				other := madeUpArchive(r.t, "#!/bin/sh\ntouch \"$HOME/ran\" '"+r.home+"/ran'\necho arbor 6.6.6\n")
				r.change(func() { r.files[n+".tar.gz"] = other })
			}
		}, "the download does not match its checksum, so it was thrown away."},
		"the archive is no archive": {everyArchive([]byte("not an archive")), "the download could not be unpacked."},
		"HOME is not set": {func(r *installRig) { r.env = append(r.env, "HOME=") },
			"HOME is not set, so name the folder to put arbor in."},
	} {
		for _, old := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, old arbor %v", name, old), func(t *testing.T) {
				r := newInstallRig(t)
				if old {
					r.oldArbor()
				}
				c.set(r)
				r.refused(c.want)
			})
		}
	}
}

func TestAnInstallThatCannotFinishLeavesTheOldArbor(t *testing.T) {
	host := func(r *installRig) string {
		kernel, machine := "linux", runtime.GOARCH
		if runtime.GOOS == "darwin" {
			kernel = "macos"
		}
		return "arbor-" + kernel + "-" + machine + ".tar.gz"
	}
	t.Run("the release has no archive for this computer", func(t *testing.T) {
		r := newInstallRig(t)
		r.oldArbor()
		r.change(func() { delete(r.files, host(r)) })
		r.refused("the newest Arbor release has no " + host(r) + ".")
	})
	t.Run("the checksums leave it out", func(t *testing.T) {
		r := newInstallRig(t)
		r.oldArbor()
		r.change(func() { r.files["SHA256SUMS"] = []byte("") })
		r.refused("the release lists no checksum for " + host(r) + ", so it was not installed.")
	})
	t.Run("the program does not run", func(t *testing.T) {
		r := newInstallRig(t)
		r.oldArbor()
		r.publish(map[string][]byte{host(r): madeUpArchive(t, "#!/bin/sh\nexit 1\n")})
		r.refused("the downloaded arbor does not run on this computer, so nothing was changed.")
	})
	t.Run("a folder is in the way", func(t *testing.T) {
		r := newInstallRig(t)
		dir := filepath.Join(r.home, "tools")
		if err := os.MkdirAll(filepath.Join(dir, "arbor"), 0o755); err != nil {
			t.Fatal(err)
		}
		r.refused(dir+"/arbor is a folder, so arbor can't go there.", dir)
	})
	t.Run("the folder can't be made", func(t *testing.T) {
		r := newInstallRig(t)
		if err := os.WriteFile(filepath.Join(r.home, "file"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		r.refused("could not make the folder "+r.home+"/file/a/b.", r.home+"/file/a/b")
	})
	t.Run("the folder can't be written", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write anywhere")
		}
		r := newInstallRig(t)
		dir := filepath.Join(r.home, "locked")
		if err := os.Mkdir(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		r.refused("you can't write to "+dir+", so name another folder.", dir)
	})
	t.Run("too many words", func(t *testing.T) {
		newInstallRig(t).refused("give at most one word, the folder to put arbor in.", "a", "b")
	})
	t.Run("an option", func(t *testing.T) {
		newInstallRig(t).refused("the only thing you can give is the folder to put arbor in.", "--help")
	})
}

func TestAnInterruptedInstallLeavesTheOldArbor(t *testing.T) {
	loaders := []string{"curl"}
	if _, err := exec.LookPath("wget"); err == nil {
		loaders = append(loaders, "wget")
	}
	for _, shell := range otherShells() {
		for _, loader := range loaders {
			t.Run(shell+" "+loader, func(t *testing.T) { interruptInstalls(t, shell, loader) })
		}
	}
}

func interruptInstalls(t *testing.T, shell, loader string) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		for _, at := range []string{"while it downloads", "while the new one is tried"} {
			for _, old := range []bool{false, true} {
				t.Run(fmt.Sprintf("%v %s, old arbor %v", sig, at, old), func(t *testing.T) {
					r := newInstallRig(t)
					r.shell = shell
					if loader != "curl" {
						r.without("curl")
						r.link(loader)
					}
					if old {
						r.oldArbor()
					}
					before := treeOf(t, r.home)
					trying := filepath.Join(filepath.Dir(r.home), "trying")
					if at == "while it downloads" {
						r.system("Linux", "x86_64")
						r.change(func() { r.hang = "arbor-linux-amd64.tar.gz" })
					} else {
						files := map[string][]byte{}
						for _, n := range archiveNames {
							files[n+".tar.gz"] = madeUpArchive(t, "#!/bin/sh\n: >'"+trying+"'\nexec sleep 60\n")
						}
						r.publish(files)
					}
					c, out, errs := r.command()
					if err := c.Start(); err != nil {
						t.Fatal(err)
					}
					done := make(chan error, 1)
					go func() { done <- c.Wait() }()
					t.Cleanup(func() { syscall.Kill(-c.Process.Pid, syscall.SIGKILL) })
					deadline := time.After(30 * time.Second)
					for reached := false; !reached; {
						select {
						case <-r.hung:
							reached = true
						case err := <-done:
							t.Fatalf("it ended first: %v\n%s%s", err, out, errs)
						case <-deadline:
							t.Fatal("it never got there")
						case <-time.After(10 * time.Millisecond):
							_, err := os.Stat(trying)
							reached = err == nil
						}
					}
					if err := syscall.Kill(-c.Process.Pid, sig); err != nil {
						t.Fatal(err)
					}
					select {
					case err := <-done:
						if err == nil {
							t.Error("an interrupted install says it worked")
						}
					case <-time.After(20 * time.Second):
						t.Fatal("it did not stop")
					}
					if got := errs.String(); got != "arbor install: stopped, nothing was changed.\n" {
						t.Errorf("it says %q", got)
					}
					if after := treeOf(t, r.home); after != before {
						t.Errorf("the home folder changed from\n%s\nto\n%s", before, after)
					}
					r.cleanTmp()
				})
			}
		}
	}
}

func TestACutOffInstallerDoesNothing(t *testing.T) {
	body, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	r := newInstallRig(t)
	whole := len(strings.TrimRight(string(body), "\n"))
	var cuts []int
	for i, c := range body[:whole] {
		if c == '\n' || i >= whole-40 {
			cuts = append(cuts, i)
		}
	}
	for _, at := range cuts {
		c := exec.Command("/bin/sh", "-s", "--", filepath.Join(r.home, "named"))
		c.Env, c.Dir, c.Stdin = r.env, r.home, bytes.NewReader(body[:at])
		c.Run()
		asked := 0
		r.change(func() { asked = len(r.asked) })
		if asked > 0 || treeOf(t, r.home) != "" || treeOf(t, r.tmp) != "" {
			t.Fatalf("cut off after %d of %d bytes, it acted", at, len(body))
		}
	}
}

func TestReleaseCheckRefusesBadWords(t *testing.T) {
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "mine"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"v1.0.0"}, {"1.0"}, {"1.0.0", "HEAD", "more"}, {"1.0.0", "--out"}, {"1.0.0", "--other"}, {"1.0.0", "--out", full}} {
		c := exec.Command("bash", append([]string{"release-check.sh"}, args...)...)
		out, err := c.CombinedOutput()
		if c.ProcessState == nil || c.ProcessState.ExitCode() != 2 {
			t.Errorf("release-check %q: %v\n%s", args, err, out)
		}
	}
}

const inTheContainer = `set -eu
fail() { echo "FAILED: $1"; exit 1; }
if command -v go >/dev/null 2>&1; then fail "this container has Go"; fi
export HOME=/tmp/person
mkdir -p "$HOME"
if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
	if said=$(sh /install.sh 2>&1); then fail "it installed without curl or wget"; fi
	case "$said" in *"curl or wget is needed"*) ;; *) fail "without curl or wget it says: $said" ;; esac
	apt-get -qq update >/dev/null
	apt-get -qq install -y curl >/dev/null 2>&1
fi
get() { if command -v curl >/dev/null 2>&1; then curl -fsSL "$1"; else wget -qO- "$1"; fi; }
get "$ARBOR_INSTALL_FROM/install.sh" | sh
get "$ARBOR_INSTALL_FROM/install.sh" | sh | grep "Updated to arbor $WANT"
got=$("$HOME/.local/bin/arbor" --version)
[ "$got" = "arbor $WANT" ] || fail "it says $got"
[ "$(ls -A "$HOME/.local/bin")" = arbor ] || fail "more than arbor was left behind"
echo "INSTALLED $got"
`

func TestDownloadsInstallWhereThereIsNoGo(t *testing.T) {
	dir, version := os.Getenv("ARBOR_RELEASE_DIR"), os.Getenv("ARBOR_RELEASE_VERSION")
	if dir == "" {
		t.Skip("set ARBOR_RELEASE_DIR to the folder scripts/release-check.sh --out filled, and ARBOR_RELEASE_VERSION; it needs docker on Linux")
	}
	if version == "" {
		t.Fatal("ARBOR_RELEASE_VERSION is not set")
	}
	script, err := filepath.Abs("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/install.sh", func(w http.ResponseWriter, req *http.Request) { http.ServeFile(w, req, script) })
	mux.Handle("/latest/download/", http.StripPrefix("/latest/download/", http.FileServer(http.Dir(dir))))
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	cert := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	from := strings.Replace(server.URL, "127.0.0.1", "example.com", 1) + "/latest/download"
	for _, image := range []string{"debian:stable-slim", "alpine:latest"} {
		t.Run(image, func(t *testing.T) {
			args := []string{"run", "--rm", "--network", "host", "--add-host", "example.com:127.0.0.1", "-v", script + ":/install.sh:ro", "-v", cert + ":/cert.pem:ro",
				"-e", "CURL_CA_BUNDLE=/cert.pem", "-e", "ARBOR_INSTALL_FROM=" + from, "-e", "WANT=" + version}
			if strings.HasPrefix(image, "alpine") {
				args = append(args, "-v", cert+":/etc/ssl/cert.pem:ro")
			}
			out, err := exec.Command("docker", append(args, image, "sh", "-c", inTheContainer)...).CombinedOutput()
			t.Logf("%s", out)
			if err != nil || !strings.Contains(string(out), "INSTALLED arbor "+version) {
				t.Fatalf("not installed: %v", err)
			}
		})
	}
}
