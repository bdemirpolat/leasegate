package service

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/target"
	"github.com/bdemirpolat/leasegate/web"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Whatever a person or an agent sends: no panic, what is saved runs the same
// later, and what passes the check of a limited database stays in it.
func FuzzQuery(f *testing.F) {
	var examples []struct {
		Operation string          `json:"operation"`
		Args      json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal([]byte(web.QueryExamples), &examples); err != nil {
		f.Fatal(err)
	}
	for _, e := range examples {
		f.Add(e.Operation, string(e.Args))
	}
	f.Add("aggregate", `{"pipeline":[{"$out":"x"}]}`)
	f.Add("aggregate", `{"pipeline":[{"$facet":{"a":[{"$lookup":{"from":"x","as":"y","pipeline":[]}}]}}]}`)
	f.Add("find", `{"filter":{"$where":"true"}}`)
	f.Add("find", `{"filter":{"a":[{"$code":"f()"}]}}`)

	f.Fuzz(func(t *testing.T, operation, args string) {
		var in QueryArgs
		if json.Unmarshal([]byte(args), &in) != nil {
			return
		}
		in.Operation, in.Database, in.Collection = operation, "shop", "orders"
		q, text, err := parseQuery(in)
		if err != nil {
			return
		}
		if _, err := savedQuery(operation, "shop", "orders", text); err != nil {
			t.Fatalf("saved query %q does not load: %v", text, err)
		}
		if target.Check([]string{"shop.orders"}, q) != nil {
			return
		}
		for _, part := range []any{q.Filter, q.Projection, q.Sort, q.Pipeline, q.Update, bson.A(q.Documents)} {
			noScript(t, part)
		}
		if operation == target.OpAggregate {
			readsOnlyItsCollection(t, q.Pipeline)
		}
	})
}

func noScript(t *testing.T, v any) {
	switch v := v.(type) {
	case bson.D:
		for _, e := range v {
			if slices.Contains([]string{"$where", "$function", "$accumulator"}, e.Key) {
				t.Fatalf("JavaScript operator %s passed", e.Key)
			}
			noScript(t, e.Value)
		}
	case bson.A:
		for _, item := range v {
			noScript(t, item)
		}
	case bson.JavaScript, bson.CodeWithScope:
		t.Fatalf("JavaScript value passed")
	}
}

func readsOnlyItsCollection(t *testing.T, pipeline bson.A) {
	for _, item := range pipeline {
		for _, stage := range item.(bson.D) {
			if slices.Contains([]string{"$out", "$merge", "$lookup", "$graphLookup", "$unionWith"}, stage.Key) {
				t.Fatalf("stage %s passed", stage.Key)
			}
			if facets, ok := stage.Value.(bson.D); ok && stage.Key == "$facet" {
				for _, f := range facets {
					readsOnlyItsCollection(t, f.Value.(bson.A))
				}
			}
		}
	}
}
