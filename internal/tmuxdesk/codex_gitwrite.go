package tmuxdesk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const codexGitProfile = "arbor_worktree"

const gitAskTimeout = 5 * time.Second

func codexGitWords(k programs.Kind, o StartOptions) []string {
	return codexProfileWords(k, o, "")
}

func codexProfileFor(o StartOptions, worktree, mail bool) bool {
	if !startKind(o.Program).IsCodex() || o.Sandbox != "workspace-write" || o.SkipPermissions || !worktree && !mail {
		return false
	}
	_, own := codexSandboxOf(o)
	return !own
}

func codexProfileWords(k programs.Kind, o StartOptions, mail string) []string {
	if !k.IsCodex() || o.Dir == "" || o.Sandbox != "workspace-write" || o.SkipPermissions {
		return nil
	}
	var write, read []string
	if gitDir, common := worktreeGitDirs(o.Dir); gitDir != "" {
		write = []string{gitDir, filepath.Join(common, "objects"), filepath.Join(common, "refs"), filepath.Join(common, "logs"), filepath.Join(common, "packed-refs"), filepath.Join(common, "packed-refs.lock")}
		read = []string{filepath.Join(gitDir, "commondir"), filepath.Join(gitDir, "gitdir"), filepath.Join(gitDir, "config.worktree")}
	}
	if mail != "" {
		write = append(write, mail)
	}
	if !codexProfileFor(o, len(read) > 0, mail != "") {
		return nil
	}
	roots, _ := codexSandboxOf(o)
	write = append(write, roots...)
	var entries []string
	for _, group := range []struct {
		paths  []string
		access string
	}{{write, "write"}, {read, "read"}} {
		for _, p := range group.paths {
			q, ok := tomlString(p)
			if !ok {
				return nil
			}
			entries = append(entries, q+"="+strconv.Quote(group.access))
		}
	}
	return append(codexProfileHead(), "-c", tmuxSafe(codexFilesystemKey+"={"+strings.Join(entries, ",")+"}"))
}

const codexFilesystemKey = "permissions." + codexGitProfile + ".filesystem"

func codexProfileHead() []string {
	return []string{
		"-c", "sandbox_mode=" + strconv.Quote("workspace-write"),
		"-c", "default_permissions=" + strconv.Quote(codexGitProfile),
		"-c", "permissions." + codexGitProfile + ".extends=" + strconv.Quote(":workspace"),
	}
}

func WorktreeProgramWords(o StartOptions) []string {
	return PickerProgramWords(o, true)
}

func PickerProgramWords(o StartOptions, worktree bool) []string {
	if !codexProfileFor(o, worktree, mailOn()) {
		return ProgramWords(o)
	}
	o.Sandbox = ""
	words := ProgramWords(o)
	return append(append(words, codexProfileHead()...), "-c", codexFilesystemKey+"={…}")
}

func tomlString(s string) (string, bool) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			return "", false
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), true
}

func worktreeGitDirs(dir string) (gitDir, common string) {
	ctx, cancel := context.WithTimeout(context.Background(), gitAskTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	cmd.Env = gitCleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return "", ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 {
		return "", ""
	}
	gitDir, common = resolvedDir(lines[0]), resolvedDir(lines[1])
	if gitDir == "" || common == "" || gitDir == common || !filepath.IsAbs(gitDir) || !filepath.IsAbs(common) {
		return "", ""
	}
	return gitDir, common
}

func resolvedDir(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return filepath.Clean(p)
}

func gitCleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_NAMESPACE", "GIT_PREFIX":
			continue
		}
		env = append(env, kv)
	}
	return env
}
