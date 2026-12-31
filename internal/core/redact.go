package core

import (
	"net/url"
	"strings"
)

// RedactURL returns raw for use in a message, with a password in it hidden. A text that may
// hold credentials but does not read as a URL is hidden whole, because nothing marks where
// the password is. Any other text comes back as written.
func RedactURL(raw string) string {
	if !strings.Contains(raw, "@") { // credentials end in one
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "<redacted URL>"
	}
	if _, ok := u.User.Password(); ok {
		return u.Redacted()
	}
	return raw
}
