package setupscan

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The checklist's numbered lines. The idea in plain words: everything setup
// can do is one numbered line with a tick box, in the order the checklist
// prints them: the folders that would become projects, then the running
// sessions that can be brought in, then the moves that still wait for their
// session to end (ticked: untick one to cancel it). A number flips its box;
// y does what is ticked.

// ItemKind says what a numbered line stands for.
type ItemKind int

const (
	ItemFolder  ItemKind = iota // a folder that would become a project
	ItemSession                 // a running session that can be brought in
	ItemPending                 // a move that waits for its session to end
)

// Item is one numbered line of the checklist.
type Item struct {
	Kind    ItemKind
	Folder  Folder
	Session Session
	Pending Move
	Tick    bool
}

// Items are the checklist's numbered lines, in the order Write prints them.
// A session starts unticked: nothing happens to one the user leaves alone.
func Items(r Report) []Item {
	var out []Item
	for _, f := range r.Folders {
		out = append(out, Item{Kind: ItemFolder, Folder: f, Tick: f.Tick})
	}
	for _, s := range r.Sessions {
		if Tickable(s) {
			out = append(out, Item{Kind: ItemSession, Session: s})
		}
	}
	for _, m := range r.Pending {
		out = append(out, Item{Kind: ItemPending, Pending: m, Tick: true})
	}
	return out
}

// Tickable reports whether a session gets a numbered line: one setup can
// take over or move in, that no pending move waits for already.
func Tickable(s Session) bool {
	return (s.Action == AdoptInPlace || s.Action == MoveWhenQuit) && !s.Waiting
}

// Choice is what the user ticked.
type Choice struct {
	Folders []string  // folders to add as projects
	Adopt   []Session // sessions to take over where they run
	Move    []Session // sessions to move in when they end
	Cancel  []Move    // pending moves to cancel
}

// Empty reports whether y would do nothing.
func (c Choice) Empty() bool {
	return len(c.Folders)+len(c.Adopt)+len(c.Move)+len(c.Cancel) == 0
}

// ChooseAll asks which lines to tick: a number ticks or unticks that line
// (several at once: "1 3"), y does what is ticked, q (or the end of the
// input) quits. Nothing is written either way.
func ChooseAll(in *bufio.Reader, out io.Writer, items []Item, home string) (Choice, bool) {
	ticks := make([]bool, len(items))
	onlyFolders := true
	for i, it := range items {
		ticks[i] = it.Tick
		onlyFolders = onlyFolders && it.Kind == ItemFolder
	}
	p := func(format string, a ...any) { fmt.Fprintf(out, format+"\n", a...) }
	p("")
	if onlyFolders {
		p("Type a folder's number to tick or untick it (several: \"1 3\"), y to add the ticked folders, q to quit without changing anything.")
	} else {
		p("Type a number to tick or untick that line (several: \"1 3\"), y to do what is ticked, q to quit without changing anything.")
	}
	for {
		fmt.Fprint(out, "> ")
		line, err := in.ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		if answer == "" && err != nil {
			p("")
			return Choice{}, false // the input ended: quit
		}
		switch answer {
		case "y", "yes":
			var c Choice
			for i, it := range items {
				switch {
				case it.Kind == ItemFolder && ticks[i]:
					c.Folders = append(c.Folders, it.Folder.Path)
				case it.Kind == ItemSession && ticks[i] && it.Session.Action == AdoptInPlace:
					c.Adopt = append(c.Adopt, it.Session)
				case it.Kind == ItemSession && ticks[i]:
					c.Move = append(c.Move, it.Session)
				case it.Kind == ItemPending && !ticks[i]:
					c.Cancel = append(c.Cancel, it.Pending)
				}
			}
			return c, true
		case "q", "quit", "n", "no":
			return Choice{}, false
		case "":
			continue
		}
		var nums []int
		for _, word := range strings.FieldsFunc(answer, func(r rune) bool { return r == ' ' || r == ',' }) {
			n, convErr := strconv.Atoi(word)
			if convErr != nil || n < 1 || n > len(items) {
				nums = nil
				break
			}
			nums = append(nums, n)
		}
		if len(nums) == 0 {
			if onlyFolders {
				p("Type a number from 1 to %d, y to add the ticked folders, or q to quit.", len(items))
			} else {
				p("Type a number from 1 to %d, y to do what is ticked, or q to quit.", len(items))
			}
			continue
		}
		for _, n := range nums {
			ticks[n-1] = !ticks[n-1]
		}
		for i, it := range items {
			p("  %2d %s %s", i+1, Box(ticks[i]), itemLine(it, home))
		}
		p("  %s", nowWords(items, ticks, onlyFolders))
	}
}

// Choose is ChooseAll for a list of folders only: the folders to add.
func Choose(in *bufio.Reader, out io.Writer, folders []Folder, home string) (paths []string, accepted bool) {
	items := make([]Item, len(folders))
	for i, f := range folders {
		items[i] = Item{Kind: ItemFolder, Folder: f, Tick: f.Tick}
	}
	c, ok := ChooseAll(in, out, items, home)
	return c.Folders, ok
}

// itemLine is a numbered line's text after its box.
func itemLine(it Item, home string) string {
	switch it.Kind {
	case ItemFolder:
		return Tilde(it.Folder.Path, home)
	case ItemSession:
		return sessionHead(it.Session, home) + ": " + shortAction(it.Session.Action)
	case ItemPending:
		return MoveLabel(it.Pending, home) + ": waits to move in (untick to cancel)"
	}
	return ""
}

// shortAction is what ticking a session does, in a few words.
func shortAction(a Action) string {
	switch a {
	case AdoptInPlace:
		return "taken over where it runs"
	case MoveWhenQuit:
		return "moves in when you quit it"
	case NothingToDo, CannotMove:
	}
	return ""
}

// nowWords says what y would do with the ticks as they are now.
func nowWords(items []Item, ticks []bool, onlyFolders bool) string {
	folders, sessions, cancels := 0, 0, 0
	for i, it := range items {
		switch {
		case it.Kind == ItemFolder && ticks[i]:
			folders++
		case it.Kind == ItemSession && ticks[i]:
			sessions++
		case it.Kind == ItemPending && !ticks[i]:
			cancels++
		}
	}
	if onlyFolders {
		switch folders {
		case 0:
			return "Now no folder is ticked: y would add nothing."
		case 1:
			return "Now 1 folder is ticked: y adds it."
		}
		return fmt.Sprintf("Now %d folders are ticked: y adds them.", folders)
	}
	var parts []string
	if folders > 0 {
		parts = append(parts, "adds "+plural(folders, "folder", "folders"))
	}
	if sessions > 0 {
		parts = append(parts, "brings in "+plural(sessions, "session", "sessions"))
	}
	if cancels > 0 {
		parts = append(parts, "cancels "+plural(cancels, "waiting move", "waiting moves"))
	}
	if len(parts) == 0 {
		return "Now y would change nothing."
	}
	return "Now y " + strings.Join(parts, ", ") + "."
}
