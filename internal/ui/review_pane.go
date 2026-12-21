package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// This file draws the review action (key R): the small role picker, and the
// right pane that shows the findings. The app package decides what goes in;
// these functions only lay it out.

// ReviewPickerRow is one review role in the picker.
type ReviewPickerRow struct {
	Name    string // the role's name
	Backend string // a short faint note, such as "codex", or "claude → codex" after a provider switch
	// BackendLong is the same in the providers' plain names ("Claude Code →
	// Codex"), used when the row has room for it; "" when there is none.
	BackendLong string
	Model       string // the model this review would run on, "default" for none
	CanLeft     bool   // a model to the left (h)
	CanRight    bool   // a model to the right (l)
	Note        string // dim words after a changed model, such as "(usually sonnet)"
	Bad         bool   // the role's backend can't run a review: drawn with a red mark
}

// ReviewPicker is everything the picker overlay needs.
type ReviewPicker struct {
	Rows   []ReviewPickerRow
	Cursor int
	Target string   // what will be reviewed, such as "feature-x against main"
	Reason string   // why the selected role can't run, "" when it can
	Info   []string // dim plain lines about the selected row, none for nothing to say
}

// RenderReviewPicker draws the picker centered in a width x height window,
// the way the agent picker is drawn.
func RenderReviewPicker(p ReviewPicker, width, height int) string {
	contentW := max(1, min(maxPickerWidth, width-6))
	innerW := popupInner(contentW)
	room := max(1, height-9)
	lines := []string{popLine(ThemeOn(ThemeDim).Render(OneLine(p.Target)), innerW), popLine("", innerW)}
	start := 0
	if p.Cursor >= room {
		start = p.Cursor - room + 1
	}
	for i := start; i < len(p.Rows) && i-start < room; i++ {
		lines = append(lines, reviewPickerLine(p.Rows[i], i == p.Cursor, innerW))
	}
	if p.Reason != "" {
		lines = append(lines, popLine("", innerW), popLine(ThemeOn(ThemeKilled).Render(OneLine(p.Reason)), innerW))
	}
	if len(p.Info) > 0 {
		lines = append(lines, popLine("", innerW))
		for _, info := range p.Info {
			lines = append(lines, popLine(ThemeOn(ThemeDim).Render(OneLine(info)), innerW))
		}
	}
	lines = append(lines, popLine("", innerW), ThemeHint(innerW, Hints("↵ review", "j/k identity", "h/l model", "Tab provider", "Esc close")))
	return popupPlace("Review with which identity?", lines, innerW, width, height)
}

// reviewPickerLine is "name  detail"; a role that can't run has a red mark.
func reviewPickerLine(r ReviewPickerRow, selected bool, innerW int) string {
	mark := ""
	if r.Bad {
		mark = " ✗"
	}
	text := OneLine(r.Name) + mark
	backend := OneLine(r.Backend)
	if r.BackendLong != "" && selected {
		// the plain names, when the whole selected row (with its arrows) still fits
		long := text + "  " + OneLine(r.BackendLong) + "  ◂ " + OneLine(r.Model) + " ▸"
		if r.Note != "" {
			long += "  " + OneLine(r.Note)
		}
		if ansi.StringWidth(long) <= innerW-1 {
			backend = OneLine(r.BackendLong)
		}
	}
	if backend != "" {
		text += "  " + backend
	}
	if r.Model != "" {
		model := OneLine(r.Model)
		if selected { // arrows show which way the model can be stepped
			left, right := " ", " "
			if r.CanLeft {
				left = "◂"
			}
			if r.CanRight {
				right = "▸"
			}
			model = left + " " + model + " " + right
		}
		text += "  " + model
	}
	if r.Note != "" && selected {
		text += "  " + OneLine(r.Note)
	}
	text = ansi.Truncate(text, max(1, innerW-1), "…")
	if r.Bad {
		return popRow(innerW, selected, popSpan{text, ThemeKilled})
	}
	return ThemeRow(text, innerW, selected)
}

// ReviewPane is what the right pane shows during and after a review.
type ReviewPane struct {
	Role     string
	Model    string // the model the review ran on, "" for none to show
	Branch   string
	Base     string
	Running  string // "Reviewing with X…" while the review runs, "" once done
	Findings string // the review text (cleaned here with SafeText)
	Problem  string // why the review failed, "" when it did not
	Scroll   int    // first body line shown
	Question string // a y/n question, shown in place of the keys
	Note     string // a plain one-line note, such as "No open pull request"
	Keys     []Hint // the keys that work now
}

// reviewHeaderLines is how many lines come before the findings: the title,
// the target, the base and a blank line.
const reviewHeaderLines = 4

// reviewFooterLines is how many lines come after: the note and the keys.
const reviewFooterLines = 2

// ReviewViewport is how many lines of findings fit in a pane of this height.
func ReviewViewport(height int) int {
	return max(1, height-reviewHeaderLines-reviewFooterLines)
}

// ReviewBodyLines is the findings as screen lines no wider than width. Tabs
// become spaces so the width is what it looks like.
func ReviewBodyLines(findings string, width int) []string {
	return WrapText(strings.ReplaceAll(SafeText(findings), "\t", "    "), width)
}

// modelSuffix is " · opus" after the role in the pane's title, "" for none.
func modelSuffix(model string) string {
	if strings.TrimSpace(model) == "" {
		return ""
	}
	return " · " + OneLine(model)
}

// RenderReviewPane draws the header, the findings from p.Scroll on, and a
// footer with the note and the keys. The caller keeps Scroll in range.
func RenderReviewPane(p ReviewPane, width, height int) string {
	out := []string{
		HeadingStyle.Render(ansi.Truncate("Review: "+OneLine(p.Role)+modelSuffix(p.Model), width, "…")),
		ansi.Truncate(DimStyle.Render("Branch:  ")+OneLine(p.Branch), width, "…"),
		ansi.Truncate(DimStyle.Render("Base:    ")+OneLine(p.Base), width, "…"),
		"",
	}
	body := ReviewViewport(height)
	switch {
	case p.Running != "":
		out = append(out, ansi.Truncate(OneLine(p.Running), width, "…"))
	case p.Problem != "":
		out = append(out, WrapText(ThemeOn(ThemeKilled).Render("The review did not finish."), width)...)
		for _, l := range ReviewBodyLines(p.Problem, width) {
			out = append(out, PanelText(l))
		}
	default:
		lines := ReviewBodyLines(p.Findings, width)
		for i := max(p.Scroll, 0); i < len(lines) && i-p.Scroll < body; i++ {
			out = append(out, PanelText(lines[i]))
		}
	}
	if len(out) > height-reviewFooterLines {
		out = out[:max(0, height-reviewFooterLines)]
	}
	for len(out) < height-reviewFooterLines {
		out = append(out, "")
	}
	footer := DimStyle.Render(ansi.Truncate(OneLine(p.Note), width, "…"))
	keys := ThemeHint(width, p.Keys)
	if p.Question != "" {
		// A question that does not fit on one line goes on the footer line too,
		// so the y/n at its end is never cut off.
		ql := WrapText(OneLine(p.Question), width)
		if len(ql) == 1 {
			keys = ThemeOn(ThemeNeeds).Render(ql[0])
		} else {
			footer = ThemeOn(ThemeNeeds).Render(ql[0])
			keys = ThemeOn(ThemeNeeds).Render(ansi.Truncate(strings.Join(ql[1:], " "), width, "…"))
		}
	}
	return strings.Join(append(out, footer, keys), "\n")
}
