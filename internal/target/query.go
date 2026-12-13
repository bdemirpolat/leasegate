package target

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Limits of one query.
const (
	MaxDocuments = 100
	maxResult    = 1 << 20 // bytes of documents
	maxQueryTime = 10 * time.Second
)

// Query operations.
const (
	OpFind       = "find"
	OpAggregate  = "aggregate"
	OpCount      = "count"
	OpInsertMany = "insertMany"
	OpUpdateMany = "updateMany"
	OpDeleteMany = "deleteMany"
)

// Query is one operation on one collection.
type Query struct {
	Operation  string
	Database   string
	Collection string
	Filter     bson.D
	Projection bson.D
	Sort       bson.D
	Pipeline   bson.A
	Update     any
	Documents  []any
	Limit      int // of find and aggregate, at most MaxDocuments
}

// Result of a query.
type Result struct {
	Documents []json.RawMessage `json:"documents,omitempty"`
	Count     int64             `json:"count"` // counted, returned or changed
	Truncated bool              `json:"truncated,omitempty"`
}

// QueryError is why the database refused a query. It is safe to show to who
// sent the query.
type QueryError struct{ Reason string }

func (e *QueryError) Error() string { return e.Reason }

// Run runs a query as a temporary user, so MongoDB enforces the rights of that
// user. It never uses the admin credentials.
func (c *Cluster) Run(ctx context.Context, username, password string, q Query) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, maxQueryTime) // also sent as maxTimeMS
	defer cancel()
	client, err := mongo.Connect(clientOptions(c.uri).SetAuth(options.Credential{Username: username, Password: password, AuthSource: authDB}))
	if err != nil {
		return Result{}, safe(err)
	}
	defer client.Disconnect(context.WithoutCancel(ctx)) //nolint:errcheck // only frees local resources
	res, err := run(ctx, client.Database(q.Database).Collection(q.Collection), q)
	return res, queryError(err)
}

func run(ctx context.Context, col *mongo.Collection, q Query) (Result, error) {
	limit := q.Limit
	if limit <= 0 || limit > MaxDocuments {
		limit = MaxDocuments
	}
	filter := q.Filter
	if filter == nil {
		filter = bson.D{}
	}
	switch q.Operation {
	case OpFind:
		opts := options.Find().SetLimit(int64(limit) + 1) // one more shows that there is more
		if q.Projection != nil {
			opts.SetProjection(q.Projection)
		}
		if q.Sort != nil {
			opts.SetSort(q.Sort)
		}
		cur, err := col.Find(ctx, filter, opts)
		return read(ctx, cur, err, limit)
	case OpAggregate:
		cur, err := col.Aggregate(ctx, q.Pipeline, options.Aggregate().SetBatchSize(int32(limit)+1))
		return read(ctx, cur, err, limit)
	case OpCount:
		n, err := col.CountDocuments(ctx, filter)
		return Result{Count: n}, err
	case OpInsertMany:
		res, err := col.InsertMany(ctx, q.Documents)
		if err != nil {
			return Result{}, err
		}
		return Result{Count: int64(len(res.InsertedIDs))}, nil
	case OpUpdateMany:
		res, err := col.UpdateMany(ctx, filter, q.Update)
		if err != nil {
			return Result{}, err
		}
		return Result{Count: res.ModifiedCount}, nil
	case OpDeleteMany:
		res, err := col.DeleteMany(ctx, filter)
		if err != nil {
			return Result{}, err
		}
		return Result{Count: res.DeletedCount}, nil
	}
	return Result{}, &QueryError{Reason: "unknown operation"}
}

func read(ctx context.Context, cur *mongo.Cursor, err error, limit int) (Result, error) {
	if err != nil {
		return Result{}, err
	}
	defer cur.Close(context.WithoutCancel(ctx)) //nolint:errcheck // the server frees it anyway
	res := Result{Documents: []json.RawMessage{}}
	size := 0
	for cur.Next(ctx) {
		doc, err := bson.MarshalExtJSON(cur.Current, false, false)
		if err != nil {
			return Result{}, fmt.Errorf("encode document: %w", err)
		}
		if size += len(doc); len(res.Documents) == limit || size > maxResult {
			res.Truncated = true
			break
		}
		res.Documents = append(res.Documents, doc)
	}
	res.Count = int64(len(res.Documents))
	return res, cur.Err()
}

// queryError keeps the database's reason for a wrong query. Its other errors
// can hold a host or a user name, so they become our own reasons.
func queryError(err error) error {
	if err == nil {
		return nil
	}
	var mine *QueryError
	var command mongo.CommandError
	var write mongo.BulkWriteException
	switch {
	case errors.As(err, &mine):
		return mine
	case hasCode(err, codeUnauthorized):
		return &QueryError{Reason: "not allowed: the access does not cover this collection or operation"}
	case mongo.IsTimeout(err):
		return &QueryError{Reason: "the query took too long and was stopped"}
	case mongo.IsNetworkError(err) || isAuthError(err):
		return safe(err)
	case errors.As(err, &command):
		return &QueryError{Reason: command.Name + ": " + command.Message}
	case errors.As(err, &write) && len(write.WriteErrors) > 0:
		return &QueryError{Reason: write.WriteErrors[0].Message}
	}
	return safe(err)
}
