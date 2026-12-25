package app

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func crowdedPage(t *testing.T, agents, width, height int) (*Model, func()) {
	t.Helper()
	colourTerminal(t)
	sc := pipeScene(t)
	m := sc.m
	var all []fakeSession
	var names []string
	for i := range agents {
		name := fmt.Sprintf("busy%02d", i)
		names = append(names, name)
		all = append(all, fakeSession{ID: fmt.Sprintf("c%07d", i), Name: name, Cwd: sc.a.Path, State: "working", Status: "busy"})
	}
	sc.listing(all...)
	sc.poll(t)
	in := m.agents.Inner()
	p := in.Projects[sc.a.ID]
	p.Lead, p.Specialists = names[0], names[1:]
	in.Projects[sc.a.ID] = p
	m.one.now, in.Now = time.Now, time.Now
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m.pipe.project = sc.a.ID
	m.Update(struct{}{})
	m.View()
	m.pipe.lights = lightsState{}
	n := 0
	return m, func() {
		n++
		held := in.Answer.Held.Passes[sc.a.ID]
		in.Answer.Held.Passes = map[string][]workspace.Delivered{sc.a.ID: append(held[:len(held):len(held)],
			workspace.Delivered{ID: "p" + strconv.Itoa(n), From: names[0], To: names[1+n%(agents-1)], At: time.Now()})}
	}
}

type passEveryMsg struct{}

type costModel struct {
	*Model
	pass func()
}

func (c costModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(passEveryMsg); ok {
		c.pass()
		_, cmd := c.Model.Update(struct{}{})
		return c, tea.Batch(cmd, tea.Tick(time.Second, func(time.Time) tea.Msg { return passEveryMsg{} }))
	}
	_, cmd := c.Model.Update(msg)
	return c, cmd
}

func cpuUsed(t *testing.T) time.Duration {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

func TestWhatTheLightsCostOnATerminal(t *testing.T) {
	if os.Getenv("ARBOR_LIGHTS_COST") == "" {
		t.Skip("set ARBOR_LIGHTS_COST=1 to measure the lights on a pseudo-terminal")
	}
	const run = 6 * time.Second
	for _, size := range [][2]int{{170, 50}, {170, 200}} {
		for _, agents := range []int{3, 20, 60} {
			for _, what := range []string{"still", "work", "pass"} {
				t.Run(fmt.Sprintf("%dx%d/%d/%s", size[0], size[1], agents, what), func(t *testing.T) {
					m, pass := crowdedPage(t, agents, size[0], size[1])
					if what == "still" && !m.saveSetting("Moving lights", func(s *keys.Settings) { s.StillLights = true }) {
						t.Fatal(m.notice)
					}
					team, _, _, _ := m.pipelineTeam()
					master, slave := lightsPTY(t, size[0], size[1])
					var wrote, reads atomic.Int64
					go func() {
						b := make([]byte, 1<<16)
						for {
							n, err := master.Read(b)
							wrote.Add(int64(n))
							reads.Add(1)
							if err != nil {
								return
							}
						}
					}()
					cm := costModel{Model: m, pass: pass}
					in, _ := io.Pipe()
					prog := tea.NewProgram(cm, tea.WithAltScreen(), tea.WithInput(in), tea.WithOutput(ui.NewLockedOutput(slave)), tea.WithoutSignalHandler())
					done := make(chan struct{})
					go func() { defer close(done); _, _ = prog.Run() }()
					time.Sleep(2 * time.Second)
					if what == "pass" {
						prog.Send(passEveryMsg{})
						time.Sleep(time.Second)
					}
					cpu, bytes, from := cpuUsed(t), wrote.Load(), time.Now()
					draws := m.frameDraws
					time.Sleep(run)
					took := time.Since(from).Seconds()
					cpu, bytes = cpuUsed(t)-cpu, wrote.Load()-bytes
					prog.Kill()
					<-done
					t.Logf("COST %dx%d agents=%d boxes=%d %s: cpu %.1f%% bytes/s %.0f draws/s %.1f lit=%v notice=%q", size[0], size[1], agents, len(team.Nodes), what,
						100*cpu.Seconds()/took, float64(bytes)/took, float64(m.frameDraws-draws)/took, m.pipe.lights.lit, m.notice)
				})
			}
		}
	}
}
