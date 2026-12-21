package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ocParent = "ses_0mNAf4wUvYcnSABl0QWj1jFsIh"
	ocFork   = "ses_d7b41ccfbffewgYaUzQ9FqgBN7"
	ocCopy   = "ses_Copy0f0penCodeSessi0nAbcde"
)

const ocForkExport = `{"info":{"id":"ses_d7b41ccfbffewgYaUzQ9FqgBN7","fork":{"sessionID":"ses_0mNAf4wUvYcnSABl0QWj1jFsIh","boundary":{"type":"through","messageID":"msg_1"}},"title":"made up (fork #1)","location":{"directory":"/somewhere"}},"messages":[{"id":"msg_f_1","type":"user","text":"PARENT-QUESTION"},{"id":"msg_f_2","type":"assistant","content":[{"type":"text","text":"PARENT-ANSWER"}]}]}`

type ocStand struct {
	log, imported, dir string
}

func openCodeForkDesk(t *testing.T, fail string) (*Desk, string, string, ocStand) {
	t.Helper()
	d, log, stand := openCodeDesk(t)
	tmp := t.TempDir()
	s := ocStand{log: filepath.Join(tmp, "oc.log"), imported: filepath.Join(tmp, "imported.json"), dir: t.TempDir()}
	export := filepath.Join(tmp, "export.json")
	if err := os.WriteFile(export, []byte(ocForkExport), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
echo "$(pwd -P)|$*" >> "$OC_LOG"
case "$1 $2" in
"api --standalone") case "$OC_FAIL" in
  fork) exit 1 ;;
  forkmade) echo made > "$OC_MADE"; echo "timed out" >&2; exit 1 ;;
  noid) echo made > "$OC_MADE"; echo '{"data":{}}' ;;
  *) echo '{"data":{"id":"'"$OC_FORK"'"}}' ;;
  esac ;;
