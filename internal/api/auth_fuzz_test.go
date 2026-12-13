package api

import (
	"net/url"
	"strings"
	"testing"
)

// A login link must never send a person to another site, also after what a
// browser does to an address: it drops tabs and new lines, and reads "\" as "/".
func FuzzLocalPath(f *testing.F) {
	for _, seed := range []string{"/requests/1", "//evil.example", `/\evil.example`, "https://evil.example", "/\t/evil.example", "/%2f%2fevil.example", ""} {
		f.Add(seed)
	}
	app, _ := url.Parse("https://app.example")
	browser := strings.NewReplacer("\t", "", "\r", "", "\n", "", `\`, "/")
	f.Fuzz(func(t *testing.T, next string) {
		path := localPath(next)
		ref, err := url.Parse(browser.Replace(path))
		if !strings.HasPrefix(path, "/") || err != nil || app.ResolveReference(ref).Host != app.Host {
			t.Fatalf("localPath(%q) = %q leaves the app", next, path)
		}
	})
}
