package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests cover Identities as a page of its own: Settings has no Identities
// tab, the page opens from Home's row and from :identities, and it reads well
// at 80 columns.

// Settings' tab strip is Agents, Theme, Alerts, Autopilot, MCP, Advanced. No key
// reaches an Identities page, and the strip never names one.
func TestSettingsHasNoIdentitiesTab(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	want := []string{"Agents", "Theme", "Alerts", "Autopilot", "MCP", "Advanced"}
	for i := 0; i < 2*len(want); i++ {
		strip := ansi.Strip(m.View())
		if strings.Contains(strip, "Identities") {
			t.Fatalf("tab %d: the strip has an Identities page:\n%s", m.keys.Tab(), strip)
		}
		for _, name := range want {
			if !strings.Contains(strip, name) {
				t.Fatalf("tab %d: the strip lacks %q:\n%s", m.keys.Tab(), name, strip)
			}
		}
		if m.keys.Tab() == settingsview.TabRoles || m.one.overlay != ovSettings {
			t.Fatalf("step %d: Settings landed on the Identities page (tab %d, overlay %q)", i, m.keys.Tab(), m.one.overlay.name())
		}
		press(m, "]")
	}
}

// :identities and Home's row open the page, and Settings opened after it is
// on a tab of the strip again.
func TestIdentitiesPageOpensFromColonAndSettingsAfterItIsOnGeneral(t *testing.T) {
	sc := oneSceneKeys(t, 120, 40)
	m := sc.m
	colon(m, "identities")
	if m.one.overlay != ovIdentities || m.keys.Tab() != settingsview.TabRoles {
		t.Fatalf(":identities opened %q on tab %d", m.one.overlay.name(), m.keys.Tab())
	}
	text := oneScreenText(m)
	if !strings.Contains(text, "arbor › Identities") {
		t.Errorf("no page title:\n%s", text)
	}
	for _, not := range []string{"General", "Backends", "Notifications"} {
		if strings.Contains(text, not) {
			t.Errorf("the Identities page shows the Settings tab strip (%q):\n%s", not, text)
		}
	}
	// [ and ] are not tabs here.
	press(m, "]")
	if m.one.overlay != ovIdentities || m.keys.Tab() != settingsview.TabRoles {
		t.Errorf("] left the page: overlay %q tab %d", m.one.overlay.name(), m.keys.Tab())
	}
	press(m, "esc")
	colon(m, "settings")
	if m.one.overlay != ovSettings || m.keys.Tab() != settingsview.TabAgents {
		t.Errorf("Settings after Identities: overlay %q tab %d", m.one.overlay.name(), m.keys.Tab())
	}
}

// W and the flip key work on the page like on the others: they close it and
// do what they do on the list.
func TestWAndFlipKeyWorkOnTheIdentitiesPage(t *testing.T) {
	sc := oneSceneKeys(t, 120, 40)
	m := sc.m
	colon(m, "identities")
	press(m, flipKey)
	if m.one.overlay != ovNone {
		t.Errorf("the flip key left the Identities page open (overlay %q)", m.one.overlay.name())
	}
}

// W with nothing waiting keeps the page open and says so (it used to close
// the page and say it on the list).
func TestWWithNothingWaitingKeepsTheIdentitiesPageOpen(t *testing.T) {
	e := rolesEnv(t) // no agent waits here
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m := e.m
	m.openOverlay(ovIdentities)
	m.View()
	press(m, nextUpKey)
	if m.one.overlay != ovIdentities || m.notice != "Nothing is waiting for you" {
		t.Errorf("overlay %q notice %q", m.one.overlay.name(), m.notice)
	}
}

// Every permission mode is said by what it does, never as "<mode> mode".
func TestIdentitiesPagePermissionWordsPerMode(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	for mode, want := range map[string]string{
		"manual": "Permissions: asks first", "acceptEdits": "asks first, but edits files without asking", "plan": "plans first",
		"auto": "auto: decides by itself", "dontAsk": "doesn't ask: only what is already allowed",
	} {
		writeRoleFile(t, e, "perm.md", "---\nname: Perm\nkind: agent\nbackend: claudecode\npermission: "+mode+"\n---\nhi\n")
		e.m.keys.ReloadRoles(e.m.settingsHost(), "perm.md")
		if text := pageText(e.m); !strings.Contains(text, want) || strings.Contains(text, " mode") {
			t.Errorf("permission %s: want %q, got:\n%s", mode, want, text)
		}
	}
	// A headless role with a mode set shows it too; one without shows none.
	writeRoleFile(t, e, "perm.md", "---\nname: Perm\nkind: headless\nbackend: claudecode\npermission: plan\n---\nhi\n")
	e.m.keys.ReloadRoles(e.m.settingsHost(), "perm.md")
	if text := pageText(e.m); !strings.Contains(text, "Permissions: plans first") {
		t.Errorf("headless permission not shown:\n%s", text)
	}
}

