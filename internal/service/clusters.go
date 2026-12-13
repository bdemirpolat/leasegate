package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/target"
)

const checkDeadline = time.Minute

// SaveClusterInput is the body of POST /api/clusters and PUT /api/clusters/{id}.
type SaveClusterInput struct {
	Name        string   `json:"name" validate:"required,max=60"`
	URI         string   `json:"uri" validate:"omitempty,startswith=mongodb://|startswith=mongodb+srv://,max=2000"` // empty in a change: keep the old one
	AllowedIDPs []string `json:"allowed_idps" validate:"required,min=1,max=50,unique"`
	Managers    []string `json:"managers" validate:"max=50,unique"` // group ids
	// KeepPassword keeps the password of the connection string. By default
	// leasegate changes it to a random one that nobody knows.
	KeepPassword bool   `json:"keep_password"`
	AllowNoTLS   bool   `json:"allow_no_tls"`
	Kind         string `json:"kind,omitempty" validate:"omitempty,oneof=atlas"`
	// QueriesOnly: no temporary users. Always so on Atlas. URI is then a user
	// that can only read, and WriteURI, optional, one that can write. They come
	// together: a change with a new URI and no WriteURI removes the write user.
	QueriesOnly bool   `json:"queries_only"`
	WriteURI    string `json:"write_uri,omitempty" validate:"omitempty,startswith=mongodb://|startswith=mongodb+srv://,max=2000"`
}

// AddClusterInput is the body of POST /api/clusters.
type AddClusterInput struct {
	ID string `json:"id" validate:"required,alphanum,lowercase,max=30"`
	SaveClusterInput
}

// SaveClusterResult has the steps of the user check. The cluster is
// saved only if all of them passed.
type SaveClusterResult struct {
	Saved bool          `json:"saved"`
	Steps []target.Step `json:"steps"`
}

// Cluster is a cluster as admins and its managers see it, without the URI.
type Cluster struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	AllowedIDPs []string `json:"allowed_idps"`
	Managers    []string `json:"managers"`
	NoTLS       bool     `json:"no_tls"`
	Kind        string   `json:"kind,omitempty"`
	QueriesOnly bool     `json:"queries_only"` // no temporary users
	CanWrite    bool     `json:"can_write"`    // false: queries only and no write user
	// PrivateFields are the fields agents never read.
	PrivateFields []model.PrivateFields `json:"private_fields"`
	// Sensitive and RequirePerson limit what agents may approve.
	Sensitive     []string `json:"sensitive"`
	RequirePerson bool     `json:"require_person"`
}

// SaveAgentGuardsInput is the body of PUT /api/clusters/{id}/agent-guards.
type SaveAgentGuardsInput struct {
	Sensitive     []string `json:"sensitive" validate:"max=200,dive,required,max=200"`
	RequirePerson bool     `json:"require_person"`
}

// SavePrivateFieldsInput is the body of PUT /api/clusters/{id}/private-fields.
type SavePrivateFieldsInput struct {
	PrivateFields []model.PrivateFields `json:"private_fields" validate:"max=200,dive"`
}

// ListClusters returns the clusters the actor manages.
func (s *Service) ListClusters(ctx context.Context, actor model.User) ([]Cluster, error) {
	managed, err := s.managedClusters(ctx, actor)
	if err != nil {
		return nil, err
	}
	list := make([]Cluster, len(managed))
	for i, c := range managed {
		list[i] = Cluster{ID: c.ID, Name: c.Name, AllowedIDPs: c.AllowedIDPs, Managers: c.Managers, NoTLS: c.NoTLS,
			Kind: c.Kind, QueriesOnly: c.Limited(), CanWrite: !c.Limited() || c.WriteURI != nil,
			PrivateFields: append([]model.PrivateFields{}, c.Private...),
			Sensitive:     append([]string{}, c.Sensitive...), RequirePerson: c.RequirePerson}
	}
	return list, nil
}

// AddCluster checks the users of a cluster and saves it.
func (s *Service) AddCluster(ctx context.Context, actor model.User, in AddClusterInput) (SaveClusterResult, error) {
	if !actor.IsAdmin {
		return SaveClusterResult{}, errForbidden
	}
	if in.URI == "" {
		return SaveClusterResult{}, errNoURI
	}
	return s.saveCluster(ctx, actor, in.ID, in.SaveClusterInput, func(ctx context.Context, doc model.Cluster) error {
		_, err := s.db.Collection(model.ClusterCollection).InsertOne(ctx, doc)
		if mongo.IsDuplicateKeyError(err) {
			return errClusterExists
		}
		return err
	})
}

