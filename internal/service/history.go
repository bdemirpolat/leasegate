package service

import (
	"context"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// historyPage is how many entries one page of the history has.
const historyPage = 100

// Profile is the logged-in user, as GET /api/me answers.
type Profile struct {
	Me
	IsOwner       bool   `json:"is_owner"`
	CanSeeHistory bool   `json:"can_see_history"`
	TimeZone      string `json:"time_zone"` // the web app shows times in it
}

// Profile returns the user with what the web app must know to show pages.
func (s *Service) Profile(ctx context.Context, actor model.User) (Profile, error) {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return Profile{}, err
	}
	all, clusters := v.historyScope()
	zone, err := s.timeZone(ctx)
	return Profile{Me: MeOf(actor), IsOwner: v.owner, CanSeeHistory: all || len(clusters) > 0, TimeZone: zone}, err
}

// historyScope is what history the viewer sees: all of it, or only that of the
// clusters they are a named manager of.
func (v viewer) historyScope() (all bool, clusters []string) {
	clusters = []string{}
	for id := range v.clusters {
		if v.namedManager(id) {
			clusters = append(clusters, id)
		}
	}
	return v.history, clusters
}

// historyFilter is the start of both history lists. field holds the cluster id.
func (s *Service) historyFilter(ctx context.Context, actor model.User, before string) (v viewer, older, inScope bson.D, err error) {
	v, err = s.viewer(ctx, actor)
	if err != nil {
		return v, nil, nil, err
	}
	all, clusters := v.historyScope()
	if !all && len(clusters) == 0 {
		return v, nil, nil, errForbidden
	}
	older, inScope = bson.D{}, bson.D{}
	if !all {
		inScope = bson.D{{Key: "cluster_id", Value: bson.D{{Key: "$in", Value: clusters}}}}
	}
	if before != "" {
		id, err := objectID(before)
		if err != nil {
			return v, nil, nil, err
		}
		older = bson.D{{Key: "_id", Value: bson.D{{Key: "$lt", Value: id}}}}
	}
	return v, older, inScope, nil
}

// HistoryRequests returns all requests the actor may see in the history,
// newest first. before is the ID of the last one of the page before, or "".
func (s *Service) HistoryRequests(ctx context.Context, actor model.User, before string) ([]Request, error) {
	v, older, inScope, err := s.historyFilter(ctx, actor, before)
	if err != nil {
		return nil, err
	}
	docs, err := find[model.Request](ctx, s.db.Collection(model.RequestCollection), append(append(bson.D{}, older...), inScope...), // never nil
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(historyPage))
	if err != nil {
		return nil, err
	}
	list := make([]Request, len(docs))
	for i, d := range docs {
		list[i] = v.view(d)
	}
	return list, nil
}

// HistoryQuery is one query that leasegate ran or was asked to run, with who
// asked and who approved. Never what it returned, nor why it failed: that can
// hold data.
type HistoryQuery struct {
	model.Query
	RequestID   string           `json:"request_id"`
	Requester   model.Person     `json:"requester"`
	ClusterName string           `json:"cluster_name"`
	Reason      string           `json:"reason"`
	Approvals   []model.Approval `json:"approvals"`
}

// HistoryQueries returns the queries, newest first, paged like HistoryRequests.
func (s *Service) HistoryQueries(ctx context.Context, actor model.User, before string) ([]HistoryQuery, error) {
	v, older, inScope, err := s.historyFilter(ctx, actor, before)
	if err != nil {
		return nil, err
	}
	queries, err := find[model.Query](ctx, s.db.Collection(model.QueryCollection), append(append(bson.D{}, older...), inScope...),
		options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(historyPage))
	if err != nil {
		return nil, err
	}
	ids := make([]bson.ObjectID, len(queries))
	for i, q := range queries {
		ids[i] = q.RequestID
	}
	requests, err := s.requestsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	list := make([]HistoryQuery, len(queries))
	for i, q := range queries {
		r := requests[q.RequestID]
		list[i] = HistoryQuery{
			// Field by field, so a new field of a query is not shown by itself.
			Query: model.Query{ID: q.ID, Time: q.Time, Operation: q.Operation, Database: q.Database, Collection: q.Collection,
				Text: q.Text, Status: q.Status, Matched: q.Matched, Documents: q.Documents, DecidedBy: q.DecidedBy},
			RequestID: q.RequestID.Hex(), Requester: r.Requester, ClusterName: v.clusters[r.ClusterID].Name,
			Reason: r.Reason, Approvals: r.Approvals,
		}
	}
	return list, nil
}

// requestsByID reads the requests that the entries of a list are about.
func (s *Service) requestsByID(ctx context.Context, ids []bson.ObjectID) (map[bson.ObjectID]model.Request, error) {
	docs, err := find[model.Request](ctx, s.db.Collection(model.RequestCollection),
		bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: append([]bson.ObjectID{}, ids...)}}}})
	byID := make(map[bson.ObjectID]model.Request, len(docs))
	for _, r := range docs {
		byID[r.ID] = r
	}
	return byID, err
}

// SaveHistoryViewersInput is the body of PUT /api/settings/history.
type SaveHistoryViewersInput struct {
	Groups []string `json:"groups" validate:"max=100,unique,dive,max=200"`
	Users  []string `json:"users" validate:"max=500,unique,dive,max=24"`
}

// GetHistoryViewers returns who sees the history besides the owner.
func (s *Service) GetHistoryViewers(ctx context.Context, actor model.User) (model.HistoryViewers, error) {
	if err := s.checkOwner(ctx, actor); err != nil {
		return model.HistoryViewers{}, err
	}
	doc, _, err := readSetting[model.HistoryViewers](ctx, s, model.HistoryViewersID)
	doc.Groups, doc.Users = append([]string{}, doc.Groups...), append([]string{}, doc.Users...)
	return doc, err
}

// SaveHistoryViewers replaces who sees the history besides the owner.
func (s *Service) SaveHistoryViewers(ctx context.Context, actor model.User, in SaveHistoryViewersInput) error {
	if err := s.checkOwner(ctx, actor); err != nil {
		return err
	}
	groups, err := find[model.Group](ctx, s.db.Collection(model.GroupCollection),
		bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: append([]string{}, in.Groups...)}}}})
	if err != nil {
		return err
	}
	if len(groups) != len(in.Groups) {
		return errUnknownGroup
	}
	ids := []bson.ObjectID{}
	for _, hex := range in.Users {
		id, err := objectID(hex)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	users, err := find[model.User](ctx, s.db.Collection(model.UserCollection), bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}})
	if err != nil {
		return err
	}
	if len(users) != len(in.Users) {
		return errNotFound
	}
	names := append([]string{}, in.Groups...)
	for _, u := range users {
		names = append(names, userName(u))
	}
	event := byUser(actor, model.ActionHistoryViewers)
	event.Details = "the owner only"
	if len(names) > 0 {
		event.Details = "the owner and " + strings.Join(names, ", ")
	}
	return s.saveSetting(ctx, model.HistoryViewersID,
		model.HistoryViewers{ID: model.HistoryViewersID, Groups: in.Groups, Users: in.Users}, event)
}
