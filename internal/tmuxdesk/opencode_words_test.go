package tmuxdesk

import (
	"strings"
	"testing"
)

func TestOpenCodeAtWorkIsNamedInARefusal(t *testing.T) {
	look := realOpenCode(t, "session-idle-120")
	look.rows = append(append([]string(nil), look.rows...), "  ⬝⬝■■⬝⬝  esc interrupt")
	if why := look.inTheWay(); why != OpenCodeWorkingWhy {
		t.Errorf("r says %q", why)
	}
	if why := look.stopBlocked(); why != OpenCodeWorkingWhy {
		t.Errorf(":restart says %q", why)
	}
}

func TestOnlyAMeasuredWidthIsCalledTooNarrow(t *testing.T) {
	for name, want := range map[string]string{
		"home-empty-30":    OpenCodeNarrowWhy,
		"shell-mode-120":   OpenCodeShellWhy,
		"palette-120":      OpenCodeDialogWhy,
		"command-list-120": BoxHeldWhy,

		"pasted-at-file-list-120": BoxHeldWhy,
	} {
		if _, why := OpenCodeReadiness(realOpenCode(t, name).plain()); why != want {
			t.Errorf("%s: %q, want %q", name, why, want)
		}
	}
	wide := strings.Replace(realOpenCode(t, "shell-mode-120").plain(), openCodeShellKeys, "esc something else", 1)
	if r, why := OpenCodeReadiness(wide); r == Ready || strings.Contains(why, OpenCodeTooNarrow) {
		t.Errorf("a wide pane: %v %q", r, why)
	}
}
