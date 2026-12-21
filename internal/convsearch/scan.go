package convsearch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type Options struct {
	ClaudeDir, CodexDir string

	Folders []string

	Conversations []string

	Known map[string]bool

	ToolOutput bool
	Thinking   bool
	Subagents  bool

	MaxHits, MaxPerConversation, Workers int

	OnHits    func([]Hit)
	OnRead    func(time.Time)
	OnlyKnown bool
}

const (
	DefaultMaxHits            = 200
	DefaultMaxPerConversation = 3
	DefaultWorkers            = 4
)

type Hit struct {
	Program        string
	ConversationID string
	Subagent       bool
	SubagentID     string
	Known          bool
	File           string
	Folder         string
	Line           int
	At             time.Time
	Role           string
	Kind           string

	Text  string
	Marks []Mark

	InConversation int
}

type Mark struct{ Start, End int }

type Result struct {
	Hits     []Hit
	Files    int
	Matches  int
	Complete bool
}

const (
	maxLine       = 4 << 20
	maxSnippet    = 160
	proofLines    = 256
	cancelEvery   = 256
	cancelBytes   = 1 << 20
	readBufBytes  = 256 << 10
	codexMetaLine = 1
)

func Scan(ctx context.Context, q Query, o Options) (Result, error) {
	if len(q.terms) == 0 {
		return Result{}, ErrEmptyQuery
	}
	if o.MaxHits <= 0 {
		o.MaxHits = DefaultMaxHits
	}
	if o.MaxPerConversation <= 0 {
		o.MaxPerConversation = DefaultMaxPerConversation
	}
	if o.Workers <= 0 {
		o.Workers = DefaultWorkers
	}
	f := newFolders(o.Folders)
	var srcs []source
	if len(f.paths) > 0 || len(o.Conversations) > 0 {
		srcs = append(srcs, claudeSources(o.ClaudeDir, f, o.Conversations, o.Subagents)...)
	}
	if len(f.paths) > 0 {
		srcs = append(srcs, codexSources(o.CodexDir)...)
	}
	if o.OnlyKnown {
		srcs = slices.DeleteFunc(srcs, func(s source) bool { return programs.ByProgram(s.program).IsClaudeCode() && !o.Known[s.id] })
	}
	sort.SliceStable(srcs, func(i, j int) bool { return srcs[i].mtime.After(srcs[j].mtime) })

	s := &scan{q: q, o: &o, f: f, srcs: srcs, complete: true}
	if o.OnHits != nil || o.OnRead != nil {
		s.d = newDelivery(ctx, o.OnHits, o.OnRead)
	}
	var wg sync.WaitGroup
	for range min(o.Workers, max(1, len(srcs))) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := bufio.NewReaderSize(nil, readBufBytes)
			for {
				src, ok := s.next(ctx)
				if !ok {
					return
				}
				s.file(ctx, r, src)
			}
		}()
	}
	wg.Wait()
	if s.d != nil {
		s.d.close()
		select {
		case <-s.d.done:
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Result{Hits: s.kept, Files: s.files, Matches: s.matches, Complete: s.complete}, nil
}

type scan struct {
	q Query
	o *Options
	f folders

	mu       sync.Mutex
	srcs     []source
	taken    int
	complete bool
	kept     []Hit
	files    int
	matches  int

	d *delivery
}

func (s *scan) next(ctx context.Context) (source, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.taken >= len(s.srcs) {
		return source{}, false
	}
	src := s.srcs[s.taken]
	if len(s.kept) >= s.o.MaxHits && !s.kept[len(s.kept)-1].At.Before(src.mtime) {
		s.complete = false
		return source{}, false
	}
	s.taken++
	return src, true
}

func (s *scan) add(hits []Hit) []Hit {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files++
	if len(hits) == 0 {
		return nil
	}
	s.matches += len(hits)
	byNewest(hits)
	for i := range hits {
		hits[i].InConversation = len(hits)
	}
	hits = hits[:min(len(hits), s.o.MaxPerConversation)]
	s.kept = append(s.kept, hits...)
	byNewest(s.kept)
	s.kept = s.kept[:min(len(s.kept), s.o.MaxHits)]
	return slices.Clone(hits)
}

type delivery struct {
	mu     sync.Mutex
	queue  []readFile
	onRead bool
	closed bool
	wake   chan struct{}
	done   chan struct{}
}

type readFile struct {
	hits []Hit
	at   time.Time
}

func newDelivery(ctx context.Context, hits func([]Hit), read func(time.Time)) *delivery {
	d := &delivery{wake: make(chan struct{}, 1), done: make(chan struct{}), onRead: read != nil}
	go d.run(ctx, hits, read)
	return d
}

func (d *delivery) send(h []Hit, at time.Time) {
	d.mu.Lock()
	if !d.closed && (len(h) > 0 || d.onRead) {
		d.queue = append(d.queue, readFile{h, at})
	}
	d.mu.Unlock()
	d.poke()
}

func (d *delivery) close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.poke()
}

