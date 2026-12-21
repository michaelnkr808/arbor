package tmuxdesk

import (
	"context"
	"encoding/base64"
	"strings"
)

const AskedOption = "@arbor-asked"

func EncodeAskedOption(name, asked string) string {
	a := SanitizeName(asked)
	if a == "" || name == "" {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(name + "\x00" + a))
}

func DecodeAskedOption(v, name string) string {
	if v == "" || name == "" {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return ""
	}
	who, asked, found := strings.Cut(string(raw), "\x00")
	if !found || who != name || asked == "" || SanitizeName(asked) != asked {
		return ""
	}
	if asked != name && ClashPlainName(name, asked) == "" {
		return ""
	}
	return asked
}

func PlainNameAsked(session, asked string) string {
	if SanitizeName(asked) == "" {
		return PlainName(session)
	}
	if p := ClashPlainName(session, asked); p != "" {
		return p
	}
	return session
}

func (d *Desk) setAskedOption(ctx context.Context, name string, o StartOptions) {
	if v := EncodeAskedOption(name, o.Asked); v != "" {
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-t", "="+name+":", AskedOption, v)
	} else {
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-u", "-t", "="+name+":", AskedOption)
	}
}
