package ui

import (
	"bytes"
	"encoding/base64"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
)

var logoOrder = []string{programs.IDClaudeCode, programs.IDCodex, programs.IDAntigravity, programs.IDOpenCode, programs.IDGrok, programs.IDMuse}

const (
	logoTokenBase   = rune(0xF1A40)
	logoImageBase   = uint32(0xA2B100)
	logoPlaceholder = rune(0x10EEEE)
	logoChunk       = 4096
	logoLightImages = uint32(0x10)
	logoLightSuffix = "-light"
)

const (
	logosAway int32 = iota
	logosOffered
	logosReady
)

var logoDiacritics = [2]rune{0x0305, 0x030D}

var (
	logoMu    sync.RWMutex
	logoFiles = map[string][]byte{}
	logosHere atomic.Int32
	logosOn   atomic.Bool
	logoNote  atomic.Value
)

func AddProgramLogo(id string, png []byte) {
	if logoIndex(strings.TrimSuffix(id, logoLightSuffix)) == 0 || len(png) == 0 {
		return
	}
	logoMu.Lock()
	logoFiles[id] = bytes.Clone(png)
	logoMu.Unlock()
}

func HasProgramLogos() bool {
	logoMu.RLock()
	defer logoMu.RUnlock()
	return len(logoFiles) > 0
}

func hasLogo(id string) bool {
	logoMu.RLock()
	defer logoMu.RUnlock()
	_, ok := logoFiles[id]
	return ok
}

func SetLogosReady(on bool) {
	if on {
		logosHere.Store(logosReady)
		return
	}
	logosHere.Store(logosAway)
}

func OfferLogos() { logosHere.Store(logosOffered) }

func LogosReady() bool { return logosHere.Load() == logosReady && HasProgramLogos() }

func LogosCanShow() bool { return logosHere.Load() != logosAway && HasProgramLogos() }

func SetProgramLogos(on bool) { logosOn.Store(on && HasProgramLogos()) }

func ProgramLogosOn() bool { return logosOn.Load() }

func SetLogoNote(s string) { logoNote.Store(s) }

func LogoNote() string {
	s, _ := logoNote.Load().(string)
	return s
}

func logoIndex(id string) int {
	for i, x := range logoOrder {
		if x == id {
			return i + 1
		}
	}
	return 0
}

func logoToken(id string) string {
	if !logosOn.Load() || !hasLogo(id) {
		return ""
	}
	left := logoTokenBase + rune(2*logoIndex(id))
	return string([]rune{left, left + 1})
}

func ProgramLogo(id string) string { return logoToken(id) }

func logoTokenOf(r rune) (idx int, left bool, ok bool) {
	off := r - logoTokenBase
	if off < 2 || off >= rune(2*(len(logoOrder)+1)) {
		return 0, false, false
	}
	return int(off / 2), off%2 == 0, true
}

func isLogoToken(r rune) bool {
	_, _, ok := logoTokenOf(r)
	return ok
}

func logoOnLight() bool {
	bg, ok := parseHex(string(ThemeBG))
	if !ok {
		return false
	}
	sel, ok := parseHex(string(ThemeSelected))
	if !ok {
		sel = bg
	}
	reads := func(ink rgb) float64 { return min(contrast(ink, bg), contrast(ink, sel)) }
	return reads(rgb{0, 0, 0}) > reads(rgb{255, 255, 255})
}

func logoImage(idx int) uint32 {
	id := logoImageBase + uint32(idx)
	if hasLogo(logoOrder[idx-1]+logoLightSuffix) && logoOnLight() {
		id += logoLightImages
	}
	return id
}

func logoCells(idx int) string {
	id := logoImage(idx)
	var b strings.Builder
	b.WriteString("\x1b[38;2;")
	b.WriteString(strconv.Itoa(int(id>>16&0xff)) + ";" + strconv.Itoa(int(id>>8&0xff)) + ";" + strconv.Itoa(int(id&0xff)) + "m")
	for _, col := range logoDiacritics {
		b.WriteRune(logoPlaceholder)
		b.WriteRune(logoDiacritics[0])
		b.WriteRune(col)
	}
	return b.String()
}

