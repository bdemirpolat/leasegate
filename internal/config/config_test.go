package config

import (
	"bytes"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSecretKeyFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := SecretKey(func(k string) string { return map[string]string{"K_FILE": path}[k] }, "K")
	if err != nil || string(key) != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("SecretKey() = %q, %v; want the key in the file", key, err)
	}
}

func TestFromEnv(t *testing.T) {
	const uri = "mongodb://u:p@localhost:27017/?replicaSet=rs0"
	const key = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=" // 32 bytes: 0123456789abcdef twice
	valid := func(extra map[string]string) map[string]string {
		env := map[string]string{
			"LEASEGATE_DATABASE_URI": uri,
			"LEASEGATE_SECRET_KEY":   key,
			"LEASEGATE_PUBLIC_URL":   "https://jit.example.com",
		}
		for k, v := range extra {
			env[k] = v
		}
		return env
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr []string // parts the error must contain; nil means no error
	}{
		{
			name: "defaults",
			env:  valid(nil),
			want: Config{DatabaseURI: uri, DatabaseName: "leasegate", PublicURL: "https://jit.example.com", Listen: ":8080", MonitorListen: "127.0.0.1:9464"},
		},
		{
			name: "all set, trailing slash removed",
			env: valid(map[string]string{
				"LEASEGATE_DATABASE_NAME": "jit_prod",
				"LEASEGATE_LISTEN":        "127.0.0.1:9000",
				"LEASEGATE_PUBLIC_URL":    "https://jit.example.com/",
			}),
			want: Config{DatabaseURI: uri, DatabaseName: "jit_prod", PublicURL: "https://jit.example.com", Listen: "127.0.0.1:9000", MonitorListen: "127.0.0.1:9464"},
		},
		{
			name: "http on localhost is allowed",
			env:  valid(map[string]string{"LEASEGATE_PUBLIC_URL": "http://localhost:8080"}),
			want: Config{DatabaseURI: uri, DatabaseName: "leasegate", PublicURL: "http://localhost:8080", Listen: ":8080", MonitorListen: "127.0.0.1:9464"},
		},
		{
			name:    "nothing set",
			env:     map[string]string{},
			wantErr: []string{"LEASEGATE_DATABASE_URI is required", "LEASEGATE_SECRET_KEY is required", "LEASEGATE_PUBLIC_URL is required"},
		},
		{
			name:    "bad uri does not leak the password",
			env:     valid(map[string]string{"LEASEGATE_DATABASE_URI": "postgres://u:secretpw@host"}),
			wantErr: []string{"not a valid MongoDB connection string"},
		},
		{
			name:    "bad database name",
			env:     valid(map[string]string{"LEASEGATE_DATABASE_NAME": "bad.name"}),
			wantErr: []string{"LEASEGATE_DATABASE_NAME must not contain"},
		},
		{
			name:    "short key",
			env:     valid(map[string]string{"LEASEGATE_SECRET_KEY": "c2hvcnQ="}),
			wantErr: []string{"must be 32 bytes in base64"},
		},
		{
			name:    "key not base64",
			env:     valid(map[string]string{"LEASEGATE_SECRET_KEY": "not base64!"}),
			wantErr: []string{"must be 32 bytes in base64"},
		},
		{
			name:    "key and key file",
			env:     valid(map[string]string{"LEASEGATE_SECRET_KEY_FILE": "/run/secrets/key"}),
			wantErr: []string{"set only one of LEASEGATE_SECRET_KEY and LEASEGATE_SECRET_KEY_FILE"},
		},
		{
			name:    "missing key file",
			env:     valid(map[string]string{"LEASEGATE_SECRET_KEY": "", "LEASEGATE_SECRET_KEY_FILE": "/nowhere/key"}),
			wantErr: []string{"LEASEGATE_SECRET_KEY_FILE"},
		},
		{
			name:    "http on a real host",
			env:     valid(map[string]string{"LEASEGATE_PUBLIC_URL": "http://jit.example.com"}),
			wantErr: []string{"must use https"},
		},
		{
			name: "trusted proxies",
			env: valid(map[string]string{
				"LEASEGATE_TRUSTED_PROXIES": "10.0.0.0/8, 127.0.0.1, ::1",
			}),
			want: Config{
				DatabaseURI: uri, DatabaseName: "leasegate", PublicURL: "https://jit.example.com", Listen: ":8080", MonitorListen: "127.0.0.1:9464",
				TrustedProxies: []netip.Prefix{
					netip.MustParsePrefix("10.0.0.0/8"),
					netip.MustParsePrefix("127.0.0.1/32"),
					netip.MustParsePrefix("::1/128"),
				},
			},
		},
		{
			name:    "invalid trusted proxy",
			env:     valid(map[string]string{"LEASEGATE_TRUSTED_PROXIES": "10.0.0.0/8, not-an-ip"}),
			wantErr: []string{"LEASEGATE_TRUSTED_PROXIES"},
		},
		{
			name:    "empty trusted proxy entry",
			env:     valid(map[string]string{"LEASEGATE_TRUSTED_PROXIES": "10.0.0.0/8,"}),
			wantErr: []string{"LEASEGATE_TRUSTED_PROXIES"},
		},
		{
			name:    "public url with a path",
			env:     valid(map[string]string{"LEASEGATE_PUBLIC_URL": "https://example.com/jit"}),
			wantErr: []string{"scheme and host only"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FromEnv(func(k string) string { return tt.env[k] })
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("FromEnv() error = %v, want nil", err)
				}
				if !bytes.Equal(got.SecretKey, []byte("0123456789abcdef0123456789abcdef")) {
					t.Fatalf("SecretKey = %q, want the decoded key", got.SecretKey)
				}
				got.SecretKey = nil
				if !reflect.DeepEqual(got, tt.want) {
					t.Fatalf("FromEnv() = %+v, want %+v", got, tt.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("FromEnv() error = nil, want %q", tt.wantErr)
			}
			for _, part := range tt.wantErr {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("error %q does not contain %q", err, part)
				}
			}
			if strings.Contains(err.Error(), "secretpw") {
				t.Errorf("error %q leaks the password", err)
			}
		})
	}
}

func TestLogLevel(t *testing.T) {
	read := func(value string) (Config, error) {
		return FromEnv(func(name string) string { return map[string]string{"LEASEGATE_LOG_LEVEL": value}[name] })
	}
	if cfg, _ := read(""); cfg.LogLevel != nil {
		t.Errorf("LogLevel without the variable = %v, want nil", cfg.LogLevel)
	}
	for value, want := range map[string]slog.Level{"info": slog.LevelInfo, "debug": slog.LevelDebug} {
		if cfg, _ := read(value); cfg.LogLevel == nil || *cfg.LogLevel != want {
			t.Errorf("LogLevel for %q = %v, want %v", value, cfg.LogLevel, want)
		}
	}
	if _, err := read("trace"); err == nil || !strings.Contains(err.Error(), "LEASEGATE_LOG_LEVEL") {
		t.Errorf("FromEnv() error = %v, want it to name LEASEGATE_LOG_LEVEL", err)
	}
}
