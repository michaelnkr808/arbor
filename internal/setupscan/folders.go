package setupscan

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Limits on reading a transcript: only its first part is read, since the
// folder is written near the top (within the first few dozen lines).
const (
	transcriptHeadBytes = 1 << 20
	transcriptHeadLines = 400
)

// worktreesPart is where Claude Code keeps the worktrees of a repository.
var worktreesPart = string(filepath.Separator) + filepath.Join(".claude", "worktrees") + string(filepath.Separator)

// scanTranscripts counts every transcript changed in the last RecentDays
// under the folder it was made in.
func scanTranscripts(sys System, folders map[string]*Folder, projects []string, r *Report) {
	root := filepath.Join(sys.ClaudeDir, "projects")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		r.Problems = append(r.Problems, "Could not read Claude Code's conversations folder ("+err.Error()+"), so no recent folders are listed.")
		return
	}
	cutoff := sys.Now().Add(-RecentDays * 24 * time.Hour)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, d.Name()))
		if err != nil {
			continue
		}
		for _, e := range files {
			if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			info, err := e.Info()
			if err != nil || info.ModTime().Before(cutoff) {
				continue
			}
			r.Transcripts++
			cwd := transcriptCwd(filepath.Join(root, d.Name(), e.Name()))
			if cwd == "" {
				r.Unread++
				continue
			}
			folder, viaWorktree, likeIn := projectFolder(cwd, sys.UserHome, projects)
			f := folders[folder]
			if f == nil {
				f = &Folder{Path: folder}
				folders[folder] = f
			}
			f.LikeOthersIn = likeIn
			f.Conversations++
			if viaWorktree {
				f.Worktrees++
			}
			if info.ModTime().After(f.LastUsed) {
				f.LastUsed = info.ModTime()
			}
		}
	}
}

