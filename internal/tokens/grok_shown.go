package tokens

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type GrokOpen struct {
	Session string `json:"session_id"`
	PID     int    `json:"pid"`
	Cwd     string `json:"cwd"`
}

type GrokLook struct {
	Screen string
	Title  string
}

const (
	grokPaneName  = "grok"
	grokPaneAfter = " - " + grokPaneName
	grokCellSep   = "│"
	grokDashboard = "[Dashboard]"
	grokNewAgent  = "+ New Agent"
	grokCut       = "…"
	grokExit      = "end Grok Build there with /exit, which prints the id to go on with"
	grokWayOut    = " (send a message in the session you started with /new, then try again, or " + grokExit + ")"
	grokBare      = "the top line of its screen shows no context figure beside " + grokDashboard + ", as before a session's first message (send it a message, then try again, or " + grokExit + ")"
)

var (
	grokPlace    = regexp.MustCompile(`^(\S+ )?(~|/|…|\.\.\./)\S*(\s|$)`)
	grokPosition = regexp.MustCompile(`^‹\s*\d+/\d+\s*›$`)
	grokContext  = regexp.MustCompile(`(?:^|\s)(\S+) / \d\S*$`)
	writtenCount = regexp.MustCompile(`^(\d+(?:\.\d+)?)([kM]?)$`)
)

func grokFolder(home string) string { return programs.ByID(programs.IDGrok).SettingsFolder(home) }

func GrokOpenFile(home string) string { return filepath.Join(grokFolder(home), "active_sessions.json") }

func grokSessionFile(home, id, name string) string {
	return filepath.Join(grokFolder(home), "agent-host", "sessions", id, name)
}

func grokMetaFile(home, id string) string { return grokSessionFile(home, id, "meta.json") }

func readGrokOpen(home string) ([]GrokOpen, error) {
	raw, err := os.ReadFile(GrokOpenFile(home))
	if err != nil {
		return nil, err
	}
	if len(raw) > grokUsageMax {
		return nil, errors.New("it is too large")
	}
	var open []GrokOpen
	return open, json.Unmarshal(raw, &open)
}

func GrokOpenIn(home string, runs func(pid int) bool) ([]GrokOpen, error) {
	open, err := readGrokOpen(home)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return slices.DeleteFunc(open, func(o GrokOpen) bool { return o.Session == "" || o.PID <= 1 || !runs(o.PID) }), err
}

func GrokShown(home, own string, runs func(pid int) bool, look func() (GrokLook, bool)) (id, why string) {
	open, err := readGrokOpen(home)
	if os.IsNotExist(err) {
		return own, ""
	}
	if err != nil {
		return "", "Grok Build's list of its open sessions (" + GrokOpenFile(home) + ") can't be read (try again in a moment)"
	}
	var ids []string
	for _, o := range open {
		if o.Session != "" && o.PID > 1 && runs(o.PID) && !slices.Contains(ids, o.Session) {
			ids = append(ids, o.Session)
		}
	}
	switch len(ids) {
	case 0:
		return "", "Grok Build's list of its open sessions names none for this agent's process (it has just started, or shows its welcome screen: send it a message)"
	case 1:
		return ids[0], ""
	}
	several := "Grok Build has " + strconv.Itoa(len(ids)) + " sessions open in it, and "
	var titled []grokTitled
	for _, id := range ids {
		title, ok := grokTitle(home, id)
		if !ok {
			return "", several + "the title of session " + id + " can't be read (try again in a moment)"
		}
		titled = append(titled, grokTitled{id: id, title: title})
	}
	seen, ok := look()
	if !ok {
		return "", several + "its screen can't be read (try again in a moment)"
	}
	if id, why = grokOnScreen(titled, seen); why != "" {
		return "", several + why
	}
	return id, ""
}

type grokTitled struct{ id, title string }

func grokTitle(home, id string) (string, bool) {
	if id != filepath.Base(id) || strings.HasPrefix(id, ".") {
		return "", false
	}
	raw, err := os.ReadFile(grokMetaFile(home, id))
	var meta struct {
		Session string `json:"sessionId"`
		Title   string `json:"title"`
	}
	if err != nil || len(raw) > grokUsageMax || json.Unmarshal(raw, &meta) != nil || meta.Session != id {
		return "", false
	}
	return grokWords(meta.Title), true
}

