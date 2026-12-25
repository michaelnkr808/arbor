package modellist

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheSharedListIsOfTheHomeItWasReadFor(t *testing.T) {
	k := programs.ByID(programs.IDAntigravity)
	bin := t.TempDir()
	script := "#!/bin/sh\nn=$(basename \"$HOME\")\nprintf \"model-$n\\tModel $n\\n\"\n"
	if err := os.WriteFile(filepath.Join(bin, k.Program), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	homes := t.TempDir()
	for _, name := range []string{"one", "two"} {
		t.Setenv("HOME", filepath.Join(homes, name))
		if res, known := Known(k); known {
			t.Errorf("home %s, never asked: knows %v", name, res.Names)
		}
		if res, err := Listed(context.Background(), k); err != nil || len(res.Names) != 1 || res.Names[0] != "model-"+name {
			t.Errorf("home %s lists %v, %v", name, res.Names, err)
		}
	}
	t.Setenv("HOME", filepath.Join(homes, "one"))
	if res, known := Known(k); !known || res.Names[0] != "model-one" {
		t.Errorf("back at home one: %v %v", res.Names, known)
	}
}
