package review

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A review role whose body still has a template placeholder line is refused
// with the same plain message as an agent role, wherever the line sits.
func TestReviewRoleWithAPlaceholderLineIsRefused(t *testing.T) {
	for name, body := range map[string]string{
		"alone":      workspace.RoleVariantPlaceholder,
		"below text": "Check the docs.\n\n" + workspace.RoleVariantPlaceholder,
		"above text": workspace.RoleVariantPlaceholder + "\nCheck the docs.",
		"headless":   workspace.RoleHeadlessPlaceholder,
		"agent":      workspace.RolePlaceholder + ", or delete the text.",
	} {
		r := workspace.Role{Name: "Rev", Kind: workspace.RoleReview, Backend: workspace.BackendCodex, Prompt: body}
		if got := Refusal(r); !strings.Contains(got, "edit the identity's prompt first") {
			t.Errorf("%s: Refusal = %q", name, got)
		}
	}
	ok := workspace.Role{Name: "Rev", Kind: workspace.RoleReview, Backend: workspace.BackendCodex, Prompt: "Check the docs."}
	if got := Refusal(ok); got != "" {
		t.Errorf("an edited role was refused: %q", got)
	}
}
