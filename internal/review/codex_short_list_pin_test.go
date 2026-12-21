package review

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestPinTheCodexShortListInThePicker(t *testing.T) {
	h := newHost()
	h.settings = map[string]string{keys.Codex: "gpt-s"}
	rv := pickerOn(h, "", codexRole("gpt-own"), claudeRole("opus"), codexRole(""))
	if got := rv.Models[0].Options; !slices.Equal(got, []string{"gpt-own", ""}) || rv.Models[0].Model() != "gpt-own" {
		t.Errorf("codex role with a model: %q on %q", got, rv.Models[0].Model())
	}
	if got := rv.Models[2].Options; !slices.Equal(got, []string{""}) {
		t.Errorf("codex role with no model: %q", got)
	}
	row := rv.PickerView().Rows[0]
	if row.Model != "gpt-own" || row.CanLeft || !row.CanRight || row.Note != "" {
		t.Errorf("picker row %+v", row)
	}
	rv.HandleKey(h, key("l"))
	row = rv.PickerView().Rows[0]
	if row.Model != "default" || row.CanRight || row.Note != "(usually gpt-own)" {
		t.Errorf("stepped row %+v", row)
	}
	rv.HandleKey(h, key("j"))
	tab(rv, h)
	if got := rv.Models[1].Options; !slices.Equal(got, []string{"gpt-s", ""}) || rv.Models[1].Model() != "gpt-s" {
		t.Errorf("claude role switched to codex: %q on %q", got, rv.Models[1].Model())
	}
}
