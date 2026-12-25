package tokens

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"time"
)

const (
	// FirstWindow is the first chunk read from the end of a file. A window
	// that holds no usable line is doubled, up to MaxWindow, and then the
	// reader gives up: a file is never read whole.
	FirstWindow = 256 << 10
	MaxWindow   = 8 << 20

	ttl5m = 5 * time.Minute
	ttl1h = time.Hour
	// maxFuture is how far ahead of the clock a timestamp may be before it is
	// distrusted.
	maxFuture = time.Minute
)

// Figure is what one session file says about its conversation.
type Figure struct {
	Tokens     int           // the context size, in tokens
	Window     int           // the recorded window; 0 when the file does not say (Claude)
	LastActive time.Time     // the timestamp of the line the figure came from
	CacheTTL   time.Duration // how long the prompt cache lives; 0 when no mark can be made
	Compacted  bool          // Tokens is the size right after a /compact, not yet replaced by a reply
	// Asked is a likely guess that the agent is waiting on an answer: the last
	// assistant message ends in a question and nothing came after it in the
	// transcript tail (Claude Code, Codex and OpenCode). Whether the agent is idle is for the caller.
	Asked   bool
	Model   string
	ModelAt time.Time
	Spent   Spent
	Last    string
	LastAt  time.Time

	Conversation string
	Began        time.Time
}

// Cold reports whether the prompt cache has probably gone cold by now.
func (f Figure) Cold(now time.Time) bool {
	return f.CacheTTL > 0 && !f.Compacted && now.Sub(f.LastActive) > f.CacheTTL
}

// Percent is the share of the window used, and false when the window is unknown.
func (f Figure) Percent() (int, bool) {
	if f.Window <= 0 {
		return 0, false
	}
	return f.Tokens * 100 / f.Window, true
}

// Text is the figure as the row shows it: "38k" for Claude (the window is not
// recorded), "6%" for Codex.
func (f Figure) Text() string {
	if p, ok := f.Percent(); ok {
		return strconv.Itoa(p) + "%"
	}
	return Count(f.Tokens)
}

// Count writes a token count short: 950, 38k, 1.2M.
func Count(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 999_500:
		return strconv.Itoa((n+500)/1000) + "k"
	}
	return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
}

// matcher looks at one line. decided says to stop walking; ok says whether
// that stop carries a figure.
type matcher func(line []byte, now time.Time) (fig Figure, ok, decided bool)

// ReadClaude reads the context size from a Claude Code transcript.
func ReadClaude(path string) (Figure, bool) { return readFile(path, claudeMatcher()) }

// ReadCodex reads the context size from a Codex rollout file.
func ReadCodex(path string) (Figure, bool) { return readFile(path, codexLine) }

func readFile(path string, match matcher) (Figure, bool) {
	f, err := os.Open(path) // read only
	if err != nil {
		return Figure{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return Figure{}, false
	}
	return scanTail(f, st.Size(), time.Now(), match)
}

// scanTail walks the lines of the last part of r backwards and gives each to
// match until one decides. Bytes after the last newline are an unfinished line
// and are ignored; the first line of a window that does not start the file is
// probably cut and is ignored too. A window with nothing decisive is doubled up
// to MaxWindow.
func scanTail(r io.ReaderAt, size int64, now time.Time, match matcher, restart ...func()) (Figure, bool) {
	for window := int64(FirstWindow); ; window *= 2 {
		for _, f := range restart { // a wider window walks the lines again from the newest
			f()
		}
		window = min(window, MaxWindow)
		start := max(size-window, 0)
		buf := make([]byte, size-start)
		if n, err := r.ReadAt(buf, start); err != nil && n != len(buf) {
			return Figure{}, false
		}
		if end := bytes.LastIndexByte(buf, '\n'); end >= 0 {
			buf = buf[:end]
		} else {
			buf = nil
		}
		if start > 0 { // the first line may be cut
			if nl := bytes.IndexByte(buf, '\n'); nl >= 0 {
				buf = buf[nl+1:]
			} else {
				buf = nil
			}
		}
		for len(buf) > 0 {
			i := bytes.LastIndexByte(buf, '\n')
			line := buf[i+1:]
			if i < 0 {
				buf = nil
			} else {
				buf = buf[:i]
			}
			if fig, ok, decided := match(line, now); decided {
				return fig, ok
			}
		}
		if start == 0 || window >= MaxWindow {
			return Figure{}, false
		}
	}
}

// ---- Claude ----

type claudeRec struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input         int `json:"input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			Creation      struct {
				Hour int `json:"ephemeral_1h_input_tokens"`
				Five int `json:"ephemeral_5m_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
	Compact struct {
		PostTokens int `json:"postTokens"`
	} `json:"compactMetadata"`
}

