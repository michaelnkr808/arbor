package programs

import (
	"slices"
	"testing"
	"time"
)

func TestEachRowSaysHowItsModelsAreListed(t *testing.T) {
	cx, ok := ByID(IDCodex).ModelCatalog()
	if !ok || !slices.Equal(cx.Args, []string{"debug", "models"}) || cx.Format != CatalogCodexJSON || cx.Timeout != 5*time.Second {
		t.Errorf("Codex's catalog %+v %v", cx, ok)
	}
	oc, ok := ByID(IDOpenCode).ModelCatalog()
	if !ok || !slices.Equal(oc.Args, []string{"models", "--standalone"}) || oc.Format != CatalogLines {
		t.Errorf("OpenCode's catalog %+v %v", oc, ok)
	}
	for _, k := range []Kind{ByID(IDClaudeCode), ByID("nope"), {}} {
		if _, ok := k.ModelCatalog(); ok {
			t.Errorf("%q has a catalog", k.ID)
		}
	}
}

func TestACallerCannotChangeACatalog(t *testing.T) {
	cat, _ := ByID(IDCodex).ModelCatalog()
	cat.Args[0] = "changed"
	again, _ := ByID(IDCodex).ModelCatalog()
	if again.Args[0] != "debug" {
		t.Errorf("a caller changed Codex's catalog: %v", again.Args)
	}
}

func TestCodexKeepsNoLinesCommand(t *testing.T) {
	if ByID(IDCodex).ModelsArgs() != nil {
		t.Error("Codex has a lines command")
	}
}
