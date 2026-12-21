package pipeline

import (
	"bytes"
	"encoding/xml"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/logview"
)

var updateTracks = flag.Bool("update-tracks", false, "rewrite the tracks goldens")

func tracksFacts() Facts {
	a, b, c := oid('a'), oid('b'), oid('c')
	f := Facts{
		Projects: []Project{
			{ID: "p1", Name: "lantern", Lead: "keeper", Git: GitYes, Repo: "maker/lantern", RepoKnown: true},
			{ID: "p2", Name: "orchard", Git: GitYes, RepoKnown: true},
		},
		GH:       okGH(),
		Now:      at(102),
		FlowRead: true,
		Agents: []Agent{
			{Key: "k1", ProjectID: "p1", Name: "builder", Role: "agent", State: StateWorking, Branch: "feat/basket-page", Top: "/w/1"},
			{Key: "k2", ProjectID: "p1", Name: "scout", Role: "agent", State: StateIdle, Branch: "spike/search", Top: "/w/2"},
			{Key: "k3", ProjectID: "p1", Name: "asker", Role: "agent", State: StateNeedsYou, Branch: "fix/login-form", Top: "/w/3"},
			{Key: "k4", ProjectID: "p2", Name: "grower", Role: "agent", State: StateWorking, Branch: "seed-list", Top: "/w/4"},
		},
		PRs: []PR{
			{Repo: "maker/lantern", Number: 12, Title: "add the basket page", HeadRef: "feat/basket-page", ProjectID: "p1", Updated: at(40),
				Pull: pull(12, a, b).stamp(41, "Review", b, "findings")},
			{Repo: "maker/lantern", Number: 14, Title: "tidy the font sizes", HeadRef: "font-sizes", ProjectID: "p1", Updated: at(70),
				Pull: pull(14, c)},
			{Repo: "maker/lantern", Number: 15, Title: "count visits per day", HeadRef: "visits", ProjectID: "p1", Updated: at(90),
				Pull: pull(15, a, b).review(5, "CHANGES_REQUESTED", a).review(9, "APPROVED", b).checks("SUCCESS")},
		},
		Merged: []MergedPR{{Repo: "maker/lantern", Number: 11, Title: "show the opening hours", HeadRef: "hours", ProjectID: "p1", MergedAt: at(30)}},
	}
	return f
}

func tracksOf(f Facts) Tracks { return BuildTracks(BuildFlow(f), f.Now, logview.MaskSecrets) }

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateTracks {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update-tracks to write it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs:\n%s", name, got)
	}
}

func TestTracksTextGolden(t *testing.T) {
	golden(t, "tracks.txt", []byte(TracksText(tracksOf(tracksFacts()))))
}

func TestTracksSVGGolden(t *testing.T) {
	golden(t, "tracks.svg", TracksSVG(tracksOf(tracksFacts())))
}

func TestTracksShowEachPieceOfWorkOnceWithItsStep(t *testing.T) {
	tr := tracksOf(tracksFacts())
	want := map[string]BlockID{
		"#12 add the basket page":    InFix,
		"#14 tidy the font sizes":    InReview,
		"#15 count visits per day":   YourWord,
		"#11 show the opening hours": MergedToday,
		"search":                     Working,
		"login-form":                 Working,
	}
	got := map[string]int{}
	for _, r := range tr.Projects[0].Rows {
		got[r.Name]++
		step, ok := want[r.Name]
		if !ok {
			t.Errorf("unexpected row %q", r.Name)
			continue
		}
		for i, s := range TrackSteps {
			if r.At[i] != (s == step) {
				t.Errorf("%q: step %s marked %v", r.Name, s, r.At[i])
			}
		}
	}
	for name := range want {
		if got[name] != 1 {
			t.Errorf("%q drawn %d times", name, got[name])
		}
	}
	if len(tr.Projects) != 2 || tr.Projects[1].Note != FoldNoRemote {
		t.Errorf("second project %+v", tr.Projects[1:])
	}
}

func TestTracksMarkReportsAndGuessesWithTheLegend(t *testing.T) {
	tr := tracksOf(tracksFacts())
	marks := map[string]string{}
	for _, r := range tr.Projects[0].Rows {
		marks[r.Name] = r.Mark
	}
	if marks["#12 add the basket page"] != "†" {
		t.Errorf("a reported finding is not marked †: %q", marks["#12 add the basket page"])
	}
	if marks["#15 count visits per day"] != "" {
		t.Errorf("seen work is marked %q", marks["#15 count visits per day"])
	}
	f := tracksFacts()
	f.PRs[0].Pull = pull(12, oid('a'))
	tr = tracksOf(f)
	for _, r := range tr.Projects[0].Rows {
		if r.Name == "#12 add the basket page" && r.Mark != "≈" {
			t.Errorf("a pull request linked by the branch's name is marked %q, want ≈", r.Mark)
		}
	}
	text, svg := TracksText(tr), string(TracksSVG(tr))
	for _, out := range []string{text, svg} {
		for _, want := range []string{"† reported, not seen", "≈ a guess"} {
			if !strings.Contains(out, want) {
				t.Errorf("no %q in\n%s", want, out)
			}
		}
	}
}

