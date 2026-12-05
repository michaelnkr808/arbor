package logview

import "testing"

func TestMaskSecrets(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"anthropic", "key sk-ant-FAKE0000000000000000000000000000 here", "key [hidden] here"},
		{"anthropic short", "sk-ant-abc", "[hidden]"},
		{"openai", "use sk-proj-abcdEFGH1234 now", "use [hidden] now"},
		{"google", "AIzaSyA1234567890abcdefghijklmnopqrstuv", "[hidden]"},
		{"github ghp", "ghp_abcdefghijklmnopqrstuvwxyz0123456789", "[hidden]"},
		{"github gho", "gho_abcdefghijklmnopqrstuvwxyz0123456789", "[hidden]"},
		{"github ghs", "ghs_abcdefghijklmnopqrstuvwxyz0123456789", "[hidden]"},
		{"github pat", "github_pat_11ABCDEFG0abcdefghijkl_mnopqrstuv", "[hidden]"},
		{"slack bot", "xoxb-1234567890-abcdefghij", "[hidden]"},
		{"slack user", "xoxp-1234567890-abcdefghij", "[hidden]"},
		{"aws", "AKIAIOSFODNN7EXAMPLE", "[hidden]"},
		{"pem", "-----BEGIN RSA PRIVATE KEY----- stuff", "[hidden] stuff"},
		{"pem plain", "-----BEGIN PRIVATE KEY-----", "[hidden]"},
		{"long mixed", "token abcdef0123456789abcdef0123456789 end", "token [hidden] end"},
		{"long mixed dashes", "a1-b2-c3-d4-e5-f6-g7-h8-i9-j0-k1-l2-m3", "[hidden]"},
		{"long letters only", "abcdefghijklmnopqrstuvwxyzabcdefghij", "abcdefghijklmnopqrstuvwxyzabcdefghij"},
		{"long digits only", "123456789012345678901234567890123", "123456789012345678901234567890123"},
		{"31 chars mixed", "abcdef0123456789abcdef012345678", "abcdef0123456789abcdef012345678"},
		{"ordinary", "Worker \"run tests\" finished, task-list sk-x", "Worker \"run tests\" finished, task-list sk-x"},
		{"two keys", "sk-ant-aaaa1111 and AKIAIOSFODNN7EXAMPLE", "[hidden] and [hidden]"},
	}
	for _, c := range cases {
		if got := MaskSecrets(c.in); got != c.want {
			t.Errorf("%s: MaskSecrets(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}
