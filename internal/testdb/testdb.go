// Package testdb gives integration tests a metadata database of their own.
package testdb

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"testing"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/config"
	"github.com/bdemirpolat/leasegate/internal/secret"
)

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9_]+`)

// Box returns the encryption box for a config from Config.
func Box(t *testing.T, cfg config.Config) *secret.Box {
	t.Helper()
	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		t.Fatalf("secret.New() error = %v", err)
	}
	return box
}

// Config returns a config that points to the MongoDB in LEASEGATE_TEST_URI
// (see docker-compose.yml), with a database used only by this test. The
// database is dropped when the test ends.
func Config(t *testing.T) config.Config {
	t.Helper()
	uri := os.Getenv("LEASEGATE_TEST_URI")
	if uri == "" {
		t.Fatal("LEASEGATE_TEST_URI is not set; start MongoDB with `docker compose up -d --wait` and set " +
			"LEASEGATE_TEST_URI=mongodb://root:root@localhost:27017/?replicaSet=rs0")
	}
	// The process ID keeps two test runs on one MongoDB apart.
	name := "test_" + unsafeChars.ReplaceAllString(t.Name(), "_")
	if len(name) > 50 {
		name = name[:50]
	}
	name += "_" + strconv.Itoa(os.Getpid())
	t.Cleanup(func() {
		client, err := mongo.Connect(options.Client().ApplyURI(uri))
		if err != nil {
			t.Errorf("connect to drop test database: %v", err)
			return
		}
		defer client.Disconnect(context.Background()) //nolint:errcheck // best effort in test cleanup
		if err := client.Database(name).Drop(context.Background()); err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})
	return config.Config{
		DatabaseURI:  uri,
		DatabaseName: name,
		SecretKey:    []byte("test-key-test-key-test-key-32byt"),
		PublicURL:    "http://localhost:8080",
		Listen:       "127.0.0.1:0",
	}
}
