package service

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// resourceName is "db.collection" or "db.*".
var resourceName = regexp.MustCompile(`^[^/\\. "$*<>:|?]{1,63}\.(\*|[^*$]{1,200})$`)

// SavePolicyInput is the body of POST /api/policies and PUT /api/policies/{id}.
type SavePolicyInput struct {
	ClusterID  string             `json:"cluster_id" validate:"required"`
	Name       string             `json:"name" validate:"required,max=60"`
	Requesters []string           `json:"requesters" validate:"required,min=1,max=20,unique"` // group ids
	Resources  []string           `json:"resources" validate:"required,min=1,max=50,unique"`
	Access     string             `json:"access" validate:"required,oneof=read write"`
	MaxMinutes int                `json:"max_minutes" validate:"required,min=1,max=1440"`
	Steps      []model.PolicyStep `json:"steps" validate:"required,min=1,max=10,dive"`
	Agents     string             `json:"agents,omitempty" validate:"omitempty,oneof=credential query"` // "": for people
	Queries    bool               `json:"queries,omitempty"`                                            // people: one approved query, no user
	// Agents in query mode with write access. 0: the default, 100.
	MaxWriteDocuments int `json:"max_write_documents,omitempty" validate:"min=0,max=10000"`
	// Agents in query mode, per request. 0: the default, 1,000 and 5.
	MaxReadDocuments int `json:"max_read_documents,omitempty" validate:"min=0,max=100000"`
	MaxReadMB        int `json:"max_read_mb,omitempty" validate:"min=0,max=100"`
}

// Policy is a policy with its cluster, for lists and forms.
type Policy struct {
	ID string `json:"id"`
	SavePolicyInput
	ClusterName string `json:"cluster_name"`
	// WithoutApp: approvers of a step with require_code who cannot approve yet.
	// Only for managers.
	WithoutApp []string `json:"without_app,omitempty"`
}

// ListPolicies returns the policies of the clusters the actor manages.
func (s *Service) ListPolicies(ctx context.Context, actor model.User) ([]Policy, error) {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return nil, err
	}
	list, err := s.policies(ctx, v, func(p model.Policy) bool { return v.manages(p.ClusterID) })
	if err != nil {
		return nil, err
	}
	return list, s.addWithoutApp(ctx, v, list)
}

func (s *Service) addWithoutApp(ctx context.Context, v viewer, list []Policy) error {
	hasApp, err := s.usersWithApp(ctx)
	if err != nil {
		return err
	}
	for i, p := range list {
		groups := approverGroups(slices.DeleteFunc(slices.Clone(p.Steps), func(step model.PolicyStep) bool { return !step.RequireCode }))
		if len(groups) == 0 {
			continue
		}
		users, err := s.usersIn(ctx, groups)
		if err != nil {
			return err
		}
		for _, u := range users {
			if !hasApp[u.ID] && slices.Contains(v.clusters[p.ClusterID].AllowedIDPs, u.IDPID) {
				list[i].WithoutApp = append(list[i].WithoutApp, u.Email)
			}
		}
		slices.Sort(list[i].WithoutApp)
	}
	return nil
}

// ListAccess returns the policies the actor can use to ask for access.
func (s *Service) ListAccess(ctx context.Context, actor model.User) ([]Policy, error) {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.policies(ctx, v, func(p model.Policy) bool { return v.offers(p) })
}

func (s *Service) policies(ctx context.Context, v viewer, keep func(model.Policy) bool) ([]Policy, error) {
	docs, err := find[model.Policy](ctx, s.db.Collection(model.PolicyCollection), bson.D{}, byName)
	if err != nil {
		return nil, err
	}
	list := []Policy{}
	for _, p := range docs {
		if keep(p) {
			limit := 0
			if agentWrites(p) {
				limit = p.WriteLimit()
			}
			documents, mb := 0, 0
			if p.Agents == model.AgentQuery {
				documents, mb = p.ReadLimit()
			}
			list = append(list, Policy{ID: p.ID.Hex(), ClusterName: v.clusters[p.ClusterID].Name, SavePolicyInput: SavePolicyInput{
				ClusterID: p.ClusterID, Name: p.Name, Requesters: p.Requesters, Resources: p.Resources,
				Access: p.Access, MaxMinutes: p.MaxMinutes, Steps: p.Steps, Agents: p.Agents, Queries: p.Queries, MaxWriteDocuments: limit,
				MaxReadDocuments: documents, MaxReadMB: mb}})
		}
	}
	return list, nil
}

