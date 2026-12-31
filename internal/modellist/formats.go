package modellist

import (
	"errors"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
)

type format struct {
	guarded  bool
	read     func(kind programs.Kind, out string) (names []string, models []Model, refused int, err error)
	unlisted func(out string) []Model
}

func codexModels(from []codexcli.Model) []Model {
	models := make([]Model, len(from))
	for i, m := range from {
		models[i] = Model{Name: m.Slug, Display: m.Display, Efforts: m.Efforts, DefaultEffort: m.DefaultEffort}
	}
	return models
}

func namesOnly(f programs.CatalogFormat) format {
	return format{
		read: func(_ programs.Kind, out string) ([]string, []Model, int, error) {
			names, leftOut := programs.ParseListed(f, out)
			return names, nil, leftOut, nil
		},
	}
}

var formats = map[programs.CatalogFormat]format{
	programs.CatalogLines: {
		guarded: true,
		read: func(kind programs.Kind, out string) ([]string, []Model, int, error) {
			names, refused := kind.ParseModels(out)
			return names, nil, refused, nil
		},
	},
	programs.CatalogTabLines: {
		read: func(_ programs.Kind, out string) ([]string, []Model, int, error) {
			models := ParseTabLines(out, savedAntigravityModel())
			names := make([]string, len(models))
			for i, m := range models {
				names[i] = m.Name
			}
			return names, models, 0, nil
		},
	},
	programs.CatalogBulletLines: namesOnly(programs.CatalogBulletLines),
	programs.CatalogPlainLines:  namesOnly(programs.CatalogPlainLines),
	programs.CatalogCodexJSON: {
		read: func(_ programs.Kind, out string) ([]string, []Model, int, error) {
			listed, err := codexcli.ParseCatalog([]byte(out))
			if errors.Is(err, codexcli.ErrNoModels) {
				return nil, nil, 0, nil
			}
			if err != nil {
				return nil, nil, 0, err
			}
			names := make([]string, len(listed))
			for i, m := range listed {
				names[i] = m.Slug
			}
			return names, codexModels(listed), 0, nil
		},
		unlisted: func(out string) []Model { return codexModels(codexcli.ParseUnlisted([]byte(out))) },
	},
}
