package claudeagents

import "testing"

func TestCommentsAndListsOverLinesAreReadAsYAMLReadsThem(t *testing.T) {
	text := "---\nname: \"one # two\" # three\nmodel: opus # four\nnote: it's # five\ntools: [\n  Read, # six\n  \"a ] b\"\n]\ncolor: blue#1\nlist:\n  - \"x # y\" # seven\n  - z\ntext: |\n  keep # this\n---\nbody\n"
	fields, body, err := ParseFrontmatter(text)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"name": "one # two", "model": "opus", "note": "it's", "tools": "[ Read, \"a ] b\" ]", "color": "blue#1", "list": "\"x # y\", z", "text": "keep # this"}
	for _, f := range fields {
		if f.Value != want[f.Key] {
			t.Errorf("%s = %q, want %q", f.Key, f.Value, want[f.Key])
		}
	}
	if len(fields) != len(want) || body != "body\n" {
		t.Errorf("%+v %q", fields, body)
	}
}
