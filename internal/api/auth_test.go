package api

import "testing"

func TestLocalPath(t *testing.T) {
	for next, want := range map[string]string{
		"/requests/1":         "/requests/1",
		"/?view=approve":      "/?view=approve",
		"":                    "/",
		"requests/1":          "/",
		"https://evil.com/":   "/",
		"//evil.com/":         "/",
		"///evil.com/":        "/",
		`/\evil.com/`:         "/",
		"/\t/evil.com/":       "/",
		"javascript:alert(1)": "/",
	} {
		if got := localPath(next); got != want {
			t.Errorf("localPath(%q) = %q, want %q", next, got, want)
		}
	}
}
