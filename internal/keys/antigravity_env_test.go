package keys

import (
	"slices"
	"testing"
)

func TestAntigravityLosesItsKeyVariables(t *testing.T) {
	got := ProgramStrippedEnv("agy")
	for _, name := range []string{"AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_PROJECT", "GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_GENAI_USE_ENTERPRISE"} {
		if !slices.Contains(got, name) {
			t.Errorf("%s is kept: %v", name, got)
		}
	}
	if !slices.Contains(StrippedEnv(), "GEMINI_API_KEY") || !slices.Contains(StrippedEnv(), "GOOGLE_API_KEY") {
		t.Error("the Gemini keys are not stripped from every agent")
	}
	if slices.Contains(ProgramStrippedEnv("grok"), "AGY_ADC_AUTH") || slices.Contains(StrippedEnv(), "AGY_ADC_AUTH") {
		t.Error("Antigravity's list leaks into other starts")
	}
}
