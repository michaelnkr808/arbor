package review

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A review role with both a prompt_file and its own text (a variant) reviews
// with the file, a blank line, then its own text. A file-only role is unchanged.
func TestReviewVariantPromptIsBasePlusBlankLinePlusBody(t *testing.T) {
	base := filepath.Join(t.TempDir(), "base.md")
	if err := os.WriteFile(base, []byte("Base review rules.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHost()
	variant := workspace.Role{Kind: workspace.RoleReview, PromptFile: base, Prompt: "Also check docs."}
	if got, want := systemPrompt(h, variant), "Base review rules.\n\nAlso check docs."; got != want {
		t.Errorf("variant prompt = %q, want %q", got, want)
	}
	fileOnly := workspace.Role{Kind: workspace.RoleReview, PromptFile: base}
	if got, want := systemPrompt(h, fileOnly), "Base review rules."; got != want {
		t.Errorf("file-only prompt = %q, want %q", got, want)
	}
	bodyOnly := workspace.Role{Kind: workspace.RoleReview, Prompt: "Just a body."}
	if got, want := systemPrompt(h, bodyOnly), "Just a body."; got != want {
		t.Errorf("body-only prompt = %q, want %q", got, want)
	}
}
