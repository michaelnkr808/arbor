package gitwork

import (
	"html"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const zw = "\u200b"

var (
	escapeRe      = regexp.MustCompile(`\\[!-/:-@\[-` + "`" + `{-~]`)
	entityRe      = regexp.MustCompile(`&(?:#[xX][0-9a-fA-F]+|#[0-9]+|[A-Za-z][A-Za-z0-9]*);?`)
	viewMentionRe = regexp.MustCompile(`@[A-Za-z0-9]`)
	viewRefRe     = regexp.MustCompile(`#[0-9]`)
	viewGHRe      = regexp.MustCompile(`(?i)gh-[0-9]`)
	viewCloseRe   = regexp.MustCompile(`(?i)close[sd]?|fix(?:e[sd])?|resolve[sd]?`)
	emailHeadRe   = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._%+-]*$`)
	emailTailRe   = regexp.MustCompile(`^@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`)
	lineBreakRe   = regexp.MustCompile(`\r\n|\r|\n`)
	blockOpenerRe = regexp.MustCompile(`(?i)<(?:pre|script|style|textarea|!--|\?|!\[cdata\[|![a-z])`)
)

func decodeEntity(m string) string {
	if !strings.HasPrefix(m, "&#") {
		return html.UnescapeString(m)
	}
	digits, base := strings.TrimSuffix(m[2:], ";"), 10
	if digits[0] == 'x' || digits[0] == 'X' {
		digits, base = digits[1:], 16
	}
	v := 0
	for _, d := range digits {
		n := strings.IndexRune("0123456789abcdef", unicode.ToLower(d))
		if v <= unicode.MaxRune {
			v = v*base + n
		}
	}
	if v == 0 || v > unicode.MaxRune || (v >= 0xd800 && v <= 0xdfff) {
		return string(utf8.RuneError)
	}
	return string(rune(v))
}

func githubView(s string) string {
	s = escapeRe.ReplaceAllStringFunc(s, func(m string) string { return m[1:] })
	return entityRe.ReplaceAllStringFunc(s, decodeEntity)
}

func boundaryAt(v string, k int) bool {
	if k == 0 {
		return true
	}
	c := v[k-1]
	return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9')
}

func liveShapes(raw string) []string {
	v := githubView(raw)
	var out []string
	for _, m := range viewMentionRe.FindAllStringIndex(v, -1) {
		if boundaryAt(v, m[0]) && !(emailHeadRe.MatchString(v[:m[0]]) && emailTailRe.MatchString(v[m[0]:])) {
			out = append(out, v[m[0]:m[1]])
		}
	}
	for _, m := range viewRefRe.FindAllStringIndex(v, -1) {
		out = append(out, v[m[0]:m[1]])
	}
	for _, m := range viewGHRe.FindAllStringIndex(v, -1) {
		if boundaryAt(v, m[0]) {
			out = append(out, v[m[0]:m[1]])
		}
	}
	for _, m := range viewCloseRe.FindAllStringIndex(v, -1) {
		if boundaryAt(v, m[0]) && (m[1] == len(v) || boundaryAt(v, m[1]+1)) {
			out = append(out, v[m[0]:m[1]])
		}
	}
	return out
}

func liveOutsideFences(out string) []string {
	var live []string
	pos := 0
	for _, f := range certainFences(out) {
		live = append(live, liveShapes(out[pos:f.start])...)
		pos = f.end
	}
	return append(live, liveShapes(out[pos:])...)
}

func checkNothingLive(t *testing.T, in, out string) {
	t.Helper()
	fences := certainFences(out)
	for k, f := range fences {
		checkCertainFence(t, in, out, f, fences[:k])
	}
	if live := liveOutsideFences(out); len(live) > 0 {
		t.Errorf("live %q outside certain fences in %q (from %q)", live, out, in)
	}
	if twice := DefuseGitHubText(out); twice != out {
		t.Errorf("second pass changed the text\n in:    %q\n once:  %q\n twice: %q", in, out, twice)
	}
}

func checkCertainFence(t *testing.T, in, text string, f span, earlier []span) {
	t.Helper()
	fail := func(why string) {
		t.Errorf("reported fence %q is not certain (%s) in %q (from %q)", text[f.start:f.end], why, text, in)
	}
	if f.start > 0 && text[f.start-1] != '\n' && text[f.start-1] != '\r' {
		fail("does not start a line")
		return
	}
	lines := lineBreakRe.Split(text[f.start:f.end], -1)
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 2 {
		fail("one line")
		return
	}
	open := lines[0]
	c := open[0]
	if c != '`' && c != '~' {
		fail("no fence mark in column 0")
		return
	}
	n := len(open) - len(strings.TrimLeft(open, string(c)))
	if n < 3 || (c == '`' && strings.Contains(open[n:], "`")) {
		fail("bad opener")
	}
	if f.start > 0 {
		before := lineBreakRe.Split(text[:f.start], -1)
		before = before[:len(before)-1]
		if strings.Trim(before[len(before)-1], " \t") != "" {
			fail("no blank line before")
		}
	}
	closer := lines[len(lines)-1]
	m := len(closer) - len(strings.TrimLeft(closer, string(c)))
	if m < n || strings.Trim(closer[m:], " ") != "" {
		fail("bad closer")
	}
	three := strings.Repeat(string(c), 3)
	for _, l := range lines[1 : len(lines)-1] {
		if strings.HasPrefix(strings.TrimLeft(l, " \t"), three) {
			fail("fence-like line inside")
		}
	}
	if blockOpenerRe.MatchString(text[:f.start]) {
		fail("html block opener earlier")
	}
	pos := 0
	for _, e := range earlier {
		checkNoFenceLike(t, text[pos:e.start], fail)
		pos = e.end
	}
	checkNoFenceLike(t, text[pos:f.start], fail)
}

func checkNoFenceLike(t *testing.T, s string, fail func(string)) {
	t.Helper()
	for _, l := range lineBreakRe.Split(s, -1) {
		l = strings.TrimLeft(l, " \t")
		if strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			fail("an earlier fence-like line outside certain fences")
		}
	}
}

