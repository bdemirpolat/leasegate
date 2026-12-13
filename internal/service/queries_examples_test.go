package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/target"
	"github.com/bdemirpolat/leasegate/web"
)

// The form and the agents show these: every one must be accepted as it is.
func TestQueryExamples(t *testing.T) {
	var examples []struct {
		Operation string          `json:"operation"`
		Title     string          `json:"title"`
		Args      json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal([]byte(web.QueryExamples), &examples); err != nil {
		t.Fatal(err)
	}
	for _, e := range examples {
		in := QueryArgs{Operation: e.Operation, Database: "shop", Collection: "orders"}
		dec := json.NewDecoder(strings.NewReader(string(e.Args)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			t.Fatalf("%s: %v", e.Title, err)
		}
		q, _, err := parseQuery(in)
		if err != nil {
			t.Fatalf("%s: %v", e.Title, err)
		}
		if err := target.Check([]string{"shop.orders"}, q); err != nil {
			t.Fatalf("%s: %v", e.Title, err)
		}
	}
}
