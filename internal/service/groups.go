package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

var groupName = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// Group is a group as admins and cluster managers see it.
type Group struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	IDPID   string   `json:"idp_id"`
	Members []string `json:"members"` // user ids; only users who have logged in once
}

// SaveGroupInput is the body of PUT /api/groups/local/{name}.
type SaveGroupInput struct {
	Members []string `json:"members" validate:"required,max=1000,unique,dive,len=24,hexadecimal"`
}

// ListGroups returns all groups, for admins and cluster managers.
func (s *Service) ListGroups(ctx context.Context, actor model.User) ([]Group, error) {
	managed, err := s.managedClusters(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !actor.IsAdmin && len(managed) == 0 {
		return nil, errForbidden
	}
	docs, err := find[model.Group](ctx, s.db.Collection(model.GroupCollection), bson.D{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	users, err := find[model.User](ctx, s.db.Collection(model.UserCollection), bson.D{})
	if err != nil {
		return nil, err
	}
	groups := make([]Group, len(docs))
	for i, d := range docs {
		groups[i] = Group{ID: d.ID, Name: d.Name, IDPID: d.IDPID, Members: []string{}}
		for _, u := range users {
			if isMember(u, d) {
				groups[i].Members = append(groups[i].Members, u.ID.Hex())
			}
		}
	}
	return groups, nil
}

// GroupLabels returns readable names for the groups whose ID is not readable:
// synced groups have the ID of the IdP. Every logged-in user may read them,
// because policies and requests show who approves.
func (s *Service) GroupLabels(ctx context.Context, _ model.User) (map[string]string, error) {
	docs, err := find[model.Group](ctx, s.db.Collection(model.GroupCollection), bson.D{},
		options.Find().SetProjection(bson.D{{Key: "members", Value: 0}}).SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, g := range docs {
		count[g.IDPID+"/"+g.Name]++
	}
	labels := map[string]string{}
	for _, g := range docs {
		label := g.IDPID + "/" + g.Name
		if label == g.ID {
			continue
		}
		if count[label] > 1 { // two groups with one name must not look the same
			label += " (" + g.ID[len(g.IDPID)+1:] + ")"
		}
		labels[g.ID] = label
	}
	return labels, nil
}

// SaveLocalGroup creates a local group or replaces its members.
func (s *Service) SaveLocalGroup(ctx context.Context, actor model.User, name string, in SaveGroupInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	if !groupName.MatchString(name) {
		return errGroupName
	}
	id := model.LocalIDP + "/" + name
	// Or an admin could add themselves to a group that sees the history.
	chosen, _, err := readSetting[model.HistoryViewers](ctx, s, model.HistoryViewersID)
	if err != nil {
		return err
	}
	if slices.Contains(chosen.Groups, id) {
		if err := s.checkOwner(ctx, actor); err != nil {
			return err
		}
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.GroupCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: id}},
			model.Group{ID: id, IDPID: model.LocalIDP, Name: name, Members: in.Members}, options.Replace().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save group %s: %w", id, err)
		}
		event := byUser(actor, model.ActionGroupSaved)
		event.Target, event.Details = id, fmt.Sprintf("%d members", len(in.Members))
		return s.audit(ctx, event)
	})
}

// setGroups makes the user a member of exactly these groups of their IdP. Call
// it inside inTx. Unchanged groups are not written, so logins do not conflict.
func (s *Service) setGroups(ctx context.Context, user model.User, names []string) error {
	groups := s.db.Collection(model.GroupCollection)
	current, err := find[model.Group](ctx, groups, bson.D{{Key: "idp_id", Value: user.IDPID}, {Key: "members", Value: user.Subject}})
	if err != nil {
		return err
	}
	for _, g := range current {
		if slices.Contains(names, g.Name) {
			continue
		}
		_, err := groups.UpdateOne(ctx, bson.D{{Key: "_id", Value: g.ID}}, bson.D{{Key: "$pull", Value: bson.D{{Key: "members", Value: user.Subject}}}})
		if err != nil {
			return fmt.Errorf("leave group %s: %w", g.ID, err)
		}
	}
	for _, name := range names {
		if slices.ContainsFunc(current, func(g model.Group) bool { return g.Name == name }) {
			continue
		}
		_, err := groups.UpdateOne(ctx, bson.D{{Key: "_id", Value: user.IDPID + "/" + name}}, bson.D{
			{Key: "$setOnInsert", Value: bson.D{{Key: "idp_id", Value: user.IDPID}, {Key: "name", Value: name}}},
			{Key: "$addToSet", Value: bson.D{{Key: "members", Value: user.Subject}}},
		}, options.UpdateOne().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("join group %s: %w", name, err)
		}
	}
	return nil
}

// checkGroups makes sure the groups exist and belong to the allowed IdPs or
// are local groups.
func (s *Service) checkGroups(ctx context.Context, ids, allowedIDPs []string) error {
	if len(ids) == 0 {
		return nil
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	n, err := s.db.Collection(model.GroupCollection).CountDocuments(ctx, bson.D{
		{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
		{Key: "idp_id", Value: bson.D{{Key: "$in", Value: append([]string{model.LocalIDP}, allowedIDPs...)}}},
	})
	if err != nil {
		return fmt.Errorf("check groups: %w", err)
	}
	if int(n) != len(ids) {
		return errUnknownGroup
	}
	return nil
}

// usersIn returns the known users of the groups.
func (s *Service) usersIn(ctx context.Context, groupIDs []string) ([]model.User, error) {
	groups, err := find[model.Group](ctx, s.db.Collection(model.GroupCollection), bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: groupIDs}}}})
	if err != nil {
		return nil, err
	}
	users, err := find[model.User](ctx, s.db.Collection(model.UserCollection), bson.D{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(users, func(u model.User) bool {
		return !slices.ContainsFunc(groups, func(g model.Group) bool { return isMember(u, g) })
	}), nil
}

func isMember(u model.User, g model.Group) bool {
	if g.IDPID == model.LocalIDP {
		return slices.Contains(g.Members, u.ID.Hex())
	}
	return g.IDPID == u.IDPID && slices.Contains(g.Members, u.Subject)
}
