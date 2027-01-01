package tokens

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/sqlread"
)

const (
	maxOpenCodeMessages = 20000
	maxOpenCodeFolders  = 256
	maxOpenCodeSilent   = 400
)

type Spent struct {
	In, Out, Reasoning, CacheRead, CacheWrite int
	Cost                                      float64
}

func (s Spent) Text() string {
	if s.In <= 0 && s.Out <= 0 && s.CacheRead <= 0 && s.CacheWrite <= 0 {
		return ""
	}
	parts := []string{Count(s.In) + " in", Count(s.Out) + " out"}
	if s.Reasoning > 0 {
		parts = append(parts, Count(s.Reasoning)+" reasoning")
	}
	if s.CacheRead > 0 {
		parts = append(parts, Count(s.CacheRead)+" read from cache")
	}
	if s.CacheWrite > 0 {
		parts = append(parts, Count(s.CacheWrite)+" written to cache")
	}
	if s.Cost > 0 {
		parts = append(parts, "$"+strconv.FormatFloat(s.Cost, 'f', 2, 64))
	}
	return strings.Join(parts, " · ")
}

func OpenCodeDB(home string) string {
	own := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if _, err := os.Stat(own); err != nil {
		if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
			if moved := filepath.Join(d, "opencode", "opencode.db"); moved != own {
				if _, err := os.Stat(moved); err == nil {
					return moved
				}
			}
		}
	}
	return own
}

type openCodeTokens struct {
	Input     int `json:"input"`
	Output    int `json:"output"`
	Reasoning int `json:"reasoning"`
	Cache     struct {
		Read  int `json:"read"`
		Write int `json:"write"`
	} `json:"cache"`
}

func (t openCodeTokens) sum() int {
	return t.Input + t.Output + t.Reasoning + t.Cache.Read + t.Cache.Write
}

type openCodeModel struct {
	ID       string `json:"id"`
	Provider string `json:"providerID"`
}

func (m openCodeModel) name() string {
	if m.ID == "" {
		return ""
	}
	if m.Provider == "" {
		return m.ID
	}
	return m.Provider + "/" + m.ID
}