func DrawLogos(frame string) string {
	if !logosOn.Load() || !strings.ContainsFunc(frame, isLogoToken) {
		return frame
	}
	var b strings.Builder
	b.Grow(len(frame) + 64)
	var sgr []string
	for i := 0; i < len(frame); {
		c := frame[i]
		if c == '\n' {
			sgr = sgr[:0]
			b.WriteByte(c)
			i++
			continue
		}
		if c == 0x1b && i+1 < len(frame) && frame[i+1] == '[' {
			j := i + 2
			for j < len(frame) && (frame[j] < 0x40 || frame[j] > 0x7e) {
				j++
			}
			if j >= len(frame) {
				b.WriteString(frame[i:])
				break
			}
			seq := frame[i : j+1]
			if frame[j] == 'm' {
				if p := frame[i+2 : j]; p == "" || p == "0" {
					sgr = sgr[:0]
				} else {
					sgr = append(sgr, seq)
				}
			}
			b.WriteString(seq)
			i = j + 1
			continue
		}
		r, n := utf8.DecodeRuneInString(frame[i:])
		idx, left, ok := logoTokenOf(r)
		if !ok {
			b.WriteString(frame[i : i+n])
			i += n
			continue
		}
		if left {
			r2, n2 := utf8.DecodeRuneInString(frame[i+n:])
			if idx2, left2, ok2 := logoTokenOf(r2); ok2 && !left2 && idx2 == idx {
				b.WriteString(logoCells(idx))
				b.WriteString("\x1b[39m")
				for _, s := range sgr {
					b.WriteString(s)
				}
				i += n + n2
				continue
			}
		}
		b.WriteByte(' ')
		i += n
	}
	return b.String()
}

func LogoTransmit(inTmux bool) []byte {
	logoMu.RLock()
	defer logoMu.RUnlock()
	var b bytes.Buffer
	for i, id := range logoOrder {
		image := logoImageBase + uint32(i+1)
		if data, ok := logoFiles[id]; ok {
			sendLogo(&b, image, data, inTmux)
		}
		if data, ok := logoFiles[id+logoLightSuffix]; ok {
			sendLogo(&b, image+logoLightImages, data, inTmux)
		}
	}
	return b.Bytes()
}

func sendLogo(b *bytes.Buffer, image uint32, data []byte, inTmux bool) {
	enc := base64.StdEncoding.EncodeToString(data)
	first := true
	for {
		n := min(logoChunk, len(enc))
		chunk := enc[:n]
		enc = enc[n:]
		more := "0"
		if len(enc) > 0 {
			more = "1"
		}
		ctl := "m=" + more
		if first {
			ctl = "a=T,U=1,f=100,i=" + strconv.FormatUint(uint64(image), 10) + ",c=2,r=1,q=2,m=" + more
			first = false
		}
		seq := "\x1b_G" + ctl + ";" + chunk + "\x1b\\"
		if inTmux {
			seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
		}
		b.WriteString(seq)
		if len(enc) == 0 {
			return
		}
	}
}

type LockedOutput struct {
	mu   sync.Mutex
	f    *os.File
	rows screenRows
}

func NewLockedOutput(f *os.File) *LockedOutput { return &LockedOutput{f: f} }

func (o *LockedOutput) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	began := time.Now()
	small := o.rows.shrink(b)
	n, err := o.f.Write(small)
	noteWrite(time.Since(began))
	if err != nil || n < len(small) {
		o.rows.forget()
		return min(n, len(b)), err
	}
	return len(b), nil
}

func (o *LockedOutput) Read(b []byte) (int, error) { return o.f.Read(b) }
func (o *LockedOutput) Close() error               { return o.f.Close() }
func (o *LockedOutput) Fd() uintptr                { return o.f.Fd() }
func (o *LockedOutput) Name() string               { return o.f.Name() }