var (
	claudeUser      = []byte(`"type":"user"`)
	claudeAssistant = []byte(`"type":"assistant"`)
	claudeCompact   = []byte(`compact_boundary`)
)

// claudeMatcher is claudeLine plus the one thing a single line cannot say: a
// user line that comes after the last assistant message (an answer, or a tool
// result) means the agent is not waiting on a question any more. Lines are
// walked newest first, so a user line is seen before the reply it follows.
func claudeMatcher() matcher {
	sawUser := false
	return func(line []byte, now time.Time) (Figure, bool, bool) {
		if bytes.Contains(line, claudeUser) && !bytes.Contains(line, claudeAssistant) {
			sawUser = true
			return Figure{}, false, false
		}
		fig, ok, decided := claudeLine(line, now)
		if sawUser {
			fig.Asked = false
		}
		return fig, ok, decided
	}
}

// endsInQuestion reports whether the last content block of an assistant
// message is text whose last character, ignoring closing quotes, brackets and
// emphasis marks, is a question mark.
func endsInQuestion(content json.RawMessage) bool {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil || len(blocks) == 0 {
		return false // a plain string or nothing: not an assistant reply block list
	}
	last := blocks[len(blocks)-1]
	if last.Type != "text" {
		return false // it ended on a tool call or thinking
	}
	return EndsAsking(last.Text)
}

func claudeLine(line []byte, now time.Time) (Figure, bool, bool) {
	if !bytes.Contains(line, claudeAssistant) && !bytes.Contains(line, claudeCompact) {
		return Figure{}, false, false
	}
	var rec claudeRec
	if json.Unmarshal(line, &rec) != nil {
		return Figure{}, false, false
	}
	at, tsOK := parseTime(rec.Timestamp, now)
	switch {
	case rec.Type == "system" && rec.Subtype == "compact_boundary":
		// A compaction after the last reply: that reply's figure is stale.
		if rec.Compact.PostTokens <= 0 || !tsOK {
			return Figure{}, false, true
		}
		return Figure{Tokens: rec.Compact.PostTokens, LastActive: at, Compacted: true}, true, true
	case rec.Type == "assistant" && rec.Message.Usage != nil:
		u := rec.Message.Usage
		sum := u.Input + u.CacheCreation + u.CacheRead
		if sum <= 0 {
			return Figure{}, false, false
		}
		if !tsOK {
			return Figure{}, false, true
		}
		ttl := ttl5m // none recorded: the shorter one
		if u.Creation.Hour > 0 {
			ttl = ttl1h
		}
		return Figure{Tokens: sum, LastActive: at, CacheTTL: ttl, Asked: endsInQuestion(rec.Message.Content)}, true, true
	}
	return Figure{}, false, false
}

// ---- Codex ----

type codexRec struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type string `json:"type"`
		Info *struct {
			Last struct {
				Input int `json:"input_tokens"`
			} `json:"last_token_usage"`
			Window int `json:"model_context_window"`
		} `json:"info"`
	} `json:"payload"`
}

var codexTokenCount = []byte(`"token_count"`)

func codexLine(line []byte, now time.Time) (Figure, bool, bool) {
	if !bytes.Contains(line, codexTokenCount) {
		return Figure{}, false, false
	}
	var rec codexRec
	if json.Unmarshal(line, &rec) != nil || rec.Type != "event_msg" || rec.Payload.Type != "token_count" ||
		rec.Payload.Info == nil || rec.Payload.Info.Last.Input <= 0 {
		return Figure{}, false, false
	}
	at, ok := parseTime(rec.Timestamp, now)
	if !ok {
		return Figure{}, false, true
	}
	return Figure{Tokens: rec.Payload.Info.Last.Input, Window: max(rec.Payload.Info.Window, 0), LastActive: at, CacheTTL: ttl1h}, true, true
}

// parseTime reads a line's UTC timestamp; one that does not parse or lies in
// the future is not trusted.
func parseTime(s string, now time.Time) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.After(now.Add(maxFuture)) {
		return time.Time{}, false
	}
	return t, true
}
