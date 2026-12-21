package ui

import (
	"strconv"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// PipelineTitle is the page's title extra: which project, of how many.
func PipelineTitle(name string, index, count int) string {
	if count <= 1 {
		return name
	}
	return "project " + strconv.Itoa(index) + " of " + strconv.Itoa(count) + ": " + name
}

func pipeAgentName(a pipeline.Agent) string {
	k := programs.ByID(a.Program)
	if !k.Known() {
		return a.Name
	}
	s := a.Name + " " + ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter}.Sign()
	if nick := programs.ModelNickname(a.Model); nick != "" {
		s += " " + nick
	}
	return s
}
