package flagwords

import (
	"regexp"
	"slices"
	"strings"
)

const Unread = "all"

var (
	plainName = regexp.MustCompile(`^[A-Za-z0-9!*][A-Za-z0-9._:/@\[\],;!*+%-]{0,200}$`)
	number    = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,4})?$`)
	attached  = regexp.MustCompile(`^-[A-Za-z]`)
	pathWord  = regexp.MustCompile(`^(~|\.{0,2})(/[^\x00-\x1f"'{}<>|?=&;]*)?$`)
	inline    = regexp.MustCompile(`^\s*[{\[]|"\s*:|[\x00-\x1f]`)
	toolName  = regexp.MustCompile(`^[A-Za-z*][A-Za-z0-9_.*-]*$`)
	toolWord  = regexp.MustCompile(`^(mcp__[A-Za-z0-9_.*-]+|[A-Z*][A-Za-z0-9_*]*|default)$`)
	plainURL  = regexp.MustCompile(`^https?://[^\s?#@]+$`)

	keyShape = regexp.MustCompile(`(^|[^A-Za-z0-9])(sk-(ant|proj|svcacct|or)-[A-Za-z0-9_-]{4,}|(sk|pk|rk)_(live|test)_[A-Za-z0-9]{4,}|gh[opusr]_[A-Za-z0-9]{6,}|github_pat_[A-Za-z0-9_]{6,}|` +
		`glpat-[A-Za-z0-9_-]{6,}|xox[a-z]-[A-Za-z0-9-]{6,}|(AKIA|ASIA)[A-Z0-9]{8,}|eyJ[A-Za-z0-9_-]{10,}|AIza[A-Za-z0-9_-]{10,}|(hf|npm)_[A-Za-z0-9]{10,})`)
	dashKey  = regexp.MustCompile(`(^|[^A-Za-z0-9])sk-[A-Za-z0-9_-]{6,}`)
	longRun  = regexp.MustCompile(`[A-Za-z0-9+]{24,}`)
	digits   = regexp.MustCompile(`[0-9]+`)
	signedIn = regexp.MustCompile(`(?i)\bbearer\s+[a-z0-9._~+/=-]{4,}|(^|\s)(-u|--user)[\s=]+[^\s:]*[a-z][^\s:]*:[^\s*]|(^|\s)(-H|--header)[\s=]*["']?[a-z0-9-]+:\s*[^\s*"']`)
	badLink  = regexp.MustCompile(`(?i)://[^/\s]*@|://\S*[?#]\S|://\S*hook`)
	script   = regexp.MustCompile(`((?:^|[(;&|]\s*)(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*(?:npm\s+run(?:-script)?|(?:pnpm|yarn|bun|composer)(?:\s+run)?|deno\s+task|turbo\s+run|php\s+artisan|rake|task)\s+)(?:[A-Za-z]+(?:-[A-Za-z]+)*)(?::(?:[A-Za-z]+(?:-[A-Za-z]+)*|e2e))+((?::|\s+)?\*)?\)$`)
	testID   = regexp.MustCompile(`(\.py)(?:::[Tt]est[A-Za-z0-9_]*)+((?::|\s+)?\*)?\)$`)
	userPass = regexp.MustCompile(`^[^:/\s]+:[^:/\s]*[^0-9:/\s][^:/\s]*$`)
	password = regexp.MustCompile(`\b(mysql|mariadb)[a-z]*\b.*\s-p[^\s:*]|\bsshpass\s+-p\s*[^\s:*]`)
	given    = regexp.MustCompile(`(-{0,2}[A-Za-z0-9_.-]+)(["']?\s*=\s*["']?|["']?\s*:\s*["']?|\s+["']?)`)
	valueEnd = regexp.MustCompile(`[\s"'&;,)]`)
	nameEdge = regexp.MustCompile(`([a-z0-9])([A-Z])`)
)

var plainWords = wordSet(`true false yes no on off auto none default always never low medium high max xhigh minimal info warn warning error debug trace
	json text plain dark light host stdio http sse local user project production development test staging`)

func wordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(text) {
		set[w] = true
	}
	return set
}

var secretWords = []string{"token", "secret", "password", "passwd", "passphrase", "credential", "apikey", "accesskey", "webhook", "cookie", "authoriz", "authentic", "passcode", "passkey", "pincode", "verification", "onetime"}

var secretEnds = []string{"pass", "pwd", "otp"}

var notSecret = wordSet(`bypass compass`)

var secretParts = wordSet(`key keys pwd pw pass pat pin auth oauth cred creds session sessionid sid dsn jwt bearer signature sig salt cert login mfa 2fa cvv cvc ssn`)

func saysSecret(name string) bool {
	name = strings.ToLower(nameEdge.ReplaceAllString(name, "${1}_${2}"))
	if slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(name, w) }) {
		return true
	}
	return slices.ContainsFunc(strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == '.' }), func(part string) bool {
		part = strings.TrimRight(part, "0123456789")
		return secretParts[part] || !notSecret[part] && slices.ContainsFunc(secretEnds, func(end string) bool { return strings.HasSuffix(part, end) })
	})
}

