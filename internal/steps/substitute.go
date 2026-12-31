package steps

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// The parts of a request that take {{name}} placeholders, as errors name them.
const (
	partPath   = "path"
	partHeader = "header"
	partBody   = "body"
)

// reBraces matches each "{{" of a template. Group 1 is the name of a valid placeholder.
// Otherwise the match is what a message quotes, which stays on one line and short.
var reBraces = regexp.MustCompile(`\{\{(?:([A-Za-z_][A-Za-z0-9_]*)\}\}|[^{}\r\n]{0,40}(?:\}\})?)`)

// reJSONScalar matches a value that can stand outside a JSON string without changing the
// structure around it.
var reJSONScalar = regexp.MustCompile(`^(?:true|false|null|-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?)$`)

// placeholder is one "{{" of a template. name is empty when it is malformed.
type placeholder struct {
	start, end int // text[start:end] is the placeholder, or the malformed text to quote
	name       string
}

func placeholders(text string) []placeholder {
	var out []placeholder
	for _, m := range reBraces.FindAllStringSubmatchIndex(text, -1) {
		p := placeholder{start: m[0], end: m[1]}
		if m[2] >= 0 {
			p.name = text[m[2]:m[3]]
		}
		out = append(out, p)
	}
	return out
}

// malformed says why p is not a placeholder. In a header the rest of the text may be a
// secret, so only the braces are quoted.
func (p placeholder) malformed(part, text string) string {
	quoted := text[p.start:p.end]
	if part == partHeader {
		quoted = "{{"
	}
	return fmt.Sprintf("%q does not start a {{name}} placeholder", quoted)
}

// substitute replaces each {{name}} of a request part with its value, escaped for the
// place it lands in. Values are never scanned for placeholders themselves.
func substitute(part, text string, vars map[string]string) (string, error) {
	var out strings.Builder
	var scan jsonScan
	last := 0
	for _, p := range placeholders(text) {
		if p.name == "" {
			return "", fmt.Errorf("%s part: %s", part, p.malformed(part, text))
		}
		value, ok := vars[p.name]
		if !ok {
			return "", fmt.Errorf("%s part: {{%s}} is not defined", part, p.name)
		}
		var err error
		switch part {
		case partPath:
			value, err = escapeInPath(p.name, value, strings.Contains(text[:p.start], "?"))
		case partBody:
			scan.read(text[last:p.start])
			value, err = escapeInBody(p.name, value, scan)
		}
		if err != nil {
			return "", err
		}
		out.WriteString(text[last:p.start])
		out.WriteString(value)
		last = p.end
	}
	out.WriteString(text[last:])
	if part == partPath {
		if err := checkSegments(text, out.String()); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func escapeInPath(name, value string, inQuery bool) (string, error) {
	if inQuery {
		return url.QueryEscape(value), nil
	}
	if value == "." || value == ".." {
		return "", fmt.Errorf("path part: {{%s}} is %q, which a server may resolve to another path", name, value)
	}
	return url.PathEscape(value), nil
}

// checkSegments refuses a finished path in which a placeholder helped to make an empty
// segment or a dot segment: DELETE /things/{{id}} must not become DELETE /things/. Values
// cannot add a "/" or a "?", so the segments of both texts line up.
func checkSegments(template, finished string) error {
	template, _, _ = strings.Cut(template, "?")
	finished, _, _ = strings.Cut(finished, "?")
	before := strings.Split(template, "/")
	for i, seg := range strings.Split(finished, "/") {
		plain := strings.ReplaceAll(strings.ToLower(seg), "%2e", ".")
		if seg != before[i] && (plain == "" || plain == "." || plain == "..") {
			return fmt.Errorf("path part: the segment %q becomes %q, which a server may resolve to another path", before[i], seg)
		}
	}
	return nil
}

// jsonScan tracks whether the end of the text read so far is inside a JSON string, and
// whether a backslash there still waits for the character it escapes. It only counts
// quotes, because a template need not be valid JSON until its values are in.
type jsonScan struct{ inString, escaping bool }

func (s *jsonScan) read(text string) {
	for _, c := range text {
		switch {
		case s.escaping:
			s.escaping = false
		case c == '\\':
			s.escaping = s.inString
		case c == '"':
			s.inString = !s.inString
		}
	}
}

func escapeInBody(name, value string, at jsonScan) (string, error) {
	switch {
	case at.escaping:
		return "", fmt.Errorf("body: {{%s}} follows an unpaired backslash", name)
	case at.inString:
		return escapeJSONString(value), nil
	case !reJSONScalar.MatchString(value):
		return "", fmt.Errorf("body part: {{%s}} is %q, which is not a JSON number, true, false or null; to send a string, put the placeholder in quotes", name, value)
	}
	return value, nil
}

// escapeJSONString escapes what cannot stand in a JSON string as it is.
func escapeJSONString(value string) string {
	var b strings.Builder
	for _, c := range []byte(value) {
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20:
			fmt.Fprintf(&b, `\u%04x`, c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
