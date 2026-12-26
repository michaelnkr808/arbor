package procgroup

import (
	"bufio"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestReadLineDropsALongLineAndCountsItsBytes(t *testing.T) {
	long := strings.Repeat("x", 100)
	r := bufio.NewReaderSize(strings.NewReader("ab\r\n"+long+"\nlast"), 16)
	for _, want := range []struct {
		line    string
		tooLong bool
		n       int
	}{{"ab", false, 4}, {"", true, 101}, {"last", false, 4}} {
		line, tooLong, n, err := ReadLine(r, 20)
		if string(line) != want.line || tooLong != want.tooLong || n != want.n || err != nil {
			t.Errorf("ReadLine = %q %v %d %v, want %+v", line, tooLong, n, err, want)
		}
	}
	if _, _, _, err := ReadLine(r, 20); err != io.EOF {
		t.Errorf("after the last line: %v", err)
	}
}

func TestTailBufferKeepsTheEndWithoutEscapeCodes(t *testing.T) {
	b := &TailBuffer{Max: 32}
	_, _ = io.WriteString(b, strings.Repeat("old\n", 20))
	_, _ = io.WriteString(b, "\x1b[31mred\x1b[0m\n\n  end  \n")
	if got := b.LastLines(2); got != "red / end" {
		t.Errorf("LastLines = %q", got)
	}
}

func TestStopAsksWithAnInterruptThenKillsTheGroup(t *testing.T) {
	for _, c := range []struct {
		name, script string
		want         string
	}{
		{"takes the hint", "trap 'echo asked; exit 0' INT; echo ready; while :; do sleep 0.05; done", "asked"},
		{"ignores it", "trap '' INT; echo ready; while :; do sleep 0.05; done", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command("sh", "-c", c.script)
			Own(cmd)
			pr, pw := io.Pipe()
			cmd.Stdout = pw
			end, err := Start(cmd)
			if err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() { _ = cmd.Wait(); pw.Close(); end(); close(exited) }()
			out := bufio.NewReader(pr)
			if line, _ := out.ReadString('\n'); line != "ready\n" {
				t.Fatalf("the program said %q", line)
			}
			rest := make(chan string)
			go func() { data, _ := io.ReadAll(out); rest <- string(data) }()
			Stop(cmd, exited, 2*time.Second)
			select {
			case <-exited:
			case <-time.After(10 * time.Second):
				t.Fatal("the program is still running")
			}
			if got := <-rest; strings.TrimSpace(got) != c.want {
				t.Errorf("after the stop it said %q, want %q", got, c.want)
			}
		})
	}
}