func hostileFacts() Facts {
	long := strings.Repeat("very long title ", 40)
	evil := []string{
		"\x1b]52;c;ZXZpbA==\x07grab", "\x1b[2J\x1b[31mred", "\u202eevil\u202c", "\u2066iso\u2069", "<script>alert(1)</script>",
		"]]>", "\"quoted\" 'single' & amp", "/Users/someone/secret/plans", "~/notes/private", "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ",
		"tab\there\nnewline", "zero\u200bwidth", "\ufeffbom", long,
	}
	f := Facts{
		Projects: []Project{{ID: "p", Name: "<b>proj</b>\x1b[1m" + long, Git: GitYes, Repo: "o/r", RepoKnown: true}},
		GH:       okGH(),
		Now:      at(102),
		FlowRead: true,
	}
	for i, s := range evil {
		n := 100 + i
		f.PRs = append(f.PRs, PR{Repo: "o/r", Number: n, Title: s, HeadRef: "h" + s, ProjectID: "p", Updated: at(10), Pull: pull(n, oid('a'))})
		f.Agents = append(f.Agents, Agent{Key: "k" + s, ProjectID: "p", Name: s, Role: "agent", State: StateWorking, Branch: "b/" + s, Top: "/t/" + s})
	}
	return f
}

var hostileBits = []string{"\x1b", "\x07", "\u202e", "\u202c", "\u2066", "\u2069", "\u200b", "\ufeff", "/Users/", "~/notes",
	"sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ", "\t"}

var markupBits = []string{"<script", "]]>", "<b>", "\"quoted", "'single"}

func TestTracksHoldNoHostileTextUnescaped(t *testing.T) {
	tr := tracksOf(hostileFacts())
	text := TracksText(tr)
	svg := TracksSVG(tr)
	for _, bad := range hostileBits {
		if strings.Contains(text, bad) {
			t.Errorf("the text holds %q", bad)
		}
		if bytes.Contains(svg, []byte(bad)) {
			t.Errorf("the SVG holds %q", bad)
		}
	}
	for _, bad := range markupBits {
		if bytes.Contains(svg, []byte(bad)) {
			t.Errorf("the SVG holds %q unescaped", bad)
		}
	}
	if !bytes.Contains(svg, []byte("&lt;script&gt;")) {
		t.Error("the title with a script tag is not in the SVG as text")
	}
	for i, line := range strings.Split(text, "\n") {
		if w := ansi.StringWidth(line); w > 170 {
			t.Errorf("text line %d is %d wide", i, w)
		}
		for _, r := range line {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				t.Errorf("text line %d holds %U", i, r)
			}
		}
	}
	if strings.Contains(text, strings.Repeat("very long title ", 4)) {
		t.Error("a long title was not clipped")
	}
	checkSVGShape(t, svg)
}

func checkSVGShape(t *testing.T, svg []byte) {
	t.Helper()
	allowed := map[string]map[string]bool{
		"svg":    {"xmlns": true, "width": true, "height": true, "viewBox": true, "font-family": true, "font-size": true},
		"rect":   {"x": true, "y": true, "width": true, "height": true, "rx": true, "fill": true},
		"text":   {"x": true, "y": true, "fill": true, "text-anchor": true},
		"circle": {"cx": true, "cy": true, "r": true, "fill": true, "stroke": true, "stroke-width": true},
		"line":   {"x1": true, "y1": true, "x2": true, "y2": true, "stroke": true, "stroke-width": true},
	}
	d := xml.NewDecoder(bytes.NewReader(svg))
	d.Strict = true
	texts := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("the SVG is not well formed: %v", err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			attrs, ok := allowed[v.Name.Local]
			if !ok {
				t.Errorf("element %q in the SVG", v.Name.Local)
				continue
			}
			for _, a := range v.Attr {
				if !attrs[a.Name.Local] || a.Name.Space != "" && a.Name.Local != "xmlns" {
					t.Errorf("attribute %q on %s", a.Name.Local, v.Name.Local)
				}
				if strings.Contains(a.Value, "http") && a.Name.Local != "xmlns" {
					t.Errorf("a link in %s=%q", a.Name.Local, a.Value)
				}
			}
		case xml.CharData:
			s := string(v)
			if strings.TrimSpace(s) == "" {
				continue
			}
			texts++
			if w := ansi.StringWidth(s); w > 140 {
				t.Errorf("a text of width %d: %q", w, s)
			}
			for _, r := range s {
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
					t.Errorf("text %q holds %U", s, r)
				}
			}
		case xml.ProcInst, xml.Directive, xml.Comment:
			t.Errorf("the SVG holds %T", v)
		}
	}
	if texts == 0 {
		t.Error("the SVG has no text")
	}
}

func TestTracksAreBounded(t *testing.T) {
	f := Facts{GH: okGH(), Now: at(102), FlowRead: true}
	for p := 0; p < TrackMaxProjects+5; p++ {
		id := "p" + strings.Repeat("x", p)
		f.Projects = append(f.Projects, Project{ID: id, Name: "project", Git: GitYes, Repo: "o/" + id, RepoKnown: true})
		for i := 0; i < 10; i++ {
			n := p*100 + i + 1
			f.PRs = append(f.PRs, PR{Repo: "o/" + id, Number: n, Title: "work", HeadRef: "h", ProjectID: id, Updated: at(1), Pull: pull(n, oid('a'))})
		}
	}
	tr := tracksOf(f)
	rows, more := 0, 0
	for _, p := range tr.Projects {
		rows += len(p.Rows)
		more += p.More
	}
	if len(tr.Projects) != TrackMaxProjects || tr.Hidden != 5 || rows != TrackMaxRows || more == 0 {
		t.Errorf("projects %d hidden %d rows %d more %d", len(tr.Projects), tr.Hidden, rows, more)
	}
	text := TracksText(tr)
	if !strings.Contains(text, "more not drawn") || !strings.Contains(text, "5 more projects not drawn") {
		t.Error("the cut is not said")
	}
	checkSVGShape(t, TracksSVG(tr))
}
