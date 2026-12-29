package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrRoleExists is returned by CreateRole when the file is already there.
var ErrRoleExists = errors.New("identity file already exists")

// CreateRole makes roles/<file> from the template for the kind, with the given
// display name. It never replaces an existing file (ErrRoleExists) and refuses a
// name that finds another role (ErrRoleNameTaken). Identities'
// n and the c picker's "New agent..." both make roles through this one
// function, so a new role is the same whichever way it is made. The caller
// cleans the name and makes the file name from it. A roles folder that is a
// link outside Arbor's home is refused.
func (w *Workspace) CreateRole(file, name string, kind RoleKind) error {
	return w.createRoleFile(file, name, RoleTemplate(name, kind))
}

func (w *Workspace) createRoleFile(file, name, text string) error {
	if err := w.ensureDirInsideHome(w.RolesDir()); err != nil {
		return err
	}
	if _, err := os.Lstat(w.RolePath(file)); err == nil {
		return ErrRoleExists
	}
	if err := w.newNameTaken(file, name); err != nil {
		return err
	}
	// O_EXCL makes the create fail if the file exists, so nothing is replaced.
	f, err := os.OpenFile(w.RolePath(file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return ErrRoleExists
	}
	if err != nil {
		return fmt.Errorf("make %s: %w", file, err)
	}
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("write %s: %w", file, werr)
	}
	return nil
}

// ErrRoleNameTaken is what CreateRole, CreateRoleVariant and RenameRole refuse
// with when another role already has the name (two roles may not share a name,
// ignoring case); a RoleNameError or FormerNameError says which.
var ErrRoleNameTaken = errors.New("an identity already has that name")

// CreateRoleVariant makes roles/<file> as a variant of the role in srcFile: the
// same header (kind, backend, model, effort, permission, skip_permissions and
// prompt_file, whichever the source has) under the new name. A source with a
// prompt_file gets one placeholder line as its body, so the variant shares the
// base prompt and adds its own lines (see CombinePrompt). A source whose prompt
// is its body gets a copy of that body, since there is no shared file to
// build on. It never replaces a file (ErrRoleExists) and refuses a name another
// role has (ErrRoleNameTaken). The caller cleans the name and makes the file
// name from it.
func (w *Workspace) CreateRoleVariant(srcFile, file, name string) error {
	src, err := w.loadRole(srcFile)
	if err != nil {
		return fmt.Errorf("%s can't be used as a base: %w", srcFile, err)
	}
	if err := w.newNameTaken(file, name); err != nil {
		return err
	}
	data, err := os.ReadFile(w.RolePath(srcFile))
	if err != nil {
		return fmt.Errorf("read %s: %w", srcFile, err)
	}
	header, _, err := splitHeader(string(data))
	if err != nil {
		return err
	}
	body := src.Prompt
	if src.PromptFile != "" {
		body = RoleVariantPlaceholder
	}
	if err := w.ensureDirInsideHome(w.RolesDir()); err != nil {
		return err
	}
	// O_EXCL makes the create fail if the file exists, so nothing is replaced.
	f, err := os.OpenFile(w.RolePath(file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return ErrRoleExists
	}
	if err != nil {
		return fmt.Errorf("make %s: %w", file, err)
	}
	_, werr := f.WriteString(variantText(header, name, src.Name, body))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("write %s: %w", file, werr)
	}
	return nil
}

// variantText builds a variant's file: the new name, a variant_of line naming
// the role it was made from, the source's other header lines (comments, blank
// lines and the source's own variant_of and replaces: own are left behind),
// then the body.
func variantText(header []string, name, parent, body string) string {
	var b strings.Builder
	b.WriteString("---\nname: " + name + "\n" + VariantOfKey + ": " + parent + "\n")
	for _, line := range header {
		line = strings.TrimSpace(line)
		key, value, _ := strings.Cut(line, ":")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if line == "" || strings.HasPrefix(line, "#") || key == "name" || key == VariantOfKey || key == ReplacesKey && value != ReplacesOff {
			continue
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("---\n" + body + "\n")
	return b.String()
}

// ensureDirInsideHome makes dir (and parents) and refuses it when, with links
// followed, it is outside Arbor's home. Arbor writes only inside its home, so
// a roles/ folder that is a link elsewhere is refused. Nothing is
// created through such a link: the folder already exists, so MkdirAll adds
// nothing, and this check runs before any file is made.
func (w *Workspace) ensureDirInsideHome(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("make the folder %s: %w", dir, err)
	}
	return w.checkDirInsideHome(dir)
}

// checkDirInsideHome refuses an existing dir that, with links followed, is
// outside Arbor's home. A folder that does not exist yet passes: it will be
// made inside the home. It creates nothing, so callers that react to the
// folder existing (the first-run examples) are not disturbed.
func (w *Workspace) checkDirInsideHome(dir string) error {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not resolve %s: %w", dir, err)
	}
	home, err := filepath.EvalSymlinks(w.home)
	if err != nil {
		return fmt.Errorf("could not resolve Arbor's home: %w", err)
	}
	rel, err := filepath.Rel(home, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("the folder %s is a link to %s, outside Arbor's home; Arbor writes only inside its home", dir, real)
	}
	return nil
}