var reviewInputs = []string{
	"a ` @bob and later @eve",
	"x`@bob",
	"`a\n@bob`",
	"\\`@bob` then @eve",
	"<details>\n```\n@bob\n```\n</details>",
	"<details>\n```\n@bob",
	"@a@b",
	"#12#13",
	"Fixes #12",
	"Fixes: #12",
	"Fixes\n#12",
	"FIXES #12",
	"closes owner/repo#3",
	"GH-12",
	"closes <https://github.com/acme/app/issues/12>",
	"Resolves: https://github.com/acme/app/issues/9 ok",
	"fixed https://github.com/acme/app/pull/9",
	"(@bob) [@bob](x) # @bob\n- @bob\n<b>@bob</b>",
	zw + "@bob",
	"ask @acme/core-team now",
	"`code`@bob",
	"    @bob\n\n> @bob",
	"\xff@bob \xc3",
	"`a` x ```@bob",
	"1. foo\n   ```\n@bob",
	"- a\n  ```\n  code\n\n@bob",
	"1) a\n   ~~~\n\n@bob",
	"| a | b |\n|---|---|\n| `x | @bob` | y |",
	"a | b\n--|--\n`x | @bob`",
	"x &@bob",
	"src/@bob",
	"<code>@bob</code>",
	"```\nx\n ```\n@bob\n```",
	"~~~\nx\n  ~~~\n@bob\n~~~",
	"x <a title='`'>@bob</a>`",
	"x <http://a`> @bob `",
	"</code>\n```\n@bob\n```",
	"<code>\n```\n@bob\n```",
	"# `a|b` @x",
	"para\n```\n@bob\n```",
	"```\r\n@kept\r\n```\r\n@bob",
	"  ```\nfoo\n\n```\n@bob\n```",
	"<!-- x -->\n\n```\n@bob\n```",
	"<pre>\n\n```\n@bob\n```\n</pre>\n@eve",
	"````\n```\n@b\n````\n@c",
	"```go\n@b\n@c",
	"``` x `y\n@bob\n```",
	"a/#1 color #fff entity &#123; #12ab",
	"mail me at bob@example.com and a.b+c@x.test",
	"hi &#64;bob, &#x40;eve, &commat;amy, &#0064;tom",
	"see &#35;12, &num;3, &#x23;4 and GH&#45;5",
	"_em_@bob and first_@bob",
	"~~~\nx\r~~~\r@bob\n~~~\n",
	"x\r```\n\n```\n@bob\n```",
	"```\r@kept\r```\r\r@bob",
	"@&#98;ob, &#64;&#x62;ob, #&#49;2, GH-&#49;",
	"&#00000064;bob",
	"&#00000035;12",
	"GH&#00000045;12",
	"@&#00000064;b",
	"GH\\-12 and gh\\-12",
	"G&#72;-12, &#71;H-12, &#71;&#72;&#45;12, G&#x48;-12",
	"&#70;ixes https://github.com/o/r/issues/12",
	"fixe&#115; https://github.com/o/r/issues/12",
	"fixes https://github.com/o/r/issues/&#49;2",
	"<div>\n&#x40octocat\nG&#x48-12\n</div>",
	"fixes [text](https://github.com/o/r/issues/12)",
	"fixes <a href=\"https://github.com/o/r/issues/12\">x</a>",
	"fixes http://github.com:443/o/r/issues/12",
	"fixes https\\://github.com/o/r/issues/12",
	"\n\n```\nfixes #12\n```\n",
	"FiXe\xc5\xbf and clo\xc5\xbfe\xc5\xbf",
}

