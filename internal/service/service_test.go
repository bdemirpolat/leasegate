package service

import "testing"

func TestSupportsTransactions(t *testing.T) {
	tests := []struct {
		name  string
		hello helloResult
		want  bool
	}{
		{"replica set member", helloResult{SetName: "rs0"}, true},
		{"mongos", helloResult{Msg: "isdbgrid"}, true},
		{"standalone", helloResult{}, false},
	}
	for _, tt := range tests {
		if got := tt.hello.supportsTransactions(); got != tt.want {
			t.Errorf("%s: supportsTransactions() = %v, want %v", tt.name, got, tt.want)
		}
	}
}