// UpdateCluster changes a cluster. Users of an IdP that is no longer allowed
// lose their access at once.
func (s *Service) UpdateCluster(ctx context.Context, actor model.User, id string, in SaveClusterInput) (SaveClusterResult, error) {
	if !actor.IsAdmin {
		return SaveClusterResult{}, errForbidden
	}
	old, err := findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), id)
	if err != nil {
		return SaveClusterResult{}, err
	}
	if in.Kind != old.Kind || (model.Cluster{Kind: in.Kind, QueriesOnly: in.QueriesOnly}).Limited() != old.Limited() {
		return SaveClusterResult{}, errClusterKind
	}
	res, err := s.saveCluster(ctx, actor, id, in, func(ctx context.Context, doc model.Cluster) error {
		if doc.URI == nil {
			doc.URI, doc.NextURI, doc.NoTLS, doc.WriteURI = old.URI, old.NextURI, old.NoTLS, old.WriteURI
		} else if err := s.checkMove(ctx, old, in.URI); err != nil {
			return err
		}
		// Read again inside the transaction: a manager may save them meanwhile.
		now, err := findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), id)
		if err != nil {
			return err
		}
		doc.Private, doc.Sensitive, doc.RequirePerson = now.Private, now.Sensitive, now.RequirePerson
		if _, err := s.db.Collection(model.ClusterCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: id}}, doc); err != nil {
			return err
		}
		return s.endAccess(ctx, bson.D{
			{Key: "cluster_id", Value: id},
			{Key: "requester.idp_id", Value: bson.D{{Key: "$nin", Value: in.AllowedIDPs}}},
		}, "The identity provider is no longer allowed for this database.")
	})
	s.wakeRevoker()
	return res, err
}

// SavePrivateFields replaces the private fields of a cluster. Temporary users
// of agents on those databases are removed.
func (s *Service) SavePrivateFields(ctx context.Context, actor model.User, id string, in SavePrivateFieldsInput) error {
	if err := s.checkManages(ctx, actor, id); err != nil {
		return err
	}
	private, names, err := cleanPrivateFields(in.PrivateFields)
	if err != nil {
		return err
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.ClusterCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "private", Value: private}}}}); err != nil {
			return fmt.Errorf("save private fields of %s: %w", id, err)
		}
		event := byUser(actor, model.ActionPrivateFieldsSaved)
		event.Target, event.ClusterID, event.Details = id, id, names
		return s.audit(ctx, event)
	})
	s.wakeRevoker()
	return err
}

// checkManages refuses everybody but admins and managers of the cluster.
func (s *Service) checkManages(ctx context.Context, actor model.User, id string) error {
	v, err := s.viewer(ctx, actor)
	if err != nil {
		return err
	}
	if !v.manages(id) {
		return errForbidden
	}
	if _, ok := v.clusters[id]; !ok {
		return errNotFound
	}
	return nil
}

// SaveAgentGuards changes what agents may approve on a cluster, from now on.
func (s *Service) SaveAgentGuards(ctx context.Context, actor model.User, id string, in SaveAgentGuardsInput) error {
	if err := s.checkManages(ctx, actor, id); err != nil {
		return err
	}
	sensitive := slices.Compact(slices.Sorted(slices.Values(in.Sensitive)))
	if slices.ContainsFunc(sensitive, func(r string) bool { return !validResource(r) || strings.HasPrefix(r, ".") }) {
		return errSensitiveName
	}
	event := byUser(actor, model.ActionAgentGuardsSaved)
	event.Target, event.ClusterID = id, id
	event.Details = fmt.Sprintf("person required: %t, sensitive: %s", in.RequirePerson, strings.Join(sensitive, ", "))
	return s.inTx(ctx, func(ctx context.Context) error {
		if _, err := s.db.Collection(model.ClusterCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "sensitive", Value: sensitive}, {Key: "require_person", Value: in.RequirePerson}}}}); err != nil {
			return fmt.Errorf("save agent guards of %s: %w", id, err)
		}
		return s.audit(ctx, event)
	})
}

// cleanPrivateFields checks the names and drops a field that another one
// covers, because MongoDB refuses both together. names is for the audit log.
func cleanPrivateFields(in []model.PrivateFields) (out []model.PrivateFields, names string, err error) {
	out, seen, list := []model.PrivateFields{}, map[string]bool{}, []string{}
	for _, p := range in {
		db, collection, _ := strings.Cut(p.Collection, ".")
		if !validResource(p.Collection) || collection == "*" || db == "" || seen[p.Collection] ||
			slices.ContainsFunc(p.Fields, func(f string) bool { return !validFieldPath(f) }) {
			return nil, "", errPrivateName
		}
		seen[p.Collection] = true
		var fields []string
		for _, f := range slices.Sorted(slices.Values(p.Fields)) {
			if !slices.ContainsFunc(fields, func(kept string) bool { return f == kept || strings.HasPrefix(f, kept+".") }) {
				fields = append(fields, f)
			}
		}
		out = append(out, model.PrivateFields{Collection: p.Collection, Fields: fields})
		list = append(list, p.Collection+": "+strings.Join(fields, ", "))
	}
	if len(list) == 0 {
		return out, "none", nil
	}
	return out, strings.Join(list, "; "), nil
}

