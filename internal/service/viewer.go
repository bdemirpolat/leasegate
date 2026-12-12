package service

import (
	"context"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// viewer is a user with everything that decides their rights, read fresh for
// every call. Rights are never stored in the session.
type viewer struct {
	model.User
	groups   []string
	clusters map[string]model.Cluster
}

func (s *Service) viewer(ctx context.Context, user model.User) (viewer, error) {
	groups, err := find[model.Group](ctx, s.db.Collection(model.GroupCollection), bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "idp_id", Value: user.IDPID}, {Key: "members", Value: user.Subject}},
		bson.D{{Key: "idp_id", Value: model.LocalIDP}, {Key: "members", Value: user.ID.Hex()}},
	}}})
	if err != nil {
		return viewer{}, err
	}
	clusters, err := find[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), bson.D{})
	if err != nil {
		return viewer{}, err
	}
	v := viewer{User: user, groups: []string{}, clusters: map[string]model.Cluster{}}
	for _, g := range groups {
		v.groups = append(v.groups, g.ID)
	}
	for _, c := range clusters {
		v.clusters[c.ID] = c
	}
	return v, nil
}

func (v viewer) inAny(groups []string) bool {
	return slices.ContainsFunc(groups, func(g string) bool { return slices.Contains(v.groups, g) })
}

// allowed is true when users of the viewer's IdP may work with the cluster.
func (v viewer) allowed(clusterID string) bool {
	return slices.Contains(v.clusters[clusterID].AllowedIDPs, v.IDPID)
}

// manages is true for admins and for the managers of the cluster.
func (v viewer) manages(clusterID string) bool {
	return v.IsAdmin || v.allowed(clusterID) && v.inAny(v.clusters[clusterID].Managers)
}

// covers checks that a policy gives the viewer this access today.
func (v viewer) covers(p model.Policy, resources []string, access string, minutes int) error {
	if !v.allowed(p.ClusterID) || !v.inAny(p.Requesters) {
		return errPolicyNotForYou
	}
	outside := slices.ContainsFunc(resources, func(r string) bool { return !slices.Contains(p.Resources, r) })
	if outside || access == model.AccessWrite && p.Access != model.AccessWrite || minutes > p.MaxMinutes {
		return errOutsidePolicy
	}
	return nil
}

// mayApprove checks the approval rules for the current step of a request.
func (v viewer) mayApprove(r model.Request) error {
	switch {
	case r.Status != model.StatusPending:
		return errRequestChanged
	case !v.allowed(r.ClusterID) || !v.inAny(r.WaitingFor):
		return errNotApprover
	case v.same(r.Requester):
		return errOwnRequest
	case slices.ContainsFunc(r.Approvals, func(a model.Approval) bool { return v.same(a.By) }):
		return errApprovedBefore
	}
	return nil
}

// same is true for the same person, also when they use accounts in two IdPs.
func (v viewer) same(p model.Person) bool { return v.ID == p.ID || v.Email == p.Email }

// sees is true for the requester, the approvers of any step and the managers.
func (v viewer) sees(r model.Request) bool {
	return r.Requester.ID == v.ID || v.manages(r.ClusterID) ||
		v.allowed(r.ClusterID) && slices.ContainsFunc(r.Steps, func(s model.PolicyStep) bool { return v.inAny(s.Approvers) })
}

// managedClusters returns the clusters the user manages, sorted by name.
func (s *Service) managedClusters(ctx context.Context, user model.User) ([]model.Cluster, error) {
	v, err := s.viewer(ctx, user)
	if err != nil {
		return nil, err
	}
	managed := []model.Cluster{}
	for _, c := range v.clusters {
		if v.manages(c.ID) {
			managed = append(managed, c)
		}
	}
	slices.SortFunc(managed, func(a, b model.Cluster) int { return strings.Compare(a.Name, b.Name) })
	return managed, nil
}

func clusterIDs(clusters []model.Cluster) []string {
	ids := make([]string, len(clusters))
	for i, c := range clusters {
		ids[i] = c.ID
	}
	return ids
}