// The delete question names the identity, then the file; a long prompt fills
// the pane; a prompt edited outside Arbor shows when the page is shown again.
func TestIdentitiesPageDeleteQuestionLongPromptAndRefresh(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	var long strings.Builder
	for i := 1; i <= 15; i++ {
		long.WriteString("line number " + strings.Repeat("x", i) + "\n")
	}
	writeRoleFile(t, e, "tiny-prompter.md", "---\nname: Tiny prompter\nkind: agent\nbackend: claudecode\n---\n"+long.String())
	e.m.keys.ReloadRoles(e.m.settingsHost(), "tiny-prompter.md")
	text := pageText(e.m)
	if !strings.Contains(text, "line number "+strings.Repeat("x", 15)) {
		t.Errorf("a long prompt stops early:\n%s", text)
	}
	press(e.m, "d")
	if text := pageText(e.m); !strings.Contains(text, "Delete the identity Tiny prompter? y/n (deletes tiny-prompter.md)") {
		t.Errorf("delete question:\n%s", text)
	}
	press(e.m, "n")
	writeRoleFile(t, e, "tiny-prompter.md", "---\nname: Tiny prompter\nkind: agent\nbackend: claudecode\n---\nEdited elsewhere.\n")
	press(e.m, "esc")
	e.m.openOverlay(ovIdentities)
	selectRole(t, e.m, "Tiny prompter")
	if text := pageText(e.m); !strings.Contains(text, "Edited elsewhere.") {
		t.Errorf("the page shows an old prompt:\n%s", text)
	}
}

// The page's keys line is one line at the bottom of the right pane and names
// every action; at 80x24 names and the prompt preview are not cut.
func TestIdentitiesPageAt80And120(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		e := rolesEnv(t)
		send(e.m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		e.m.openOverlay(ovIdentities)
		selectRole(t, e.m, "Lead")
		view := e.m.View()
		assertFits(t, view, size[0], size[1])
		plain := ansi.Strip(view)
		for _, want := range []string{"Agents", "Background jobs", "Reviews", "Crew worker  sonnet", "Be a lead.", "e opens the full prompt", "↵ edit", "e prompt", "n new"} {
			if !strings.Contains(plain, want) {
				t.Errorf("%dx%d: the page lacks %q:\n%s", size[0], size[1], want, plain)
			}
		}
		for _, key := range []string{"v variant", "r rename", "d delete"} { // whole words; two lines at 80 columns
			if !strings.Contains(plain, key) {
				t.Errorf("%dx%d: the keys line lacks %q:\n%s", size[0], size[1], key, plain)
			}
		}
		if strings.Contains(plain, "codex  codex") || strings.Contains(plain, "␣ fold") {
			t.Errorf("%dx%d: a repeated tag or a key that does not apply here:\n%s", size[0], size[1], plain)
		}
		if strings.Contains(plain, "…") {
			t.Errorf("%dx%d: something is cut with an ellipsis:\n%s", size[0], size[1], plain)
		}
		if strings.Contains(plain, "prompt_file") || strings.Contains(plain, ": -") {
			t.Errorf("%dx%d: raw key: value lines or empty fields show:\n%s", size[0], size[1], plain)
		}
		// Every row, and the form, still fit.
		for i := 0; i < e.m.keys.RowCount(); i++ {
			*e.m.keys.Cursor() = i
			assertFits(t, e.m.View(), size[0], size[1])
		}
	}
}

// A role that skips permissions shows the red tag; one that asks says so; a
// Claude Code agent says where it comes from.
func TestIdentitiesPageSummaryPermissionsAndReadOnlyOrigin(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	writeRoleFile(t, e, "bold.md", "---\nname: Bold\nkind: agent\nbackend: claudecode\nmodel: fable\neffort: high\nskip_permissions: true\n---\nGo fast and do the thing.\n")
	e.m.keys.ReloadRoles(e.m.settingsHost(), "bold.md")
	text := pageText(e.m)
	for _, want := range []string{"Claude Code agent · fable · high effort", "Permissions: ✗ skips prompts"} {
		if !strings.Contains(text, want) {
			t.Errorf("Bold's summary lacks %q:\n%s", want, text)
		}
	}
	selectRole(t, e.m, "Lead")
	if text := pageText(e.m); !strings.Contains(text, "Permissions: asks first") || strings.Contains(text, "skips prompts") {
		t.Errorf("Lead's permissions:\n%s", text)
	}
}

// Home's Identities row opens the page, Esc comes back to Home.
func TestIdentitiesRowOnHomeOpensThePage(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 120, 40)
	m := e.m
	pressDrawn(m, "~")
	runPaletteWord(m, "identities")
	if m.one.overlay != ovIdentities || m.view != common.ViewSettings {
		t.Fatalf("overlay %q view %v", m.one.overlay.name(), m.view)
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Errorf("Esc went to %q, want Home", m.one.overlay.name())
	}
}

// At 80x24 the list column is narrow (about a quarter of the window, so the
// summary gets the room) and the names sit two columns in from their headings.
func TestIdentitiesPageAt80ListIsNarrowAndItemsAreIndented(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	e.m.openOverlay(ovIdentities)
	plain := ansi.Strip(e.m.View())
	col := func(line, word string) int {
		i := strings.Index(line, word)
		if i < 0 {
			return -1
		}
		return ansi.StringWidth(line[:i])
	}
	head, item, rule := -1, -1, -1
	for _, line := range strings.Split(plain, "\n") {
		if c := col(line, "Agents"); c >= 0 && head < 0 {
			head = c
		}
		if c := col(line, "Crew worker"); c >= 0 && item < 0 {
			item = c
			rule = col(line[strings.Index(line, "Crew worker"):], "│")
			rule += item
		}
	}
	if head < 0 || item != head+2 {
		t.Errorf("heading at column %d, item at %d: want the item two further in:\n%s", head, item, plain)
	}
	if rule < 0 || rule > 29 {
		t.Errorf("the list column ends at %d: want it narrow (about 26):\n%s", rule, plain)
	}
}