// validFieldPath refuses a number as a part: $unset reads "a.0" as a field
// named "0", so an array item would stay visible.
func validFieldPath(path string) bool {
	return !slices.ContainsFunc(strings.Split(path, "."), func(part string) bool {
		_, err := strconv.Atoi(part)
		return err == nil || part == "" || strings.HasPrefix(part, "$") || strings.ContainsRune(part, 0) || part != strings.TrimSpace(part)
	})
}

func (s *Service) saveCluster(ctx context.Context, actor model.User, id string, in SaveClusterInput,
	write func(ctx context.Context, doc model.Cluster) error) (SaveClusterResult, error) {
	idps, err := s.findIDPs(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: in.AllowedIDPs}}}})
	if err != nil {
		return SaveClusterResult{}, err
	}
	if len(idps) != len(in.AllowedIDPs) {
		return SaveClusterResult{}, errIDPNotAvailable
	}
	if err := s.checkGroups(ctx, in.Managers, in.AllowedIDPs); err != nil {
		return SaveClusterResult{}, err
	}
	doc := model.Cluster{ID: id, Name: in.Name, AllowedIDPs: in.AllowedIDPs, Managers: append([]string{}, in.Managers...),
		Kind: in.Kind, QueriesOnly: in.QueriesOnly}
	if in.WriteURI != "" && (!doc.Limited() || in.URI == "") {
		return SaveClusterResult{}, errWriteURI
	}
	res := SaveClusterResult{Steps: []target.Step{}}
	// Only an admin user gets a new password.
	newPassword := !doc.Limited() && !in.KeepPassword
	if in.URI != "" {
		cluster, noTLS, err := connectChecked(ctx, in.URI, in.AllowNoTLS)
		if err != nil {
			return SaveClusterResult{}, err
		}
		defer cluster.Close(ctx)
		doc.NoTLS = noTLS
		checkCtx, cancel := context.WithTimeout(ctx, checkDeadline)
		defer cancel()
		var ok bool
		if doc.Limited() {
			if in.WriteURI != "" {
				writer, noTLS, err := connectChecked(ctx, in.WriteURI, in.AllowNoTLS)
				if err != nil {
					return SaveClusterResult{}, err
				}
				defer writer.Close(ctx)
				if !cluster.SameServers(in.WriteURI) {
					return SaveClusterResult{}, errWriteServers
				}
				cluster.Writer, doc.NoTLS = writer, doc.NoTLS || noTLS
			}
			res.Steps, ok = cluster.CheckLimited(checkCtx)
		} else {
			res.Steps, ok = cluster.Check(checkCtx, newPassword)
		}
		if !ok {
			return res, nil
		}
		doc.URI = s.box.Seal([]byte(in.URI), secret.ClusterURI, id)
		if in.WriteURI != "" {
			doc.WriteURI = s.box.Seal([]byte(in.WriteURI), secret.ClusterURI, writeID(id))
		}
		if newPassword {
			// Saved before the change, so a crash cannot lock us out.
			doc.NextURI = s.box.Seal([]byte(target.WithPassword(in.URI, rand.Text())), secret.ClusterURI, id)
		}
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		if err := write(ctx, doc); err != nil {
			var svcErr *Error
			if errors.As(err, &svcErr) {
				return err
			}
			return fmt.Errorf("save cluster %s: %w", id, err)
		}
		event := byUser(actor, model.ActionClusterSaved)
		event.Target, event.ClusterID = id, id
		if in.URI != "" && doc.NoTLS {
			event.Details = "Without TLS."
		}
		return s.audit(ctx, event)
	})
	res.Saved = err == nil
	if res.Saved && in.URI != "" && newPassword {
		res.Steps = append(res.Steps, s.changeAdminPassword(ctx, id))
	}
	return res, err
}

// connectChecked opens a connection string of the input and refuses one
// without TLS, unless the admin allowed it.
func connectChecked(ctx context.Context, uri string, allowNoTLS bool) (*target.Cluster, bool, error) {
	cluster, err := target.Connect(uri)
	if err != nil {
		return nil, false, errBadURI
	}
	// An unencrypted connection to this computer never leaves it.
	noTLS := slices.ContainsFunc(cluster.PlainHosts(), func(h string) bool { return !config.IsLoopback(h) })
	if noTLS && !allowNoTLS {
		cluster.Close(ctx)
		return nil, false, errTLSRequired
	}
	return cluster, noTLS, nil
}

