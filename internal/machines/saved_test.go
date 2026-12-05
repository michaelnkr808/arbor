package machines

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckName(t *testing.T) {
	for _, ok := range []string{"a", "studio", "mac-mini-2", "-x", strings.Repeat("x", MaxName)} {
		if err := CheckName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Studio", "my mac", "a_b", "a.b", strings.Repeat("x", MaxName+1), "é", "a\n"} {
		if err := CheckName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCheckDest(t *testing.T) {
	for _, ok := range []string{"studio", "studio.local", "me@studio", "me@10.0.0.2", "my-alias", "[::1]"} {
		if err := CheckDest(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for name, bad := range map[string]string{
		"empty":        "",
		"an option":    "-oProxyCommand=touch x",
		"a dash":       "-",
		"space":        "my host",
		"tab":          "a\tb",
		"newline":      "host\n-oX",
		"escape":       "host\x1b[2J",
		"nul":          "host\x00",
		"not text":     "host\xff",
		"too long":     strings.Repeat("h", 256),
		"leading tab":  "\thost",
		"wide space":   "host\u00a0x",
		"line sep":     "host\u2028",
		"bidi control": "host\u202e",
	} {
		if err := CheckDest(bad); err == nil {
			t.Errorf("%s: %q accepted", name, bad)
		}
	}
}

func TestCheckArborPath(t *testing.T) {
	for _, ok := range []string{"", "/usr/local/bin/arbor", "/Users/me/My Tools/arbor", "/x/it's/arbor"} {
		if err := CheckArborPath(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"arbor", "~/go/bin/arbor", "$HOME/arbor", "/a\nb", "/a\x1b"} {
		if err := CheckArborPath(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSaveLoadAddRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if list, err := Load(path); err != nil || list != nil {
		t.Fatalf("a missing file must be an empty list: %v %v", list, err)
	}
	list, err := Added(nil, Machine{Name: "studio", Dest: "studio.local"})
	if err != nil {
		t.Fatal(err)
	}
	if list, err = Added(list, Machine{Name: "mini", Dest: "me@mini", Arbor: "/opt/arbor"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Added(list, Machine{Name: "studio", Dest: "other"}); err == nil {
		t.Fatal("a second machine called studio was accepted")
	}
	if _, err := Added(list, Machine{Name: "bad", Dest: "-oProxyCommand=x"}); err == nil {
		t.Fatal("an option as destination was accepted")
	}
	if err := Save(path, list); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("machines.json is %v, want 0600", info.Mode().Perm())
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != list[0] || got[1] != list[1] {
		t.Fatalf("got %+v, want %+v", got, list)
	}
	left, found := Removed(got, "studio")
	if !found || len(left) != 1 || left[0].Name != "mini" {
		t.Fatalf("remove: %v %+v", found, left)
	}
	if _, found := Removed(got, "nope"); found {
		t.Fatal("removed a machine that is not there")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("Save left a temp file behind: %v", entries)
	}
	// A file someone edited into something bad is refused as a whole.
	os.WriteFile(path, []byte(`{"machines":[{"name":"x","dest":"-oProxyCommand=y"}]}`), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("a bad destination in the file was accepted")
	}
	os.WriteFile(path, []byte(`{"machines":[{"name":"x","dest":"a"},{"name":"x","dest":"b"}]}`), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("a name twice in the file was accepted")
	}
}

// echoArgs is a stand-in arbor that prints each argument in brackets.
const echoArgs = "#!/bin/sh\nfor a in \"$@\"; do printf '[%s]\\n' \"$a\"; done\n"

// runRemote runs the string RemoteCommand built through a real sh, the way
// sshd hands it to the login shell, with a bare environment.
func runRemote(t *testing.T, cmd, home, dir string) (string, int) {
	t.Helper()
	c := exec.Command("/bin/sh", "-c", cmd)
	c.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home}
	c.Dir = dir
	out, err := c.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

// hostileArgs are arguments a shell would read as something if they were
// not quoted: a substitution, a separator, a glob, quotes of both kinds, a
// newline, a variable.
var hostileArgs = []string{"report", "$(touch pwned)", "`touch pwned2`", "a; touch pwned3", "*", "it's", `say "hi"`, "two\nlines", "$HOME", "", "-x"}

func wantEcho(args []string) string {
	var b strings.Builder
	for _, a := range args {
		b.WriteString("[" + a + "]\n")
	}
	return b.String()
}

func TestRemoteCommandQuotesASavedPath(t *testing.T) {
	dir := t.TempDir()
	odd := filepath.Join(dir, "my tools", "it's here")
	if err := os.MkdirAll(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(odd, "arbor")
	if err := os.WriteFile(bin, []byte(echoArgs), 0o755); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	cmd := RemoteCommand(Machine{Name: "m", Dest: "m", Arbor: bin}, hostileArgs...)
	out, code := runRemote(t, cmd, t.TempDir(), work)
	if code != 0 || out != wantEcho(hostileArgs) {
		t.Fatalf("exit %d, out:\n%s\nwant:\n%s\ncommand: %s", code, out, wantEcho(hostileArgs), cmd)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("an argument ran as a command: %v", entries)
	}
}

func TestRemoteCommandFindsArborInTheUsualPlaces(t *testing.T) {
	for _, p := range []string{"/opt/homebrew/bin/arbor", "/usr/local/bin/arbor"} {
		if _, err := os.Stat(p); err == nil {
			t.Skip("arbor is installed at " + p + " here, which the finder would pick")
		}
	}
	home := t.TempDir()
	work := t.TempDir()
	cmd := RemoteCommand(Machine{Name: "m", Dest: "m"}, hostileArgs...)

	out, code := runRemote(t, cmd, home, work)
	if code != 127 || !strings.Contains(out, NotInstalledText) {
		t.Fatalf("with no arbor anywhere: exit %d, %q", code, out)
	}
	for _, place := range []string{".local/bin", "go/bin"} {
		bin := filepath.Join(home, place, "arbor")
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte(echoArgs), 0o755); err != nil {
			t.Fatal(err)
		}
		out, code = runRemote(t, cmd, home, work)
		if code != 0 || out != wantEcho(hostileArgs) {
			t.Fatalf("arbor in ~/%s: exit %d, out:\n%s", place, code, out)
		}
	}
	// A file there that can't run is passed over.
	os.Chmod(filepath.Join(home, "go/bin/arbor"), 0o644)
	os.Chmod(filepath.Join(home, ".local/bin/arbor"), 0o644)
	if out, code = runRemote(t, cmd, home, work); code != 127 {
		t.Fatalf("a file that can't run was used: exit %d, %q", code, out)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 0 {
		t.Fatalf("an argument ran as a command: %v", entries)
	}
}

func TestShellQuote(t *testing.T) {
	for _, s := range []string{"", "a", "it's", "''", "a'b'c", "\\", "$x"} {
		out, err := exec.Command("/bin/sh", "-c", "printf %s "+ShellQuote(s)).Output()
		if err != nil || string(out) != s {
			t.Errorf("%q came back as %q (%v)", s, out, err)
		}
	}
}
