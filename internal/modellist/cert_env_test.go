package modellist

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheReadKeepsCodexsCertificateSettings(t *testing.T) {
	t.Setenv("CODEX_CA_CERTIFICATE", "/etc/ssl/company-ca.pem")
	t.Setenv("SSL_CERT_FILE", "/etc/ssl/other.pem")
	t.Setenv("CODEX_API_KEY", "not-a-real-key")
	seen := t.TempDir() + "/certs"
	codexStandIn(t, "echo \"ca=$CODEX_CA_CERTIFICATE ssl=$SSL_CERT_FILE key=${CODEX_API_KEY-unset}\" > '"+seen+"'\n"+
		"printf '%s' '{\"models\":[{\"slug\":\"gpt-a\",\"visibility\":\"list\"}]}'")
	bin := strings.Split(os.Getenv("PATH"), ":")[0] + "/codex"
	if _, err := FreshAt(context.Background(), codex(), bin); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(seen)
	if got := strings.TrimSpace(string(data)); got != "ca=/etc/ssl/company-ca.pem ssl=/etc/ssl/other.pem key=unset" {
		t.Errorf("the read saw %q", got)
	}
}

func TestOnlyCodexsRowKeepsItsCertificateVariable(t *testing.T) {
	t.Setenv("CODEX_CA_CERTIFICATE", "/etc/ssl/company-ca.pem")
	if env := cleanEnv(programs.ByID(programs.IDOpenCode)); slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "CODEX_CA_CERTIFICATE=") }) {
		t.Errorf("OpenCode's read got Codex's certificate setting")
	}
}
