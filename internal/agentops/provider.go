package agentops

import (
	"fmt"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/llm/codexp"
	"github.com/michaelnkr808/arbor/internal/llm/headless"
	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// ProviderFactory builds a ready-to-use llm.Provider from a provider ID, a
// model name and an effort level ("" means the provider's own default). The
// Model holds one of these (instead of calling NewProvider directly) so tests
// can swap in a fake that never starts a program.
type ProviderFactory func(providerID, model, effort string) (llm.Provider, error)

// Builders lists the providers Arbor's own jobs can run on: the owner's two
// subscriptions. Neither takes a key; each uses the login the owner already
// has.
var Builders = map[string]ProviderFactory{
	keys.ClaudeCode: func(_, model, effort string) (llm.Provider, error) {
		// "claude" is looked up on PATH.
		p, err := headless.New("claude", model, effort)
		if err != nil {
			return nil, err // return a plain nil, not a nil *headless.Provider
		}
		return p, nil
	},
	keys.Codex: func(_, model, effort string) (llm.Provider, error) {
		// Like Claude Code: "codex" is looked up on PATH and uses the owner's
		// ChatGPT login. Whether that login exists is checked on the first
		// call of the provider (see codexp).
		p, err := codexp.New("codex", model, effort)
		if err != nil {
			return nil, err // a plain nil again, see above
		}
		return p, nil
	},
	programs.IDOpenCode: func(_, model, _ string) (llm.Provider, error) {
		p, err := opencodep.New("opencode", model)
		if err != nil {
			return nil, err
		}
		return p, nil
	},
}

// NewProvider is the real ProviderFactory used by the Arbor binary.
func NewProvider(providerID, model, effort string) (llm.Provider, error) {
	build, ok := Builders[providerID]
	if !ok {
		return nil, fmt.Errorf("%s is not one of Arbor's providers", keys.DisplayName(providerID))
	}
	return build(providerID, model, effort)
}
