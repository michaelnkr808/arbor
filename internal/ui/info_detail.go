package ui

// InfoDetail is a plain titled detail with labelled lines (a heading of the
// agents list, the Settings summary). Its drawing is below.

// InfoField is one "Label: value" line of an info detail.
type InfoField struct {
	Label string
	Value string
}

// InfoDetail is the right pane for a row that has no richer renderer (a
// project, for example): a title, labelled lines and one faint hint.
type InfoDetail struct {
	Title  string
	Fields []InfoField
	Hint   string
}

// RenderInfoDetail draws the info as plain labelled lines.
func RenderInfoDetail(d InfoDetail, width, height int) string {
	lines := []string{HeadingStyle.Render(OneLine(d.Title)), ""}
	for _, f := range d.Fields {
		lines = append(lines, DimStyle.Render(f.Label+": ")+PanelText(OneLine(f.Value)))
	}
	if d.Hint != "" {
		lines = append(lines, "", DimStyle.Render(d.Hint))
	}
	return fitLines(lines, width, height)
}
