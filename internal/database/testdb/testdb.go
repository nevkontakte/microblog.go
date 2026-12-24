// Package testdb gives each test its own database with the schema of the original. Only
// tests import it.
//
// schema.sql is the schema that the original makes with "alembic upgrade head". To make it
// again, run "alembic upgrade head" in a copy of the original, with a configuration whose
// sqlalchemy_database is an empty file. Then write the sql of each row of sqlite_master,
// in the order of rowid, and the row of alembic_version.
package testdb

import (
	"context"
	_ "embed"
	"path/filepath"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
)

//go:embed schema.sql
var schema string

// Open makes a database with the schema of the original and no rows, in a directory of
// the test, and sets database.DB to it. t.Cleanup closes the database and sets
// config.DBPath and database.DB back. Tests that use Open must not run in parallel.
//
// TODO(port): config.DBPath and database.DB are global state (STYLE.md 2.4). After
// parity, give the database to the code as an argument, so that the tests can run in
// parallel.
func Open(t testing.TB) {
	t.Helper()
	oldPath, oldDB := config.DBPath, database.DB
	t.Cleanup(func() { config.DBPath, database.DB = oldPath, oldDB })
	config.DBPath = filepath.Join(t.TempDir(), "microblogpub.db")
	if err := database.Init(); err != nil {
		t.Fatalf("want: database.Init() returns no error; got: %v", err)
	}
	db := database.DB
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("want: DB.Close() returns no error; got: %v", err)
		}
	})
	if _, err := db.ExecContext(context.Background(), schema); err != nil {
		t.Fatalf("want: DB.ExecContext() makes the schema with no error; got: %v", err)
	}
}
