package tmuxdesk

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func (d *Desk) ReportGiven(k programs.Kind, argv []string) string {
	l := k.Launch()
	if d.ReportHome == "" || l.ReportFlag == "" || l.ReportKey == "" {
		return ""
	}
	name := ""
	for i := 0; i+1 < len(argv) && argv[i] != "--"; i++ {
		list, ok := strings.CutPrefix(argv[i+1], l.ReportKey+"=")
		if argv[i] != l.ReportFlag || !ok {
			continue
		}
		name = d.reportIn(list)
	}
	return name
}

func (d *Desk) reportIn(list string) string {
	line := wordsOf(list)
	if at := slices.Index(line, codexcli.PreviousNotify); at >= 0 && at+1 < len(line) {
		line = wordsOf(line[at+1])
	}
	own := ReportCommand("", d.ReportHome, Report{})
	if len(line) < len(own) || !filepath.IsAbs(line[3]) || filepath.Clean(line[3]) != filepath.Clean(d.ReportHome) {
		return ""
	}
	for _, at := range []int{1, 2, 4, 6} {
		if line[at] != own[at] {
			return ""
		}
	}
	return line[5]
}

func wordsOf(list string) []string {
	var words []string
	if json.Unmarshal([]byte(list), &words) != nil {
		return nil
	}
	return words
}

func (d *Desk) StartedPane(ctx context.Context, pane string, pid int) bool {
	if !paneIDRe.MatchString(pane) || pid <= 1 {
		return false
	}
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}\t"+livePIDFormat+"\t"+pidStampCond(pid))
	if err != nil {
		return false
	}
	return slices.Contains(strings.Split(out, "\n"), pane+"\t"+strconv.Itoa(pid)+"\t1")
}
