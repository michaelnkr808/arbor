package agentsview

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func (m *State) IdentityModels(k programs.Kind) (lines []PickerLine, why string, read func() []PickerLine) {
	if why = programFixedNote(k, choiceModel); why != "" {
		return []PickerLine{{Name: modelWord(""), Detail: k.Name + "'s own"}}, why, nil
	}
	if _, listed := k.ModelCatalog(); !listed {
		return staticLists(k).Models, "", nil
	}
	ctx := m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	for _, it := range modelMenu(k, listedModels{state: fetchLoading}, "") {
		lines = append(lines, pickerLine(it))
	}
	return lines, "", func() []PickerLine {
		res, err := listModels(ctx, k)
		return ListsFor(k, res, err).Models
	}
}

func (m *State) IdentityLists(k programs.Kind) func() ProgramLists {
	ctx := m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func() ProgramLists {
		res, err := listModels(ctx, k)
		lists := ListsFor(k, res, err)
		for _, lm := range res.Models {
			for _, slug := range lm.Variants {
				if _, listed := lists.Efforts[slug]; !listed {
					lists.Efforts[slug] = lists.Efforts[lm.Name]
				}
			}
		}
		return lists
	}
}