func toolSecret(v string, tools []string) bool {
	checked := make([]string, len(tools))
	for i, t := range tools {
		checked[i] = testID.ReplaceAllString(script.ReplaceAllString(t, "${1}script)"), "${1})")
	}
	return shapedLikeKey(v) || Secret(strings.Join(checked, " "))
}

func namesSecret(v string) bool {
	for _, at := range given.FindAllStringSubmatchIndex(v, -1) {
		name, sep, rest := v[at[2]:at[3]], v[at[4]:at[5]], v[at[1]:]
		if !saysSecret(name) || strings.Trim(sep, " \t\"'") == "" && !strings.HasPrefix(name, "-") {
			continue
		}
		if end := valueEnd.FindStringIndex(rest); end != nil {
			rest = rest[:end[0]]
		}
		if rest = strings.TrimSuffix(rest, ":*"); rest != "" && !strings.ContainsAny(rest[:1], "*$-") && !plainFor(name, rest) {
			return true
		}
	}
	return false
}

func plainFor(name, v string) bool {
	return v == "true" || v == "false" || number.MatchString(v) && strings.Contains(strings.ToLower(name), "tokens") ||
		pathName.MatchString(name) && settingPath.MatchString(v) && !Secret(v)
}

func keyRun(v string) bool {
	return slices.ContainsFunc(longRun.FindAllString(v, -1), func(run string) bool {
		inside := digits.FindAllStringIndex(run, -1)
		return len(inside) > 1 || len(inside) == 1 && inside[0][0] > 0 && inside[0][1] < len(run)
	})
}

func shapedLikeKey(v string) bool {
	return keyShape.MatchString(v) || slices.ContainsFunc(dashKey.FindAllString(v, -1), digits.MatchString)
}

func Secret(v string) bool {
	return shapedLikeKey(v) || keyRun(v) || signedIn.MatchString(v) || badLink.MatchString(v) || password.MatchString(v) || namesSecret(v)
}

func PlainName(v string) bool { return plainName.MatchString(v) && !Secret(v) }

func PlainPath(v string) bool {
	if v == "" || inline.MatchString(v) || strings.Contains(v, "://") || shapedLikeKey(v) || namesSecret(v) {
		return false
	}
	return strings.Contains(v, "/") || !keyRun(v)
}

func knownWord(v string) bool {
	return plainWords[strings.ToLower(v)] || number.MatchString(v) || v != "" && pathWord.MatchString(v)
}

func toolsIn(v string) []string {
	var out []string
	depth, from := 0, 0
	for i, r := range v {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case depth == 0 && (r == ',' || r == ' '):
			if out, from = append(out, v[from:i]), i+1; out[len(out)-1] == "" {
				out = out[:len(out)-1]
			}
		}
		if depth < 0 {
			return nil
		}
	}
	if depth != 0 {
		return nil
	}
	if from < len(v) {
		out = append(out, v[from:])
	}
	return out
}

func plainTools(v string) bool {
	tools := toolsIn(v)
	if len(tools) == 0 || toolSecret(v, tools) {
		return false
	}
	for _, t := range tools {
		name, _, rule := strings.Cut(t, "(")
		if !toolName.MatchString(name) || rule && !strings.HasSuffix(t, ")") || !rule && len(tools) > 1 && !toolWord.MatchString(t) {
			return false
		}
	}
	return true
}

func plain(name, v string) bool {
	switch f := values[name]; f.val {
	case aPath:
		return PlainPath(v) && !userPass.MatchString(v)
	case aName:
		return PlainName(v) && !userPass.MatchString(v)
	case aTool:
		return plainTools(v)
	case aURL:
		return plainURL.MatchString(v) && !Secret(v)
	case anything:
		return f.kind == Bool && (saysSecret(name) && plainFor(name, v) || !saysSecret(name) && knownWord(v) && !Secret(v))
	}
	return false
}

var (
	settingWord  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]{0,80}$`)
	settingModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,100}(:[0-9]{1,3})?(\[1m\])?$`)
	settingPath  = regexp.MustCompile(`^(~|\.{1,2})?(/[A-Za-z0-9._+ -]*)+$`)
	pathName     = regexp.MustCompile(`(?i)[_-](path|file|dir)$`)
	settingPaths = regexp.MustCompile(`^[A-Za-z0-9._/~:-]{1,400}$`)
	settingURL   = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._/-]*)?$`)
	settingProxy = regexp.MustCompile(`^((https?|socks5h?)://[A-Za-z0-9.-]+(:[0-9]{1,5})?|(localhost|[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+):[0-9]{1,5})/?$`)
	settingHosts = regexp.MustCompile(`^(\*|::1|[*.]{0,2}[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*(:[0-9]{1,5}|/[0-9]{1,2})?)(, ?(\*|::1|[*.]{0,2}[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*(:[0-9]{1,5}|/[0-9]{1,2})?))*$`)
	settingDebug = regexp.MustCompile(`^-?[A-Za-z0-9*][A-Za-z0-9*._/-]{0,60}(:\*)?([, ]-?[A-Za-z0-9*][A-Za-z0-9*._/-]{0,60}(:\*)?)*$`)
	settingFlags = regexp.MustCompile(`^--[a-z-]+(=[0-9]{1,8})?( --[a-z-]+(=[0-9]{1,8})?)*$`)
)

