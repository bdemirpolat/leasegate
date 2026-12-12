package service

import "testing"

// Test values from RFC 6238, appendix B (last 6 of the 8 digits).
func TestCodeAt(t *testing.T) {
	key := []byte("12345678901234567890")
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := codeAt(key, unix/codePeriod); got != want {
			t.Errorf("codeAt(%d) = %s, want %s", unix, got, want)
		}
	}
}

func TestValidResource(t *testing.T) {
	for r, want := range map[string]bool{
		"shop.orders": true, "shop.*": true, "shop.a.b": true,
		"shop": false, "shop.": false, "*.orders": false, "*.*": false, "shop.o*": false,
		"admin.users": false, "Admin.users": false, "config.x": false, "local.oplog.rs": false, "admin.*": false,
		"shop.system.js": false, "shop.system.views": false, "shop.$cmd": false, "sh$op.x": false, "": false,
	} {
		if got := validResource(r); got != want {
			t.Errorf("validResource(%q) = %t, want %t", r, got, want)
		}
	}
}
