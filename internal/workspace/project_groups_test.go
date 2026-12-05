package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// groupRig is a home with a parent folder and projects inside it:
//
//	root/          parent
//	root/app       child of parent
//	root/app/core  child of app (two deep)
//	root/apps      a sibling whose name starts like app's: child of parent, not of app
func groupRig(t *testing.T) (*Workspace, string, map[string]Project) {
	t.Helper()
	w := Open(t.TempDir())
	root, err := CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ps := map[string]Project{}
	for _, rel := range []string{"", "app", "app/core", "apps"} {
		dir := filepath.Join(root, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p, err := w.AddProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		name := rel
		if name == "" {
			name = "parent"
		}
		name = filepath.Base(name)
		if err := w.RenameProject(p.ID, name); err != nil {
			t.Fatal(err)
		}
		p.Name = name
		ps[name] = p
	}
	return w, root, ps
}

func TestProjectParentsNestAndKeepToFolderBoundaries(t *testing.T) {
	w, _, ps := groupRig(t)
	all, err := w.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	parents := ProjectParents(all)
	want := map[string]string{
		ps["app"].ID:  ps["parent"].ID,
		ps["core"].ID: ps["app"].ID, // the nearest one, not the top
		ps["apps"].ID: ps["parent"].ID,
	}
	for id, p := range want {
		if parents[id] != p {
			t.Errorf("parent of %s is %q, want %q", id, parents[id], p)
		}
	}
	if len(parents) != len(want) {
		t.Errorf("parents %v, want only %v (Personal and the top project have none)", parents, want)
	}
}

func TestFamilyOfListsAncestorsNearestFirstAndChildren(t *testing.T) {
	w, _, ps := groupRig(t)
	f, err := w.FamilyOf(ps["core"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Ancestors) != 2 || f.Ancestors[0].ID != ps["app"].ID || f.Ancestors[1].ID != ps["parent"].ID {
		t.Errorf("ancestors of core: %v", f.Ancestors)
	}
	f, _ = w.FamilyOf(ps["parent"].ID)
	if len(f.Children) != 2 || f.Children[0].Name != "app" || f.Children[1].Name != "apps" {
		t.Errorf("children of parent: %v (core is a grandchild)", f.Children)
	}
	if f, _ := w.FamilyOf(PersonalID); len(f.Ancestors)+len(f.Children) != 0 {
		t.Errorf("Personal has a family: %v", f)
	}
}

func TestProjectParentsResolveSymlinksAndCapitals(t *testing.T) {
	root, err := CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(root, "inner")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere, err := CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(elsewhere, "link")
	if err := os.Symlink(inner, link); err != nil {
		t.Fatal(err)
	}
	// A list kept by hand (or by an older Arbor) with the child spelled
	// through a link: it is still inside root.
	got := ProjectParents([]Project{{ID: "top", Path: root}, {ID: "linked", Path: link}, personal})
	if got["linked"] != "top" {
		t.Errorf("a child reached through a symlink: parents %v", got)
	}
	if runtime.GOOS == "darwin" {
		got := ProjectParents([]Project{{ID: "top", Path: strings.ToUpper(root)}, {ID: "low", Path: inner}})
		if got["low"] != "top" {
			t.Errorf("on macOS capitals are ignored: parents %v", got)
		}
	}
}

func TestComposeBriefPromptForAProjectGroup(t *testing.T) {
	w, _, ps := groupRig(t)
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	compose := func(p Project, agent string) (string, bool) {
		t.Helper()
		path, changed, err := w.ComposeBriefPrompt(p.ID, agent, "")
		if err != nil {
			t.Fatal(err)
		}
		if !changed {
			return "", false
		}
		return read(path), true
	}
	// No lead anywhere: nothing is added.
	if _, changed := compose(ps["app"], "worker"); changed {
		t.Error("a child with no leads around it got a prompt")
	}
	// The parent has a lead, the child none: the child's agent gets only the parent's line.
	if err := w.SetProjectLead(ps["parent"].ID, "manager"); err != nil {
		t.Fatal(err)
	}
	text, changed := compose(ps["app"], "worker")
	if !changed || !strings.Contains(text, "sits inside parent") || !strings.Contains(text, w.BriefPath(ps["parent"].ID)) ||
		!strings.Contains(text, "read-only for you") || !strings.Contains(text, "parent's lead (manager)") {
		t.Errorf("child without a lead, parent with one:\n%s", text)
	}
	if strings.Contains(text, w.BriefPath(ps["app"].ID)) {
		t.Errorf("the child has no lead, but its own brief is named:\n%s", text)
	}
	// Both have a lead: the child's own lines first, then the parent's.
	if err := w.SetProjectLead(ps["app"].ID, "app-lead"); err != nil {
		t.Fatal(err)
	}
	text, _ = compose(ps["app"], "worker")
	own, up := strings.Index(text, w.BriefPath(ps["app"].ID)), strings.Index(text, w.BriefPath(ps["parent"].ID))
	if own < 0 || up < 0 || own > up {
		t.Errorf("both with leads: want the child's brief, then the parent's:\n%s", text)
	}
	// A child with a lead and a parent without one: only the child's lines.
	if err := w.ClearProjectLead(ps["parent"].ID); err != nil {
		t.Fatal(err)
	}
	text, _ = compose(ps["app"], "worker")
	if strings.Contains(text, "sits inside") || !strings.Contains(text, w.BriefPath(ps["app"].ID)) {
		t.Errorf("parent without a lead:\n%s", text)
	}
	if err := w.SetProjectLead(ps["parent"].ID, "manager"); err != nil {
		t.Fatal(err)
	}
	// Two levels: core's agent hears of app, then parent, nearest first.
	text, changed = compose(ps["core"], "deep")
	a, p := strings.Index(text, "sits inside app,"), strings.Index(text, "sits inside parent,")
	if !changed || a < 0 || p < 0 || a > p {
		t.Errorf("two-level chain: want app's line, then parent's:\n%s", text)
	}
	// The parent's lead hears of the projects inside it, with their briefs and leads.
	text, _ = compose(ps["parent"], "manager")
	for _, want := range []string{"own its brief", "read-only for you",
		"app: " + w.BriefPath(ps["app"].ID) + " (lead: app-lead)",
		"apps: " + w.BriefPath(ps["apps"].ID) + " (no lead yet)"} {
		if !strings.Contains(text, want) {
			t.Errorf("the parent's lead's prompt has no %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "core:") {
		t.Errorf("a grandchild is listed as the parent's child:\n%s", text)
	}
	// Another agent in the parent does not get the list.
	text, _ = compose(ps["parent"], "helper")
	if strings.Contains(text, "sit inside yours") {
		t.Errorf("a plain agent in the parent got the lead's list:\n%s", text)
	}
}
