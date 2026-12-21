package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// editDone is the message an editor's end sends.
type editDone struct{ err error }

// editorModel opens child on e; it keeps every key and editDone it gets.
// When blockOnUp is set, its first Up keeps it busy until let goes.
type editorModel struct {
	child     func() *exec.Cmd
	mu        *sync.Mutex
	got       *[]string
	blockOnUp bool
	busy, let chan struct{}
	upSeen    *bool
}

func newEditorModel(child func() *exec.Cmd) editorModel {
	return editorModel{child: child, mu: &sync.Mutex{}, got: &[]string{}, busy: make(chan struct{}), let: make(chan struct{}), upSeen: new(bool)}
}

func (m editorModel) Init() tea.Cmd { return nil }
func (m editorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	note := func(s string) {
		m.mu.Lock()
		*m.got = append(*m.got, s)
		m.mu.Unlock()
	}
	switch msg := msg.(type) {
	case editDone:
		note("done")
		if msg.err != nil {
			note("error " + msg.err.Error())
		}
	case tea.KeyMsg:
		note(msg.String())
		if m.blockOnUp && msg.Type == tea.KeyUp && !*m.upSeen {
			*m.upSeen = true
			close(m.busy)
			<-m.let
		}
		if msg.String() == "e" && m.child != nil {
			return m, ExecProcess(m.child(), func(err error) tea.Msg { return editDone{err} })
		}
	}
	return m, nil
}
func (m editorModel) View() string { return "" }
func (m editorModel) has(s string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, g := range *m.got {
		if g == s {
			return true
		}
	}
	return false
}
func (m editorModel) all() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(*m.got, " | ")
}

// exists reports whether path exists.
func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// An editor opened through ExecProcess gets the terminal itself: it reads
// the keys typed while it runs, an arrow key (ESC) among them; its end comes
// back to Arbor at once; and the next key typed after it reaches Arbor.
// (Given the gate as its stdin, the editor read through a pipe, its end
// waited for one more key, and after an ESC the gate waited for good on a
// program busy running it.)
func TestAnEditorGetsTheTerminalAndArborGetsItBack(t *testing.T) {
	dir := t.TempDir()
	started, out := filepath.Join(dir, "started"), filepath.Join(dir, "out")
	in, w := pipeIn(t)
	m := newEditorModel(func() *exec.Cmd {
		return exec.Command("sh", "-c", `touch "$1"; head -c 3 > "$2"`, "sh", started, out)
	})
	prog := gatedProgram(m, in, tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	done := start(prog)
	if _, err := w.WriteString("e"); err != nil {
		t.Fatal(err)
	}
	until(t, "the editor to start", func() bool { return exists(started) })
	if _, err := w.WriteString("\x1b[B"); err != nil { // Down, typed into the editor
		t.Fatal(err)
	}
	until(t, "the editor's end to reach Arbor", func() bool { return m.has("done") })
	if data, _ := os.ReadFile(out); string(data) != "\x1b[B" {
		t.Errorf("the editor read %q, want the Down key", data)
	}
	if _, err := w.WriteString("j"); err != nil {
		t.Fatal(err)
	}
	until(t, "j after the editor to reach Arbor", func() bool { return m.has("j") })
	prog.Quit()
	ended(t, done)
	if got := m.all(); got != "e | done | j" {
		t.Errorf("Arbor got %q, want e, the editor's end, j", got)
	}
}

// sendWaiting reports whether a goroutine is waiting in Program.Send.
func sendWaiting() bool {
	buf := make([]byte, 1<<20)
	for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, "[select") && strings.Contains(g, "bubbletea.(*Program).Send") {
			return true
		}
	}
	return false
}

// A read waiting in the gate when an editor opens lets go at once: nothing
// reads the terminal beside the editor, the key typed ahead goes to the
// editor, and once the editor ends the next key reaches Arbor, from Arbor's
// new reader. (Before, the read stayed in the gate for the whole edit and
// then read the next key itself, beside the new reader.)
func TestAReadWaitingInTheGateLetsGoWhenAnEditorOpens(t *testing.T) {
	dir := t.TempDir()
	started, goOn, out := filepath.Join(dir, "started"), filepath.Join(dir, "go"), filepath.Join(dir, "out")
	in, w := pipeIn(t)
	m := newEditorModel(nil)
	m.blockOnUp = true
	prog := gatedProgram(m, in, tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	done := start(prog)
	if _, err := w.WriteString("\x1b[A"); err != nil { // Up: an ESC, so the next read waits in the gate
		t.Fatal(err)
	}
	<-m.busy
	// The editor is asked for first, so the program takes it before the
	// gate's marker (a channel's waiting senders are served in order).
	child := exec.Command("sh", "-c", `touch "$1"; while [ ! -e "$2" ]; do sleep 0.02; done; head -c 1 > "$3"`, "sh", started, goOn, out)
	go prog.Send(ExecProcess(child, func(err error) tea.Msg { return editDone{err} })())
	until(t, "the editor's message to wait for the program", sendWaiting)
	if _, err := w.WriteString("e"); err != nil {
		t.Fatal(err)
	}
	until(t, "the read of e to wait in the gate", inGate)
	close(m.let)
	until(t, "the editor to start", func() bool { return exists(started) })
	until(t, "no read left in the gate while the editor runs", func() bool { return !inGate() })
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	until(t, "the editor's end to reach Arbor", func() bool { return m.has("done") })
	if data, _ := os.ReadFile(out); string(data) != "e" {
		t.Errorf("the editor read %q, want the e typed ahead", data)
	}
	if _, err := w.WriteString("j"); err != nil {
		t.Fatal(err)
	}
	until(t, "j after the editor to reach Arbor", func() bool { return m.has("j") })
	prog.Quit()
	ended(t, done)
	if got := m.all(); got != "up | done | j" {
		t.Errorf("Arbor got %q, want up, the editor's end, j", got)
	}
}

// TestEveryEditorGoesThroughExecProcess holds the line handoff.go draws:
// Arbor hands its terminal to another program only through ui.ExecProcess,
// so the program gets the terminal file and the gate lets go meanwhile. A
// call of Bubble Tea's Exec or ExecProcess anywhere else fails here.
func TestEveryEditorGoesThroughExecProcess(t *testing.T) {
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
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if filepath.ToSlash(rel) == "internal/ui/handoff.go" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return err
		}
		name := ""
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == "github.com/charmbracelet/bubbletea" {
				name = "tea"
				if imp.Name != nil {
					name = imp.Name.Name
				}
			}
		}
		files++
		if name == "" {
			return nil
		}
		if f, err = parser.ParseFile(fset, path, nil, 0); err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Exec" && sel.Sel.Name != "ExecProcess") {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == name {
				t.Errorf("%s: %s.%s hands the terminal over without ui.ExecProcess: the program would read through Arbor's gate and could hang it", fset.Position(sel.Pos()), name, sel.Sel.Name)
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
