package workspace

import "github.com/michaelnkr808/arbor/internal/programs"

func (r Role) withOnePermission() Role {
	if r.Permission != "" {
		r.SkipPermissions = false
	}
	return r
}

func (r Role) ModeStays(program string) string {
	k := programs.ByID(program)
	if r.Permission == "" || !k.Known() || k.Has(programs.PermissionModes) {
		return ""
	}
	return "its " + cleanOneLine(r.Permission, 20) + " mode reaches " + programs.With(programs.PermissionModes) + " only"
}

func (r Role) ModeElsewhere(program string) string {
	stays := r.ModeStays(program)
	if stays == "" {
		return ""
	}
	k := programs.ByID(program)
	return stays + "; on " + k.Name + ": " + k.OwnModeWords()
}

func settlePermission(file, old, text, key, value string) (changed, notice string, err error) {
	was, _ := parseRole(file, old)
	other := ""
	switch {
	case key == "permission" && (value != "" || was.Permission != ""):
		other = "skip_permissions"
	case key == "skip_permissions" && value == "true":
		other = "permission"
	default:
		return text, "", nil
	}
	changed, err = replaceHeaderLine(text, other, "")
	if err != nil || changed == text {
		return changed, "", err
	}
	return changed, "Saved " + key + ". Its " + other + " line went, as an identity has one answer (the old file is in backups/identities)", nil
}
