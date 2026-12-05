package workspace

import "strings"

// This file nests variants under the role they were made from, for the
// Identities page and the c picker.

// RoleSlot is one role's place in the nested list: where it is in the roles
// slice, how deep it sits, and whether variants hang under it.
type RoleSlot struct {
	Index       int  // position in the roles slice
	Depth       int  // 0 for a top-level role, 1 for a variant of it, and so on
	Parent      int  // the Index of the role this one hangs under, or -1
	HasChildren bool // some variant hangs under this role
}

// ArrangeRoles puts the roles in the order the lists show them: each role,
// then its variants right below it (a variant of a variant below that). A
// variant whose variant_of names no role, or only itself or a loop of roles,
// is listed as a normal top-level role. Order within a level is the order of
// the slice.
func ArrangeRoles(roles []Role) []RoleSlot {
	parent := make([]int, len(roles))
	for i, r := range roles {
		parent[i] = variantParent(roles, i, r)
	}
	// A loop (A made from B, B made from A) has no top: cut it by listing the
	// roles in it on their own.
	for i := range roles {
		at := i
		for steps := 0; at >= 0 && steps <= len(roles); steps++ {
			at = parent[at]
			if at == i {
				parent[i] = -1
				break
			}
		}
	}
	has := make([]bool, len(roles))
	for _, p := range parent {
		if p >= 0 {
			has[p] = true
		}
	}
	var out []RoleSlot
	var add func(i, depth int)
	add = func(i, depth int) {
		out = append(out, RoleSlot{Index: i, Depth: depth, Parent: parent[i], HasChildren: has[i]})
		for j := range roles {
			if parent[j] == i {
				add(j, depth+1)
			}
		}
	}
	for i := range roles {
		if parent[i] < 0 {
			add(i, 0)
		}
	}
	return out
}

// variantParent is the index of the role roles[i] hangs under, or -1.
func variantParent(roles []Role, i int, r Role) int {
	if r.VariantOf != "" {
		for j, other := range roles {
			if j != i && strings.EqualFold(other.Name, r.VariantOf) {
				return j
			}
		}
		return -1 // a missing parent: listed on its own
	}
	return legacyVariantParent(roles, i, r)
}

// legacyVariantParent finds the parent of a variant made before the
// variant_of line existed. Such a variant has the base's prompt_file plus
// lines of its own, so it is taken for a variant when exactly one role of the
// same kind has the same prompt_file, no lines of its own and no variant_of.
// Nothing is written to the file. A variant of a role whose prompt is its body
// has no shared file to recognise it by, so it stays top-level.
func legacyVariantParent(roles []Role, i int, r Role) int {
	if r.PromptFile == "" || r.Prompt == "" {
		return -1
	}
	found := -1
	for j, other := range roles {
		if j == i || other.Kind != r.Kind || other.PromptFile != r.PromptFile || other.Prompt != "" || other.VariantOf != "" {
			continue
		}
		if found >= 0 {
			return -1 // two bases: not clear which one
		}
		found = j
	}
	return found
}