// transcriptCwd is the folder a transcript was made in: the first cwd field
// in its first lines, "" when there is none. The file is opened without
// following a link or waiting on a pipe, and only its head is read.
func transcriptCwd(path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	rd := bufio.NewReader(io.LimitReader(f, transcriptHeadBytes))
	for i := 0; i < transcriptHeadLines; i++ {
		line, err := rd.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"cwd"`)) {
			var rec struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(line, &rec) == nil && filepath.IsAbs(rec.Cwd) {
				return filepath.Clean(rec.Cwd)
			}
		}
		if err != nil {
			return ""
		}
	}
	return ""
}

// projectFolder is the folder that would be the project of work done in
// cwd, in its symlink-free spelling: one project per repository, so
//   - a Claude Code worktree (<repo>/.claude/worktrees/<x>) and any linked
//     git worktree (its .git file points into <repo>/.git/worktrees) is its
//     repository (viaWorktree),
//   - a folder inside a git repository is the repository's top folder, except
//     when the user already keeps subfolders of that repository as Arbor
//     projects (projects: the existing projects' folders): then it is the
//     repository's top-level subfolder it sits in, beside those projects, and
//     likeIn names the repository,
//   - any other folder is itself.
//
// A repository at the home folder (dotfiles) or above it does not count: the
// home folder is never a project, and folders below it are their own.
func projectFolder(cwd, home string, projects []string) (folder string, viaWorktree bool, likeIn string) {
	cwd = canonical(cwd)
	if i := strings.Index(cwd, worktreesPart); i > 0 {
		return canonical(cwd[:i]), true, ""
	}
	root := gitRoot(cwd, home)
	if root == "" {
		return cwd, false, ""
	}
	if repo := linkedWorktreeRepo(root); repo != "" {
		return canonical(repo), true, ""
	}
	if cwd != root && hasSubfolderProject(root, projects) {
		rel, err := filepath.Rel(root, cwd)
		if err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			top, _, _ := strings.Cut(rel, string(filepath.Separator))
			return filepath.Join(root, top), false, root
		}
	}
	return root, false, ""
}

// hasSubfolderProject reports whether an existing project's folder lies
// strictly inside root: the user keeps parts of that repository as projects
// of their own.
func hasSubfolderProject(root string, projects []string) bool {
	for _, p := range projects {
		if p != root && inside(p, root) {
			return true
		}
	}
	return false
}

// projectFolders are the canonical folders of the Arbor projects there are.
func projectFolders(ws *workspace.Workspace) []string {
	list, err := ws.ListProjects()
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range list {
		if p.Path != "" {
			out = append(out, canonical(p.Path))
		}
	}
	return out
}

// gitRoot is the top folder of the git repository dir is in (the nearest
// folder at or above dir with a .git entry), "" when there is none. The walk
// stops below home: a repository at the home folder or above it is not
// taken (a dotfiles repository would make every folder look like one).
func gitRoot(dir, home string) string {
	home = canonical(home)
	underHome := home != "" && inside(dir, home) && dir != home
	for d := dir; ; d = filepath.Dir(d) {
		if underHome && (d == home || !inside(d, home)) {
			return ""
		}
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			if d == home || filepath.Dir(d) == d {
				return ""
			}
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// linkedWorktreeRepo is the repository of a linked git worktree at dir (its
// .git is a file "gitdir: <repo>/.git/worktrees/<name>"), "" otherwise.
func linkedWorktreeRepo(dir string) string {
	path := filepath.Join(dir, ".git")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<10 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(data), "\n")
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:")
	if !ok {
		return ""
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	marker := string(filepath.Separator) + filepath.Join(".git", "worktrees") + string(filepath.Separator)
	if i := strings.Index(filepath.Clean(gitdir)+string(filepath.Separator), marker); i > 0 {
		return filepath.Clean(gitdir)[:i]
	}
	return ""
}

// canonical is a folder's symlink-free spelling, or the folder as it is when
// that can't be read (it no longer exists, say).
func canonical(dir string) string {
	if c, err := workspace.CanonicalPath(dir); err == nil {
		return c
	}
	return dir
}

// TempFolders are the folders whose contents are throwaway: this computer's
// temporary folders. A folder below one is listed unticked.
func TempFolders() []string {
	list := []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders", os.TempDir()}
	for i, d := range list {
		list[i] = canonical(d)
	}
	return list
}

// inside reports whether path is folder or below it.
func inside(path, folder string) bool {
	if folder == "" || path == "" {
		return false
	}
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, string(filepath.Separator))+string(filepath.Separator))
}

// foldNested merges a listed folder that is not in a git repository into
// another listed folder that contains it (the outermost one that could be a
// project), so no project would sit inside another. A git repository is
// never folded: it is a project of its own wherever it is. A folder that is
// gone, the home folder, "/" or any folder that can't be a project takes
// nothing in (a conversation once run in "/" must not swallow every folder).
func foldNested(folders map[string]*Folder, home string) {
	home = canonical(home)
	paths := make([]string, 0, len(folders))
	for p := range folders {
		paths = append(paths, p)
	}
	sort.Strings(paths) // a folder sorts before everything inside it
	canTake := map[string]bool{}
	for _, p := range paths {
		info, err := os.Stat(p)
		canTake[p] = err == nil && info.IsDir() && p != home && workspace.FolderRefusal(p, home) == ""
	}
	for _, p := range paths {
		f := folders[p]
		if gitRoot(p, home) != "" {
			continue
		}
		for _, outer := range paths {
			o := folders[outer]
			if outer == p || o == nil || !canTake[outer] || !inside(p, outer) {
				continue
			}
			o.Conversations += f.Conversations
			o.Worktrees += f.Worktrees
			o.Running += f.Running
			if f.LastUsed.After(o.LastUsed) {
				o.LastUsed = f.LastUsed
			}
			delete(folders, p)
			break
		}
	}
}

// sortFolders decides each folder: left out (gone, the home folder, already
// a project), or listed, ticked or not.
func sortFolders(sys System, ws *workspace.Workspace, folders map[string]*Folder, r *Report) []Folder {
	foldNested(folders, sys.UserHome)
	var temps []string
	for _, t := range sys.TempDirs {
		temps = append(temps, canonical(t))
	}
	var out []Folder
	for _, f := range folders {
		info, err := os.Stat(f.Path)
		switch {
		case err != nil || !info.IsDir():
			r.Gone++
			continue
		case workspace.FolderRefusal(f.Path, sys.UserHome) != "",
			inside(f.Path, canonical(sys.ClaudeDir)), sys.ArborHome != "" && inside(f.Path, canonical(sys.ArborHome)):
			r.LeftOut++
			continue
		}
		if _, ok, _ := ws.ProjectFor(f.Path); ok {
			r.AlreadyProjects++
			continue
		}
		f.Git = gitRoot(f.Path, sys.UserHome) != ""
		temp := false
		for _, t := range temps {
			temp = temp || inside(f.Path, t)
		}
		switch {
		case temp:
			f.Why = "a temporary folder"
		case !f.Git:
			f.Why = "not a git repository"
		default:
			f.Tick = true
		}
		if info, err := os.Lstat(filepath.Join(f.Path, ".arbor", "session.json")); err == nil && info.Mode().IsRegular() {
			f.ImportsOldSession = true
		}
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Tick != b.Tick:
			return a.Tick
		case a.Running != b.Running:
			return a.Running > b.Running
		case !a.LastUsed.Equal(b.LastUsed):
			return a.LastUsed.After(b.LastUsed)
		}
		return a.Path < b.Path
	})
	return out
}