func (d *delivery) poke() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *delivery) run(ctx context.Context, hits func([]Hit), read func(time.Time)) {
	defer close(d.done)
	for {
		d.mu.Lock()
		if len(d.queue) > 0 {
			f := d.queue[0]
			d.queue = d.queue[1:]
			d.mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			if len(f.hits) > 0 && hits != nil {
				hits(f.hits)
			}
			if read != nil && ctx.Err() == nil {
				read(f.at)
			}
			continue
		}
		closed := d.closed
		d.mu.Unlock()
		if closed {
			return
		}
		select {
		case <-d.wake:
		case <-ctx.Done():
			return
		}
	}
}

func byNewest(h []Hit) {
	sort.SliceStable(h, func(i, j int) bool {
		if !h[i].At.Equal(h[j].At) {
			return h[i].At.After(h[j].At)
		}
		if h[i].File != h[j].File {
			return h[i].File < h[j].File
		}
		return h[i].Line > h[j].Line
	})
}

type codexMeta struct {
	Type    string `json:"type"`
	Payload struct {
		ID           string          `json:"id"`
		Cwd          string          `json:"cwd"`
		Originator   string          `json:"originator"`
		Source       json.RawMessage `json:"source"`
		ParentThread string          `json:"parent_thread_id"`
	} `json:"payload"`
}

