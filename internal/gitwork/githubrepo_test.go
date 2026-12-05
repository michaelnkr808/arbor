package gitwork

import (
	"errors"
	"testing"
)

// GitHubRepo reads every GitHub remote form, resolves an ssh host alias with
// ssh -G (a stand-in here), and refuses anything that is not github.com.
func TestGitHubRepoResolvesSSHAliases(t *testing.T) {
	asked := map[string]int{}
	old := sshConfig
	sshConfig = func(host string) (string, error) {
		asked[host]++
		switch host {
		case "github-work":
			return "user git\nhostname github.com\nport 22\n", nil
		case "gh-upper":
			return "hostname GitHub.com\n", nil
		case "gitlab-work":
			return "user git\nhostname gitlab.com\n", nil
		case "broken":
			return "", errors.New("ssh failed")
		}
		return "hostname " + host + "\n", nil // what ssh prints for a host with no config
	}
	sshHosts = map[string]bool{}
	t.Cleanup(func() { sshConfig = old; sshHosts = map[string]bool{} })

	for url, want := range map[string]string{
		"https://github.com/me/app.git":     "me/app",
		"https://x-token@GitHub.com/me/app": "me/app",
		"git@github.com:me/app.git":         "me/app",
		"ssh://git@github.com/me/app.git":   "me/app",
		"ssh://git@github.com:22/me/app":    "me/app",
		"ssh://github.com/me/app":           "me/app",
		"git@GITHUB.COM:me/app.git":         "me/app",
		"git@github-work:me/app.git":        "me/app",
		"ssh://git@github-work/me/app.git":  "me/app",
		"gh-upper:me/app":                   "me/app",
		"git@gitlab-work:me/app.git":        "",
		"git@broken:me/app.git":             "",
		"git@example.com:me/app.git":        "",
		"https://gitlab.com/me/app.git":     "",
		"https://github-work/me/app.git":    "", // no alias for https
		"/tmp/origin.git":                   "",
		"git@-oProxyCommand=x:me/app.git":   "",
		"https://github.com/me/app/extra":   "",
	} {
		if got := GitHubRepo(url); got != want {
			t.Errorf("GitHubRepo(%q) = %q, want %q", url, got, want)
		}
	}
	if asked["github.com"] != 0 || asked["GITHUB.COM"] != 0 {
		t.Errorf("ssh was asked about github.com itself: %v", asked)
	}
	GitHubRepo("git@github-work:me/other.git")
	if asked["github-work"] != 1 {
		t.Errorf("ssh -G ran %d times for one alias, want once", asked["github-work"])
	}
}
