package machines

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sample() Snapshot {
	return Snapshot{Host: "studio", Time: time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC), Rows: []Row{
		{ID: "head:", Project: "Personal", Heading: true, Header: true, Name: "This project: Personal", Fold: "▼", ShortName: "Personal"},
		{ID: "claude:ab12", Project: "Personal", Runtime: "claude", Pane: "%12", Name: "planner", State: "working", Age: "5m", Label: "A",
			Catch: "← from scout: done", CatchAge: "5m", Last: "All tests pass."},
		{ID: "worker:ab12/w1", Project: "Personal", CrewWorker: true, Pane: "%12", Indent: "  ↳ ", Name: "fix the tests"},
	}}
}

func encodeLine(t *testing.T, s Snapshot) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Encode(&buf, s); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRoundTrip(t *testing.T) {
	line := encodeLine(t, sample())
	if bytes.Count(line, []byte("\n")) != 1 || !bytes.HasSuffix(line, []byte("\n")) {
		t.Fatalf("want exactly one line, got %q", line)
	}
	if !bytes.HasPrefix(line, []byte(`{"arbor_report":1,`)) {
		t.Fatalf("the version must come first: %s", line)
	}
	got, err := Decode(line)
	if err != nil {
		t.Fatal(err)
	}
	want := sample()
	if got.Version != Version || got.Host != want.Host || !got.Time.Equal(want.Time) || len(got.Rows) != 3 {
		t.Fatalf("round trip changed the snapshot: %+v", got)
	}
	for i := range want.Rows {
		if got.Rows[i] != want.Rows[i] {
			t.Fatalf("row %d:\n got %+v\nwant %+v", i, got.Rows[i], want.Rows[i])
		}
	}
}

func TestEmptyRowsIsAList(t *testing.T) {
	line := encodeLine(t, Snapshot{Host: "h"})
	if !bytes.Contains(line, []byte(`"rows":[]`)) {
		t.Fatalf("want an empty list, got %s", line)
	}
	if _, err := Decode(line); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode([]byte(`{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","rows":null}`)); err == nil {
		t.Fatal("rows null was accepted")
	}
}

func TestOtherVersionIsTyped(t *testing.T) {
	for _, line := range []string{
		`{"arbor_report":2,"host":"h","time":"2026-11-18T09:30:00Z","rows":[],"new_field":true}`,
		`{"arbor_report":0}`,
	} {
		_, err := Decode([]byte(line))
		var ve *VersionError
		if !errors.As(err, &ve) {
			t.Fatalf("%s: want a *VersionError, got %v", line, err)
		}
		if !strings.Contains(err.Error(), "update Arbor") {
			t.Fatalf("the error should say to update Arbor: %v", err)
		}
	}
}

func TestDecodeRefuses(t *testing.T) {
	const pre = `{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","rows":`
	long := strings.Repeat("x", MaxString+1)
	cases := map[string]string{
		"not json":       `hello`,
		"no version":     `{"host":"h","rows":[]}`,
		"version string": `{"arbor_report":"1","host":"h","rows":[]}`,
		"two values":     pre + `[]} {}`,
		"no id":          pre + `[{"id":""}]}`,
		"repeated id":    pre + `[{"id":"a"},{"id":"a"}]}`,
		"pane word":      pre + `[{"id":"a","pane":"main"}]}`,
		"pane flag":      pre + `[{"id":"a","pane":"-t"}]}`,
		"pane extra":     pre + `[{"id":"a","pane":"%12;kill-server"}]}`,
		"pane newline":   pre + `[{"id":"a","pane":"%12\n"}]}`,
		"escape in name": pre + `[{"id":"a","name":"x\u001b[2J"}]}`,
		"long name":      pre + `[{"id":"a","name":"` + long + `"}]}`,
		"long host":      `{"arbor_report":1,"host":"` + strings.Repeat("h", MaxHost+1) + `","time":"2026-11-18T09:30:00Z","rows":[]}`,
	}
	for name, line := range cases {
		if _, err := Decode([]byte(line)); err == nil {
			t.Errorf("%s: accepted %.80s", name, line)
		}
	}
}

// A newer Arbor may send fields this one does not know: they are ignored,
// and every other check still holds for the fields that are known.
func TestDecodeIgnoresUnknownFields(t *testing.T) {
	const pre = `{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","extra":{"x":[1,2]},"rows":`
	s, err := Decode([]byte(pre + `[{"id":"a","name":"planner","colour":"red","pane":"%3"}]}`))
	if err != nil {
		t.Fatalf("unknown fields were refused: %v", err)
	}
	if len(s.Rows) != 1 || s.Rows[0].Name != "planner" || s.Rows[0].Pane != "%3" {
		t.Fatalf("the known fields were not read: %+v", s.Rows)
	}
	for name, line := range map[string]string{
		"bad pane":        pre + `[{"id":"a","colour":"red","pane":"main"}]}`,
		"escape in name":  pre + `[{"id":"a","colour":"red","name":"x\u001b[2J"}]}`,
		"wrong type":      pre + `[{"id":"a","name":5}]}`,
		"repeated id":     pre + `[{"id":"a","new":1},{"id":"a"}]}`,
		"two values":      pre + `[]} {}`,
		"escape in catch": pre + `[{"id":"a","catch":"x\u0007"}]}`,
		"long last":       pre + `[{"id":"a","last":"` + strings.Repeat("x", MaxString+1) + `"}]}`,
	} {
		if _, err := Decode([]byte(line)); err == nil {
			t.Errorf("%s: accepted %.80s", name, line)
		}
	}
}

