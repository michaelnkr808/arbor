package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is editing one header field of a role from inside Arbor.
//
// The idea in plain words: the Identities page shows a role as a little form,
// and changing a row has to change exactly one line of the role file and
// nothing else. So the file is treated as text: find the line, swap it, leave
// the body and any key Arbor does not know alone. The new text is checked with
// the very same rules the loader uses, and if it would not load, nothing is
// written and the reason comes back in plain words. Before a good change is
// written, the old file is copied to <home>/backups/identities/, so a slip can
// be undone by copying it back.

// backupsKept is how many old copies of each role file are kept.
const backupsKept = 10

// backupClock tells the time for backup file names. A test replaces it.
var backupClock = time.Now

// backupStamp is the time part of a backup's name. The fixed width means the
// names sort by time when sorted as text.
const backupStamp = "20060102T150405.000000000"

// RoleFieldKeys are the header fields the form edits, in the order it shows them.
func RoleFieldKeys() []string { return slices.Clone(roleKeys) }

// RolePermissions are the permission modes a role may name.
func RolePermissions() []string { return slices.Clone(validPermissions) }

// BackupsDir is the folder the old copies of edited role files go to.
func (w *Workspace) BackupsDir() string { return filepath.Join(w.home, "backups", "identities") }

// SetRoleField changes one header field of a role file ("" removes an
// optional line) and saves the file. It refuses, with a reason written for the
// user, when the result would not load as a role. Only that one line changes,
// except that a permission mode and skip_permissions take each other's line
// out (settlePermission): the body and any other header line stay as they were. If the file is a
// symlink, the file it points to is the one written, so the link survives.
//
// Another program on an agent identity's backend line also moves its plain
// model and effort lines to the old program's own (model.PROGRAM). An agent
// identity's own lines for the program it is fixed to become its plain ones
// whenever its kind, backend, model or effort is saved (settleProgramLines).
//
// The notice is "" unless the save worked and there is more to say: values
// kept for the old program, or old backups that could not be tidied; that is
// never a failed save.
func (w *Workspace) SetRoleField(file, key, value string) (notice string, err error) {
	_, _, perProgram := programKey(key)
	if !slices.Contains(roleKeys, key) && key != WhenKey && key != ReplacesKey && !perProgram {
		return "", fmt.Errorf("%q is not an identity setting", key)
	}
	value = strings.TrimSpace(value)
	if strings.ContainsFunc(value, unicode.IsControl) {
		return "", errors.New("use plain text on one line")
	}
	if key == "name" && value == "" {
		return "", errors.New("name can't be empty")
	}
	return w.changeRole(file, key == "name", func(old string) (text, kept string, err error) {
		key := ownLineKey(file, old, key)
		if text, kept, err = settleProgramLines(file, old, key, value); err != nil {
			return "", "", err
		}
		if text, err = replaceHeaderLine(text, key, value); err != nil {
			return "", "", err
		}
		if key == "kind" {
			var note string
			if text, note, err = settleWhen(file, old, text, RoleKind(value)); err != nil {
				return "", "", err
			}
			kept = strings.TrimSpace(kept + note)
		}
		text, note, err := settlePermission(file, old, text, key, value)
		return text, strings.TrimSpace(kept + note), err
	})
}

func ownLineKey(file, text, key string) string {
	field, program, ok := programKey(key)
	if role, err := parseRole(file, text); ok && err == nil && role.Kind.startsAgents() && role.Backend == program {
		return field
	}
	return key
}

func (w *Workspace) changeRole(file string, rename bool, change func(old string) (text, kept string, err error)) (notice string, err error) {
	if file == "" || filepath.Base(file) != file || !strings.HasSuffix(file, ".md") {
		return "", fmt.Errorf("%q is not an identity file name", file)
	}
	// Follow a symlink first: the temp file and the rename must happen next to
	// the real file, or the link would be replaced by a plain file. A link
	// that leads outside Arbor's home is refused: Arbor writes only inside it.
	target, err := w.insideHome(file)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", file, err)
	}
	old, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", file, err)
	}
	text, kept, err := change(string(old))
	if err != nil {
		return "", err
	}
	if text == string(old) {
		return "", nil // nothing changed, so nothing to back up or write
	}
	// The same checks the loader makes.
	role, err := parseRole(file, text)
	if err != nil {
		return "", err
	}
	if err := w.resolveRolePrompt(&role); err != nil {
		return "", err
	}
	if err := w.checkNameFree(role); err != nil {
		return "", err
	}
	was, err := w.loadRole(file)
	renamed := rename && err == nil
	// Back up, then write, then tidy. Nothing is deleted unless the write worked.
	if err := w.backupRole(file, old); err != nil {
		return "", err
	}
	undo := func() {}
	if renamed {
		if undo, err = w.noteRename(was.Name, role.Name); err != nil {
			return "", err
		}
	}
	if err := writeFileAtomicMode(target, []byte(text), info.Mode().Perm()); err != nil {
		undo()
		return "", err
	}
	if err := pruneBackups(w.BackupsDir(), strings.TrimSuffix(file, ".md")); err != nil {
		return "Saved, but old backups could not be tidied: " + err.Error(), nil
	}
	return kept, nil
}

