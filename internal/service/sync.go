package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/identity"
	"github.com/bdemirpolat/leasegate/internal/model"
)

const (
	syncEvery = 15 * time.Minute
	// syncDeadline ends one sync before the server gives up on the "Sync now" request.
	syncDeadline = 4 * time.Minute
)

// SyncIDP reads the groups of an IdP now.
func (s *Service) SyncIDP(ctx context.Context, actor model.User, id string) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	doc, err := findOne[model.IDP](ctx, s.db.Collection(model.IDPCollection), id)
	if errors.Is(err, errNotFound) || err == nil && !doc.Enabled {
		return errIDPNotAvailable
	}
	if err != nil {
		return err
	}
	if identity.Kind(doc.Kind) != identity.KindEntra && doc.ServiceAccount == nil {
		return errNoSync
	}
	return s.syncIDP(ctx, byUser(actor, ""), doc)
}

// syncDue syncs the IdPs whose time has come. Many servers can run it at once:
// each IdP is claimed by one of them.
func (s *Service) syncDue(ctx context.Context) error {
	for {
		now := s.now()
		var doc model.IDP
		err := s.db.Collection(model.IDPCollection).FindOneAndUpdate(ctx,
			bson.D{
				{Key: "enabled", Value: true},
				{Key: "next_sync_at", Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$gt", Value: now}}}}},
				{Key: "$or", Value: bson.A{
					bson.D{{Key: "kind", Value: identity.KindEntra}},
					bson.D{{Key: "kind", Value: identity.KindGoogle}, {Key: "service_account", Value: bson.D{{Key: "$exists", Value: true}}}},
				}},
			},
			bson.D{{Key: "$set", Value: bson.D{{Key: "next_sync_at", Value: now.Add(syncEvery)}}}},
			options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&doc)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("take the next IdP to sync: %w", err)
		}
		var reported *Error // syncIDP has logged it and saved it for the admin
		if err := s.syncIDP(ctx, model.AuditEvent{Actor: model.ActorSystem}, doc); err != nil && !errors.As(err, &reported) {
			return fmt.Errorf("sync IdP %s: %w", doc.ID, err)
		}
	}
}

// syncIDP saves the groups and people of an IdP and takes the access of people
// who left. It changes nothing when reading fails.
func (s *Service) syncIDP(ctx context.Context, event model.AuditEvent, doc model.IDP) error {
	start := time.Now()
	groups, people, gone, err := s.readDirectory(ctx, doc)
	s.logCall(ctx, "idp directory", start, err, "idp", doc.ID)
	if err != nil {
		level := retryLevel(err)
		if identity.Refused(err) { // the same client secret is used to log in
			level = slog.LevelError
		}
		s.log.Log(ctx, level, "group sync failed", "idp", doc.ID, "error", err)
		message := syncMessage(err)
		if _, err := s.db.Collection(model.IDPCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: doc.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "sync_error", Value: message}}}}); err != nil {
			return fmt.Errorf("save sync error: %w", err)
		}
		return &Error{Status: http.StatusBadGateway, Code: "sync_failed", Message: message}
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		changed, err := s.saveGroups(ctx, doc.ID, groups)
		if err != nil {
			return err
		}
		added, err := s.savePeople(ctx, doc.ID, people)
		if err != nil {
			return err
		}
		for _, u := range gone {
			res, err := s.db.Collection(model.SessionCollection).DeleteMany(ctx, bson.D{{Key: "user_id", Value: u.ID}})
			if err != nil {
				return fmt.Errorf("end sessions of %s: %w", u.ID.Hex(), err)
			}
			if _, err := s.db.Collection(model.AgentKeyCollection).DeleteMany(ctx, bson.D{{Key: "user_id", Value: u.ID}}); err != nil {
				return fmt.Errorf("end agent keys of %s: %w", u.ID.Hex(), err)
			}
			if err := s.endAccess(ctx, bson.D{{Key: "requester.id", Value: u.ID}}, "The requester was removed from the identity provider."); err != nil {
				return err
			}
			if res.DeletedCount > 0 {
				left := model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionUserGone, Target: u.Email}
				if err := s.audit(ctx, left); err != nil {
					return err
				}
			}
		}
		_, err = s.db.Collection(model.IDPCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: doc.ID}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "synced_at", Value: s.now()}, {Key: "sync_error", Value: ""}}}})
		if err != nil {
			return fmt.Errorf("save sync time: %w", err)
		}
		// The job runs often: it writes to the audit log only when something changed.
		if changed == 0 && added == 0 && event.Actor == model.ActorSystem {
			return nil
		}
		event.Action, event.Target = model.ActionGroupsSynced, doc.ID
		event.Details = fmt.Sprintf("%d groups, %d changed, %d new people", len(groups), changed, added)
		return s.audit(ctx, event)
	})
	if err != nil {
		return err
	}
	s.wakeRevoker() // people who lost a group lose their access now
	return nil
}