type openCodeMessage struct {
	replied bool
	Tokens  *openCodeTokens `json:"tokens"`
	Model   openCodeModel   `json:"model"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Time struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

func (m openCodeMessage) text() string {
	var parts []string
	for _, c := range m.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (m openCodeMessage) at() time.Time {
	at := m.Time.Completed
	if at <= 0 {
		at = m.Time.Created
	}
	if at <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(at)
}

type openCodeSession struct {
	id      string
	created int64
	updated int64
	model   string
	spent   Spent
	title   string

	child, answered, left bool
}

type OpenCodeAgent struct {
	Dir     string
	Since   time.Time
	Session string
	Shared  bool
	Taken   []string
	Title   string
}

func ReadOpenCode(path string, agents []OpenCodeAgent) (figs map[int]Figure) {
	defer func() {
		if recover() != nil {
			figs = nil
		}
	}()
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		figs = nil
		sessions := openCodeSessionsOf(db, agents, false)
		if len(sessions) == 0 {
			return nil
		}
		answers, said, switched := lastOpenCodeAnswers(db, sessions)
		figs = map[int]Figure{}
		for i, s := range sessions {
			msg, ok := answers[s.id]
			if !ok {
				continue
			}
			fig := Figure{Tokens: msg.Tokens.sum(), Spent: s.spent, Model: msg.Model.name(), Asked: !s.left && !msg.replied && EndsAsking(msg.text())}
			if fig.Model == "" {
				fig.Model = s.model
			}
			fig.LastActive = msg.at()
			fig.Conversation = s.id
			if s.created > 0 {
				fig.Began = time.UnixMilli(s.created)
			}
			if sw, ok := switched[s.id]; ok {
				fig.Model, fig.ModelAt = sw.Model.name(), sw.at()
			}
			if words, ok := said[s.id]; ok {
				fig.Last, fig.LastAt = words.text(), words.at()
			}
			figs[i] = fig
		}
		return nil
	})
	if err != nil {
		return nil
	}
	return figs
}

func openCodeSessionsOf(db *sqlread.DB, agents []OpenCodeAgent, unused bool) map[int]openCodeSession {
	t, err := db.Table("session_v2")
	if err != nil {
		return nil
	}
	col := map[string]int{}
	for _, name := range []string{"id", "directory", "parent_id", "time_created", "time_updated", "time_archived", "model", "cost",
		"tokens_input", "tokens_output", "tokens_reasoning", "tokens_cache_read", "tokens_cache_write"} {
		if col[name] = t.Col(name); col[name] < 0 {
			return nil
		}
	}
	titled := t.Col("title")
	type want struct {
		raw, real string
		from      int64
		shows     string
		home      bool
	}
	wants := map[int]want{}
	for i, a := range agents {
		if a.Dir == "" || a.Since.IsZero() {
			continue
		}
		raw := filepath.Clean(a.Dir)
		w := want{raw: raw, real: cleanDir(raw), from: a.Since.Truncate(time.Second).UnixMilli()}
		if titled >= 0 {
			w.shows, w.home = openCodePaneTitle(a.Title)
		}
		wants[i] = w
	}
	if len(wants) == 0 {
		return nil
	}
	realOf := map[string]string{}
	best, own, shown := map[int]openCodeSession{}, map[int]openCodeSession{}, map[int]openCodeSession{}
	showing := map[int]int{}
	err = t.Rows(false, func(r *sqlread.Row) bool {
		if !r.Null(col["time_archived"]) {
			return true
		}
		var s openCodeSession
		if s.id, _ = r.Text(col["id"]); s.id == "" {
			return true
		}
		if titled >= 0 {
			s.title, _ = r.Text(titled)
		}
		parent, _ := r.Text(col["parent_id"])
		s.child = parent != ""
		var named, seen []int
		for i, w := range wants {
			if agents[i].Session == s.id {
				named = append(named, i)
			}
			if w.shows != "" && shortOpenCodeTitle(s.title) == w.shows {
				seen = append(seen, i)
			}
		}
		var match []int
		if got, _ := r.Text(col["directory"]); got != "" && !s.child {
			got = filepath.Clean(got)
			for i, w := range wants {
				if got == w.raw || got == w.real {
					match = append(match, i)
				}
			}
			if len(match) == 0 {
				real, seen := realOf[got]
				if !seen {
					if len(realOf) < maxOpenCodeFolders {
						real = cleanDir(got)
						realOf[got] = real
					} else {
						real = got
					}
				}
				for i, w := range wants {
					if real == w.real {
						match = append(match, i)
					}
				}
			}
		}
		if len(match) == 0 && len(named) == 0 && len(seen) == 0 {
			return true
		}
		created, dated := r.Int(col["time_created"])
		s.created = created
		s.updated, _ = r.Int(col["time_updated"])
		in, _ := r.Int(col["tokens_input"])
		out, _ := r.Int(col["tokens_output"])
		reasoning, _ := r.Int(col["tokens_reasoning"])
		read, _ := r.Int(col["tokens_cache_read"])
		write, _ := r.Int(col["tokens_cache_write"])
		s.spent = Spent{In: int(in), Out: int(out), Reasoning: int(reasoning), CacheRead: int(read), CacheWrite: int(write)}
		s.spent.Cost, _ = r.Float(col["cost"])
		s.answered = unused || in+out+reasoning+read+write > 0
		if raw, ok := r.Text(col["model"]); ok {
			var m openCodeModel
			if json.Unmarshal([]byte(raw), &m) == nil {
				s.model = m.name()
			}
		}
		for _, i := range named {
			own[i] = s
		}
		for _, i := range seen {
			shown[i] = s
			showing[i]++
		}
		for _, i := range match {
			a, w := agents[i], wants[i]
			if a.Session != "" || a.Shared || !dated || created < w.from || !s.answered || slices.Contains(a.Taken, s.id) {
				continue
			}
			if w.shows != "" && shortOpenCodeTitle(s.title) != w.shows || w.home && !unnamedOpenCode(s.title) {
				continue
			}
			if b, ok := best[i]; !ok || s.updated > b.updated {
				best[i] = s
			}
		}
		return true
	})
	if err != nil {
		return nil
	}
	for i, w := range wants {
		a := agents[i]
		mine, known := own[i]
		in, open := shown[i]
		moved := open && showing[i] == 1 && !in.child && !slices.Contains(a.Taken, in.id) && (!known || shortOpenCodeTitle(mine.title) != w.shows)
		switch {
		case moved:
			best[i] = in
		case known:
			mine.left = w.home && !unnamedOpenCode(mine.title)
			best[i] = mine
		}
		if !best[i].answered {
			delete(best, i)
		}
	}
	return best
}

var openCodeUnnamed = regexp.MustCompile(`^(New session|Child session) - \d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

func unnamedOpenCode(title string) bool { return title == "" || openCodeUnnamed.MatchString(title) }

const openCodeTitlePrefix = "OC | "

func OpenCodeShowsSession(paneTitle string) bool {
	shows, _ := openCodePaneTitle(paneTitle)
	return shows != ""
}

func OpenCodeTitled(paneTitle string) bool {
	shows, home := openCodePaneTitle(paneTitle)
	return shows != "" || home
}

func openCodePaneTitle(title string) (shows string, home bool) {
	if rest, ok := strings.CutPrefix(title, openCodeTitlePrefix); ok {
		return strings.TrimSpace(rest), false
	}
	return "", strings.TrimSpace(title) == "OpenCode"
}

func shortOpenCodeTitle(title string) string {
	if unnamedOpenCode(title) {
		return ""
	}
	if units := utf16.Encode([]rune(title)); len(units) > 40 {
		title = string(utf16.Decode(units[:37])) + "…"
	}
	return strings.TrimSpace(title)
}

func lastOpenCodeAnswers(db *sqlread.DB, sessions map[int]openCodeSession) (answers, said, switched map[string]openCodeMessage) {
	t, err := db.Table("session_message")
	if err != nil {
		return nil, nil, nil
	}
	sc, tc, dc := t.Col("session_id"), t.Col("type"), t.Col("data")
	if sc < 0 || tc < 0 || dc < 0 {
		return nil, nil, nil
	}
	wanted := map[string]bool{}
	for _, s := range sessions {
		wanted[s.id] = true
	}
	out := map[string]openCodeMessage{}
	said, switched = map[string]openCodeMessage{}, map[string]openCodeMessage{}
	replied := map[string]bool{}
	seen, past := 0, 0
	err = t.Rows(true, func(r *sqlread.Row) bool {
		if seen++; seen > maxOpenCodeMessages {
			return false
		}
		if len(out) == len(wanted) {
			if past++; len(said) == len(wanted) || past > maxOpenCodeSilent {
				return false
			}
		}
		id, _ := r.Text(sc)
		if !wanted[id] {
			return true
		}
		_, answered := out[id]
		if _, spoke := said[id]; answered && spoke {
			return true
		}
		if typ, _ := r.Text(tc); typ != "assistant" {
			replied[id] = replied[id] || typ == "user"
			if _, later := switched[id]; typ == "model-switched" && !answered && !later {
				var m openCodeMessage
				if raw, ok := r.Text(dc); ok && json.Unmarshal([]byte(raw), &m) == nil && m.Model.ID != "" && !m.at().IsZero() {
					switched[id] = m
				}
			}
			return true
		}
		raw, ok := r.Text(dc)
		if !ok {
			return true
		}
		var m openCodeMessage
		if json.Unmarshal([]byte(raw), &m) != nil {
			return true
		}
		if _, spoke := said[id]; !spoke && m.text() != "" {
			said[id] = m
		}
		if answered || m.Tokens == nil || m.Tokens.sum() <= 0 {
			return true
		}
		m.replied = replied[id]
		out[id] = m
		return true
	})
	if err != nil {
		return nil, nil, nil
	}
	return out, said, switched
}

func cleanDir(dir string) string {
	dir = filepath.Clean(dir)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

func ReadAntigravity(path string) (fig Figure, found bool) {
	defer func() {
		if recover() != nil {
			fig, found = Figure{}, false
		}
	}()
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		fig, found = antigravityContext(db)
		if !found {
			return nil
		}
		if spent, at, ok := antigravitySpent(db); ok {
			fig.Spent, fig.LastActive = spent, at
		}
		fig.Last, fig.LastAt = antigravitySaid(db)
		return nil
	})
	if err != nil {
		return Figure{}, false
	}
	return fig, found
}

