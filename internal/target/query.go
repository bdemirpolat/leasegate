package target

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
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
	// OpIDs reads the _id of up to Limit matching documents, to pin a write to
	// them. Nobody can send it.
	OpIDs = "ids"
)

const maxIDBytes = 1 << 20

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
	MaxBytes   int // of their documents, 0 or more than 1 MB: 1 MB
	// Private are fields the query must not see. NoViews: the database has
	// private fields, so a view could show one under another name.
	Private []string
	NoViews bool
}

// Result of a query.
type Result struct {
	Documents []json.RawMessage `json:"documents,omitempty"`
	Count     int64             `json:"count"` // counted, returned or changed
	Truncated bool              `json:"truncated,omitempty"`
	IDs       []bson.RawValue   `json:"-"` // of OpIDs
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

// RunLimited runs a query with the stored user of a cluster where no temporary
// user can be made (queries only, always on Atlas). MongoDB still allows only reading, or with write
// only what the write user may. The limit to the approved collections is ours:
// see check.
func (c *Cluster) RunLimited(ctx context.Context, write bool, resources []string, q Query) (Result, error) {
	if err := Check(resources, q); err != nil {
		return Result{}, err
	}
	conn := c
	if write {
		conn = c.Writer
	}
	if conn == nil {
		return Result{}, &QueryError{Reason: "this database has no user that can write"}
	}
	ctx, cancel := context.WithTimeout(ctx, maxQueryTime) // also sent as maxTimeMS
	defer cancel()
	res, err := run(ctx, conn.client.Database(q.Database).Collection(q.Collection), q)
	return res, queryError(err)
}

// stages are the aggregation stages that read only their own collection. Any
// other stage is refused, so a new one of MongoDB is refused too.
var stages = []string{"$addFields", "$bucket", "$bucketAuto", "$count", "$densify", "$facet", "$fill", "$geoNear",
	"$group", "$limit", "$match", "$project", "$redact", "$replaceRoot", "$replaceWith", "$sample", "$set",
	"$setWindowFields", "$skip", "$sort", "$sortByCount", "$unset", "$unwind"}

// Check keeps a query inside the approved collections. It is the limit of
// RunLimited; a request can be refused with it before anybody approves.
func Check(resources []string, q Query) error {
	name := q.Database + "." + q.Collection
	if strings.Contains(q.Database, ".") || !model.Covers(resources, name) {
		return &QueryError{Reason: "not allowed: the access does not cover this collection"}
	}
	for _, part := range []any{q.Filter, q.Projection, q.Sort, q.Pipeline, q.Update, bson.A(q.Documents)} {
		if hasScript(part) {
			return &QueryError{Reason: "not allowed: JavaScript ($where, $function, $accumulator)"}
		}
	}
	if q.Operation == OpAggregate {
		return checkStages(q.Pipeline)
	}
	return nil
}

func checkStages(pipeline bson.A) error {
	for _, item := range pipeline {
		stage, ok := item.(bson.D)
		if !ok || len(stage) != 1 || !slices.Contains(stages, stage[0].Key) {
			name := ""
			if ok && len(stage) > 0 {
				name = " " + stage[0].Key
			}
			return &QueryError{Reason: "not allowed: the aggregation stage" + name + " can reach other collections or is unknown"}
		}
		if stage[0].Key != "$facet" {
			continue
		}
		facets, ok := stage[0].Value.(bson.D)
		if !ok {
			return &QueryError{Reason: "not allowed: $facet needs pipelines"}
		}
		for _, f := range facets {
			sub, ok := f.Value.(bson.A)
			if !ok {
				return &QueryError{Reason: "not allowed: $facet needs pipelines"}
			}
			if err := checkStages(sub); err != nil {
				return err
			}
		}
	}
	return nil
}

// hasScript looks for server side JavaScript at any depth.
func hasScript(v any) bool {
	switch v := v.(type) {
	case bson.D:
		return slices.ContainsFunc(v, func(e bson.E) bool {
			return e.Key == "$where" || e.Key == "$function" || e.Key == "$accumulator" || hasScript(e.Value)
		})
	case bson.A:
		return slices.ContainsFunc(v, hasScript)
	case bson.JavaScript, bson.CodeWithScope:
		return true
	}
	return false
}

func run(ctx context.Context, col *mongo.Collection, q Query) (Result, error) {
	limit := q.Limit
	if limit <= 0 || limit > MaxDocuments {
		limit = MaxDocuments
	}
	maxBytes := q.MaxBytes
	if maxBytes <= 0 || maxBytes > maxResult {
		maxBytes = maxResult
	}
	filter := q.Filter
	if filter == nil {
		filter = bson.D{}
	}
	if q.NoViews {
		if err := refuseView(ctx, col); err != nil {
			return Result{}, err
		}
	}
	if len(q.Private) > 0 {
		pipeline, err := hide(q, filter, limit)
		if err != nil {
			return Result{}, err
		}
		cur, err := col.Aggregate(ctx, pipeline, options.Aggregate().SetBatchSize(int32(limit)+1))
		if q.Operation == OpCount {
			return readCount(ctx, cur, err)
		}
		return read(ctx, cur, err, limit, maxBytes)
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
		return read(ctx, cur, err, limit, maxBytes)
	case OpAggregate:
		cur, err := col.Aggregate(ctx, q.Pipeline, options.Aggregate().SetBatchSize(int32(limit)+1))
		return read(ctx, cur, err, limit, maxBytes)
	case OpCount:
		n, err := col.CountDocuments(ctx, filter)
		return Result{Count: n}, err
	case OpIDs:
		opts := options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}).SetLimit(int64(q.Limit))
		cur, err := col.Find(ctx, filter, opts)
		return readIDs(ctx, cur, err)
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

func read(ctx context.Context, cur *mongo.Cursor, err error, limit, maxBytes int) (Result, error) {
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
		if size += len(doc); len(res.Documents) == limit || size > maxBytes {
			res.Truncated = true
			break
		}
		res.Documents = append(res.Documents, doc)
	}
	res.Count = int64(len(res.Documents))
	return res, cur.Err()
}

func readIDs(ctx context.Context, cur *mongo.Cursor, err error) (Result, error) {
	if err != nil {
		return Result{}, err
	}
	defer cur.Close(context.WithoutCancel(ctx)) //nolint:errcheck // the server frees it anyway
	res, size := Result{}, 0
	for cur.Next(ctx) {
		id, err := cur.Current.LookupErr("_id")
		if err != nil {
			return Result{}, &QueryError{Reason: "not allowed: a matching document has no _id"}
		}
		if size += len(id.Value); size > maxIDBytes {
			return Result{}, &QueryError{Reason: "not allowed: the _id values of this write are too big together"}
		}
		id.Value = bytes.Clone(id.Value) // the cursor reuses its memory
		res.IDs = append(res.IDs, id)
	}
	res.Count = int64(len(res.IDs))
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
	var one mongo.WriteException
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
	case errors.As(err, &one) && len(one.WriteErrors) > 0:
		return &QueryError{Reason: one.WriteErrors[0].Message}
	}
	return safe(err)
}