// readDirectory asks the IdP for its groups and people. It also returns our
// users of this IdP who are gone or blocked there.
func (s *Service) readDirectory(ctx context.Context, doc model.IDP) ([]identity.Group, []identity.Person, []model.User, error) {
	ctx, cancel := context.WithTimeout(ctx, syncDeadline)
	defer cancel()
	cfg, err := s.idpConfig(doc)
	if err != nil {
		return nil, nil, nil, err
	}
	dir, err := identity.NewDirectory(ctx, cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, err := dir.Groups(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	all, err := dir.People(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	var people []identity.Person
	active := map[string]bool{}
	for _, p := range all {
		if p.Active {
			people = append(people, p)
			active[p.ID] = true
		}
	}
	users, err := find[model.User](ctx, s.db.Collection(model.UserCollection), bson.D{{Key: "idp_id", Value: doc.ID}})
	if err != nil {
		return nil, nil, nil, err
	}
	var gone []model.User
	for _, u := range users {
		if active[u.Subject] {
			continue
		}
		gone = append(gone, u)
		for i := range groups {
			groups[i].Members = slices.DeleteFunc(groups[i].Members, func(m string) bool { return m == u.Subject })
		}
	}
	return groups, people, gone, nil
}

// savePeople adds the people of the IdP who never logged in, so an admin can
// put them in a local group before that, and keeps the email and name of the
// others as the IdP has them. It returns how many are new. Call it inside inTx.
// shortcut: one bulk write in the transaction, fine for some thousands of
// people; split it into batches for a bigger company.
func (s *Service) savePeople(ctx context.Context, idpID string, people []identity.Person) (int, error) {
	if len(people) == 0 {
		return 0, nil
	}
	now := s.now()
	writes := make([]mongo.WriteModel, len(people))
	for i, p := range people {
		writes[i] = mongo.NewUpdateOneModel().SetUpsert(true).
			SetFilter(bson.D{{Key: "idp_id", Value: idpID}, {Key: "subject", Value: p.ID}}).
			SetUpdate(bson.D{
				{Key: "$set", Value: bson.D{{Key: "email", Value: p.Email}, {Key: "name", Value: p.Name}}},
				// Never an admin: only a login or an admin makes one.
				{Key: "$setOnInsert", Value: bson.D{{Key: "is_admin", Value: false}, {Key: "created_at", Value: now}}},
			})
	}
	res, err := s.db.Collection(model.UserCollection).BulkWrite(ctx, writes, options.BulkWrite().SetOrdered(false))
	if err != nil {
		return 0, fmt.Errorf("save people of %s: %w", idpID, err)
	}
	return int(res.UpsertedCount), nil
}

// saveGroups makes the groups of the IdP equal to the list and returns how
// many changed. Call it inside inTx.
func (s *Service) saveGroups(ctx context.Context, idpID string, groups []identity.Group) (int, error) {
	collection := s.db.Collection(model.GroupCollection)
	current, err := find[model.Group](ctx, collection, bson.D{{Key: "idp_id", Value: idpID}})
	if err != nil {
		return 0, err
	}
	old := map[string]model.Group{}
	for _, g := range current {
		old[g.ID] = g
	}
	changed := 0
	for _, g := range groups {
		// The ID of the IdP, not the name: names are not unique and can change.
		doc := model.Group{ID: idpID + "/" + g.ID, IDPID: idpID, Name: g.Name, Members: slices.Compact(slices.Sorted(slices.Values(g.Members)))}
		before, ok := old[doc.ID]
		delete(old, doc.ID)
		if ok && before.Name == doc.Name && slices.Equal(before.Members, doc.Members) {
			continue
		}
		changed++
		_, err := collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: doc.ID}}, doc, options.Replace().SetUpsert(true))
		if err != nil {
			return 0, fmt.Errorf("save group %s: %w", doc.ID, err)
		}
	}
	for id := range old {
		changed++
		if _, err := collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}}); err != nil {
			return 0, fmt.Errorf("delete group %s: %w", id, err)
		}
	}
	return changed, nil
}

// syncMessage says what an admin can do, without details of the IdP's answer.
func syncMessage(err error) string {
	var status *identity.StatusError
	switch {
	case identity.Refused(err):
		return "The identity provider refused the credentials. Check the client secret, or the service account key and admin email."
	case errors.As(err, &status) && status.Status == http.StatusForbidden:
		return "The identity provider says a permission is missing. See the setup steps for group sync."
	case errors.As(err, &status):
		return fmt.Sprintf("The identity provider answered with status %d. The server log has more.", status.Status)
	}
	return "Could not read the groups. The server log has more."
}
