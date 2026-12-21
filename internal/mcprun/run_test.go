package mcprun

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

const testPrint = "0123456789abcdef"

func TestMain(m *testing.M) {
	switch os.Getenv("MCPRUN_TEST_SERVER") {
	case "":
		unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
		code := m.Run()
		unhide()
		os.Exit(code)
	case "rpc":
		serveRPC()
	case "exit7":
		os.Exit(7)
	case "term":
		serveTerm()
	case "peek":
		data, _ := os.ReadFile(os.Getenv("MCPRUN_PEEK"))
		os.Stdout.Write(data)
	}
	os.Exit(0)
}

func serveRPC() {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil {
			continue
		}
		fmt.Fprintln(os.Stderr, "server saw "+req.Method)
		result, _ := json.Marshal(map[string]any{
			"serverInfo": map[string]string{"name": "mcprun-test"},
			"token":      os.Getenv("TOKEN"),
			"args":       os.Args[1:],
		})
		fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", req.ID, result)
	}
}

func serveTerm() {
	ch := make(chan os.Signal, 1)
	signalNotify(ch)
	fmt.Println("ready")
	<-ch
	os.Exit(42)
}

func newHome(t *testing.T, servers map[string]any) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"mcpServers": servers})
	if err := os.WriteFile(filepath.Join(dir, testPrint+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func selfServer(mode string, env map[string]string, args ...string) map[string]any {
	e := map[string]string{"MCPRUN_TEST_SERVER": mode}
	for k, v := range env {
		e[k] = v
	}
	if args == nil {
		args = []string{}
	}
	return map[string]any{"command": os.Args[0], "args": args, "env": e}
}

func run(home, name, stdin string, env ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Run(Options{
		Home: home, Fingerprint: testPrint, Name: name,
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
		Env: append([]string{"PATH=" + os.Getenv("PATH")}, env...),
	})
	return code, out.String(), errOut.String()
}

func TestRoundTripInitialize(t *testing.T) {
	home := newHome(t, map[string]any{"echo": selfServer("rpc", nil)})
	req := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	code, stdout, stderr := run(home, "echo", req+"\n")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var reply struct {
		ID     int `json:"id"`
		Result struct {
			ServerInfo struct{ Name string } `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &reply); err != nil || reply.ID != 1 || reply.Result.ServerInfo.Name != "mcprun-test" {
		t.Fatalf("stdout is not the server's reply alone: %q (%v)", stdout, err)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Fatalf("stdout holds more than the server's reply: %q", stdout)
	}
	if stderr != "server saw initialize\n" {
		t.Fatalf("stderr is not the server's: %q", stderr)
	}
}

func TestFillsVariablesAndKeepsSecretOutOfArgv(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("rpc", map[string]string{"TOKEN": "${MCPRUN_SECRET}"}, "--root", "${MCPRUN_ROOT}", "plain")})
	code, stdout, stderr := run(home, "s", `{"id":1,"method":"initialize"}`+"\n", "MCPRUN_SECRET=s3cret-value", "MCPRUN_ROOT=/srv/data")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var reply struct {
		Result struct {
			Token string
			Args  []string
		}
	}
	if err := json.Unmarshal([]byte(stdout), &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Result.Token != "s3cret-value" {
		t.Fatalf("env not filled: %q", reply.Result.Token)
	}
	if got := strings.Join(reply.Result.Args, " "); got != "--root /srv/data plain" {
		t.Fatalf("argv of the server is %q", got)
	}
	if strings.Contains(strings.Join(reply.Result.Args, " "), "s3cret-value") {
		t.Fatal("the secret reached the server's argv")
	}
}

func TestMissingVariableIsAnErrorNamingIt(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("rpc", map[string]string{"TOKEN": "${MCPRUN_NOPE}"}, "${MCPRUN_ALSO}")})
	code, stdout, stderr := run(home, "s", `{"id":1,"method":"initialize"}`+"\n")
	if code != 1 || stdout != "" {
		t.Fatalf("exit %d, stdout %q", code, stdout)
	}
	if !strings.Contains(stderr, "MCPRUN_NOPE") || !strings.Contains(stderr, "MCPRUN_ALSO") {
		t.Fatalf("stderr does not name the variables: %q", stderr)
	}
	rec, ok := Lookup(home, testPrint, "s")
	if !ok || rec.State != StateRefused || !strings.Contains(rec.Detail, "MCPRUN_NOPE") {
		t.Fatalf("record %+v", rec)
	}
}

func TestUnknownNameAndFingerprint(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("rpc", nil)})
	code, _, stderr := run(home, "other", "")
	if code != 1 || !strings.Contains(stderr, "other") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if rec, ok := Lookup(home, testPrint, "other"); !ok || rec.State != StateNotFound {
		t.Fatalf("record %+v", rec)
	}
	var out, errOut bytes.Buffer
	code = Run(Options{Home: home, Fingerprint: "fedcba9876543210", Name: "s", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut})
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if rec, ok := Lookup(home, "fedcba9876543210", "s"); !ok || rec.State != StateNotFound {
		t.Fatalf("record %+v", rec)
	}
	code = Run(Options{Home: home, Fingerprint: "../../etc/passwd", Name: "s", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut})
	if code != 1 || len(ReadStatus(home)) != 2+1 {
		t.Fatalf("exit %d, records %d", code, len(ReadStatus(home)))
	}
}

func TestRemoteServerRefused(t *testing.T) {
	home := newHome(t, map[string]any{
		"web": map[string]any{"type": "http", "url": "https://example.com/mcp"},
		"bad": map[string]any{"command": "x", "Command": "y"},
	})
	for _, name := range []string{"web", "bad"} {
		code, stdout, stderr := run(home, name, "")
		if code != 1 || stdout != "" || stderr == "" {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", name, code, stdout, stderr)
		}
		if rec, _ := Lookup(home, testPrint, name); rec.State != StateRefused {
			t.Fatalf("%s: record %+v", name, rec)
		}
	}
	_, _, stderr := run(home, "web", "")
	if !strings.Contains(stderr, "only stdio") {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestOtherPeopleCanReadTheFileRefused(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("rpc", nil)})
	if err := os.Chmod(filepath.Join(home, "mcp", testPrint+".json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(home, "s", ""); code != 1 || !strings.Contains(stderr, "private") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
}

func TestTwoMissingVariablesReadAsPlural(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("rpc", map[string]string{"TOKEN": "${MCPRUN_A}"}, "${MCPRUN_B}")})
	_, _, stderr := run(home, "s", "")
	if !strings.Contains(stderr, "needs MCPRUN_A and MCPRUN_B, which are not set") {
		t.Fatalf("stderr %q", stderr)
	}
	home = newHome(t, map[string]any{"s": selfServer("rpc", map[string]string{"TOKEN": "${MCPRUN_A}"})})
	if _, _, stderr := run(home, "s", ""); !strings.Contains(stderr, "needs MCPRUN_A, which is not set") {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestOverLongArgumentsRefusedWithoutRecordsAndLongFileKeepsRecords(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("exit7", nil)})
	var out, errOut bytes.Buffer
	long := strings.Repeat("a", 5<<20)
	if code := Run(Options{Home: home, Fingerprint: long, Name: "s", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if code := Run(Options{Home: home, Fingerprint: testPrint, Name: long, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if n := len(ReadStatus(home)); n != 0 {
		t.Fatalf("%d records for refused over-long arguments", n)
	}
	if code := Run(Options{Home: home, Fingerprint: strings.Repeat("z", 60), Name: "s", Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	for k := range ReadStatus(home) {
		if len(k) > 2*maxKeyLen+1 {
			t.Fatalf("stored key of %d bytes", len(k))
		}
	}

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	big := statusDoc{Version: 1, Records: map[string]Record{}}
	for i := 0; i < 3000; i++ {
		r := Record{Fingerprint: testPrint, Name: fmt.Sprintf("n%d", i), State: StateStart, At: base.Add(time.Duration(i) * time.Second), Detail: strings.Repeat("d", 4000)}
		big.Records[recordKey(r.Fingerprint, r.Name)] = r
	}
	data, _ := json.Marshal(big)
	if len(data) <= 1<<20 {
		t.Fatalf("setup: only %d bytes", len(data))
	}
	if err := os.WriteFile(filepath.Join(home, statusFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeRecord(home, Record{Fingerprint: testPrint, Name: "fresh", State: StateStart, At: base.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got := ReadStatus(home)
	if len(got) != maxRecords {
		t.Fatalf("%d records after the trim", len(got))
	}
	if _, ok := got[recordKey(testPrint, "n2999")]; !ok {
		t.Fatal("a newer record was lost")
	}
	if _, ok := got[recordKey(testPrint, "fresh")]; !ok {
		t.Fatal("the new record is missing")
	}
	if _, ok := got[recordKey(testPrint, "n0")]; ok {
		t.Fatal("the oldest record was kept")
	}
}

func TestCorruptStatusFileIsSetAsideAndOnlyThreeKept(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, statusFile)
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(path, []byte(fmt.Sprintf("{broken %d", i)), 0o600); err != nil {
			t.Fatal(err)
		}
		r := Record{Fingerprint: testPrint, Name: fmt.Sprintf("n%d", i), State: StateStart, At: time.Now()}
		if err := writeRecord(home, r); err != nil {
			t.Fatal(err)
		}
		if got := ReadStatus(home); len(got) != 1 {
			t.Fatalf("round %d: %d records", i, len(got))
		}
	}
	aside, _ := filepath.Glob(path + ".bad.*")
	if len(aside) != keepAside {
		t.Fatalf("%d files set aside: %v", len(aside), aside)
	}
	var texts []string
	for _, f := range aside {
		data, _ := os.ReadFile(f)
		texts = append(texts, string(data))
	}
	if strings.Join(texts, "|") != "{broken 2|{broken 3|{broken 4" {
		t.Fatalf("kept %q: the newest three are wanted, none overwritten", texts)
	}
}

func TestExitCodePassedOnAndRecorded(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("exit7", nil)})
	if code, _, _ := run(home, "s", ""); code != 7 {
		t.Fatalf("exit %d", code)
	}
	rec, ok := Lookup(home, testPrint, "s")
	if !ok || rec.State != StateExit || rec.Code != 7 || rec.At.IsZero() {
		t.Fatalf("record %+v", rec)
	}
	if info, err := os.Stat(filepath.Join(home, statusFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("status file: %v %v", info, err)
	}
}

func TestStartRecordedWhileRunning(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("peek", map[string]string{"MCPRUN_PEEK": ""})})
	servers := map[string]any{"s": selfServer("peek", map[string]string{"MCPRUN_PEEK": filepath.Join(home, statusFile)})}
	data, _ := json.Marshal(map[string]any{"mcpServers": servers})
	if err := os.WriteFile(filepath.Join(home, "mcp", testPrint+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := run(home, "s", "")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var seen statusDoc
	if err := json.Unmarshal([]byte(stdout), &seen); err != nil {
		t.Fatalf("%v: %q", err, stdout)
	}
	rec := seen.Records[recordKey(testPrint, "s")]
	if rec.State != StateStart || rec.PID == 0 {
		t.Fatalf("what the server saw while running: %+v", rec)
	}
}

func TestCommandNotFound(t *testing.T) {
	home := newHome(t, map[string]any{"s": map[string]any{"command": "/nonexistent/arbor-test-server"}})
	code, _, stderr := run(home, "s", "")
	if code != 127 || !strings.Contains(stderr, "could not be started") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if rec, _ := Lookup(home, testPrint, "s"); rec.State != StateFailed {
		t.Fatalf("record %+v", rec)
	}
}

func TestSignalsForwarded(t *testing.T) {
	home := newHome(t, map[string]any{"s": selfServer("term", nil)})
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	sigs := make(chan os.Signal, 1)
	result := make(chan int, 1)
	go func() {
		var errOut bytes.Buffer
		result <- Run(Options{
			Home: home, Fingerprint: testPrint, Name: "s",
			Stdin: strings.NewReader(""), Stdout: w, Stderr: &errOut,
			Env: []string{"PATH=" + os.Getenv("PATH")}, Signals: sigs,
		})
		w.Close()
	}()
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil || line != "ready\n" {
		t.Fatalf("%q %v", line, err)
	}
	sigs <- syscall.SIGTERM
	select {
	case code := <-result:
		if code != 42 {
			t.Fatalf("exit %d, want the server's 42", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the signal was not forwarded")
	}
}

func TestStatusFileIsBounded(t *testing.T) {
	home := t.TempDir()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < maxRecords+40; i++ {
		r := Record{Fingerprint: testPrint, Name: fmt.Sprintf("s%d", i), State: StateStart, At: base.Add(time.Duration(i) * time.Second), Detail: strings.Repeat("x", 5000)}
		if err := writeRecord(home, r); err != nil {
			t.Fatal(err)
		}
	}
	got := ReadStatus(home)
	if len(got) != maxRecords {
		t.Fatalf("%d records", len(got))
	}
	if _, ok := got[recordKey(testPrint, "s0")]; ok {
		t.Fatal("the oldest record was kept")
	}
	if r := got[recordKey(testPrint, fmt.Sprintf("s%d", maxRecords+39))]; len([]rune(r.Detail)) != maxDetail {
		t.Fatalf("detail length %d", len([]rune(r.Detail)))
	}
	if info, _ := os.Stat(filepath.Join(home, statusFile)); info.Size() > 256<<10 {
		t.Fatalf("file is %d bytes", info.Size())
	}
	left, _ := filepath.Glob(filepath.Join(home, "*.tmp"))
	if len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
