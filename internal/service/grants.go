package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/target"
)

const (
	takeWithin    = 24 * time.Hour  // after the last approval
	revokeEvery   = 5 * time.Second // how often the job looks for expired grants
	removeTimeout = 30 * time.Second
)

// Credentials of a temporary user. They are returned once and never stored.
type Credentials struct {
	Username  string    `json:"username"`
	Password  string    `json:"password"`
	URI       string    `json:"uri"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TakeAccess creates the temporary user of an approved request. The time
// starts now. The requester's rights are checked again: they may have left
// the group, or the policy may have changed since the request.
func (s *Service) TakeAccess(ctx context.Context, actor model.User, id string) (Credentials, error) {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return Credentials{}, err
	}
	if !v.is(req.Requester) {
		return Credentials{}, errForbidden
	}
	if req.Mode == model.AgentQuery {
		return Credentials{}, errQueryOnly
	}
	if req.Status != model.StatusApproved {
		return Credentials{}, errRequestChanged
	}
	if req.ApprovedAt == nil || s.now().Sub(*req.ApprovedAt) > takeWithin {
		return Credentials{}, errTakenTooLate
	}
	if err := s.checkPolicy(ctx, v, req); err != nil {
		return Credentials{}, err
	}
	var cred Credentials
	err = s.withCluster(ctx, req.ClusterID, func(cluster *target.Cluster) error {
		cred, err = s.giveAccess(ctx, actor, req, cluster)
		return err
	})
	return cred, err
}

// giveAccess saves the grant of an approved request and creates its user.
func (s *Service) giveAccess(ctx context.Context, actor model.User, req model.Request, cluster *target.Cluster) (Credentials, error) {
	grant := newGrant(req, s.now().Add(time.Duration(req.Minutes)*time.Minute), model.StatusExpired)
	if err := s.activate(ctx, actor, req, grant, grantDetails(grant, s.Zone())); err != nil {
		return Credentials{}, err
	}
	return s.createUser(ctx, req, grant, cluster, func(ctx context.Context) error { return s.undoGrant(ctx, actor, req, grant) })
}

// newGrant is a new temporary user of a request.
func newGrant(req model.Request, expiresAt time.Time, endStatus string) model.Grant {
	grant := model.Grant{ID: bson.NewObjectID(), RequestID: req.ID, ClusterID: req.ClusterID, ExpiresAt: expiresAt, EndStatus: endStatus}
	grant.Username = "jit_" + grant.ID.Hex()
	return grant
}

func grantDetails(g model.Grant, zone *time.Location) string {
	return g.Username + " until " + g.ExpiresAt.In(zone).Format(time.RFC3339)
}

// insertGrant saves a grant before its user exists, so the job removes it also
// after a crash.
func (s *Service) insertGrant(ctx context.Context, grant model.Grant) error {
	if _, err := s.db.Collection(model.GrantCollection).InsertOne(ctx, grant); err != nil {
		return fmt.Errorf("save grant: %w", err)
	}
	return nil
}

// activate starts the time of an approved request with its grant.
func (s *Service) activate(ctx context.Context, actor model.User, req model.Request, grant model.Grant, details string) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeRequest(ctx, req.ID, bson.D{{Key: "status", Value: model.StatusApproved}},
			bson.D{{Key: "status", Value: model.StatusActive}, {Key: "expires_at", Value: grant.ExpiresAt}, {Key: "grant_id", Value: grant.ID}}); err != nil {
			return err
		}
		if err := s.insertGrant(ctx, grant); err != nil {
			return err
		}
		event := requestEvent(byUser(actor, model.ActionGrantCreated), req)
		event.Details = details
		return s.audit(ctx, event)
	})
}

// createUser creates the temporary user of a saved grant. undo runs when the
// database refuses.
func (s *Service) createUser(ctx context.Context, req model.Request, grant model.Grant, cluster *target.Cluster,
	undo func(context.Context) error) (Credentials, error) {
	password := rand.Text()
	// revoked removes the user of a grant that somebody ended while it was being
	// created: the job then found no user to remove.
	revoked := func(cause error) (Credentials, error) {
		return Credentials{}, errors.Join(cause, cluster.RemoveUser(context.WithoutCancel(ctx), grant.Username), errRequestChanged)
	}
	if err := cluster.CreateUser(ctx, target.Grant{Username: grant.Username, Password: password, Resources: req.Resources, Write: req.Access == model.AccessWrite}); err != nil {
		saved, findErr := findOne[model.Grant](context.WithoutCancel(ctx), s.db.Collection(model.GrantCollection), grant.ID)
		if findErr == nil && !saved.ExpiresAt.After(s.now()) {
			return revoked(nil)
		}
		s.log.ErrorContext(ctx, "create temporary user failed", "cluster", req.ClusterID, "user", grant.Username, "error", err)
		if err := undo(context.WithoutCancel(ctx)); err != nil {
			s.log.ErrorContext(ctx, "undo grant failed, it ends at its normal time", "user", grant.Username, "error", err)
		}
		return Credentials{}, errTakeFailed
	}
	saved, err := findOne[model.Grant](ctx, s.db.Collection(model.GrantCollection), grant.ID)
	if err != nil || !saved.ExpiresAt.After(s.now()) {
		return revoked(err)
	}
	return Credentials{Username: grant.Username, Password: password, ExpiresAt: grant.ExpiresAt,
		URI: cluster.UserURI(grant.Username, password)}, nil
}

// openWindow starts the time of a query access at its first query. The grant
// has no user: it only makes the job end the access.
func (s *Service) openWindow(ctx context.Context, actor model.User, req model.Request) (model.Request, error) {
	if req.Status == model.StatusApproved {
		if req.ApprovedAt == nil || s.now().Sub(*req.ApprovedAt) > takeWithin {
			return req, errTakenTooLate
		}
		grant := newGrant(req, s.now().Add(time.Duration(req.Minutes)*time.Minute), model.StatusExpired)
		grant.NoUser = true
		err := s.activate(ctx, actor, req, grant, "queries until "+grant.ExpiresAt.In(s.Zone()).Format(time.RFC3339))
		if err != nil {
			return req, err
		}
		req.Status, req.ExpiresAt = model.StatusActive, &grant.ExpiresAt
	}
	if !s.open(req) {
		return req, errAccessNotOpen
	}
	return req, nil
}

// inUse matches a request whose access was not ended.
var inUse = bson.D{{Key: "status", Value: model.StatusActive}, {Key: "end_note", Value: bson.D{{Key: "$in", Value: bson.A{nil, ""}}}}}

// open is true while the access of a request can be used.
func (s *Service) open(r model.Request) bool {
	return r.Status == model.StatusActive && r.EndNote == "" && r.ExpiresAt != nil && r.ExpiresAt.After(s.now())
}

// undoGrant lets the requester try again. The job removes what was created.
func (s *Service) undoGrant(ctx context.Context, actor model.User, req model.Request, grant model.Grant) error {
	defer s.wakeRevoker()
	return s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeRequest(ctx, req.ID, bson.D{{Key: "status", Value: model.StatusActive}},
			bson.D{{Key: "status", Value: model.StatusApproved}, {Key: "expires_at", Value: nil}, {Key: "grant_id", Value: nil}}); err != nil {
			return err
		}
		if err := s.expireGrants(ctx, req.ID, ""); err != nil {
			return err
		}
		event := requestEvent(byUser(actor, model.ActionGrantFailed), req)
		event.Details = grant.Username
		return s.audit(ctx, event)
	})
}

// NewPassword removes the old temporary user of an active request and creates a
// new one with the same end time.
func (s *Service) NewPassword(ctx context.Context, actor model.User, id string) (Credentials, error) {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return Credentials{}, err
	}
	if !v.is(req.Requester) || req.Mode == model.AgentQuery {
		return Credentials{}, errForbidden
	}
	if !s.open(req) {
		return Credentials{}, errRequestChanged
	}
	if err := s.checkPolicy(ctx, v, req); err != nil {
		return Credentials{}, err
	}
	var cred Credentials
	err = s.withCluster(ctx, req.ClusterID, func(cluster *target.Cluster) error {
		cred, err = s.replaceAccess(ctx, actor, req, cluster)
		return err
	})
	return cred, err
}

// replaceAccess removes any previous temporary user for req and creates a new
// one keeping req.ExpiresAt.
func (s *Service) replaceAccess(ctx context.Context, actor model.User, req model.Request, cluster *target.Cluster) (Credentials, error) {
	grant := newGrant(req, *req.ExpiresAt, model.StatusExpired)
	err := s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeRequest(ctx, req.ID, inUse, bson.D{{Key: "grant_id", Value: grant.ID}}); err != nil {
			return err
		}
		if err := s.expireGrants(ctx, req.ID, ""); err != nil {
			return err
		}
		if err := s.insertGrant(ctx, grant); err != nil {
			return err
		}
		event := requestEvent(byUser(actor, model.ActionGrantReplaced), req)
		event.Details = grantDetails(grant, s.Zone())
		return s.audit(ctx, event)
	})
	if err != nil {
		return Credentials{}, err
	}
	defer s.wakeRevoker()

	if err := s.removeExpired(ctx, bson.D{{Key: "request_id", Value: req.ID}}); err != nil {
		if !errors.Is(err, errNotRemoved) {
			s.log.ErrorContext(ctx, "remove old temporary user failed, trying again", "cluster", req.ClusterID, "request", req.ID.Hex(), "error", err)
		}
		if err := s.undoReplace(context.WithoutCancel(ctx), actor, req, grant); err != nil {
			s.log.ErrorContext(ctx, "undo replaced grant failed", "user", grant.Username, "error", err)
		}
		return Credentials{}, errTakeFailed
	}

	return s.createUser(ctx, req, grant, cluster, func(ctx context.Context) error { return s.undoReplace(ctx, actor, req, grant) })
}

// undoReplace records that the new user was not created. Its grant stays, so
// the request still ends at its time; the old user is already set to go.
func (s *Service) undoReplace(ctx context.Context, actor model.User, req model.Request, grant model.Grant) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		event := requestEvent(byUser(actor, model.ActionGrantFailed), req)
		event.Details = grant.Username
		return s.audit(ctx, event)
	})
}

// RevokeAccess removes the temporary user of a request before its time.
func (s *Service) RevokeAccess(ctx context.Context, actor model.User, id string) error {
	v, req, err := s.request(ctx, actor, id)
	if err != nil {
		return err
	}
	if !v.view(req).CanRevoke {
		return errRequestChanged
	}
	err = s.inTx(ctx, func(ctx context.Context) error {
		if err := s.changeRequest(ctx, req.ID, bson.D{{Key: "status", Value: model.StatusActive}},
			bson.D{{Key: "end_note", Value: "Revoked by " + userName(actor) + "."}}); err != nil {
			return err
		}
		return s.expireGrants(ctx, req.ID, model.StatusRevoked)
	})
	if err != nil {
		return err
	}
	if err := s.removeExpired(ctx, bson.D{{Key: "request_id", Value: req.ID}}); err != nil {
		if !errors.Is(err, errNotRemoved) {
			s.log.ErrorContext(ctx, "revoke failed, the job tries again", "request", id, "error", err)
		}
		return errRevokeLater
	}
	return nil
}

// endAccess cancels the open requests that match the filter and revokes the
// active ones. Call it inside inTx, and wakeRevoker after it.
func (s *Service) endAccess(ctx context.Context, filter bson.D, note string) error {
	open := bson.E{Key: "status", Value: bson.D{{Key: "$in", Value: bson.A{model.StatusPending, model.StatusApproved, model.StatusActive}}}}
	requests, err := find[model.Request](ctx, s.db.Collection(model.RequestCollection), append(filter, open))
	if err != nil {
		return err
	}
	for _, r := range requests {
		event := requestEvent(model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionRequestCancelled, Details: note}, r)
		change := ended(model.StatusCancelled, note)
		if r.Status == model.StatusActive { // the job sets the status when the user is really gone
			change = bson.D{{Key: "end_note", Value: note}}
			if err := s.expireGrants(ctx, r.ID, model.StatusRevoked); err != nil {
				return err
			}
		} else if err := s.audit(ctx, event); err != nil {
			return err
		}
		if err := s.changeRequest(ctx, r.ID, bson.D{{Key: "status", Value: r.Status}}, change); err != nil {
			return err
		}
	}
	return nil
}

// expireGrants ends the grants of a request now. A grant without an end status
// (a replaced or a query user) never changes the request.
func (s *Service) expireGrants(ctx context.Context, requestID bson.ObjectID, endStatus string) error {
	_, err := s.db.Collection(model.GrantCollection).UpdateMany(ctx,
		bson.D{{Key: "request_id", Value: requestID}, {Key: "removed_at", Value: nil}},
		mongo.Pipeline{{{Key: "$set", Value: bson.D{{Key: "expires_at", Value: s.now()}, {Key: "end_status", Value: bson.D{
			{Key: "$cond", Value: bson.A{bson.D{{Key: "$eq", Value: bson.A{"$end_status", ""}}}, "", endStatus}}}}}}}})
	if err != nil {
		return fmt.Errorf("end grant: %w", err)
	}
	return nil
}

// RunJobs removes expired temporary users and sends emails until ctx is done.
// It also cleans up what expired while the server was down. Many servers can
// run it at once.
func (s *Service) RunJobs(ctx context.Context) {
	// Apart: a slow mail server or IdP must not delay a revoke.
	var others sync.WaitGroup
	defer others.Wait()
	others.Go(func() { s.runEvery(ctx, emailEvery, "send emails", s.sendEmails) })
	others.Go(func() { s.runEvery(ctx, runQueriesEvery, "run approved queries", s.runApproved) })
	others.Go(func() { s.runEvery(ctx, time.Minute, "sync groups", s.syncDue) })
	others.Go(func() { s.runEvery(ctx, settingsEvery, "read settings", s.readSettings) })
	ticker := time.NewTicker(revokeEvery)
	defer ticker.Stop()
	for {
		s.revoke(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// overdueAfter is how long a temporary user may live past its end before the
// metrics count it as a problem.
const overdueAfter = time.Minute

// revoke is one run of the most important job.
func (s *Service) revoke(ctx context.Context) {
	ctx, done := s.tel.Job(ctx, "revoke")
	lost := s.endLostRights(ctx)
	if lost != nil && ctx.Err() == nil {
		s.log.ErrorContext(ctx, "check rights of active users failed, trying again", "error", lost)
	}
	expired := s.removeExpired(ctx, bson.D{})
	if errors.Is(expired, errNotRemoved) {
		expired = nil // already logged, and counted as an overdue user
	} else if expired != nil && ctx.Err() == nil {
		s.log.ErrorContext(ctx, "remove expired users failed, trying again", "error", expired)
	}
	done(errors.Join(lost, expired))
}

// runEvery runs one job now and then again and again until ctx is done.
func (s *Service) runEvery(ctx context.Context, every time.Duration, name string, job func(context.Context) error) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		runCtx, done := s.tel.Job(ctx, name)
		err := job(runCtx)
		if err != nil && ctx.Err() == nil {
			s.log.ErrorContext(runCtx, name+" failed, trying again", "error", err)
		}
		done(err)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// endLostRights revokes active access that the requester could not ask for
// any more: they left the group, or the policy or the database changed.
func (s *Service) endLostRights(ctx context.Context) error {
	active, err := find[model.Request](ctx, s.db.Collection(model.RequestCollection), inUse)
	if err != nil {
		return err
	}
	for _, r := range active {
		covered, err := s.stillCovered(ctx, r)
		if err != nil {
			return err
		}
		if covered {
			continue
		}
		err = s.inTx(ctx, func(ctx context.Context) error {
			return s.endAccess(ctx, bson.D{{Key: "_id", Value: r.ID}}, "The requester lost the right to this access.")
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// stillCovered is true when the requester could ask for this access today.
func (s *Service) stillCovered(ctx context.Context, r model.Request) (bool, error) {
	user, err := s.user(ctx, r.Requester.ID)
	if err != nil {
		return false, err
	}
	if !r.Requester.AgentID.IsZero() {
		agent, err := s.liveAgent(ctx, bson.D{{Key: "_id", Value: r.Requester.AgentID}})
		if errors.Is(err, ErrNotAuthenticated) {
			return false, nil // the key was removed or is too old
		}
		if err != nil {
			return false, err
		}
		user.Agent = &agent
	}
	v, err := s.viewer(ctx, user)
	if err != nil {
		return false, err
	}
	err = s.checkPolicy(ctx, v, r)
	var refused *Error
	if errors.As(err, &refused) { // the policy is gone or gives less now
		return false, nil
	}
	return err == nil, err
}

// checkPolicy checks that the policy of a request still gives the viewer this
// access.
func (s *Service) checkPolicy(ctx context.Context, v viewer, r model.Request) error {
	policy, err := findOne[model.Policy](ctx, s.db.Collection(model.PolicyCollection), r.PolicyID)
	if err != nil {
		return err
	}
	return v.coversRequest(policy, r)
}

// wakeRevoker makes the job run now.
func (s *Service) wakeRevoker() {
	select {
	case s.wake <- struct{}{}:
	default: // it will already run
	}
}

// errNotRemoved: removeExpired has logged why some users are still there.
var errNotRemoved = errors.New("temporary users not removed")

// removeExpired removes the users of all expired grants that match the filter.
// One cluster that does not answer does not stop the others.
func (s *Service) removeExpired(ctx context.Context, filter bson.D) error {
	grants, err := find[model.Grant](ctx, s.db.Collection(model.GrantCollection), append(filter,
		bson.E{Key: "removed_at", Value: nil}, bson.E{Key: "expires_at", Value: bson.D{{Key: "$lte", Value: s.now()}}}))
	if err != nil {
		return err
	}
	var errs []error
	for _, g := range grants {
		if err := s.removeGrant(ctx, g); err != nil {
			errs = append(errs, fmt.Errorf("%s on %s: %w", g.Username, g.ClusterID, err))
			if ctx.Err() == nil {
				level := retryLevel(err)
				if s.now().Sub(g.ExpiresAt) > time.Minute { // the user still has access
					level = slog.LevelError
				}
				s.log.Log(ctx, level, "temporary user not removed, trying again",
					"cluster", g.ClusterID, "user", g.Username, "request", g.RequestID.Hex(), "error", err)
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%w: %w", errNotRemoved, errors.Join(errs...))
	}
	return nil
}

func (s *Service) removeGrant(ctx context.Context, g model.Grant) error {
	ctx, cancel := context.WithTimeout(ctx, removeTimeout)
	defer cancel()
	var err error
	if !g.NoUser {
		err = s.withCluster(ctx, g.ClusterID, func(cluster *target.Cluster) error {
			return cluster.RemoveUser(ctx, g.Username)
		})
	}
	if err != nil {
		return errors.Join(err, s.auditRevokeFailed(ctx, g))
	}
	return s.inTx(ctx, func(ctx context.Context) error {
		res, err := s.db.Collection(model.GrantCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: g.ID}, {Key: "removed_at", Value: nil}}, bson.D{{Key: "$set", Value: bson.D{{Key: "removed_at", Value: s.now()}}}})
		if err != nil {
			return fmt.Errorf("close grant: %w", err)
		}
		if res.MatchedCount == 0 || g.EndStatus == "" { // another server was faster, or the access was never given
			return nil
		}
		req, err := findOne[model.Request](ctx, s.db.Collection(model.RequestCollection), g.RequestID)
		if err != nil {
			return err
		}
		if err := s.changeRequest(ctx, req.ID, bson.D{{Key: "status", Value: model.StatusActive}}, bson.D{{Key: "status", Value: g.EndStatus}}); err != nil {
			return err
		}
		// One query of a person that ran already said so: they never held access.
		if req.Query == nil || g.EndStatus != model.StatusDone {
			if err := s.notify(ctx, req.ID, "Your access has ended ("+g.EndStatus+").", req.Requester.ID); err != nil {
				return err
			}
		}
		event := requestEvent(model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionGrantEnded}, req)
		event.Details = g.Username + " " + g.EndStatus + ". " + req.EndNote
		return s.audit(ctx, event)
	})
}

// auditRevokeFailed writes the first failure to remove a user. The reason is in
// the server log: it can hold the host of the cluster.
func (s *Service) auditRevokeFailed(ctx context.Context, g model.Grant) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		res, err := s.db.Collection(model.GrantCollection).UpdateOne(ctx,
			bson.D{{Key: "_id", Value: g.ID}, {Key: "failed_at", Value: nil}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "failed_at", Value: s.now()}}}})
		if err != nil {
			return fmt.Errorf("save revoke failure: %w", err)
		}
		if res.MatchedCount == 0 { // already written
			return nil
		}
		event := model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionRevokeFailed, Target: g.RequestID.Hex(), ClusterID: g.ClusterID}
		event.Details = g.Username + " could not be removed. It is tried again."
		return s.audit(ctx, event)
	})
}
