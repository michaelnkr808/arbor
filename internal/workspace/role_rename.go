package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// RenameRole gives the role in file a new display name and moves it to
// roles/<newFile>. The caller cleans the name and makes the file name from it
// (the same slug rule as a new role). It refuses an empty name or one another
// role has (ignoring case, ErrRoleNameTaken) and never replaces a file
// (ErrRoleExists). The role's own text is kept; only its name: line changes.
//
// What points at the old name is kept working: every variant's variant_of
// line (matched ignoring case), and every agent started as the role, in any
// project, running or not, since the rename is remembered (noteRename) and
// FindRole finds the role by the name it had. The old
// generated prompt copy in roles/.prompts is removed (it is rebuilt under the
// new file name when the role starts). The list of built-in roles already
// offered (roles/.examples) names files, not roles, so a renamed built-in is
// not written again at the next start.
//
// Everything is written inside Arbor's home: a role that is a link
// leading outside it is refused.
func (w *Workspace) RenameRole(file, newFile, newName string) error {
	newName = strings.TrimSpace(newName)
	switch {
	case newName == "":
		return errors.New("the name can't be empty")
	case strings.ContainsFunc(newName, unicode.IsControl):
		return errors.New("use plain text on one line")
	}
	role, err := w.loadRole(file)
	if err != nil {
		return fmt.Errorf("%s can't be renamed: %w", file, err)
	}
	roles, _, err := w.LoadRoles()
	if err != nil {
		return err
	}
	for _, other := range roles {
		if other.File != file && strings.EqualFold(other.Name, newName) {
			return RoleNameError{Name: newName, By: other.Name, File: other.File}
		}
	}
	if err := w.formerNameTaken(roles, newFile, newName, file); err != nil {
		return err
	}
	target, err := w.insideHome(file)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(w.RolePath(newFile)); err == nil && newFile != file {
		return ErrRoleExists
	}
	old, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	text, err := replaceHeaderLine(string(old), "name", newName)
	if err != nil {
		return err
	}
	if err := w.backupRole(file, old); err != nil {
		return err
	}
	undo, err := w.noteRename(role.Name, newName)
	if err != nil {
		return err
	}
	if err := w.writeRenamed(target, file, newFile, text); err != nil {
		undo()
		return err
	}
	if err := w.repointVariants(roles, file, role.Name, newName); err != nil {
		return err
	}
	return nil
}

func (w *Workspace) writeRenamed(target, file, newFile, text string) error {
	if newFile != file {
		return w.moveRoleFile(target, file, newFile, text)
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	return writeFileAtomicMode(target, []byte(text), info.Mode().Perm())
}

// moveRoleFile writes text to roles/<newFile> (never over a file that is
// there) and then removes the old file and its prompt copy.
func (w *Workspace) moveRoleFile(target, file, newFile, text string) error {
	if filepath.Base(newFile) != newFile || !strings.HasSuffix(newFile, ".md") {
		return fmt.Errorf("%q is not an identity file name", newFile)
	}
	if err := w.ensureDirInsideHome(w.RolesDir()); err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	// O_EXCL makes the create fail if the file exists, so nothing is replaced.
	f, err := os.OpenFile(w.RolePath(newFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if errors.Is(err, os.ErrExist) {
		return ErrRoleExists
	}
	if err != nil {
		return fmt.Errorf("make %s: %w", newFile, err)
	}
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(w.RolePath(newFile))
		return fmt.Errorf("write %s: %w", newFile, werr)
	}
	if err := os.Remove(w.RolePath(file)); err != nil {
		_ = os.Remove(w.RolePath(newFile))
		return fmt.Errorf("remove the old file %s: %w", file, err)
	}
	_ = os.Remove(w.RolePromptCopy(file)) // usually there is no copy
	return nil
}

// repointVariants changes variant_of from the old name to the new one in every
// other role that named it.
func (w *Workspace) repointVariants(roles []Role, file, oldName, newName string) error {
	for _, r := range roles {
		if r.File == file || !strings.EqualFold(r.VariantOf, oldName) {
			continue
		}
		target, err := w.insideHome(r.File)
		if err != nil {
			return fmt.Errorf("variant %s: %w", r.File, err)
		}
		if err := w.rewriteHeaderLine(target, r.File, VariantOfKey, newName); err != nil {
			return fmt.Errorf("variant %s: %w", r.File, err)
		}
	}
	return nil
}

// rewriteHeaderLine sets one header line in the file at target, keeping
// everything else and the file's permissions. backupFile is the role file name
// that is backed up first.
func (w *Workspace) rewriteHeaderLine(target, backupFile, key, value string) error {
	old, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	text, err := replaceHeaderLine(string(old), key, value)
	if err != nil || text == string(old) {
		return err
	}
	if err := w.backupRole(backupFile, old); err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	return writeFileAtomicMode(target, []byte(text), info.Mode().Perm())
}
