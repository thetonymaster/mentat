package steps

import "testing"

func TestSubstitute(t *testing.T) {
	t.Parallel()
	vars := map[string]string{
		"id": "7", "neg": "-1.5e3", "yes": "true", "nil": "null", "word": "abc", "empty": "",
		"route": "a/b?c", "ask": "a? b", "amp": "a b&c", "pct": "%2e", "quote": `say "hi" \o/`, "ctl": "a\nb\x01",
		"dot": ".", "dots": "..", "inject": "0,true", "spaced": " 7", "lines": "7\n",
		"tpl": "{{id}}", "crlf": "s3cret\r\nX: y", "long_Name2": "x",
	}
	const scalar = ", which is not a JSON number, true, false or null; to send a string, put the placeholder in quotes"
	tests := []struct {
		name    string
		part    string
		text    string
		want    string
		wantErr string
	}{
		{name: "no placeholder", part: "path", text: "/a?b=1", want: "/a?b=1"},
		{name: "path", part: "path", text: "/things/{{id}}/parts/{{long_Name2}}", want: "/things/7/parts/x"},
		{name: "path value with a slash and a question mark", part: "path", text: "/things/{{route}}", want: "/things/a%2Fb%3Fc"},
		{name: "query", part: "path", text: "/things?q={{amp}}&r={{id}}", want: "/things?q=a+b%26c&r=7"},
		{name: "escaping switches at the template's question mark", part: "path", text: "/{{ask}}/{{amp}}?q={{ask}}", want: "/a%3F%20b/a%20b&c?q=a%3F+b"},
		{name: "a later question mark changes nothing", part: "path", text: "/a?b={{amp}}?{{amp}}", want: "/a?b=a+b%26c?a+b%26c"},
		{name: "escape sequence in a path value", part: "path", text: "/{{pct}}", want: "/%252e"},
		{name: "a value is not substituted again", part: "path", text: "/{{tpl}}?a={{tpl}}", want: "/%7B%7Bid%7D%7D?a=%7B%7Bid%7D%7D"},

		{name: "dot value", part: "path", text: "/things/{{dot}}/a", wantErr: `path part: {{dot}} is ".", which a server may resolve to another path`},
		{name: "dot-dot value", part: "path", text: "/things/{{dots}}", wantErr: `path part: {{dots}} is "..", which a server may resolve to another path`},
		{name: "dot value inside a segment", part: "path", text: "/v1{{dot}}5", wantErr: `path part: {{dot}} is ".", which a server may resolve to another path`},
		{name: "dot segment from a literal and an empty value", part: "path", text: "/a/..{{empty}}/b", wantErr: `path part: the segment "..{{empty}}" becomes "..", which a server may resolve to another path`},
		{name: "encoded dot segment", part: "path", text: "/a/%2E%2e{{empty}}", wantErr: `path part: the segment "%2E%2e{{empty}}" becomes "%2E%2e", which a server may resolve to another path`},
		{name: "dot segment before the query", part: "path", text: "/a/.{{empty}}?b=1", wantErr: `path part: the segment ".{{empty}}" becomes ".", which a server may resolve to another path`},
		{name: "empty segment", part: "path", text: "/things/{{empty}}", wantErr: `path part: the segment "{{empty}}" becomes "", which a server may resolve to another path`},
		{name: "empty segment from two values", part: "path", text: "/a/{{empty}}{{empty}}/b?c=1", wantErr: `path part: the segment "{{empty}}{{empty}}" becomes "", which a server may resolve to another path`},
		{name: "empty value in a segment with other text", part: "path", text: "/things/v{{empty}}", want: "/things/v"},
		{name: "empty segment without a placeholder", part: "path", text: "/a//{{id}}/", want: "/a//7/"},
		{name: "empty value in a query", part: "path", text: "/a?b={{empty}}", want: "/a?b="},
		{name: "empty value in a header", part: "header", text: "{{empty}}", want: ""},
		{name: "empty value in a body string", part: "body", text: `{"a":"{{empty}}"}`, want: `{"a":""}`},
		{name: "dot segment without a placeholder", part: "path", text: "/a/../{{id}}", want: "/a/../7"},
		{name: "dots in a query", part: "path", text: "/a?b={{dots}}/{{dot}}", want: "/a?b=../."},

		{name: "header", part: "header", text: "Bearer {{amp}}/{{id}}", want: "Bearer a b&c/7"},
		{name: "header value is not substituted again", part: "header", text: "{{tpl}}", want: "{{id}}"},

		{name: "body string", part: "body", text: `{"a":"{{quote}}","b":"x{{ctl}}"}`, want: `{"a":"say \"hi\" \\o/","b":"x` + "a\\u000ab\\u0001" + `"}`},
		{name: "body string is not substituted again", part: "body", text: `{"a":"{{tpl}}{{id}}"}`, want: `{"a":"{{id}}7"}`},
		{name: "body scalars", part: "body", text: `{"a":{{id}},"b":[{{neg}},{{yes}},{{nil}}]}`, want: `{"a":7,"b":[-1.5e3,true,null]}`},
		{name: "body word outside a string", part: "body", text: `{"a":{{word}}}`, wantErr: `body part: {{word}} is "abc"` + scalar},
		{name: "body structure outside a string", part: "body", text: `{"a":{{inject}}}`, wantErr: `body part: {{inject}} is "0,true"` + scalar},
		{name: "nothing outside a string", part: "body", text: `{"a":{{empty}}}`, wantErr: `body part: {{empty}} is ""` + scalar},
		{name: "space around a scalar", part: "body", text: `{"a":{{spaced}}}`, wantErr: `body part: {{spaced}} is " 7"` + scalar},
		{name: "line break after a scalar", part: "body", text: `{"a":{{lines}}}`, wantErr: `body part: {{lines}} is "7\n"` + scalar},
		{name: "escaped quote does not end a string", part: "body", text: `{"a":"\"{{word}}"}`, want: `{"a":"\"abc"}`},
		{name: "escaped backslash before a closing quote", part: "body", text: `{"a":"\\","b":{{word}}}`, wantErr: `body part: {{word}} is "abc"` + scalar},
		{name: "quotes in a value do not end a string", part: "body", text: `{"a":"{{quote}}{{word}}"}`, want: `{"a":"say \"hi\" \\o/abc"}`},
		{name: "unpaired backslash", part: "body", text: `{"a":"\{{word}}"}`, wantErr: `body: {{word}} follows an unpaired backslash`},
		{name: "three backslashes", part: "body", text: `{"a":"\\\{{word}}"}`, wantErr: `body: {{word}} follows an unpaired backslash`},
		{name: "paired backslash", part: "body", text: `{"a":"\\{{word}}"}`, want: `{"a":"\\abc"}`},

		{name: "unknown name in a path", part: "path", text: "/{{nope}}", wantErr: `path part: {{nope}} is not defined`},
		{name: "unknown name in a query", part: "path", text: "/a?b={{nope}}", wantErr: `path part: {{nope}} is not defined`},
		{name: "unknown name in a header", part: "header", text: "a{{nope}}", wantErr: `header part: {{nope}} is not defined`},
		{name: "unknown name in a body", part: "body", text: `{{nope}}`, wantErr: `body part: {{nope}} is not defined`},
		{name: "names are case-sensitive", part: "path", text: "/{{ID}}", wantErr: `path part: {{ID}} is not defined`},
		{name: "unclosed", part: "path", text: "/a/{{id", wantErr: `path part: "{{id" does not start a {{name}} placeholder`},
		{name: "bare braces", part: "path", text: "/a/{{", wantErr: `path part: "{{" does not start a {{name}} placeholder`},
		{name: "spaces in a name", part: "body", text: `"{{ id }}"`, wantErr: `body part: "{{ id }}" does not start a {{name}} placeholder`},
		{name: "a name starts with a letter", part: "body", text: `{{1a}}`, wantErr: `body part: "{{1a}}" does not start a {{name}} placeholder`},
		{name: "empty name", part: "path", text: "/{{}}", wantErr: `path part: "{{}}" does not start a {{name}} placeholder`},
		{name: "three braces", part: "path", text: "/{{{id}}}", wantErr: `path part: "{{" does not start a {{name}} placeholder`},
		{name: "only the start of a long text is quoted", part: "body", text: "{{ a rather long sentence that never closes its braces", wantErr: `body part: "{{ a rather long sentence that never close" does not start a {{name}} placeholder`},
		{name: "a malformed header placeholder is not quoted", part: "header", text: "{{s3cret", wantErr: `header part: "{{" does not start a {{name}} placeholder`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := substitute(tt.part, tt.text, vars)
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			if msg != tt.wantErr || got != tt.want {
				t.Errorf("substitute(%q, %q) = %q, %q; want %q, %q", tt.part, tt.text, got, msg, tt.want, tt.wantErr)
			}
		})
	}
}
