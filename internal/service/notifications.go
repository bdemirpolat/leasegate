package service

import (
	"context"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

const notificationPage = 50

// ListNotifications returns the newest notifications of the actor.
func (s *Service) ListNotifications(ctx context.Context, actor model.User) ([]model.Notification, error) {
	return find[model.Notification](ctx, s.db.Collection(model.NotificationCollection), bson.D{{Key: "user_id", Value: actor.ID}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(notificationPage))
}

// ReadNotifications marks one notification of the actor as read, or all of
// them when id is "".
func (s *Service) ReadNotifications(ctx context.Context, actor model.User, id string) error {
	filter := bson.D{{Key: "user_id", Value: actor.ID}, {Key: "read", Value: false}}
	if id != "" {
		oid, err := objectID(id)
		if err != nil {
			return err
		}
		filter = append(filter, bson.E{Key: "_id", Value: oid})
	}
	_, err := s.db.Collection(model.NotificationCollection).UpdateMany(ctx, filter, bson.D{{Key: "$set", Value: bson.D{{Key: "read", Value: true}}}})
	if err != nil {
		return fmt.Errorf("read notifications: %w", err)
	}
	return nil
}

// notify tells users about a request, or with NilObjectID about their account.
func (s *Service) notify(ctx context.Context, requestID bson.ObjectID, text string, userIDs ...bson.ObjectID) error {
	if len(userIDs) == 0 {
		return nil
	}
	_, email, err := s.emailSettings(ctx)
	if err != nil {
		return err
	}
	docs := make([]model.Notification, len(userIDs))
	for i, id := range userIDs {
		docs[i] = model.Notification{UserID: id, RequestID: requestID, Text: text, CreatedAt: s.now()}
		if email { // saved with the change; the job sends it later
			docs[i].Email = &model.EmailState{State: model.EmailWaiting, NextAt: s.now()}
		}
	}
	if _, err := s.db.Collection(model.NotificationCollection).InsertMany(ctx, docs); err != nil {
		return fmt.Errorf("save notifications: %w", err)
	}
	return nil
}

// notifyApprovers tells everyone who can approve the current step.
func (s *Service) notifyApprovers(ctx context.Context, req model.Request) error {
	text := fmt.Sprintf("%s asks for %s access to %s for %d minutes.", requesterName(req), req.Access, strings.Join(req.Resources, ", "), req.Minutes)
	if q := req.Query; q != nil {
		text = fmt.Sprintf("%s asks to run one %s on %s.%s.", requesterName(req), q.Operation, q.Database, q.Collection)
	}
	return s.notifyGroups(ctx, req, req.WaitingFor, text)
}

// notifyGroups tells the members of the groups about a request, but not who
// asked.
func (s *Service) notifyGroups(ctx context.Context, req model.Request, groups []string, text string) error {
	users, err := s.usersIn(ctx, groups)
	if err != nil {
		return err
	}
	var ids []bson.ObjectID
	for _, u := range users {
		if u.Email != req.Requester.Email {
			ids = append(ids, u.ID)
		}
	}
	return s.notify(ctx, req.ID, text, ids...)
}

// requesterName names who asks, a person or their agent.
func requesterName(r model.Request) string {
	if r.Requester.Agent != "" {
		return "The agent " + r.Requester.Agent + " of " + r.Requester.Email
	}
	return r.Requester.Email
}

// tellOwner tells a person what their agent decided for them. Call it inside inTx.
func (s *Service) tellOwner(ctx context.Context, actor model.User, req model.Request, did string) error {
	if actor.Agent == nil {
		return nil
	}
	return s.notify(ctx, req.ID, fmt.Sprintf("Your agent %s %s a request of %s.", actor.Agent.Name, did, requesterName(req)), actor.ID)
}