func antigravityContext(db *sqlread.DB) (Figure, bool) {
	t, err := db.Table("gen_metadata")
	if err != nil || t.Col("data") < 0 {
		return Figure{}, false
	}
	var fig Figure
	found := false
	err = t.Rows(true, func(r *sqlread.Row) bool {
		data, ok := r.Blob(t.Col("data"))
		if !ok {
			return true
		}
		gen, ok := protoMessage(data, 1)
		if !ok {
			return true
		}
		var used, limit uint64
		if usage, ok := protoMessage(gen, 9); ok {
			if window, ok := protoMessage(usage, 10); ok {
				used, _ = protoVarint(window, 1)
				limit, _ = protoVarint(window, 4)
			}
		}
		if used == 0 || used > math.MaxInt32 || limit > math.MaxInt32 {
			return true
		}
		fig = Figure{Tokens: int(used), Window: int(limit)}
		if name, ok := protoMessage(gen, 21); ok && len(name) > 0 {
			fig.Model = string(name)
		} else if id, ok := protoMessage(gen, 19); ok {
			fig.Model = string(id)
		}
		found = true
		return false
	})
	return fig, found && err == nil
}

func antigravitySpent(db *sqlread.DB) (Spent, time.Time, bool) {
	t, err := db.Table("steps")
	if err != nil || t.Col("metadata") < 0 {
		return Spent{}, time.Time{}, false
	}
	var s Spent
	var last time.Time
	err = t.Rows(false, func(r *sqlread.Row) bool {
		meta, ok := r.Blob(t.Col("metadata"))
		if !ok {
			return true
		}
		usage, ok := protoMessage(meta, 9)
		if !ok {
			return true
		}
		count := func(field int) int {
			v, _ := protoVarint(usage, field)
			return int(min(v, math.MaxInt32))
		}
		s.In += count(2)
		s.Out += count(3)
		s.CacheWrite += count(4)
		s.CacheRead += count(5)
		s.Reasoning += count(9)
		if bits, ok := protoFixed32(meta, 10); ok {
			if cost := float64(math.Float32frombits(bits)); cost > 0 && !math.IsInf(cost, 0) && !math.IsNaN(cost) {
				s.Cost += cost
			}
		}
		if done, ok := protoMessage(meta, 8); ok {
			if at := protoTime(done); !at.IsZero() {
				last = at
			}
		}
		return true
	})
	return s, last, err == nil
}

