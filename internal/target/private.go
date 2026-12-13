package target

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// hide turns a read into a pipeline that removes the private fields before
// anything of the query sees them, so it cannot return, filter, sort or copy
// one. Everything that could is refused.
func hide(q Query, filter bson.D, limit int) (bson.A, error) {
	remove := bson.D{{Key: "$unset", Value: q.Private}}
	match := bson.D{{Key: "$match", Value: filter}}
	switch q.Operation {
	case OpCount:
		return bson.A{remove, match, bson.D{{Key: "$count", Value: "n"}}}, nil
	case OpAggregate:
		// $lookup, $unionWith and others would read the fields again.
		if err := checkStages(q.Pipeline); err != nil {
			return nil, err
		}
		return append(bson.A{remove}, q.Pipeline...), nil
	case OpFind:
		var pipeline bson.A
		// Before $unset, so it can use an index.
		if len(q.Sort) > 0 {
			if slices.ContainsFunc(q.Sort, func(e bson.E) bool { return overlaps(e.Key, q.Private) }) {
				return nil, &QueryError{Reason: "not allowed: the sort uses a private field"}
			}
			pipeline = append(pipeline, bson.D{{Key: "$sort", Value: q.Sort}})
		}
		pipeline = append(pipeline, remove, match, bson.D{{Key: "$limit", Value: limit + 1}})
		if len(q.Projection) > 0 {
			pipeline = append(pipeline, bson.D{{Key: "$project", Value: q.Projection}})
		}
		return pipeline, nil
	}
	return nil, &QueryError{Reason: "not allowed: no writes on a collection with private fields"}
}

// overlaps is true when path is a private field, holds one or is inside one.
func overlaps(path string, private []string) bool {
	return slices.ContainsFunc(private, func(p string) bool {
		return path == p || strings.HasPrefix(path, p+".") || strings.HasPrefix(p, path+".")
	})
}

// refuseView needs only a right on the collection, as the query itself.
func refuseView(ctx context.Context, col *mongo.Collection) error {
	found, err := col.Database().ListCollectionSpecifications(ctx, bson.D{{Key: "name", Value: col.Name()}},
		options.ListCollections().SetNameOnly(true).SetAuthorizedCollections(true))
	if err != nil {
		return fmt.Errorf("check for a view: %w", err)
	}
	if slices.ContainsFunc(found, func(c mongo.CollectionSpecification) bool { return c.Type == "view" }) {
		return &QueryError{Reason: "not allowed: a view in a database with private fields"}
	}
	return nil
}

func readCount(ctx context.Context, cur *mongo.Cursor, err error) (Result, error) {
	if err != nil {
		return Result{}, err
	}
	var counted []struct {
		N int64 `bson:"n"`
	}
	if err := cur.All(ctx, &counted); err != nil || len(counted) == 0 { // $count gives nothing for 0
		return Result{}, err
	}
	return Result{Count: counted[0].N}, nil
}
