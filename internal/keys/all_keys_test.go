package keys

import (
	"slices"
	"testing"
)

func TestAllKeyVariablesAreTheSharedOnesAndEveryRowsOwn(t *testing.T) {
	got := AllKeyVariables()
	want := append(StrippedEnv(), "XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "CURSOR_API_KEY",
		"AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_PROJECT", "GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_GENAI_USE_ENTERPRISE",
		"META_API_KEY", "LLAMA_API_KEY")
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("AllKeyVariables = %v, want %v", got, want)
	}
	got[0] = "CHANGED"
	if AllKeyVariables()[0] == "CHANGED" {
		t.Error("the list is shared")
	}
}