func (s *scan) file(ctx context.Context, r *bufio.Reader, src source) {
	if ctx.Err() != nil {
		return
	}
	var hits []Hit
	defer func() {
		if ctx.Err() != nil {
			return
		}
		if kept := s.add(hits); s.d != nil {
			s.d.send(kept, src.mtime)
		}
	}()

	fh, err := openRegular(src.path)
	if err != nil {
		return
	}
	defer fh.Close()
	r.Reset(fh)

	conv, sub, folder := src.id, src.subagent, ""
	proven := src.proven
	parse := parseClaude
	codex := programs.ByProgram(src.program).IsCodex()
	if codex {
		parse = parseCodex
	}
	var low []byte
	n := 0
	_ = eachLine(r, func() bool { return ctx.Err() != nil }, func(line []byte) bool {
		n++
		if n%cancelEvery == 0 && ctx.Err() != nil {
			return false
		}
		if len(line) == 0 && (!codex || n != codexMetaLine) {
			return true
		}
		if codex && n == codexMetaLine {
			var m codexMeta
			if json.Unmarshal(line, &m) != nil || m.Type != "session_meta" || m.Payload.ID == "" ||
				m.Payload.Originator != "codex-tui" || !s.f.inside(m.Payload.Cwd) {
				return false
			}
			if s.o.OnlyKnown && !s.o.Known[m.Payload.ID] && !s.o.Known[m.Payload.ParentThread] {
				return false
			}
			var plain string
			if json.Unmarshal(m.Payload.Source, &plain) != nil {

				if !s.o.Subagents {
					return false
				}
				conv, sub = m.Payload.ParentThread, m.Payload.ID
				if conv == "" {
					conv = m.Payload.ID
				}
			} else {
				conv = m.Payload.ID
			}
			folder, proven = m.Payload.Cwd, true
			return true
		}
		if !proven || (folder == "" && n <= proofLines) {

			if n > proofLines && !proven {
				return false
			}
			_, info, ok := parse(line, s.o)
			if !ok || info.cwd == "" {
				return true
			}
			if !proven && !s.f.inside(info.cwd) {
				return false
			}
			folder, proven = info.cwd, true
		}

		low = lowerASCII(low, line)
		for _, t := range s.q.terms {
			for _, w := range t.words {
				if !bytes.Contains(low, w) {
					return true
				}
			}
		}
		msgs, info, ok := parse(line, s.o)
		if !ok || (info.sidechain && !s.o.Subagents) {
			return true
		}
		for _, m := range msgs {
			h, ok := s.q.hit(m)
			if !ok {
				continue
			}
			h.Program, h.ConversationID, h.SubagentID = src.program, conv, sub
			h.Subagent = sub != "" || info.sidechain
			h.Known = s.o.Known[conv]
			h.File, h.Folder, h.Line = src.path, folder, n
			h.At = info.at
			if h.At.IsZero() {
				h.At = src.mtime
			}
			hits = append(hits, h)
		}
		return true
	})
}

func eachLine(r *bufio.Reader, stop func() bool, fn func([]byte) bool) error {
	var long []byte
	tooLong := false
	read := 0
	for {
		chunk, err := r.ReadSlice('\n')
		if read += len(chunk); read >= cancelBytes {
			read = 0
			if stop() {
				return nil
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			if !tooLong {
				if len(long)+len(chunk) > maxLine {
					tooLong, long = true, long[:0]
				} else {
					long = append(long, chunk...)
				}
			}
			continue
		}
		line := chunk
		if len(long) > 0 || tooLong {
			line = append(long, chunk...)
			long = long[:0]
			if tooLong || len(line) > maxLine+1 {
				line = nil
			}
			tooLong = false
		}
		line = bytes.TrimRight(line, "\r\n")
		if (len(line) > 0 || err == nil) && !fn(line) {
			return nil
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (q Query) hit(m message) (Hit, bool) {
	clean := []rune(cleanText(m.text))
	low := lowerRunes(clean)
	spans, ok := q.match(low)
	if !ok {
		return Hit{}, false
	}
	first := spans[0]
	for _, sp := range spans[1:] {
		if sp.start < first.start {
			first = sp
		}
	}

	lead := maxSnippet / 3
	if n := first.end - first.start; n+lead > maxSnippet {
		lead = max(0, maxSnippet-n)
	}
	start := max(0, first.start-lead)
	end := min(len(clean), start+maxSnippet)
	start = max(0, min(start, end-maxSnippet))
	var b strings.Builder
	shift := -start
	if start > 0 {
		b.WriteString("…")
		shift++
	}
	b.WriteString(string(clean[start:end]))
	if end < len(clean) {
		b.WriteString("…")
	}
	var marks []Mark
	for _, sp := range q.all(low) {

		if from, to := max(sp.start, start), min(sp.end, end); from < to {
			marks = append(marks, Mark{from + shift, to + shift})
		}
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].Start < marks[j].Start })
	merged := marks[:0]
	for _, mk := range marks {
		if k := len(merged); k > 0 && mk.Start <= merged[k-1].End {
			merged[k-1].End = max(merged[k-1].End, mk.End)
			continue
		}
		merged = append(merged, mk)
	}
	return Hit{Role: m.role, Kind: m.kind, Text: b.String(), Marks: merged}, true
}
