package procgroup

import (
	"bufio"
	"bytes"
	"io"
	"regexp"
	"strings"
	"sync"
)

// ReadLine reads one line (without its newline) from r. A line longer than
// max bytes is read and thrown away, and tooLong is true, so one huge line
// can neither break the reader nor use up memory. n is how many bytes the
// line took on the wire, for the total output cap.
func ReadLine(r *bufio.Reader, max int) (line []byte, tooLong bool, n int, err error) {
	for {
		var piece []byte
		piece, err = r.ReadSlice('\n')
		n += len(piece)
		if !tooLong {
			if len(line)+len(piece) > max {
				tooLong = true
				line = nil
			} else {
				line = append(line, piece...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF && n > 0 {
			err = nil
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, n, err
	}
}

type TailBuffer struct {
	mu   sync.Mutex
	data []byte
	Max  int
}

func (b *TailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.Max {
		b.data = b.data[len(b.data)-b.Max:]
	}
	return len(p), nil
}

func (b *TailBuffer) LastLines(n int) string {
	b.mu.Lock()
	text := string(b.data)
	b.mu.Unlock()
	var lines []string
	for _, l := range strings.Split(StripEscapes(text), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

var escapeCodes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

func StripEscapes(s string) string { return escapeCodes.ReplaceAllString(s, "") }