func TestDecodeRefusesTooManyRows(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","rows":[`)
	for i := 0; i <= MaxRows; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"id":"r` + strconv.Itoa(i) + `"}`)
	}
	b.WriteString("]}")
	if _, err := Decode([]byte(b.String())); err == nil || !strings.Contains(err.Error(), "rows") {
		t.Fatalf("want a refusal for %d rows, got %v", MaxRows+1, err)
	}
}

func TestDecodeRefusesALongLine(t *testing.T) {
	line := append([]byte(`{"arbor_report":1,"host":"`), bytes.Repeat([]byte("h"), MaxLine)...)
	if _, err := Decode(line); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("want a refusal for the line size, got %v", err)
	}
}

func TestEncodeRefusesWhatDecodeWould(t *testing.T) {
	s := sample()
	s.Rows[1].Pane = "12"
	var buf bytes.Buffer
	if err := Encode(&buf, s); err == nil || buf.Len() != 0 {
		t.Fatalf("Encode wrote a bad pane: %v %q", err, buf.String())
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x1b[31mb\nc", 100); got != "a [31mb c" {
		t.Fatalf("got %q", got)
	}
	if got := Clean("ééé", 5); got != "éé" { // cut at a character boundary
		t.Fatalf("got %q", got)
	}
	if err := checkText("x", Clean("\x7f"+strings.Repeat("y", 2000), MaxString), MaxString); err != nil {
		t.Fatal(err)
	}
}

func TestValidPane(t *testing.T) {
	for _, ok := range []string{"%0", "%12", "%123456"} {
		if !ValidPane(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", "%", "12", "%a", "%12 ", " %12", "%-1", "=s:", "%12\n"} {
		if ValidPane(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Unicode format characters (a right-to-left override, zero-width ones, a
// soft hyphen ...) can make what is drawn differ from what was sent: Decode
// refuses them in every text field, and Clean replaces them with spaces.
func TestFormatCharacters(t *testing.T) {
	const pre = `{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","rows":`
	for _, f := range []string{"\u202e", "\u202d", "\u2066", "\u2069", "\u200b", "\u200d", "\u200e", "\u00ad", "\ufeff", "\U000e0001"} {
		esc := strconv.QuoteToASCII(f) // the JSON form of the character, quotes included
		esc = esc[1 : len(esc)-1]
		if r := []rune(f)[0]; r > 0xffff { // JSON writes it as a surrogate pair
			b, _ := json.Marshal(f)
			esc = strings.Trim(string(b), "\"")
		}
		for _, field := range []string{"name", "title", "state", "catch", "last", "project", "summary"} {
			line := pre + `[{"id":"a","` + field + `":"plan` + esc + `ner"}]}`
			if _, err := Decode([]byte(line)); err == nil || !strings.Contains(err.Error(), "format character") {
				t.Errorf("%q in %s: err = %v", f, field, err)
			}
		}
		if _, err := Decode([]byte(pre + `[{"id":"a` + esc + `"}]}`)); err == nil {
			t.Errorf("%q in an id: accepted", f)
		}
		if _, err := Decode([]byte(`{"arbor_report":1,"host":"st` + esc + `udio","time":"2026-11-18T09:30:00Z","rows":[]}`)); err == nil {
			t.Errorf("%q in the host: accepted", f)
		}
		got := Clean("evil"+f+"name", MaxString)
		if got != "evil name" {
			t.Errorf("Clean(%q) = %q", f, got)
		}
		if err := checkText("x", got, MaxString); err != nil {
			t.Errorf("Clean(%q) is still refused: %v", f, err)
		}
	}
	// Accents, CJK and emoji are fine.
	s := sample()
	s.Rows[1].Name, s.Rows[1].Title = "café 計画", "ship it 🚀"
	if _, err := Decode(encodeLine(t, s)); err != nil {
		t.Fatalf("plain Unicode was refused: %v", err)
	}
	// Encode refuses what Decode would.
	s.Rows[1].Title = "abc\u202ecba"
	var buf bytes.Buffer
	if err := Encode(&buf, s); err == nil || buf.Len() != 0 {
		t.Fatalf("Encode wrote a format character: %v", err)
	}
}

// Ident is a field added after version 1 went out: it round-trips, an older
// Arbor's line (none) still decodes with no identity, an older Arbor reading
// a newer line ignores it, and it is checked like every other text.
func TestIdentIsAnOptionalLaterField(t *testing.T) {
	s := sample()
	s.Rows[1].Ident = "outside:4242:Tue Nov 18 09:00:00 2026"
	got, err := Decode(encodeLine(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if got.Rows[1].Ident != s.Rows[1].Ident || got.Rows[0].Ident != "" {
		t.Fatalf("idents %q and %q", got.Rows[1].Ident, got.Rows[0].Ident)
	}
	if bytes.Contains(encodeLine(t, sample()), []byte(`"ident"`)) {
		t.Error("a row with no identity sends an ident field")
	}
	old := `{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","rows":[{"id":"claude:a","pane":"%1","name":"a"}]}`
	if got, err := Decode([]byte(old)); err != nil || got.Rows[0].Ident != "" {
		t.Fatalf("an older Arbor's line: %+v, %v", got, err)
	}
	var older struct {
		Rows []struct {
			ID string `json:"id"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(encodeLine(t, s), &older); err != nil || older.Rows[1].ID != "claude:ab12" {
		t.Fatalf("a reader that does not know ident: %+v, %v", older, err)
	}
	bad := `{"arbor_report":1,"host":"h","time":"2026-11-18T09:30:00Z","rows":[{"id":"a","ident":"x\u001b[2J"}]}`
	if _, err := Decode([]byte(bad)); err == nil || !strings.Contains(err.Error(), "ident") {
		t.Fatalf("an ident with an escape: %v", err)
	}
}