const antigravityReply = 15

func antigravitySaid(db *sqlread.DB) (said string, at time.Time) {
	t, err := db.Table("steps")
	if err != nil || t.Col("step_type") < 0 || t.Col("step_payload") < 0 || t.Col("metadata") < 0 {
		return "", time.Time{}
	}
	err = t.Rows(true, func(r *sqlread.Row) bool {
		if kind, _ := r.Int(t.Col("step_type")); kind != antigravityReply {
			return true
		}
		payload, ok := r.Blob(t.Col("step_payload"))
		if !ok {
			return true
		}
		reply, ok := protoMessage(payload, 20)
		if !ok {
			return true
		}
		words, ok := protoMessage(reply, 1)
		if !ok || !utf8.Valid(words) || strings.TrimSpace(string(words)) == "" {
			return true
		}
		said = string(words)
		if meta, ok := r.Blob(t.Col("metadata")); ok {
			for _, field := range []int{8, 1} {
				if when, ok := protoMessage(meta, field); ok && at.IsZero() {
					at = protoTime(when)
				}
			}
		}
		return false
	})
	if err != nil {
		return "", time.Time{}
	}
	return said, at
}

func protoTime(b []byte) time.Time {
	sec, _ := protoVarint(b, 1)
	nano, _ := protoVarint(b, 2)
	if sec == 0 || sec >= math.MaxInt32*4 {
		return time.Time{}
	}
	return time.Unix(int64(sec), int64(nano%1e9))
}

