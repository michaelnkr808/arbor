package codexcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheComputerUseHelperIsMatchedAsCodexMatchesIt(t *testing.T) {
	for program, want := range map[string]bool{
		helperPath: true,
		"/x/SkyComputerUseClient.app//Contents/./MacOS/SkyComputerUseClient": true,
		"SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient":       true,
		"/x/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient/":   true,
		"/x/bin/SkyComputerUseClient":                                        false,
		"/x/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient2":   false,
		"/x/skycomputeruseclient.app/Contents/MacOS/SkyComputerUseClient":    false,
		"/x/SkyComputerUseClient.app/Contents/../MacOS/SkyComputerUseClient": false,
		"C:\\tools\\Codex-Computer-Use.EXE. ":                                true,
		"/x/codex-computer-use-arm64.exe":                                    true,
		"/x/codex-computer-use":                                              false,
		"notify-send":                                                        false,
		"/x/codex-computer-uſe.exe":                                          false,
		"/x/CODEX-COMPUTER-USE.EXE":                                          true,
		"/x/codex-computer-use.exKe":                                         false,
		"/x/codex-computer-use.ex":                                           false,
		"/x/sub\\codex-computer-use-ARM64.exe . .":                           true,
		"/x/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient.":   false,
		"/x/SkyComputerUseClient.app/Contents/MacOS/skycomputeruseclient":    false,
	} {
		if got := IsComputerUseHelper(program); got != want {
			t.Errorf("%q: %v, want %v", program, got, want)
		}
	}
	if !HelperLine([]string{helperPath, "turn-ended"}) || HelperLine([]string{helperPath}) || HelperLine([]string{helperPath, "turn-started"}) {
		t.Error("HelperLine")
	}
}

func TestTheVersionDecidesHowCodexRunsTheHelper(t *testing.T) {
	for text, want := range map[string]NotifyWay{
		"codex-cli 0.166.0\n":         NotifyPlain,
		"codex-cli 0.174.0\n":         NotifyPlain,
		"codex-cli 0.9.12":            NotifyPlain,
		"codex-cli 0.174.1\n":         NotifyUnknown,
		"codex-cli 0.174.99\n":        NotifyUnknown,
		"codex-cli 0.175.0\n":         NotifyChain,
		"codex-cli 0.177.4\n":         NotifyChain,
		"codex-cli 1.0.0\n":           NotifyChain,
		"codex-cli 0.0.0\n":           NotifyUnknown,
		"codex-cli 0.176.0-alpha.3\n": NotifyUnknown,
		"codex-cli 0.166.0\nmore\n":   NotifyUnknown,
		"codex 0.166.0\n":             NotifyUnknown,
		" codex-cli 0.166.0\n":        NotifyUnknown,
		"codex-cli 0.166.0\r\n":       NotifyUnknown,
		"codex-cli 00.166.0\n":        NotifyUnknown,
		"codex-cli 0.1666666666.0\n":  NotifyUnknown,
		"":                            NotifyUnknown,
	} {
		if got := notifyWayOfVersion(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// standInCodex is a stand-in codex binary whose --version prints text and
// adds a line to a file each time it runs.
func standInCodex(t *testing.T, text string) (program, runs string) {
	t.Helper()
	dir := t.TempDir()
	program, runs = filepath.Join(dir, "codex"), filepath.Join(dir, "runs")
	script := "#!/bin/sh\necho run >> '" + runs + "'\n[ \"$1\" = --version ] && printf '" + text + "'\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, runs
}

func runsOf(t *testing.T, runs string) int {
	t.Helper()
	b, _ := os.ReadFile(runs)
	return strings.Count(string(b), "run")
}

func TestNotifyWayOfAsksTheBinaryOnceWhileItStaysTheSame(t *testing.T) {
	for text, want := range map[string]NotifyWay{
		"codex-cli 0.166.0\\n": NotifyPlain,
		"codex-cli 0.175.0\\n": NotifyChain,
		"codex-cli 0.174.5\\n": NotifyUnknown,
	} {
		program, runs := standInCodex(t, text)
		for range 3 {
			if got := NotifyWayOf(program); got != want {
				t.Errorf("%q: %v, want %v", text, got, want)
			}
		}
		if n := runsOf(t, runs); n != 1 {
			t.Errorf("%q: ran %d times", text, n)
		}
	}
	program, runs := standInCodex(t, "codex-cli 0.166.0\\n")
	NotifyWayOf(program)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(program, later, later); err != nil {
		t.Fatal(err)
	}
	NotifyWayOf(program)
	if n := runsOf(t, runs); n != 2 {
		t.Errorf("a changed binary was asked %d times in all", n)
	}
}

func TestNotifyWayOfIsUnknownForABinaryThatCanNotAnswer(t *testing.T) {
	dir := t.TempDir()
	fails := filepath.Join(dir, "fails")
	slow := filepath.Join(dir, "slow")
	loud := filepath.Join(dir, "loud")
	for path, script := range map[string]string{
		fails: "#!/bin/sh\necho 'codex-cli 0.166.0'\nexit 1\n",
		slow:  "#!/bin/sh\nsleep 5\necho 'codex-cli 0.166.0'\n",
		loud:  "#!/bin/sh\nhead -c 100000 /dev/zero\n",
	} {
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	was := VersionTimeout
	VersionTimeout = 300 * time.Millisecond
	t.Cleanup(func() { VersionTimeout = was })
	began := time.Now()
	for _, program := range []string{fails, slow, loud, filepath.Join(dir, "missing"), "codex", dir} {
		if got := NotifyWayOf(program); got != NotifyUnknown {
			t.Errorf("%s: %v", program, got)
		}
	}
	if took := time.Since(began); took > 4*time.Second {
		t.Errorf("took %v", took)
	}
}