func TestDefuseGitHubTextReviewInputs(t *testing.T) {
	for _, in := range reviewInputs {
		checkNothingLive(t, in, DefuseGitHubText(in))
	}
}

func TestDefuseGitHubTextExamples(t *testing.T) {
	cases := []struct{ in, want string }{
		{"thanks @octocat.", "thanks @" + zw + "octocat."},
		{"see acme/app#55 and #4", "see acme/app#" + zw + "55 and #" + zw + "4"},
		{"per GH-17, gh-3", "per GH-" + zw + "17, gh-" + zw + "3"},
		{"Fixes https://github.com/acme/app/issues/9", "F" + zw + "ixes https://github.com/acme/app/issues/9"},
		{"Fixed the fix, then closed it", "F" + zw + "ixed the f" + zw + "ix, then c" + zw + "losed it"},
		{"prefix fixture unfixed", "prefix fixture unfixed"},
		{"GH\\-12 and a\\*b", "GH\\-" + zw + "12 and a\\*" + zw + "b"},
		{"&#64;bob &amp; &#00000064;", "&" + zw + "#" + zw + "64;bob &" + zw + "amp; &" + zw + "#" + zw + "00000064;"},
		{"Tom & Jerry", "Tom & Jerry"},
		{"\n\n```\nfixes #12 &#64;\n```\n", "\n\n```\nfixes #12 &#64;\n```\n"},
		{"mail bob@example.com", "mail bob@example.com"},
		{"color #fff and a`b`", "color #fff and a`b`"},
		{"run `@bob` now", "run `@" + zw + "bob` now"},
		{"x @a\n\n```\n@b\n```\n@c\n", "x @" + zw + "a\n\n```\n@b\n```\n@" + zw + "c\n"},
		{"1. foo\n   ```\n@bob", "1. foo\n   ```\n@" + zw + "bob"},
		{"```\nx\n ```\n@bob\n```", "```\nx\n ```\n@" + zw + "bob\n```"},
		{"", ""},
	}
	for _, c := range cases {
		if got := DefuseGitHubText(c.in); got != c.want {
			t.Errorf("DefuseGitHubText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDefuseGitHubTextLeavesNothingLive(t *testing.T) {
	pieces := []string{
		"@bob", "@eve", "@acme/team", "bob@ex.test", "#1", "acme/app#12", "GH-3", "gh-4", "&#1;", "&",
		"Fixes ", "closes: ", "resolved\n", "fix", "https://github.com/a/b/issues/9", "<https://github.com/a/b/pull/3>", "github.com/a/b/pull/7",
		"`", "``", "```", "````", "~~~", "~~~~", "```go", "|", " | ", " ", "  ", "    ", "\t", "\n", "\n\n", "\r\n", "\r",
		"- ", "* ", "1. ", "> ", "<div>", "</div>", "<pre>", "<script>", "<style>", "<textarea>", "<!--", "-->", "<?", "<![CDATA[", "<!DOC", "<b>", "</code>",
		"x", "word", "_", "/", "G", "H", "&#00000064;", "&#x48", "&#70;", "&#x40", "\\-", "\\:", "\\\\", "[t](", ")", "&#64;", "&#x40;", "&#98;", "&#49;", "&commat;", "&#35;", "&num;", "GH&#45;", "\\", "\xc3\xa9", "\xff", zw, "\n\n```\n", "\n```\n", "\n~~~\n", "\n  ```\n",
	}
	withFence := 0
	rng0 := rand.New(rand.NewSource(99))
	special := "@#&\\-;`~\n\r <gGhHfixes0123456789"
	for seed := int64(1); seed <= 5; seed++ {
		rng := rand.New(rand.NewSource(seed))
		for n := 0; n < 8000; n++ {
			var b strings.Builder
			for k := rng.Intn(20) + 1; k > 0; k-- {
				b.WriteString(pieces[rng.Intn(len(pieces))])
			}
			in := b.String()
			out := DefuseGitHubText(in)
			if len(certainFences(out)) > 0 {
				withFence++
			}
			checkNothingLive(t, in, out)
			if t.Failed() {
				return
			}
		}
	}
	for n := 0; n < 20000; n++ {
		raw := make([]byte, rng0.Intn(40))
		for k := range raw {
			raw[k] = byte(rng0.Intn(256))
			if rng0.Intn(2) == 0 {
				raw[k] = special[rng0.Intn(len(special))]
			}
		}
		out := DefuseGitHubText(string(raw))
		if DefuseGitHubText(out) != out {
			t.Fatalf("second pass changed %q", raw)
		}
		DefuseGitHubTextWithin(string(raw), 10)
	}
	if withFence < 400 {
		t.Errorf("only %d generated texts held a certain fence", withFence)
	}
}

func TestDefuseGitHubTextKeepsCertainFences(t *testing.T) {
	in := "intro @a\n\n```go\n@kept #3\n```\n\n~~~~\n@also\n```\n~~~~~ \nafter @b\n"
	got := DefuseGitHubText(in)
	if !strings.Contains(got, "```go\n@kept #3\n```\n") || !strings.Contains(got, "~~~~\n@also\n```\n~~~~~ \n") {
		t.Errorf("certain fences changed: %q", got)
	}
	if len(certainFences(got)) != 2 {
		t.Errorf("want two certain fences in %q", got)
	}
	checkNothingLive(t, in, got)
}

func TestDefuseGitHubTextIsLinear(t *testing.T) {
	inputs := []string{
		strings.Repeat("```a\n", 12000),
		strings.Repeat("\n\n```\n", 12000),
		strings.Repeat("@a", 30000),
		strings.Repeat("fix github.com/", 4000),
		strings.Repeat("fixes ", 10000) + "https://github.com/a/b/issues/1",
		strings.Repeat("a-", 30000) + "@x.y",
		strings.Repeat("-@a.b", 12000),
		strings.Repeat("&#1", 20000),
		strings.Repeat("`", 60000),
		strings.Repeat("\xff@", 30000),
		strings.Repeat("&#x0000", 10000),
	}
	for _, in := range inputs {
		start := time.Now()
		out := DefuseGitHubTextWithin(in, maxPRBody)
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("took %v on %q...", d, in[:20])
		}
		if utf8.RuneCountInString(out) > maxPRBody {
			t.Errorf("over the limit on %q...", in[:20])
		}
	}
}

func TestDefuseGitHubTextWithinCutsBeforeDefusing(t *testing.T) {
	got := DefuseGitHubTextWithin("hi @bobby", 7)
	if utf8.RuneCountInString(got) > 7 || len(liveOutsideFences(got)) != 0 {
		t.Errorf("got %q", got)
	}
	got = DefuseGitHubTextWithin("\xc3\xa9\xc3\xa9\xc3\xa9 @bob", 5)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) > 5 {
		t.Errorf("got %q", got)
	}
	got = DefuseGitHubTextWithin(strings.Repeat("@a ", 100), 100)
	if utf8.RuneCountInString(got) > 100 || len(liveOutsideFences(got)) != 0 {
		t.Errorf("long: %q", got)
	}
	got = DefuseGitHubTextWithin("```\n@a\n```\n", 9)
	if utf8.RuneCountInString(got) > 9 || len(liveOutsideFences(got)) != 0 {
		t.Errorf("cut fence: %q", got)
	}
}

func TestPRCreateInDefusesMentionsAndIssueLinks(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "pr")
	dir := t.TempDir()
	args, body := filepath.Join(dir, "args"), filepath.Join(dir, "body")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + args + "\ncat > " + body + "\necho https://example.test/pull/7\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	in := "cc @acme/core\nFixes #7 and mail a@b.test\n\n```\n@kept\n```\n"
	if _, err := e.g.PRCreateIn(ctx, wt, "acme/app", "arbor/pr", "main", "Thanks @octocat, fixes #5", in); err != nil {
		t.Fatal(err)
	}
	gotArgs, _ := os.ReadFile(args)
	if !strings.Contains(string(gotArgs), "Thanks @"+zw+"octocat, f"+zw+"ixes #"+zw+"5\n") {
		t.Errorf("title not defused: %q", gotArgs)
	}
	gotBody, _ := os.ReadFile(body)
	if want := "cc @" + zw + "acme/core\nF" + zw + "ixes #" + zw + "7 and mail a@b.test\n\n```\n@kept\n```\n"; string(gotBody) != want {
		t.Errorf("body = %q, want %q", gotBody, want)
	}
}

