package tmuxdesk

import (
	"context"
	"strings"
)

func (d *Desk) PaneTitles(ctx context.Context) (map[string]string, error) {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}\t#{pane_title}")
	if err != nil {
		return nil, err
	}
	titles := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if id, title, ok := strings.Cut(line, "\t"); ok && paneIDPattern.MatchString(id) {
			titles[id] = title
		}
	}
	return titles, nil
}
