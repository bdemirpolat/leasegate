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
	owner    bool // decides who sees the history
	history  bool // sees the whole history: the owner and who they chose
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
	if user.Agent != nil {
		user.IsAdmin = false // an agent never has its owner's admin rights
	}
	v := viewer{User: user, groups: []string{}, clusters: map[string]model.Cluster{}}
	for _, g := range groups {
		v.groups = append(v.groups, g.ID)
	}
	for _, c := range clusters {
		v.clusters[c.ID] = c
	}
	if v.Agent == nil {
		chosen, _, err := readSetting[model.HistoryViewers](ctx, s, model.HistoryViewersID)
		if err != nil {
			return viewer{}, err
		}
		owner, err := s.owner(ctx)
		if err != nil {
			return viewer{}, err
		}
		v.owner = v.ID == owner
		v.history = v.owner || v.inAny(chosen.Groups) || slices.Contains(chosen.Users, v.ID.Hex())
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
	return v.Agent == nil && v.IsAdmin || v.namedManager(clusterID)
}

// namedManager is true for the managers of the cluster, not for every admin.
func (v viewer) namedManager(clusterID string) bool {
	return v.Agent == nil && v.allowed(clusterID) && v.inAny(v.clusters[clusterID].Managers)
}

// approves is true when the viewer is an approver of any step of the request.
func (v viewer) approves(r model.Request) bool {
	return v.allowed(r.ClusterID) && slices.ContainsFunc(r.Steps, func(s model.PolicyStep) bool { return v.inAny(s.Approvers) })
}

// readsQueries is true when the viewer may read the query texts of a request
// that they see. Being an admin is not enough. What an agent sees, it reads.
func (v viewer) readsQueries(r model.Request) bool {
	return v.Agent != nil || r.Requester.ID == v.ID || v.history || v.namedManager(r.ClusterID) || v.approves(r)
}

// covers checks that a policy gives the viewer this access today.
func (v viewer) covers(p model.Policy, resources []string, access string, minutes int) error {
	if !v.offers(p) {
		return errPolicyNotForYou
	}
	outside := slices.ContainsFunc(resources, func(r string) bool { return !model.Covers(p.Resources, r) })
	if outside || access == model.AccessWrite && p.Access != model.AccessWrite || minutes > p.MaxMinutes {
		return errOutsidePolicy
	}
	if p.Agents == model.AgentCredential && privateIn(v.clusters[p.ClusterID], resources) {
		return errPrivateUser
	}
	return nil
}

// privateIn is true when a database of the resources has private fields. A
// temporary user of an agent would read them, in the collection or in a view.
func privateIn(c model.Cluster, resources []string) bool {
	return slices.ContainsFunc(resources, func(r string) bool {
		db, _, _ := strings.Cut(r, ".")
		return c.PrivateIn(db)
	})
}

// offers is true when the viewer may ask for access with this policy. Agents
// use only agent policies, and people never do.
func (v viewer) offers(p model.Policy) bool {
	return v.allowed(p.ClusterID) && v.inAny(p.Requesters) && (p.Agents != "") == (v.Agent != nil)
}

// coversRequest is covers for a request that was already made.
func (v viewer) coversRequest(p model.Policy, r model.Request) error {
	if p.Mode() != r.Mode || p.Queries != (r.Query != nil) {
		return errPolicyNotForYou
	}
	return v.covers(p, r.Resources, r.Access, r.Minutes)
}

// is is true when the viewer, with the same agent or none, made the request.
func (v viewer) is(p model.Person) bool { return v.ID == p.ID && agentID(v.User) == p.AgentID }

func agentID(u model.User) bson.ObjectID {
	if u.Agent == nil {
		return bson.NilObjectID
	}
	return u.Agent.ID
}

// mayDecide is true for an approver of any step who is not the requester. They
// decide about the writes of an agent. An agent may only when such a step
// allows agents and no step asks for a code.
func (v viewer) mayDecide(r model.Request) bool {
	if v.Agent != nil && (!v.Agent.Approves || slices.ContainsFunc(r.Steps, needsCode)) {
		return false
	}
	return !v.same(r.Requester) && v.allowed(r.ClusterID) && slices.ContainsFunc(r.Steps, func(s model.PolicyStep) bool {
		return v.inAny(s.Approvers) && (v.Agent == nil || s.AllowAgents)
	})
}

func needsCode(s model.PolicyStep) bool { return s.RequireCode }

// agentMay is true when a person asks, or an agent that may approve this step.
// Write access is only allowed by a person.
func (v viewer) agentMay(r model.Request) bool {
	if v.Agent == nil {
		return true
	}
	step := r.Steps[min(len(r.Approvals), len(r.Steps)-1)]
	c := v.clusters[r.ClusterID]
	// The last step, with no person before it, would be agents alone.
	alone := c.RequirePerson && len(r.Approvals) >= len(r.Steps)-1 &&
		!slices.ContainsFunc(r.Approvals, func(a model.Approval) bool { return a.By.AgentID.IsZero() })
	return v.Agent.Approves && step.AllowAgents && !step.RequireCode && r.Access == model.AccessRead &&
		!alone && !sensitive(c, r.Resources)
}

// sensitive is true when the resources touch a sensitive one, in any direction:
// "db.*" covers a sensitive collection of db.
func sensitive(c model.Cluster, resources []string) bool {
	return slices.ContainsFunc(resources, func(r string) bool {
		return slices.ContainsFunc(c.Sensitive, func(s string) bool {
			return model.Covers([]string{s}, r) || model.Covers([]string{r}, s)
		})
	})
}

// mayApprove checks the approval rules for the current step of a request.
func (v viewer) mayApprove(r model.Request) error {
	switch {
	case r.Status != model.StatusPending:
		return errRequestChanged
	case !v.allowed(r.ClusterID) || !v.inAny(r.WaitingFor) || !v.agentMay(r):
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

// sees is true for the requester, the approvers of any step, the managers,
// admins and history viewers. Seeing gives no right: each action checks its own.
// An agent sees its own requests, and what it may approve or has approved.
func (v viewer) sees(r model.Request) bool {
	if v.Agent != nil {
		return v.is(r.Requester) || r.Status == model.StatusPending && v.mayApprove(r) == nil || v.mayDecide(r) ||
			slices.ContainsFunc(r.Approvals, func(a model.Approval) bool { return a.By.AgentID == v.Agent.ID })
	}
	return r.Requester.ID == v.ID || v.history || v.manages(r.ClusterID) || v.approves(r)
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