// writeID binds the sealed write connection string to its place, so it cannot
// be swapped with the read one.
func writeID(cluster string) string { return cluster + "/write" }

// changeAdminPassword reports the password change of a new connection string.
// withCluster does the change, and tries again at every use until it works.
func (s *Service) changeAdminPassword(ctx context.Context, id string) target.Step {
	step := target.Step{Name: "Change the admin password to a random one"}
	err := s.withCluster(ctx, id, func(*target.Cluster) error { return nil })
	if err == nil {
		var doc model.Cluster
		if doc, err = findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), id); err == nil && doc.NextURI == nil {
			return step
		}
	}
	if err != nil {
		s.log.Log(ctx, retryLevel(err), "change admin password failed, trying again at the next use", "cluster", id, "error", err)
	}
	step.Error = "not done yet, it is tried again at the next use"
	return step
}

// checkMove refuses other servers while temporary users exist on the old ones,
// because then nobody could remove them. A new password is always fine.
func (s *Service) checkMove(ctx context.Context, old model.Cluster, newURI string) error {
	same := false
	err := s.withCluster(ctx, old.ID, func(cluster *target.Cluster) error {
		same = cluster.SameServers(newURI)
		return nil
	})
	if err != nil || same {
		return err
	}
	n, err := s.db.Collection(model.GrantCollection).CountDocuments(ctx, bson.D{{Key: "cluster_id", Value: old.ID}, {Key: "removed_at", Value: nil}})
	if err != nil {
		return fmt.Errorf("count open grants: %w", err)
	}
	if n > 0 {
		return errClusterInUse
	}
	return nil
}

// withCluster connects to a cluster with its stored user (the admin user, or
// for queries only the read user and the write user), runs fn and closes
// the connection. It is the only place that opens the stored connection string,
// which never leaves this function (design 9.1).
func (s *Service) withCluster(ctx context.Context, id string, fn func(*target.Cluster) error) (err error) {
	defer func(start time.Time) { s.logCall(ctx, "cluster", start, err, "cluster", id) }(time.Now())
	doc, err := findOne[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), id)
	if err != nil {
		return err
	}
	connect := func(sealed []byte, sealedFor string) (*target.Cluster, error) {
		uri, err := s.box.Open(sealed, secret.ClusterURI, sealedFor)
		if err != nil {
			return nil, fmt.Errorf("decrypt connection string of %s (was LEASEGATE_SECRET_KEY changed?): %w", id, err)
		}
		cluster, err := target.Connect(string(uri))
		if err != nil {
			return nil, fmt.Errorf("connect to %s: %w", id, err)
		}
		return cluster, nil
	}
	cluster, err := connect(doc.URI, id)
	if err != nil {
		return err
	}
	defer cluster.Close(ctx)
	if doc.WriteURI != nil {
		writer, err := connect(doc.WriteURI, writeID(id))
		if err != nil {
			return err
		}
		defer writer.Close(ctx)
		cluster.Writer = writer
	}
	if doc.NextURI != nil {
		next, err := connect(doc.NextURI, id)
		if err != nil {
			return err
		}
		defer next.Close(ctx)
		if cluster, err = s.usePassword(ctx, doc, cluster, next); err != nil {
			return err
		}
	}
	return fn(cluster)
}

// usePassword finishes a password change, also one that a crash cut off. It
// returns the connection that works: next when its password is in MongoDB,
// else old, and then the change stays open for the next use.
func (s *Service) usePassword(ctx context.Context, doc model.Cluster, old, next *target.Cluster) (*target.Cluster, error) {
	if next.Ping(ctx) != nil {
		err := old.ChangePasswordTo(ctx, next)
		if err == nil {
			err = next.Ping(ctx)
		}
		if err != nil {
			s.log.Log(ctx, retryLevel(err), "change admin password failed, trying again at the next use", "cluster", doc.ID, "error", err)
			return old, nil
		}
	}
	err := s.inTx(ctx, func(ctx context.Context) error {
		res, err := s.db.Collection(model.ClusterCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: doc.ID}, {Key: "next_uri", Value: doc.NextURI}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "uri", Value: doc.NextURI}}}, {Key: "$unset", Value: bson.D{{Key: "next_uri", Value: ""}}}})
		if err != nil {
			return fmt.Errorf("save new admin password of %s: %w", doc.ID, err)
		}
		if res.MatchedCount == 0 { // done by another request
			return nil
		}
		return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionPasswordChanged, Target: doc.ID, ClusterID: doc.ID})
	})
	return next, err
}