// SavePolicy creates a policy, or changes one when id is not "". A change does
// not touch the steps of requests that already exist.
func (s *Service) SavePolicy(ctx context.Context, actor model.User, id string, in SavePolicyInput) error {
	in.Name = strings.TrimSpace(in.Name)
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return err
	}
	if !v.manages(in.ClusterID) {
		return errForbidden
	}
	cluster, ok := v.clusters[in.ClusterID]
	if !ok {
		return errNotFound
	}
	if slices.ContainsFunc(in.Resources, func(r string) bool { return !validResource(r) }) {
		return errBadResource
	}
	if slices.ContainsFunc(in.Steps, func(p model.PolicyStep) bool { return p.RequireCode && p.AllowAgents }) {
		return errAgentStepCode
	}
	if in.Queries && in.Agents != "" {
		return errQueriesForPeople
	}
	if cluster.Limited() {
		if !in.Queries && in.Agents != model.AgentQuery {
			return errQueriesOnly
		}
		if in.Access == model.AccessWrite && cluster.WriteURI == nil {
			return errNoWriteUser
		}
	}
	if in.Agents == model.AgentCredential && privateIn(cluster, in.Resources) {
		return errPrivateUser
	}
	if err := s.checkGroups(ctx, slices.Concat(in.Requesters, approverGroups(in.Steps)), cluster.AllowedIDPs); err != nil {
		return err
	}
	doc := model.Policy{ClusterID: in.ClusterID, Name: in.Name, Requesters: in.Requesters, Resources: in.Resources,
		Access: in.Access, MaxMinutes: in.MaxMinutes, Steps: in.Steps, Agents: in.Agents, Queries: in.Queries, ID: bson.NewObjectID()}
	if doc.Agents == model.AgentQuery {
		doc.MaxReadDocuments, doc.MaxReadMB = in.MaxReadDocuments, in.MaxReadMB
	}
	if agentWrites(doc) {
		doc.MaxWriteDocuments = in.MaxWriteDocuments
	}
	if id != "" {
		old, err := s.managedPolicy(ctx, v, id)
		if err != nil {
			return err
		}
		if old.ClusterID != in.ClusterID {
			return errPolicyCluster
		}
		doc.ID = old.ID
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		policies := s.db.Collection(model.PolicyCollection)
		if id == "" {
			_, err = policies.InsertOne(ctx, doc)
		} else {
			_, err = policies.ReplaceOne(ctx, bson.D{{Key: "_id", Value: doc.ID}}, doc)
		}
		if mongo.IsDuplicateKeyError(err) {
			return errPolicyExists
		}
		if err != nil {
			return fmt.Errorf("save policy: %w", err)
		}
		return s.audit(ctx, policyEvent(actor, model.ActionPolicySaved, doc))
	})
}

// DeletePolicy deletes a policy and ends all access that came from it.
func (s *Service) DeletePolicy(ctx context.Context, actor model.User, id string) error {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return err
	}
	policy, err := s.managedPolicy(ctx, v, id)
	if err != nil {
		return err
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.PolicyCollection).DeleteOne(ctx, bson.D{{Key: "_id", Value: policy.ID}}); err != nil {
			return fmt.Errorf("delete policy: %w", err)
		}
		if err := s.endAccess(ctx, bson.D{{Key: "policy_id", Value: policy.ID}}, "The policy was deleted."); err != nil {
			return err
		}
		return s.audit(ctx, policyEvent(actor, model.ActionPolicyDeleted, policy))
	})
	s.wakeRevoker()
	return err
}

func (s *Service) managedPolicy(ctx context.Context, v viewer, hex string) (model.Policy, error) {
	id, err := objectID(hex)
	if err != nil {
		return model.Policy{}, err
	}
	policy, err := findOne[model.Policy](ctx, s.db.Collection(model.PolicyCollection), id)
	if err == nil && !v.manages(policy.ClusterID) {
		return model.Policy{}, errNotFound
	}
	return policy, err
}

// approverGroups are the groups that approve in any of the steps.
func approverGroups(steps []model.PolicyStep) []string {
	var groups []string
	for _, step := range steps {
		groups = append(groups, step.Approvers...)
	}
	return groups
}

func policyEvent(actor model.User, action string, p model.Policy) model.AuditEvent {
	event := byUser(actor, action)
	event.Target, event.ClusterID = p.ID.Hex(), p.ClusterID
	event.Details = fmt.Sprintf("%s: %s on %s, %d steps", p.Name, p.Access, strings.Join(p.Resources, ", "), len(p.Steps))
	if p.Queries {
		event.Details += ", one approved query at a time"
	}
	if p.Agents != "" {
		event.Details += ", for agents (" + p.Agents + ")"
	}
	if p.Agents == model.AgentQuery {
		documents, mb := p.ReadLimit()
		event.Details += fmt.Sprintf(", reads at most %d documents and %d MB per request", documents, mb)
	}
	if agentWrites(p) {
		event.Details += fmt.Sprintf(", at most %d documents per write", p.WriteLimit())
	}
	return event
}

// agentWrites is true when agents write through leasegate with this policy.
func agentWrites(p model.Policy) bool {
	return p.Agents == model.AgentQuery && p.Access == model.AccessWrite
}

// validResource refuses MongoDB's own databases and collections. Writing to
// admin.system.users or system.js would give far more than one collection.
func validResource(r string) bool {
	db, collection, _ := strings.Cut(r, ".")
	return resourceName.MatchString(r) && !slices.Contains([]string{"admin", "config", "local"}, strings.ToLower(db)) &&
		!strings.HasPrefix(collection, "system.")
}
