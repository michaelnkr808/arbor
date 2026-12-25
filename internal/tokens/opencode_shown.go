package tokens

import (
	"slices"
	"strconv"
	"time"

	"github.com/michaelnkr808/arbor/internal/sqlread"
)

type OpenCodeScreen struct {
	Dir   string
	Own   string
	Title string
	Since time.Time
	Taken []string
	Past  []string
}

type openCodeRow struct {
	id, parent, title, dir string
	created                int64
	used, archived         bool
}

func OpenCodeShown(path string, s OpenCodeScreen) (id, why string) {
	shows, home := openCodePaneTitle(s.Title)
	if shows == "" && !home {
		return "", "OpenCode's title in its tmux pane names no session. If it has just started, wait a moment. If its titles are turned off, pick \"Enable terminal title\" in OpenCode's command list, and if tmux keeps programs from setting titles, run tmux set -g allow-set-title on"
	}
	rows, ok := openCodeRows(path)
	if !ok {
		return "", "OpenCode's list of its sessions, " + path + ", can't be read (if OpenCode keeps it elsewhere, start Arbor with the same XDG_DATA_HOME)"
	}
	if home {
		return openCodeUntitledShown(rows, s)
	}
	dir := cleanDir(s.Dir)
	var here, others []string
	taken := false
	for _, r := range rows {
		if shortOpenCodeTitle(r.title) != shows || r.archived && r.id != s.Own {
			continue
		}
		root := openCodeRoot(rows, r.id)
		switch {
		case slices.Contains(here, root) || slices.Contains(others, root):
		case root != s.Own && slices.Contains(s.Taken, root):
			taken = true
		case cleanDir(rows[root].dir) == dir:
			here = append(here, root)
		default:
			others = append(others, root)
		}
	}
	if len(here)+len(others) > 1 {
		now := func(ids []string) []string {
			return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id != s.Own && slices.Contains(s.Past, id) })
		}
		if h, o := now(here), now(others); len(h)+len(o) > 0 {
			here, others = h, o
		}
	}
	named := strconv.Quote(shows)
	switch {
	case len(here) == 1 && (here[0] == s.Own || len(others) == 0):
		return here[0], ""
	case len(here) == 0 && len(others) == 1 && others[0] == s.Own:
		return s.Own, ""
	case len(here)+len(others) > 1:
		return "", "its screen shows a session called " + named + ", and OpenCode has more than one of that name (rename one in OpenCode's session list, then try again)"
	case len(others) == 1:
		return "", "its screen shows the session " + named + ", which belongs to another folder, " + rows[others[0]].dir + " (open one of its own folder in its session list, then try again)"
	case taken:
		return "", "its screen shows the session " + named + ", which another agent's record has too (open its own again in its session list, then try again)"
	}
	return "", "its screen shows " + named + ", which is no session OpenCode has saved (open a session in its session list, then try again)"
}

func openCodeUntitledShown(rows map[string]openCodeRow, s OpenCodeScreen) (id, why string) {
	mine := rows[s.Own]
	switch {
	case !unnamedOpenCode(mine.title):
		return "", "its screen shows OpenCode's start screen or a session with no title yet, not its session " + strconv.Quote(shortOpenCodeTitle(mine.title)) + " (once the new session has a title, or the old one is open again, Arbor can tell)"
	case mine.used:
		return "", "its session has no title, and OpenCode's start screen looks the same to Arbor (give the session a title in OpenCode's session list, then try again)"
	}
	from := mine.created
	if !s.Since.IsZero() {
		from = max(from, s.Since.Truncate(time.Second).UnixMilli())
	}
	dir := cleanDir(s.Dir)
	for _, r := range rows {
		if r.id != s.Own && r.parent == "" && !r.archived && unnamedOpenCode(r.title) && r.created >= from && !slices.Contains(s.Taken, r.id) && cleanDir(r.dir) == dir {
			return "", "another session with no title yet began in its folder since it started (send it a message, and once its session has a title Arbor can tell)"
		}
	}
	return s.Own, ""
}

func openCodeRoot(rows map[string]openCodeRow, id string) string {
	for range len(rows) {
		up, ok := rows[rows[id].parent]
		if !ok {
			break
		}
		id = up.id
	}
	return id
}

func openCodeRows(path string) (rows map[string]openCodeRow, ok bool) {
	defer func() {
		if recover() != nil {
			rows, ok = nil, false
		}
	}()
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		rows, ok = map[string]openCodeRow{}, false
		t, err := db.Table("session_v2")
		if err != nil {
			return err
		}
		col := map[string]int{}
		for _, name := range []string{"id", "directory", "parent_id", "title", "time_created", "time_archived", "tokens_input", "tokens_output"} {
			if col[name] = t.Col(name); col[name] < 0 {
				return nil
			}
		}
		ok = true
		return t.Rows(false, func(r *sqlread.Row) bool {
			var s openCodeRow
			if s.id, _ = r.Text(col["id"]); s.id == "" {
				return true
			}
			s.parent, _ = r.Text(col["parent_id"])
			s.title, _ = r.Text(col["title"])
			s.dir, _ = r.Text(col["directory"])
			s.created, _ = r.Int(col["time_created"])
			in, _ := r.Int(col["tokens_input"])
			out, _ := r.Int(col["tokens_output"])
			s.used, s.archived = in+out > 0, !r.Null(col["time_archived"])
			rows[s.id] = s
			return true
		})
	})
	return rows, ok && err == nil
}
