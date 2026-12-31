package core

import "testing"

func TestRedactURL(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, raw, want string }{
		{name: "no credentials, kept as written", raw: "http://h:1/a%2Fb?q=a b", want: "http://h:1/a%2Fb?q=a b"},
		{name: "user only", raw: "http://u@h/a", want: "http://u@h/a"},
		{name: "password", raw: "http://u:s3cret@h/a?x=1", want: "http://u:xxxxx@h/a?x=1"},
		{name: "at sign in the path", raw: "http://h/users/a@b", want: "http://h/users/a@b"},
		{name: "unparsable without credentials", raw: "http://h:port", want: "http://h:port"},
		{name: "unparsable with a password", raw: "http://u:s3cret@h:port", want: "<redacted URL>"},
		{name: "password that ends the host early", raw: "http://u:s3/cret@h", want: "<redacted URL>"},
		{name: "password without a scheme", raw: "u:s3cret@h", want: "<redacted URL>"},
		{name: "empty", raw: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := RedactURL(tt.raw); got != tt.want {
				t.Errorf("RedactURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}
