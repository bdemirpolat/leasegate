package target

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// TestCheckLimit is the limit of a query without a temporary user (Atlas).
func TestCheckLimit(t *testing.T) {
	stage := func(name string, v any) bson.D { return bson.D{{Key: name, Value: v}} }
	agg := func(stages ...any) Query {
		return Query{Operation: OpAggregate, Database: "shop", Collection: "orders", Pipeline: stages}
	}
	lookup := stage("$lookup", bson.D{{Key: "from", Value: "users"}})
	tests := []struct {
		name string
		q    Query
		ok   bool
	}{
		{"find", Query{Operation: OpFind, Database: "shop", Collection: "orders"}, true},
		{"whole database", Query{Operation: OpFind, Database: "logs", Collection: "a.b"}, true},
		{"system collection", Query{Operation: OpFind, Database: "logs", Collection: "system.views"}, false},
		{"other collection", Query{Operation: OpFind, Database: "shop", Collection: "users"}, false},
		{"other database", Query{Operation: OpFind, Database: "hr", Collection: "orders"}, false},
		{"plain stages", agg(stage("$match", bson.D{}), stage("$facet", bson.D{{Key: "a", Value: bson.A{stage("$count", "n")}}})), true},
		{"lookup", agg(lookup), false},
		{"union", agg(stage("$unionWith", "users")), false},
		{"graph lookup", agg(stage("$graphLookup", bson.D{})), false},
		{"out", agg(stage("$out", "users")), false},
		{"merge", agg(stage("$merge", "users")), false},
		{"lookup inside facet", agg(stage("$facet", bson.D{{Key: "a", Value: bson.A{lookup}}})), false},
		{"two stages in one", agg(bson.D{{Key: "$match", Value: bson.D{}}, {Key: "$out", Value: "users"}}), false},
		{"where", Query{Operation: OpFind, Database: "shop", Collection: "orders", Filter: bson.D{{Key: "$or", Value: bson.A{stage("$where", "true")}}}}, false},
		{"function", agg(stage("$project", bson.D{{Key: "a", Value: stage("$function", bson.D{})}})), false},
		{"code value", Query{Operation: OpCount, Database: "shop", Collection: "orders", Filter: bson.D{{Key: "a", Value: bson.JavaScript("1")}}}, false},
	}
	resources := []string{"shop.orders", "logs.*"}
	for _, tt := range tests {
		if err := Check(resources, tt.q); (err == nil) != tt.ok {
			t.Errorf("%s: Check() = %v, want allowed %t", tt.name, err, tt.ok)
		}
	}
}
