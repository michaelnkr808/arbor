package tmuxdesk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mailDesk(t *testing.T) (*Desk, string) {
	t.Helper()
	old := MailRoot
	MailRoot = filepath.Join(t.TempDir(), "mail-drop")
	t.Cleanup(func() { MailRoot = old })
	return New(), MailRoot
}

func codexConfig(t *testing.T, text string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if text == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestACodexStartGetsItsOwnMailFolderAndKeepsThePersonsWritableRoots(t *testing.T) {
	codexConfig(t, "[sandbox_workspace_write]\nwritable_roots = [\"/their/root\", \"relative\"]\n")
	d, root := mailDesk(t)
	o := d.withMail(StartOptions{Program: ProgramCodex, Dir: t.TempDir(), Sandbox: "workspace-write"}, "cx")
	dir := filepath.Join(root, "cx")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("mail folder: %v %v", info, err)
	}
	args := strings.Join(startArgs("cx", "/bin/codex", o), " ")
	for _, want := range []string{"ARBOR_AGENT=cx", "ARBOR_MAIL_DIR=" + dir, `default_permissions="arbor_worktree"`, `permissions.arbor_worktree.extends=":workspace"`, `"` + dir + `"="write"`, `"/their/root"="write"`} {
		if !strings.Contains(args, want) {
			t.Errorf("no %q in %s", want, args)
		}
	}
	if strings.Contains(args, "relative") {
		t.Errorf("a relative root was passed: %s", args)
	}
}

func TestACodexStartLeavesTheSandboxAloneWhenArborCantAddTheFolderSafely(t *testing.T) {
	for _, c := range []struct {
		name, config, sandbox string
		skip                  bool
	}{
		{"own permissions profile", "default_permissions = \"mine\"\n", "workspace-write", false},
		{"network on", "[sandbox_workspace_write]\nnetwork_access = true\n", "workspace-write", false},
		{"tmp left out", "[sandbox_workspace_write]\nexclude_slash_tmp = true\n", "workspace-write", false},
		{"unreadable config", "not = [toml", "workspace-write", false},
		{"read-only", "", "read-only", false},
		{"full access", "", "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			codexConfig(t, c.config)
			d, root := mailDesk(t)
			o := d.withMail(StartOptions{Program: ProgramCodex, Dir: t.TempDir(), Sandbox: c.sandbox, SkipPermissions: c.skip}, "cx")
			args := strings.Join(startArgs("cx", "/bin/codex", o), " ")
			if !strings.Contains(args, "ARBOR_MAIL_DIR="+filepath.Join(root, "cx")) {
				t.Errorf("no mail folder named: %s", args)
			}
			if strings.Contains(args, "default_permissions") || strings.Contains(args, "arbor_worktree") {
				t.Errorf("the sandbox was changed: %s", args)
			}
		})
	}
}

func TestOnlyCodexStartsGetAMailFolder(t *testing.T) {
	codexConfig(t, "")
	d, root := mailDesk(t)
	for _, p := range []string{ProgramClaude, ProgramOpenCode} {
		o := d.withMail(StartOptions{Program: p, Dir: t.TempDir()}, "ag")
		if args := strings.Join(startArgs("ag", "/bin/prog", o), " "); strings.Contains(args, "ARBOR_MAIL_DIR") || strings.Contains(args, "ARBOR_AGENT") {
			t.Errorf("%s: %s", p, args)
		}
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("a mail folder was made: %v", err)
	}
	MailRoot = ""
	o := New().withMail(StartOptions{Program: ProgramCodex, Dir: t.TempDir(), Sandbox: "workspace-write"}, "cx")
	if args := strings.Join(startArgs("cx", "/bin/codex", o), " "); strings.Contains(args, "ARBOR_MAIL_DIR") || strings.Contains(args, "arbor_worktree") {
		t.Errorf("a desk with no mail root: %s", args)
	}
}

