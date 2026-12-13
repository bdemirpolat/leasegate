package service

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// audit writes one audit event with the current time. Inside inTx, pass the
// transaction's ctx so the event is saved together with the change it describes.
func (s *Service) audit(ctx context.Context, event model.AuditEvent) error {
	event.Time = s.now()
	if _, err := s.db.Collection(model.AuditEventCollection).InsertOne(ctx, event); err != nil {
		return fmt.Errorf("write audit event %s: %w", event.Action, err)
	}
	// Inside a transaction the line waits for the commit, see inTx.
	if events, ok := ctx.Value(txEventsKey{}).(*[]model.AuditEvent); ok {
		*events = append(*events, event)
	} else {
		s.logEvent(ctx, event)
	}
	return nil
}

// byUser starts an audit event for something a user did.
func byUser(u model.User, action string) model.AuditEvent {
	return model.AuditEvent{Actor: u.ID.Hex(), ActorName: userName(u), Action: action}
}

// userName names a user in the audit log and in lists. The IdP id is part of
// it, because two IdPs can have the same email.
func userName(u model.User) string {
	name := u.Email + " (" + u.IDPID + ")"
	if u.Agent != nil {
		name += ", agent " + u.Agent.Name
	}
	return name
}

// auditPage is how many events ListAudit returns at once.
const auditPage = 100

// ListAudit returns audit events, newest first. Cluster managers get only the
// events of their clusters. before is the ID of the last event of the page
// before, or "".
func (s *Service) ListAudit(ctx context.Context, actor model.User, before string) ([]model.AuditEvent, error) {
	filter := bson.D{}
	if !actor.IsAdmin {
		clusters, err := s.managedClusters(ctx, actor)
		if err != nil {
			return nil, err
		}
		if len(clusters) == 0 {
			return nil, errForbidden
		}
		filter = append(filter, bson.E{Key: "cluster_id", Value: bson.D{{Key: "$in", Value: clusterIDs(clusters)}}})
	}
	if before != "" {
		id, err := bson.ObjectIDFromHex(before)
		if err != nil {
			return nil, errNotFound
		}
		filter = append(filter, bson.E{Key: "_id", Value: bson.D{{Key: "$lt", Value: id}}})
	}
	return find[model.AuditEvent](ctx, s.db.Collection(model.AuditEventCollection), filter,
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(auditPage))
}