var settings = map[string]*regexp.Regexp{
	"AWS_PROFILE": settingWord, "AWS_REGION": settingWord, "AWS_DEFAULT_REGION": settingWord, "CLOUD_ML_REGION": settingWord,
	"NODE_ENV": settingWord, "RAILS_ENV": settingWord, "LOG_LEVEL": settingWord, "TZ": settingWord, "LANG": settingWord, "LC_ALL": settingWord, "TERM": settingWord,
	"ANTHROPIC_MODEL": settingModel, "ANTHROPIC_SMALL_FAST_MODEL": settingModel, "ANTHROPIC_DEFAULT_OPUS_MODEL": settingModel,
	"ANTHROPIC_DEFAULT_SONNET_MODEL": settingModel, "ANTHROPIC_DEFAULT_HAIKU_MODEL": settingModel, "CLAUDE_CODE_SUBAGENT_MODEL": settingModel,
	"PYTHONPATH": settingPaths, "NODE_PATH": settingPaths, "ANTHROPIC_BASE_URL": settingURL, "NODE_OPTIONS": settingFlags, "GOOGLE_APPLICATION_CREDENTIALS": settingPath,
	"HTTP_PROXY": settingProxy, "HTTPS_PROXY": settingProxy, "NO_PROXY": settingHosts, "DEBUG": settingDebug,
}

func plainEnv(w string) bool {
	name, v, _ := strings.Cut(w, "=")
	switch known := settings[name]; {
	case !EnvName.MatchString(name):
		return false
	case v == "":
		return true
	case known != nil && known.MatchString(v) && !Secret(v):
		return true
	case saysSecret(name):
		return plainFor(name, v)
	}
	return v == "true" || v == "false" || number.MatchString(v) || settingPath.MatchString(v) && !Secret(v)
}

type group struct {
	name  string
	words []string
	plain bool
}

func groups(words []string) []group {
	var out []group
	i := 0
	for ; i < len(words) && IsEnv(words[i]); i++ {
		name, _, _ := strings.Cut(words[i], "=")
		if !EnvName.MatchString(name) {
			return append(out, group{Unread, words[i:], false})
		}
		out = append(out, group{name, words[i : i+1], plainEnv(words[i])})
	}
	for i < len(words) {
		name, shaped := Name(words[i])
		if !shaped && attached.MatchString(name) {
			out, i = append(out, group{name[:2], words[i : i+1], false}), i+1
			continue
		}
		if !shaped {
			return append(out, group{Unread, words[i:], false})
		}
		n := Span(words, i)
		g := group{name, words[i : i+n], true}
		if _, v, given := strings.Cut(words[i], "="); given {
			g.plain = plain(name, v)
		}
		for _, v := range g.words[1:] {
			g.plain = g.plain && plain(name, v)
		}
		out, i = append(out, g), i+n
	}
	return out
}

func Keep(text string) (kept, dropped string) {
	if text == "" {
		return "", ""
	}
	words, err := Split(text, "")
	if err != nil {
		return "", Unread
	}
	var keep []string
	for _, g := range groups(words) {
		if g.plain {
			keep = append(keep, g.words...)
		} else {
			dropped = Lost(dropped, g.name)
		}
	}
	if dropped == "" {
		return text, ""
	}
	return Join(keep), dropped
}

func Lost(a, b string) string {
	if a == Unread || b == Unread {
		return Unread
	}
	names := strings.Fields(a)
	for _, n := range strings.Fields(b) {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return strings.Join(names, " ")
}

func Names(text string) string {
	words, err := Split(text, "")
	if err != nil {
		return Unread
	}
	names := ""
	for _, g := range groups(words) {
		names = Lost(names, g.name)
	}
	return names
}

func Without(lost, names string) string {
	var left []string
	for _, n := range strings.Fields(lost) {
		if !slices.Contains(strings.Fields(names), n) {
			left = append(left, n)
		}
	}
	return strings.Join(left, " ")
}

var neverLimits = wordSet(`--model --fallback-model --effort --name -n --debug -d --debug-file --verbose --betas --chrome --no-chrome --ide --brief
	--input-format --output-format --json-schema --autocompact --prompt-suggestions --ax-screen-reader --remote-control-session-name-prefix --allow-account-switch
	--file --add-dir --system-prompt-snapshot
	--exclude-dynamic-system-prompt-sections`)

func Limits(lost string) bool {
	return slices.ContainsFunc(strings.Fields(lost), func(name string) bool { return !neverLimits[name] })
}

const hidden = "(not shown)"

func Shown(text string) string {
	words, err := Split(text, "")
	if err != nil {
		return hidden
	}
	var out []string
	for _, g := range groups(words) {
		switch {
		case g.plain:
			out = append(out, Join(g.words))
		case g.name == Unread:
			out = append(out, hidden)
		default:
			out = append(out, g.name+" "+hidden)
		}
	}
	return strings.Join(out, " ")
}