func TestTheMailFolderIsEmptiedWhenAnAgentStartsUnderItsName(t *testing.T) {
	codexConfig(t, "")
	d, root := mailDesk(t)
	dir := filepath.Join(root, "cx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0123456789abcdef.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.withMail(StartOptions{Program: ProgramCodex, Dir: t.TempDir(), Sandbox: "workspace-write"}, "cx")
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
}

func TestEveryCodexLayerArborCantReadLeavesTheSandboxAlone(t *testing.T) {
	codexConfig(t, "")
	_, root := mailDesk(t)
	dir := t.TempDir()
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(filepath.Join(dir, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".codex", "config.toml"), []byte("model = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := (&Desk{}).withMail(StartOptions{Program: ProgramCodex, Dir: sub, Sandbox: "workspace-write"}, "cx")
	if args := strings.Join(startArgs("cx", "/bin/codex", o), " "); strings.Contains(args, "arbor_worktree") || !strings.Contains(args, filepath.Join(root, "cx")) {
		t.Errorf("a project layer: %s", args)
	}
	for _, text := range []string{"profile = \"night\"\n", "[profiles.night]\nmodel = \"x\"\n"} {
		codexConfig(t, text)
		o := (&Desk{}).withMail(StartOptions{Program: ProgramCodex, Dir: t.TempDir(), Sandbox: "workspace-write"}, "cx")
		if args := strings.Join(startArgs("cx", "/bin/codex", o), " "); strings.Contains(args, "arbor_worktree") {
			t.Errorf("%q: %s", text, args)
		}
	}
	codexConfig(t, "")
	managed := filepath.Join(os.Getenv("CODEX_HOME"), "managed_config.toml")
	if err := os.WriteFile(managed, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	o = (&Desk{}).withMail(StartOptions{Program: ProgramCodex, Dir: t.TempDir(), Sandbox: "workspace-write"}, "cx")
	if args := strings.Join(startArgs("cx", "/bin/codex", o), " "); strings.Contains(args, "arbor_worktree") {
		t.Errorf("a managed config: %s", args)
	}
}

func TestAWorktreeStartFollowsThePersonsSandboxToo(t *testing.T) {
	_, worktree, _ := gitRepoWithWorktree(t, "p")
	codexConfig(t, "[sandbox_workspace_write]\nwritable_roots = [\"/their/root\"]\n")
	o := StartOptions{Program: ProgramCodex, Dir: worktree, Sandbox: "workspace-write"}
	if args := strings.Join(startArgs("cx", "/bin/codex", o), " "); !strings.Contains(args, `"/their/root"="write"`) {
		t.Errorf("their root was dropped: %s", args)
	}
	codexConfig(t, "[sandbox_workspace_write]\nnetwork_access = true\n")
	args := startArgs("cx", "/bin/codex", o)
	if j := strings.Join(args, " "); strings.Contains(j, "arbor_worktree") || !strings.Contains(j, "workspace-write") {
		t.Errorf("their network was dropped: %s", j)
	}
}

func TestThePickersCommandLineMatchesTheRealCodexStart(t *testing.T) {
	_, worktree, _ := gitRepoWithWorktree(t, "p")
	for _, c := range []struct {
		name, config string
		mail, wt     bool
	}{
		{"mail, folder", "", true, false},
		{"mail, worktree", "", true, true},
		{"no mail, folder", "", false, false},
		{"no mail, worktree", "", false, true},
		{"own sandbox, folder", "[sandbox_workspace_write]\nnetwork_access = true\n", true, false},
		{"own sandbox, worktree", "default_permissions = \"mine\"\n", true, true},
		{"project layer, folder", "project", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			project := c.config == "project"
			if project {
				c.config = ""
			}
			codexConfig(t, c.config)
			mailDesk(t)
			if !c.mail {
				MailRoot = ""
			}
			dir := t.TempDir()
			if c.wt {
				dir = worktree
			}
			if project {
				if err := os.MkdirAll(filepath.Join(dir, ".codex"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".codex", "config.toml"), []byte("model = \"x\"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			o := StartOptions{Program: "codex", Name: "c1", Dir: dir, Model: "m", Sandbox: "workspace-write"}
			shown, real := PickerProgramWords(o, c.wt), codexWords(t, o)
			var realHead []string
			for _, w := range real {
				if strings.HasPrefix(w, "ARBOR_") {
					continue
				}
				realHead = append(realHead, w)
			}
			last := shown[len(shown)-1]
			if strings.HasSuffix(last, "={…}") {
				if len(realHead) == 0 || !strings.HasPrefix(realHead[len(realHead)-1], codexFilesystemKey+"={") {
					t.Fatalf("shown a profile the start has not:\nshown %q\nreal %q", shown, real)
				}
				shown, realHead = shown[:len(shown)-1], realHead[:len(realHead)-1]
			}
			if strings.Join(shown[1:], " ") != strings.Join(realHead, " ") {
				t.Errorf("shown %q\nreal %q", shown, real)
			}
		})
	}
}
