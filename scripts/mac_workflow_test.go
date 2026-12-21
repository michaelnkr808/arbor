package scripts

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const privateGuard = "toJSON(github.event.repository.private) == 'false'"

var (
	allowedRunner = regexp.MustCompile(`^(ubuntu-latest|ubuntu-[0-9]+\.[0-9]+|macos-latest|macos-[0-9]+)$`)
	indentOf      = regexp.MustCompile(`^ *`)
)

func workflowProblems(path, body string) []string {
	var problems []string
	add := func(format string, a ...any) {
		problems = append(problems, filepath.Base(path)+": "+fmt.Sprintf(format, a...))
	}
	lines := strings.Split(body, "\n")

	onInline, onKeys, inOn := "", []string{}, false
	jobs, order, inJobs, cur := map[string][]string{}, []string{}, false, ""
	for _, l := range lines {
		if strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		ind := len(indentOf.FindString(l))
		if ind == 0 {
			inOn, inJobs, cur = false, strings.HasPrefix(l, "jobs:"), ""
			if strings.HasPrefix(l, "on:") {
				onInline = strings.TrimSpace(strings.TrimPrefix(l, "on:"))
				inOn = onInline == ""
			}
			continue
		}
		if inOn && ind == 2 {
			onKeys = append(onKeys, strings.TrimSpace(strings.SplitN(strings.TrimSpace(l), ":", 2)[0]))
		}
		if !inJobs {
			continue
		}
		if ind == 2 {
			cur = strings.TrimSuffix(strings.TrimSpace(l), ":")
			order = append(order, cur)
			continue
		}
		if cur != "" {
			jobs[cur] = append(jobs[cur], l)
		}
	}
	if len(order) == 0 {
		add("no jobs found: the file cannot be checked")
	}

	macJobs := 0
	for _, name := range order {
		var runsOn, cond string
		for _, l := range jobs[name] {
			if len(indentOf.FindString(l)) != 4 {
				continue
			}
			t := strings.TrimSpace(l)
			if v, ok := strings.CutPrefix(t, "runs-on:"); ok {
				runsOn = strings.TrimSpace(v)
			}
			if v, ok := strings.CutPrefix(t, "if:"); ok {
				cond = strings.TrimSpace(v)
			}
		}
		if !allowedRunner.MatchString(runsOn) {
			add("job %s: runs-on must be ubuntu-latest, ubuntu-NN.NN, macos-latest or macos-NN, found %q", name, runsOn)
			continue
		}
		if strings.HasPrefix(runsOn, "macos-") {
			macJobs++
			if cond != privateGuard {
				add("job %s: its if must be exactly %q, found %q", name, privateGuard, cond)
			}
		}
	}
	if macJobs > 0 {
		if onInline != "" && onInline != "push" {
			add("a workflow with a macos job must trigger on push only, its on: is %q", onInline)
		}
		if onInline == "" && (len(onKeys) != 1 || onKeys[0] != "push") {
			add("a workflow with a macos job must trigger on push only, its triggers are %v", onKeys)
		}
	}
	return problems
}

func scanWorkflows(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.y*ml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow files found under %s: the guard cannot be checked", dir)
	}
	var problems []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		problems = append(problems, workflowProblems(f, string(b))...)
	}
	return problems
}

func TestEveryWorkflowJobUsesAStandardRunnerAndEveryMacJobIsGuardedAndPushOnly(t *testing.T) {
	dir := filepath.Join("..", ".github", "workflows")
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("%s not found from the scripts folder: the runner guard cannot be checked, and the export must keep this folder", dir)
	}
	if p := scanWorkflows(t, dir); len(p) > 0 {
		t.Fatalf("workflow runner rules broken:\n%s", strings.Join(p, "\n"))
	}
}

func TestWorkflowCheckCatchesBrokenWorkflows(t *testing.T) {
	good := "name: m\n\non:\n  push:\n    branches: [main]\n\njobs:\n  unit:\n    if: " + privateGuard + "\n    runs-on: macos-latest\n    steps:\n      - run: true\n"
	linux := "name: l\n\non:\n  pull_request:\n  push:\n\njobs:\n  unit:\n    runs-on: ubuntu-latest\n    steps:\n      - run: true\n"
	cases := map[string]string{
		"renamed and unguarded":   strings.Replace(good, "    if: "+privateGuard+"\n", "", 1),
		"plain comparison":        strings.Replace(good, privateGuard, "github.event.repository.private == false", 1),
		"large mac runner":        strings.Replace(good, "macos-latest", "macos-latest-xlarge", 1),
		"self hosted list":        strings.Replace(good, "macos-latest", "[self-hosted, macos]", 1),
		"pull request trigger":    strings.Replace(good, "  push:\n    branches: [main]\n", "  push:\n    branches: [main]\n  pull_request:\n", 1),
		"inline pull request":     strings.Replace(good, "on:\n  push:\n    branches: [main]\n", "on: pull_request\n", 1),
		"mac job in a linux file": linux + "  extra:\n    runs-on: macos-latest\n    steps:\n      - run: true\n",
		"custom large label":      strings.Replace(linux, "ubuntu-latest", "mac-large-pool", 1),
		"matrix expression":       strings.Replace(linux, "ubuntu-latest", "${{ matrix.os }}", 1),
		"linux large runner":      strings.Replace(linux, "ubuntu-latest", "ubuntu-latest-8-cores", 1),
		"no runs-on":              strings.Replace(linux, "    runs-on: ubuntu-latest\n", "", 1),
	}
	for _, ok := range []string{good, linux} {
		if p := workflowProblems("ok.yml", ok); len(p) != 0 {
			t.Fatalf("a good workflow was refused: %v", p)
		}
	}
	for name, body := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "any-name.yml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if p := scanWorkflows(t, dir); len(p) == 0 {
			t.Errorf("%s: not caught", name)
		}
	}
}