"session list") if [ -s "$OC_MADE" ]; then echo '[{"id":"'"$OC_FORK"'","created":'"$(date +%s)"'000},{"id":"'"$OC_PARENT"'","created":1}]'; else echo '[]'; fi ;;
"session export") [ "$OC_FAIL" = export ] && { echo "Session not found" >&2; exit 1; }; [ "$OC_FAIL" = slowexport ] && exec sleep 5; cat "$OC_EXPORT" ;;
"session delete") [ "$OC_FAIL" = delete ] && exit 1; [ "$OC_FAIL" = delcopy ] && [ "$4" = "$OC_NEW" ] && exit 1; echo "Session $4 deleted" ;;
"session import") [ "$OC_FAIL" = import ] && { echo "Session already exists"; exit 0; }; cp "$6" "$OC_IMPORTED"; echo "Imported session: $OC_NEW" ;;
esac
`
	if err := os.WriteFile(stand, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OC_LOG", s.log)
	t.Setenv("OC_IMPORTED", s.imported)
	t.Setenv("OC_EXPORT", export)
	t.Setenv("OC_FORK", ocFork)
	t.Setenv("OC_NEW", ocCopy)
	t.Setenv("OC_FAIL", fail)
	t.Setenv("OC_MADE", filepath.Join(tmp, "made"))
	t.Setenv("OC_PARENT", ocParent)
	return d, log, stand, s
}

func ocRuns(t *testing.T, s ocStand) []string {
	t.Helper()
	data, err := os.ReadFile(s.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func branchOptions(dir string) StartOptions {
	return StartOptions{Program: ProgramOpenCode, Name: "oc-b", Dir: dir, SessionID: ocCopy, Fork: &ForkOptions{From: ocParent, Instruction: "try the other way"}}
}

func hasNewSession(t *testing.T, log string) bool {
	t.Helper()
	for _, c := range calls(t, log) {
		if len(c) > 0 && c[0] == "new-session" {
			return true
		}
	}
	return false
}

func TestAnOpenCodeBranchStartsInACopyOfTheParentsSessionMadeByOpenCode(t *testing.T) {
	d, log, stand, s := openCodeForkDesk(t, "")
	st, err := d.StartRecorded(context.Background(), branchOptions(s.dir))
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := filepath.EvalSymlinks(s.dir)
	runs := ocRuns(t, s)
	want := []string{
		dir + "|api --standalone session.fork --param sessionID=" + ocParent + " -d {}",
		dir + "|session export --standalone " + ocFork,
		dir + "|session delete --standalone " + ocFork,
		dir + "|session import --standalone --directory " + s.dir + " ",
	}
	if len(runs) != len(want) {
		t.Fatalf("OpenCode ran %q", runs)
	}
	for i := range want {
		if !strings.HasPrefix(runs[i], want[i]) {
			t.Errorf("run %d = %q, want %q", i, runs[i], want[i])
		}
	}
	var copied struct {
		Info     map[string]any   `json:"info"`
		Messages []map[string]any `json:"messages"`
	}
	data, err := os.ReadFile(s.imported)
	if err != nil || json.Unmarshal(data, &copied) != nil {
		t.Fatalf("imported %q: %v", data, err)
	}
	if copied.Info["id"] != ocCopy || copied.Info["fork"] != nil || copied.Info["title"] != "made up (fork #1)" {
		t.Errorf("imported session %+v", copied.Info)
	}
	if len(copied.Messages) != 2 || copied.Messages[0]["id"] != "msg_f_1" || copied.Messages[1]["id"] != "msg_f_2" {
		t.Errorf("imported messages %+v", copied.Messages)
	}
	if tail := ocTail(t, log, 6); strings.Join(tail, " ") != stand+" --standalone --session "+ocCopy+" --prompt try the other way" {
		t.Errorf("args end %q", tail)
	}
	if st.SessionID != ocCopy {
		t.Errorf("started %+v", st)
	}
	left, _ := filepath.Glob(filepath.Join(d.OpenCodeConfigDir, ".copy-*"))
	if len(left) != 0 {
		t.Errorf("the copy file was left: %q", left)
	}
}

func TestAnOpenCodeBranchWhoseCopyFailsStartsNothing(t *testing.T) {
	for _, step := range []string{"fork", "export", "delete", "import"} {
		t.Run(step, func(t *testing.T) {
			d, log, _, s := openCodeForkDesk(t, step)
			_, err := d.StartRecorded(context.Background(), branchOptions(s.dir))
			if err == nil || !StartedNothing(err) {
				t.Fatalf("err %v", err)
			}
			if hasNewSession(t, log) {
				t.Error("an agent was started on a failed copy")
			}
			runs := strings.Join(ocRuns(t, s), "\n")
			if step != "fork" && !strings.Contains(runs, "session delete --standalone "+ocFork) {
				t.Errorf("the fork was not deleted: %q", runs)
			}
			if step != "import" && strings.Contains(runs, "session import") {
				t.Errorf("a copy was imported after %s failed: %q", step, runs)
			}
		})
	}
}

func TestAnOpenCodeBranchNeedsSessionIDsOfArbors(t *testing.T) {
	for name, o := range map[string]StartOptions{
		"parent":   {Program: ProgramOpenCode, Name: "oc-b", SessionID: ocCopy, Fork: &ForkOptions{From: "conv-a", Instruction: "go"}},
		"no new":   {Program: ProgramOpenCode, Name: "oc-b", Fork: &ForkOptions{From: ocParent, Instruction: "go"}},
		"a resume": {Program: ProgramOpenCode, Name: "oc-b", Resume: ocCopy, Fork: &ForkOptions{From: ocParent, Instruction: "go"}},
	} {
		d, log, _, s := openCodeForkDesk(t, "")
		o.Dir = s.dir
		if _, err := d.StartRecorded(context.Background(), o); err == nil {
			t.Errorf("%s: started", name)
		}
		if runs := ocRuns(t, s); len(runs) != 0 || hasNewSession(t, log) {
			t.Errorf("%s: OpenCode ran %q", name, runs)
		}
	}
}

func TestAnOpenCodeBranchMayCarryItsIdentitysPromptFile(t *testing.T) {
	d, log, _, s := openCodeForkDesk(t, "")
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := branchOptions(s.dir)
	o.PromptFile, o.Model = prompt, "opencode/big-pickle"
	if _, err := d.StartRecorded(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(newSession(t, log), " ")
	if !strings.Contains(args, "OPENCODE_CONFIG=") {
		t.Fatalf("no settings file: %q", args)
	}
	path := ""
	for _, a := range newSession(t, log) {
		if v, ok := strings.CutPrefix(a, "OPENCODE_CONFIG="); ok {
			path = v
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), prompt) || !strings.Contains(string(data), "opencode/big-pickle") {
		t.Errorf("settings %q: %v", data, err)
	}
}
