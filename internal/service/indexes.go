package service

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// indexes lists every index of the metadata database. They are created on
// start; creating an index that already exists does nothing.
var indexes = map[string][]mongo.IndexModel{
	model.AgentKeyCollection: {
		{Keys: bson.D{{Key: "token_hash", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)},
	},
	model.QueryCollection: {
		{Keys: bson.D{{Key: "request_id", Value: 1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "agent_id", Value: 1}, {Key: "time", Value: 1}}},
	},
	model.PasswordCollection: {
		{Keys: bson.D{{Key: "invite_hash", Value: 1}}, Options: options.Index().SetSparse(true)},
	},
	model.AuditEventCollection: {
		{Keys: bson.D{{Key: "cluster_id", Value: 1}, {Key: "_id", Value: -1}}},
	},
	model.GroupCollection: {
		{Keys: bson.D{{Key: "members", Value: 1}}},
	},
	model.PolicyCollection: {
		{Keys: bson.D{{Key: "cluster_id", Value: 1}, {Key: "name", Value: 1}}, Options: options.Index().SetUnique(true)},
	},
	model.ResultCollection: {
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)},
	},
	model.RequestCollection: {
		{Keys: bson.D{{Key: "status", Value: 1}},
			Options: options.Index().SetPartialFilterExpression(bson.D{{Key: "query", Value: bson.D{{Key: "$exists", Value: true}}}})},
		{Keys: bson.D{{Key: "requester.id", Value: 1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "requester.id", Value: 1}, {Key: "idempotency_key", Value: 1}},
			Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.D{{Key: "idempotency_key", Value: bson.D{{Key: "$type", Value: "string"}}}})},
		{Keys: bson.D{{Key: "waiting_for", Value: 1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "cluster_id", Value: 1}, {Key: "_id", Value: -1}}},
	},
	model.GrantCollection: {
		{Keys: bson.D{{Key: "removed_at", Value: 1}, {Key: "expires_at", Value: 1}}},
		{Keys: bson.D{{Key: "request_id", Value: 1}}},
	},
	model.NotificationCollection: {
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "email.next_at", Value: 1}},
			Options: options.Index().SetPartialFilterExpression(bson.D{{Key: "email.state", Value: model.EmailWaiting}})},
	},
	model.UserCollection: {
		{Keys: bson.D{{Key: "idp_id", Value: 1}, {Key: "subject", Value: 1}}, Options: options.Index().SetUnique(true)},
	},
	model.SessionCollection: {
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)},
	},
}

func (s *Service) ensureIndexes(ctx context.Context) error {
	for collection, models := range indexes {
		if _, err := s.db.Collection(collection).Indexes().CreateMany(ctx, models); err != nil {
			return fmt.Errorf("create indexes on %s: %w", collection, err)
		}
	}
	return nil
}