func settleProgramLines(file, text, key, value string) (changed, notice string, err error) {
	role, err := parseRole(file, text)
	if err != nil || !role.Kind.startsAgents() || !slices.Contains([]string{"kind", "backend", "model", "effort"}, key) {
		return text, "", nil
	}
	was, now := role.Backend, role.Backend
	if key == "backend" {
		if now = value; now == BackendAny {
			now = ""
		}
	}
	if now != "" && !slices.Contains(RoleBackends(), now) {
		return text, "", nil
	}
	on := role.withOwnLines()
	var moved []string
	for _, f := range []struct {
		key, plain, value string
		lines             map[string]string
		check             func(program, value string) string
	}{
		{"model", role.Model, on.Model, role.Models, CheckProgramModel},
		{"effort", role.Effort, on.Effort, role.Efforts, CheckProgramEffort},
	} {
		plain, own := f.value, map[string]string{was: "", now: ""}
		if was != now {
			plain = f.lines[now]
			if own[was] = f.value; was != "" && f.value != "" {
				if why := f.check(was, f.value); why != "" {
					return text, "", fmt.Errorf("the %s line %s can't be kept for %s (%s): clear the %s line first", f.key, f.plain, programs.ByID(was).Name, why, f.key)
				}
				moved = append(moved, f.key+" "+f.value)
			}
		}
		if text, err = replaceHeaderLine(text, f.key, plain); err != nil {
			return text, "", err
		}
		for program, v := range own {
			if program == "" {
				continue
			}
			if text, err = replaceHeaderLine(text, f.key+"."+program, v); err != nil {
				return text, "", err
			}
		}
	}
	if len(moved) > 0 {
		notice = "Saved backend. " + programs.ByID(was).Name + " keeps " + strings.Join(moved, " and ") + " for when you switch back"
	}
	return text, notice, nil
}

// insideHome returns the real path of a role file (links followed) and
// refuses it when that is outside Arbor's home.
func (w *Workspace) insideHome(file string) (string, error) {
	target, err := filepath.EvalSymlinks(w.RolePath(file))
	if err != nil {
		return "", fmt.Errorf("could not find %s: %w", file, err)
	}
	home, err := filepath.EvalSymlinks(w.home)
	if err != nil {
		return "", fmt.Errorf("could not resolve Arbor's home: %w", err)
	}
	rel, err := filepath.Rel(home, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("this identity is a link to %s, outside Arbor's home; press e to edit it in your editor", target)
	}
	return target, nil
}

// checkNameFree refuses a name another role file already has (the loader
// would refuse the second file).
func (w *Workspace) checkNameFree(role Role) error {
	others, _, err := w.LoadRoles()
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.File != role.File && strings.EqualFold(o.Name, role.Name) {
			return fmt.Errorf("the name %q is already used by %s", role.Name, o.File)
		}
	}
	return w.formerNameTaken(others, role.File, role.Name, role.File)
}

// replaceHeaderLine returns the file text with the "key: value" line set. A
// missing line is added at the end of the header; an empty value removes the
// line. Everything else, including line endings, is kept exactly.
func replaceHeaderLine(text, key, value string) (string, error) {
	bom := ""
	const byteOrderMark = "\xef\xbb\xbf" // some editors add one at the start
	if strings.HasPrefix(text, byteOrderMark) {
		bom, text = byteOrderMark, strings.TrimPrefix(text, byteOrderMark)
	}
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return "", errors.New("the file must start with a --- header line")
	}
	closing := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closing = i
			break
		}
	}
	if closing < 0 {
		return "", errors.New("the header is missing its closing --- line")
	}
	cr := ""
	if strings.HasSuffix(lines[0], "\r") {
		cr = "\r" // a file with Windows line endings keeps them
	}
	at := -1
	for i := 1; i < closing; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, _, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == key {
			at = i
			break
		}
	}
	var out []string
	switch {
	case at >= 0 && value == "":
		out = append(append(out, lines[:at]...), lines[at+1:]...)
	case at >= 0:
		out = slices.Clone(lines)
		out[at] = withValue(lines[at], value)
	case value == "":
		return bom + text, nil // already not there
	default:
		out = append(out, lines[:closing]...)
		out = append(out, key+": "+value+cr)
		out = append(out, lines[closing:]...)
	}
	return bom + strings.Join(out, "\n"), nil
}

func withValue(line, value string) string {
	head, rest, _ := strings.Cut(line, ":")
	old := strings.TrimSpace(rest)
	if old == "" {
		return head + ": " + value + strings.TrimLeft(rest, " \t")
	}
	before, after, _ := strings.Cut(rest, old)
	return head + ":" + before + value + after
}

// backupRole copies the previous text of a role file to the backups folder.
func (w *Workspace) backupRole(file string, old []byte) error {
	dir := w.BackupsDir()
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("could not make the backups folder: %w", err)
	}
	base := strings.TrimSuffix(file, ".md")
	name := base + "-" + backupClock().UTC().Format(backupStamp) + ".md"
	if err := writeFileAtomic(filepath.Join(dir, name), old); err != nil {
		return fmt.Errorf("could not back up %s first: %w", file, err)
	}
	return nil
}

// pruneBackups keeps the newest backupsKept copies of one role file.
func pruneBackups(dir, base string) error {
	// base-<stamp>.md, where the stamp is digits, so "a" does not match the
	// copies of a role called "a-b".
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(base) + `-\d{8}T\d{6}\.\d{9}\.md$`)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var mine []string
	for _, e := range entries {
		if pattern.MatchString(e.Name()) {
			mine = append(mine, e.Name())
		}
	}
	sort.Strings(mine) // oldest first
	for len(mine) > backupsKept {
		if err := os.Remove(filepath.Join(dir, mine[0])); err != nil {
			return err
		}
		mine = mine[1:]
	}
	return nil
}
