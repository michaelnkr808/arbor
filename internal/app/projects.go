package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is about projects: how a folder is judged, and removing the
// project a window was started in. The overlay that lists
// the projects is in switcher.go, and the data itself (the list, each
// project's saved tree) lives in internal/workspace.

// OpenTree loads the saved tree at path, or starts a fresh tree with a root
// titled "Root" when there is no file yet. Every error names the file and
// says it was left untouched: this function only ever reads.
func OpenTree(path string) (*tree.Manager, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return tree.NewManager("Root"), nil
		}
		return nil, untouched(path, err)
	}
	state, err := tree.Load(path)
	if err != nil {
		return nil, untouched(path, err)
	}
	manager, err := tree.NewManagerFromState(state)
	if err != nil {
		return nil, untouched(path, err)
	}
	return manager, nil
}

// untouched wraps err with the file it is about.
func untouched(path string, err error) error {
	return fmt.Errorf("cannot open the saved session %s (the file was left untouched): %w", path, err)
}

// PersonalProject is the built-in project with no folder. It matches what the
// workspace package lists first.
func PersonalProject() workspace.Project {
	return workspace.Project{ID: workspace.PersonalID, Name: "Personal"}
}

// openHome tells the model which Arbor home it is using and the window's own
// project: the one it was started in, whose store each message locks first
// (New runs it). No project is "open" on screen.
func (m *Model) openHome(h Home) {
	m.ws = h.Workspace
	m.project = h.Project
	userHome := h.UserHome
	// Project paths are stored with symlinks resolved, so resolve the home
	// folder the same way once, here. Then "~" matches on every system.
	if resolved, err := workspace.CanonicalPath(userHome); err == nil {
		userHome = resolved
	}
	m.userHome = userHome
	m.loadUsage()
	m.logEvent("Project opened")
}

// SetSessionOverride records that Arbor was started with -session, which
// saves the window's own project to one explicit file.
func (m *Model) SetSessionOverride() { m.sessionOverride = true }

// AddNotice adds a note about startup to the status line. Unlike the one-off
// notice, it stays until the user has pressed a key.
func (m *Model) AddNotice(text string) {
	if m.startNotice != "" {
		text = m.startNotice + "; " + text
	}
	m.startNotice = text
}

// ProjectID is the id of the window's own project, or "" without one.
func (m *Model) ProjectID() string { return m.project.ID }

// projectName is the window's own project's name.
func (m *Model) projectName() string { return m.project.Name }

// IsHomeOrRoot reports whether path is the user's home folder or the root
// folder "/". Arbor opens Personal there instead of a project. Folders are
// compared with os.SameFile, not by spelling, because the same folder can be
// written several ways (on macOS /users/me and /Users/me are one folder).
func IsHomeOrRoot(path, userHome string) bool {
	return sameFile(path, userHome) || sameFile(path, "/")
}

// sameFile reports whether two paths are the same existing folder or file.
func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// insideGitDir reports whether any part of the path is a ".git" folder. The
// path is resolved first, so a link into a .git folder is caught too.
func insideGitDir(path string) bool {
	if resolved, err := workspace.CanonicalPath(path); err == nil {
		path = resolved
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".git" {
			return true
		}
	}
	return false
}

// insideFolder reports whether path is root or lies below it. Both are
// resolved first, so links and different spellings of one folder match.
func insideFolder(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	if resolved, err := workspace.CanonicalPath(path); err == nil {
		path = resolved
	}
	if resolved, err := workspace.CanonicalPath(root); err == nil {
		root = resolved
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// FolderRefusal explains, in plain words, why a folder can't be a project, or
// returns "" when it can. Home and "/" are refused (Personal is for those),
// and so is anything inside a .git folder.
func FolderRefusal(path, userHome string) string {
	switch {
	case sameFile(path, userHome):
		return "That is your home folder. Use Personal for things that are not about one folder."
	case sameFile(path, "/"):
		return "That is the top-level folder of the computer, which is too big to be a project."
	case insideGitDir(path):
		return "That is inside a .git folder, which is git's own data, not a project."
	}
	return ""
}

// removeProject takes a project off the list (its data stays on disk). Any
// project but Personal may go, the one this window was started in too: that
// one is only the store each message locks first (model.go), so the window's
// own project becomes Personal before it goes (rehomeTo). Nothing on screen
// changes for it, since no project is "open".
func (m *Model) removeProject(p workspace.Project) error {
	own := p.ID == m.project.ID
	if why := m.ownBusyElsewhere(p); why != "" {
		return errors.New(why)
	}
	if own {
		if err := m.rehomeTo(PersonalProject()); err != nil {
			return err
		}
	}
	if err := m.ws.RemoveProject(p.ID); err != nil {
		if own { // still listed: it stays the window's own project, as before
			if back := m.rehomeTo(p); back != nil {
				return fmt.Errorf("%w (and %s could not be made this window's project again: %v)", err, p.Name, back)
			}
		}
		return err
	}
	m.agents.ForgetProject(p.ID) // off the list at once, not only after the next poll
	return nil
}

// ownBusyElsewhere says why the window's own project can't be removed now,
// "" when it can (or p is another project). While another window holds its
// lock, or results of this window wait to be recorded in it, removing it
// would leave those results with no project to be recorded in: they are kept
// for the window's own project only (projectlock.go drainWaiting).
func (m *Model) ownBusyElsewhere(p workspace.Project) string {
	if p.ID != m.project.ID {
		return ""
	}
	waiting := false
	for _, w := range m.hold.waiting {
		waiting = waiting || w.project == p.ID
	}
	if m.hold.elsewhere || m.hold.missed || waiting {
		return "Another Arbor window is changing " + p.Name + ", or this window still has changes to record in it, so it can't be removed now; try again in a moment"
	}
	return ""
}

// rehomeTo makes p the window's own project (Personal, when the one it was
// started in is removed). The steps are ordered so a failure leaves
// everything as it was: save the current tree (unless another window holds
// it, when nothing of this window's could have changed), find p's store, and
// only then change the model. Inside the handling of a
// message the old project's lock is given back and Personal's taken for the
// rest of it (one project's lock at a time); when it can't be had, the rest
// of the message runs as held elsewhere.
func (m *Model) rehomeTo(p workspace.Project) error {
	if p.ID == m.project.ID {
		return nil
	}
	if !m.hold.elsewhere {
		if err := m.saveTree(); err != nil {
			return fmt.Errorf("could not save %s first: %w", m.project.Name, err)
		}
	}
	next := m.stores[p.ID]
	if next == nil || next.bad != nil {
		next = m.loadStore(p)
		if next.bad != nil {
			return fmt.Errorf("could not read %s's records: %w", p.Name, next.bad)
		}
		m.stores[p.ID] = next
	} else if _, _, err := freshOf(next); err != nil {
		return untouched(next.savePath, err)
	}
	handling := m.hold.lock != nil || m.hold.elsewhere
	m.unlockOpen()
	m.hold.elsewhere, m.hold.missed, m.hold.why = false, false, nil
	next.proj = p
	m.project = p
	m.projectStore = next
	next.missed, next.why = false, nil
	if handling {
		m.hold.elsewhere = !m.lockOpen(projectLockWait)
	} else {
		m.refreshTree()
	}
	m.saveNotice = ""
	m.pointCursorAt(m.tree.State().ActiveNodeID)
	return nil
}
