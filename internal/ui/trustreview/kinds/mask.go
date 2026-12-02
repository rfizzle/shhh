package kinds

import (
	"net/url"
	"regexp"
	"strings"
)

// Command text is shown as written, because what runs is what the person is
// judging; but a command line is also where a token gets written, and the
// review is a screen somebody else may be looking at. So the three places a
// credential sits in a command line are masked and the rest is left alone:
// the password in a URL's address, the values of a URL's query string (the
// names stay, so what is being passed is still readable), and the value of
// a flag whose name is a credential's, in either the `--flag value` or the
// `--flag=value` form.

// hiddenValue stands where a masked value was.
const hiddenValue = "***"

var (
	urlToken  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)
	flagValue = regexp.MustCompile(`(--?[A-Za-z][A-Za-z0-9_-]*)(=|[ \t]+)("[^"]*"|'[^']*'|[^\s"']+)`)
)

// maskCommand is s with every URL's password and query values, and every
// secret-named flag's value, masked.
func maskCommand(s string) string {
	s = urlToken.ReplaceAllStringFunc(s, maskURL)
	return flagValue.ReplaceAllStringFunc(s, func(m string) string {
		parts := flagValue.FindStringSubmatch(m)
		if !secretName(strings.TrimLeft(parts[1], "-")) {
			return m
		}
		return parts[1] + parts[2] + hiddenValue
	})
}

// maskArgs is maskCommand over an argv, where a flag and its value are two
// elements.
func maskArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = maskCommand(a)
		if i > 0 && strings.HasPrefix(args[i-1], "-") && !strings.Contains(args[i-1], "=") &&
			secretName(strings.TrimLeft(args[i-1], "-")) {
			out[i] = hiddenValue
		}
	}
	return out
}

// maskURL is one URL with its password and query values masked. A URL that
// will not parse is masked whole, since what cannot be read cannot be shown
// to hold nothing.
func maskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return hiddenValue
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), hiddenValue)
		}
	}
	if u.RawQuery != "" {
		var parts []string
		for _, kv := range strings.Split(u.RawQuery, "&") {
			name, _, has := strings.Cut(kv, "=")
			if has {
				name += "=" + hiddenValue
			}
			parts = append(parts, name)
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	out := u.String()
	// url.String escapes the mask in the userinfo; it is the mask, not text.
	return strings.Replace(out, url.QueryEscape(hiddenValue), hiddenValue, 1)
}

// secretName reports a flag, key or variable name that is a credential's:
// one of its words, split on - and _, is key, token, secret, a password or
// a credential.
func secretName(name string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '_' || r == '-' }) {
		switch w {
		case "key", "apikey", "token", "secret", "password", "passwd", "credential", "credentials":
			return true
		}
	}
	return false
}