type protoField struct {
	num  int
	wire int
	v    uint64
	data []byte
}

func protoEach(b []byte, fn func(protoField) bool) bool {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return false
		}
		b = b[n:]
		f := protoField{num: int(key >> 3), wire: int(key & 7)}
		switch f.wire {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return false
			}
			f.v, b = v, b[n:]
		case 1:
			if len(b) < 8 {
				return false
			}
			f.v, b = binary.LittleEndian.Uint64(b), b[8:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return false
			}
			f.data, b = b[n:n+int(l)], b[n+int(l):]
		case 5:
			if len(b) < 4 {
				return false
			}
			f.v, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		default:
			return false
		}
		if !fn(f) {
			return true
		}
	}
	return true
}

func protoFind(b []byte, num, wire int) (protoField, bool) {
	var got protoField
	found := false
	ok := protoEach(b, func(f protoField) bool {
		if f.num == num && f.wire == wire {
			got, found = f, true
		}
		return true
	})
	return got, ok && found
}

func protoMessage(b []byte, num int) ([]byte, bool) {
	f, ok := protoFind(b, num, 2)
	return f.data, ok
}

func protoVarint(b []byte, num int) (uint64, bool) {
	f, ok := protoFind(b, num, 0)
	return f.v, ok
}

func protoFixed32(b []byte, num int) (uint32, bool) {
	f, ok := protoFind(b, num, 5)
	return uint32(f.v), ok
}

func GrokUsageFile(home, session string) string {
	return grokSessionFile(home, session, "usage.json")
}

type grokCounts struct {
	InputTokens         int `json:"inputTokens"`
	OutputTokens        int `json:"outputTokens"`
	CachedReadTokens    int `json:"cachedReadTokens"`
	CacheCreationTokens int `json:"cacheCreationTokens"`
	ReasoningTokens     int `json:"reasoningTokens"`
	TotalTokens         int `json:"totalTokens"`
	ModelCalls          int `json:"modelCalls"`
}

func ReadGrok(path string) (Figure, bool) {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > grokUsageMax {
		return Figure{}, false
	}
	var u struct {
		UpdatedAt time.Time    `json:"updatedAt"`
		Session   grokCounts   `json:"session"`
		Turns     []grokCounts `json:"turns"`
	}
	if json.Unmarshal(raw, &u) != nil || len(u.Turns) == 0 {
		return Figure{}, false
	}
	last := u.Turns[len(u.Turns)-1]
	if last.TotalTokens <= 0 {
		return Figure{}, false
	}
	s := u.Session
	return Figure{Tokens: last.TotalTokens / max(last.ModelCalls, 1), LastActive: u.UpdatedAt,
		Spent: Spent{In: s.InputTokens, Out: s.OutputTokens, Reasoning: s.ReasoningTokens, CacheRead: s.CachedReadTokens, CacheWrite: s.CacheCreationTokens}}, true
}

const grokUsageMax = 16 << 20