func FuzzDefuseGitHubText(f *testing.F) {
	for _, in := range reviewInputs {
		f.Add(in)
	}
	f.Fuzz(func(t *testing.T, in string) {
		checkNothingLive(t, in, DefuseGitHubText(in))
		if got := DefuseGitHubTextWithin(in, 40); utf8.RuneCountInString(got) > 40 {
			t.Errorf("over the limit: %q", got)
		}
	})
}

var liveClosingRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\b:?\s+(?:(?:[\w.-]+/[\w.-]+)?#[0-9]+|https://github\.com/[\w.-]+/[\w.-]+/issues/[0-9]+)`)
var liveMentionRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9])@[A-Za-z0-9]`)

func TestDefuseCommitTextBreaksClosingWordsAndMentionsWithoutChangingWhatShows(t *testing.T) {
	in := "Fixes #12, Closed acme/app#3, RESOLVES https://github.com/acme/app/issues/4 and fix: #5.\n" +
		"cc @octocat @acme/core, mail a@b.test, gh-7.\n\n```\nfixes #9 @inside\n```\n"
	out := DefuseCommitText(in)
	if strings.ReplaceAll(out, zw, "") != in {
		t.Errorf("visible text changed: %q", out)
	}
	if liveClosingRe.MatchString(out) || liveMentionRe.MatchString(out) || viewRefRe.MatchString(out) || viewGHRe.MatchString(out) {
		t.Errorf("still live: %q", out)
	}
	if !strings.Contains(out, "mail a@b.test") {
		t.Errorf("an email address was touched: %q", out)
	}
	if DefuseCommitText(out) != out {
		t.Errorf("second pass changed %q", out)
	}
}

