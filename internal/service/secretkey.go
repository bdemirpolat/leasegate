package service

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

// ChangeSecretKey seals every stored secret again with the main key of to, in
// one transaction. It is a server command: stop all servers first, then start
// them with the new key. Running it twice is safe.
func (s *Service) ChangeSecretKey(ctx context.Context, to *secret.Box) error {
	return s.inTx(ctx, func(ctx context.Context) error {
		clusters, err := find[model.Cluster](ctx, s.db.Collection(model.ClusterCollection), bson.D{})
		if err != nil {
			return err
		}
		for _, c := range clusters {
			for field, sealed := range map[string][]byte{"uri": c.URI, "next_uri": c.NextURI} {
				if err := s.reseal(ctx, to, model.ClusterCollection, c.ID, field, sealed, secret.ClusterURI, c.ID); err != nil {
					return err
				}
			}
			if err := s.reseal(ctx, to, model.ClusterCollection, c.ID, "write_uri", c.WriteURI, secret.ClusterURI, writeID(c.ID)); err != nil {
				return err
			}
		}
		idps, err := s.findIDPs(ctx, bson.D{})
		if err != nil {
			return err
		}
		for _, p := range idps {
			if err := s.reseal(ctx, to, model.IDPCollection, p.ID, "service_account", p.ServiceAccount, secret.ServiceAccount, p.ID); err != nil {
				return err
			}
			if err := s.reseal(ctx, to, model.IDPCollection, p.ID, "client_secret", p.ClientSecret, secret.IDPSecret, p.ID); err != nil {
				return err
			}
		}
		apps, err := find[model.Authenticator](ctx, s.db.Collection(model.AuthenticatorCollection), bson.D{})
		if err != nil {
			return err
		}
		for _, a := range apps {
			for field, sealed := range map[string][]byte{"secret": a.Secret, "pending_secret": a.PendingSecret} {
				if err := s.reseal(ctx, to, model.AuthenticatorCollection, a.UserID, field, sealed, secret.Authenticator, a.UserID.Hex()); err != nil {
					return err
				}
			}
		}
		email, _, err := s.emailSettings(ctx)
		if err != nil {
			return err
		}
		if err := s.reseal(ctx, to, model.SettingsCollection, model.EmailID, "password", email.Password, secret.SMTPPassword, model.EmailID); err != nil {
			return err
		}
		monitoring, err := s.monitoring(ctx)
		if err != nil {
			return err
		}
		if err := s.reseal(ctx, to, model.SettingsCollection, model.MonitoringID, "otel.headers", monitoring.OTel.Headers, secret.OTelHeaders, model.MonitoringID); err != nil {
			return err
		}
		// Results are kept only for a short time: delete them, not move them.
		if _, err := s.db.Collection(model.ResultCollection).DeleteMany(ctx, bson.D{}); err != nil {
			return fmt.Errorf("delete query results: %w", err)
		}
		return s.audit(ctx, model.AuditEvent{Actor: model.ActorSystem, Action: model.ActionSecretKeyChanged})
	})
}

// reseal moves one stored value to the new key. An empty value stays empty.
func (s *Service) reseal(ctx context.Context, to *secret.Box, collection string, docID any, field string,
	sealed []byte, kind secret.Kind, id string) error {
	if sealed == nil {
		return nil
	}
	moved, err := s.box.Reseal(sealed, to, kind, id)
	if err != nil {
		return fmt.Errorf("%s of %s %s cannot be opened with the current key: %w", field, collection, id, err)
	}
	_, err = s.db.Collection(collection).UpdateOne(ctx, bson.D{{Key: "_id", Value: docID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: field, Value: moved}}}})
	if err != nil {
		return fmt.Errorf("save %s of %s %s: %w", field, collection, id, err)
	}
	return nil
}
