package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckHealth(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			t.Errorf("path = %q, want /readyz", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	// Every form of LEASEGATE_LISTEN must reach the server.
	for _, listen := range []string{":" + port, "0.0.0.0:" + port, "127.0.0.1:" + port} {
		if err := checkHealth(t.Context(), listen); err != nil {
			t.Errorf("checkHealth(%q) = %v, want nil", listen, err)
		}
	}
	status = http.StatusServiceUnavailable
	if err := checkHealth(t.Context(), ":"+port); err == nil {
		t.Error("checkHealth() on 503 = nil, want error")
	}
}