func TestDefuseCommitTextLeavesMarkupAlone(t *testing.T) {
	in := "a && b, \\n and &amp; stay"
	if out := DefuseCommitText(in); out != in {
		t.Errorf("got %q", out)
	}
}

func TestDefuseCommitTextKeepsPlainClosingWordsWhole(t *testing.T) {
	for _, in := range []string{"fix: login crash", "Fixes the crash", "closed the loop\n\nresolves nothing", "fix (see notes)"} {
		if out := DefuseCommitText(in); out != in {
			t.Errorf("%q came out %q", in, out)
		}
	}
}

func TestDefuseCommitTextLeavesNoLiveReferenceAfterAClosingWord(t *testing.T) {
	for _, in := range []string{"Fixes #12", "closes: #12", "resolved acme/app#3", "fix GH-7"} {
		out := DefuseCommitText(in)
		if liveClosingRe.MatchString(out) || viewRefRe.MatchString(out) || viewGHRe.MatchString(out) {
			t.Errorf("%q came out live: %q", in, out)
		}
		if strings.ReplaceAll(out, zw, "") != in {
			t.Errorf("%q reads differently: %q", in, out)
		}
	}
	for _, in := range []string{"Fixes https://github.com/acme/app/issues/3", "closes: https://github.com/acme/app/pull/4", "RESOLVED http://github.com/acme/app/issues/5", "Fix:https://github.com/a/b/issues/3", "Fixes\nhttps://github.com/acme/app/issues/6", "Fixes\r\nhttps://github.com/acme/app/issues/6", "Fixes:\n\nhttps://github.com/acme/app/pull/6", "Fixes\xc2\xa0https://github.com/acme/app/issues/6", "Fixes <https://github.com/acme/app/issues/6>", "Fixes (https://github.com/acme/app/issues/6)", "Fixes [the bug](https://github.com/acme/app/issues/6)", "closes [https://github.com/acme/app/issues/6](https://github.com/acme/app/issues/6)"} {
		out := DefuseCommitText(in)
		if liveClosingRe.MatchString(out) || out == in || strings.ReplaceAll(out, zw, "") != in {
			t.Errorf("%q came out %q", in, out)
		}
	}
}
