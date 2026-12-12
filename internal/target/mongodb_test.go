package target

import (
	"slices"
	"testing"
)

func TestWithPassword(t *testing.T) {
	for uri, want := range map[string]string{
		"mongodb://root:p%40ss@a:1,b:2/?replicaSet=rs0": "mongodb://root:NEW@a:1,b:2/?replicaSet=rs0",
		"mongodb+srv://root@c.example.com/admin":        "mongodb+srv://root:NEW@c.example.com/admin",
		"mongodb://a:1/?appName=x@y":                    "mongodb://a:1/?appName=x@y",
	} {
		if got := WithPassword(uri, "NEW"); got != want {
			t.Errorf("WithPassword(%q) = %q, want %q", uri, got, want)
		}
	}
}

func TestPlainHosts(t *testing.T) {
	for uri, want := range map[string][]string{
		"mongodb://a:1,[::1]:2/":                                {"a", "::1"},
		"mongodb://db.example.com/?tls=true":                    nil,
		"mongodb://db.example.com/?tls=true&tlsInsecure=true":   {"db.example.com"},
		"mongodb://db.example.com:27017/?directConnection=true": {"db.example.com"},
	} {
		c, err := Connect(uri)
		if err != nil {
			t.Fatalf("Connect(%q) error = %v", uri, err)
		}
		if got := c.PlainHosts(); !slices.Equal(got, want) {
			t.Errorf("PlainHosts(%q) = %q, want %q", uri, got, want)
		}
		c.Close(t.Context())
	}
}

func TestUserURI(t *testing.T) {
	tests := []struct{ name, admin, want string }{
		{"replica set", "mongodb://root:p%40ss@a:1,b:2/?replicaSet=rs0&tls=true",
			"mongodb://jit_1:pw@a:1,b:2/?authSource=admin&replicaSet=rs0&tls=true"},
		{"srv with a database", "mongodb+srv://root:pass@c.example.com/shop?authSource=other",
			"mongodb+srv://jit_1:pw@c.example.com/?authSource=admin"},
		{"drops options that can hold a secret", "mongodb://root:pass@a/?tlsCertificateKeyFilePassword=x&authMechanism=PLAIN",
			"mongodb://jit_1:pw@a/?authSource=admin"},
		{"no options", "mongodb://root:pass@a", "mongodb://jit_1:pw@a/?authSource=admin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := userURI(tt.admin, "jit_1", "pw"); got != tt.want {
				t.Fatalf("userURI() = %q, want %q", got, tt.want)
			}
		})
	}
}
