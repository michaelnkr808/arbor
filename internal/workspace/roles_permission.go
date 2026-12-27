package workspace

func (r Role) withOnePermission() Role {
	if r.Permission != "" {
		r.SkipPermissions = false
	}
	return r
}
