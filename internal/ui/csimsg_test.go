package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// oneRead is an input that gives its data in one read and then ends, and
// keeps the buffer Bubble Tea read it into, so a test can do what Bubble
// Tea's reader does with its next read: fill that buffer again.
type oneRead struct {
	data string
	mu   sync.Mutex
	buf  []byte
	done bool
}

func (r *oneRead) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	r.buf = p
	return copy(p, r.data), nil
}

// overwrite puts s at the start of the buffer of the read before.
func (r *oneRead) overwrite(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.buf != nil {
		copy(r.buf, s)
	}
}

// collector is a model that keeps every message but the window size and
// quits on Enter or after max messages.
type collector struct {
	mu   *sync.Mutex
	msgs *[]tea.Msg
	max  int
}

func newCollector(max int) collector { return collector{&sync.Mutex{}, &[]tea.Msg{}, max} }

func (c collector) Init() tea.Cmd { return nil }
func (c collector) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return c, nil
	}
	c.mu.Lock()
	*c.msgs = append(*c.msgs, msg)
	n := len(*c.msgs)
	c.mu.Unlock()
	if k, ok := msg.(tea.KeyMsg); (ok && k.Type == tea.KeyEnter) || n >= c.max {
		return c, tea.Quit
	}
	return c, nil
}
func (c collector) View() string { return "" }
func (c collector) got() []tea.Msg {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]tea.Msg(nil), *c.msgs...)
}

// runFiltered runs model with Bubble Tea's real input reading over in,
// gated as Arbor's program reads, and filter as the program's filter.
func runFiltered(t *testing.T, model tea.Model, in io.Reader, filter func(tea.Model, tea.Msg) tea.Msg) {
	t.Helper()
	prog := gated(model, in, filter)
	done := make(chan error, 1)
	go func() { _, err := prog.Run(); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		prog.Kill()
		t.Fatal("stuck")
	}
}

// This tests the copy, not the gate: it passes without the gate.
// Shift+Enter is still Shift+Enter when Bubble Tea's reader has filled its
// buffer with the next keys after the filter ran: here the filter's buffer
// is overwritten with what "lower" typed next leaves there, the way the
// reader's next read does it on a busy machine. (Read straight from Bubble
// Tea's message, as before the filter, it read "wer2;13~" and the reply box
// took the Shift+Enter for nothing.)
func TestShiftEnterKeepsItsBytesWhenTheReaderReadsOn(t *testing.T) {
	for _, seq := range []string{"\x1b[27;2;13~", "\x1b[13;2u"} {
		in := &oneRead{data: seq}
		c := newCollector(1)
		runFiltered(t, c, in, func(m tea.Model, msg tea.Msg) tea.Msg {
			out := KeepCSI(m, msg)
			if _, mark := msg.(inputMark); !mark { // the gate's own marker comes before the read
				in.overwrite("\x1b[wer2;13~")
			}
			return out
		})
		got := c.got()
		if len(got) != 1 || !IsShiftEnter(got[0]) {
			t.Errorf("%q: the model got %#v, want Shift+Enter", seq, got)
		}
	}
}

// Through Bubble Tea's real reader, gated, and Arbor's filter, Shift+Enter
// in both of tmux's formats and DA1's answer come out as CSIMsg, read as what
// they are, each followed by a read of its own; keys Bubble Tea knows are
// handed on untouched, and GatedInput's marker reaches no model.
func TestKeepCSIGivesArborItsOwnCopy(t *testing.T) {
	c := newCollector(100)
	// Each its own read, so each read refills the buffer the one before was
	// copied from: without the gate the race detector reports it.
	in := &chunks{pieces: []string{"\x1b[27;2;13~", "\x1b[13;2u", "\x1b[?62;22c", "j", "\r"}, pause: 5 * time.Millisecond}
	runFiltered(t, c, in, KeepCSI)
	got := c.got()
	if len(got) != 5 {
		t.Fatalf("the model got %#v, want 5 messages", got)
	}
	if !IsShiftEnter(got[0]) || !IsShiftEnter(got[1]) || isDA1Answer(got[0]) {
		t.Errorf("Shift+Enter: got %#v and %#v", got[0], got[1])
	}
	if !isDA1Answer(got[2]) || IsShiftEnter(got[2]) {
		t.Errorf("DA1's answer: got %#v", got[2])
	}
	if c, ok := got[2].(CSIMsg); !ok || c.Seq != "\x1b[?62;22c" {
		t.Errorf("DA1's answer: got %#v, want CSIMsg{\"\\x1b[?62;22c\"}", got[2])
	}
	if k, ok := got[3].(tea.KeyMsg); !ok || k.String() != "j" {
		t.Errorf("a plain key: got %#v", got[3])
	}
}

// TestOnlyKeepCSIReadsBubbleTeasSequence holds the line csimsg.go draws:
// Bubble Tea's unknown sequence aliases its input buffer, so only KeepCSI,
// in csimsg.go, may read it (it copies it at once); everything else reads
// the copy, CSIMsg. The type is not exported, so code can only reach it by
// its name in a string ("%T") or its printed form ("?CSI[...]?"): a string
// with either, in any Go file but csimsg.go, tests included, fails here.
func TestOnlyKeepCSIReadsBubbleTeasSequence(t *testing.T) {
	needles := []string{"unknownCSI" + "SequenceMsg", "?CS" + "I["}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if rel == "internal/ui/csimsg.go" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		files++
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || (lit.Kind != token.STRING && lit.Kind != token.CHAR) {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				s = lit.Value
			}
			for _, needle := range needles {
				if strings.Contains(s, needle) {
					t.Errorf("%s: %q reads Bubble Tea's unknown sequence, whose bytes the next keys overwrite; read ui.CSIMsg (made by ui.KeepCSI) instead", fset.Position(lit.Pos()), needle)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 100 {
		t.Fatalf("looked at %d Go files under %s: the walk missed the repository", files, root)
	}
}