func grokWords(s string) string { return strings.Join(strings.Fields(s), " ") }

func grokOnScreen(open []grokTitled, seen GrokLook) (id, why string) {
	cells := grokCells(seen.Screen)
	name, used := grokCounted(cells)
	placed := slices.ContainsFunc(cells, grokPosition.MatchString)
	switch {
	case strings.HasPrefix(cells[0], grokNewAgent):
		return "", "it shows its dashboard, not a session" + grokWayOut
	case name == "" && placed:
		return "", "the top line of its screen shows no name" + grokWayOut
	case used == "" && !grokPlace.MatchString(cells[0]):
		return "", "the top line of its screen names none of them" + grokWayOut
	}
	whole := used != "" && slices.Contains(cells, grokDashboard)
	if whole && name != "" {
		switch ids := grokCalled(open, name); len(ids) {
		case 0:
			return "", "the top line of its screen names none of them" + grokWayOut
		case 1:
			return ids[0], ""
		}
		return "", grokTwins(name)
	}
	shows := strings.TrimLeftFunc(seen.Title, func(r rune) bool { return unicode.IsSpace(r) || r >= 0x2800 && r <= 0x28ff })
	if shows == grokPaneName {
		switch {
		case !whole && (used != "" || slices.Contains(cells, grokDashboard) || strings.Contains(cells[0], grokCut)):
			return "", grokBare
		case whole && used != "0":
			return "", "its pane's title names none of them for now (try again in a moment, or send it a message)"
		}
		return grokUntitled(open)
	}
	shows, named := strings.CutSuffix(strings.TrimPrefix(shows, "- "), grokPaneAfter)
	shows = grokWords(shows)
	switch ids := grokCalled(open, shows); {
	case !named || len(ids) == 0:
		return "", "neither the top line of its screen nor its pane's title names one of them" + grokWayOut
	case len(ids) > 1:
		return "", grokTwins(shows)
	case !whole:
		return "", grokBare
	case used == "0":
		return "", "its screen shows a new session with no message yet (send it a message, then try again)"
	default:
		return ids[0], ""
	}
}

func grokCells(screen string) []string {
	cells := strings.Split(grokTopLine(screen), grokCellSep)
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func GrokContextShown(screen string) string {
	cells := grokCells(screen)
	_, used := grokCounted(cells)
	if _, ok := ParseCount(used); !ok || !slices.Contains(cells, grokDashboard) {
		return ""
	}
	return used
}

func ParseCount(s string) (int, bool) {
	m := writtenCount.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	switch m[2] {
	case "k":
		n *= 1e3
	case "M":
		n *= 1e6
	}
	return int(math.Round(n)), n <= math.MaxInt32
}

func grokCounted(cells []string) (name, used string) {
	for i, c := range slices.Backward(cells) {
		m := grokContext.FindStringSubmatch(c)
		if m == nil {
			continue
		}
		if m[0] == c && i > 0 && grokPlace.MatchString(cells[i-1]) {
			i--
		}
		return grokWords(strings.Join(cells[:i], " "+grokCellSep+" ")), m[1]
	}
	return "", ""
}

func grokTopLine(screen string) string {
	for line := range strings.Lines(screen) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func grokTwins(name string) string {
	return "more than one of them is called " + strconv.Quote(name) + " (" + grokExit + ")"
}

func grokCalled(open []grokTitled, name string) []string {
	start, cut := strings.CutSuffix(name, grokCut)
	start = strings.TrimSpace(start)
	var ids []string
	for _, o := range open {
		if o.title != "" && (o.title == name || cut && start != "" && strings.HasPrefix(o.title, start)) {
			ids = append(ids, o.id)
		}
	}
	return ids
}

func grokUntitled(open []grokTitled) (id, why string) {
	for _, o := range open {
		switch {
		case o.title != "":
		case id != "":
			return "", "more than one of them has no title yet (send the one on its screen a message, then try again)"
		default:
			id = o.id
		}
	}
	if id == "" {
		return "", "its screen shows one with no title, which none of them is (try again in a moment)"
	}
	return id, ""
}
