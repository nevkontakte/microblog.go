package testdb

import (
	"context"
	"testing"

	"github.com/nevkontakte/microblog.go/internal/database"
)

func TestOpenMakesTheSchemaOfTheOriginal(t *testing.T) {
	Open(t)
	var version string
	err := database.DB.QueryRowContext(context.Background(),
		"SELECT version_num FROM alembic_version").Scan(&version)
	if err != nil {
		t.Fatalf("want: the query of alembic_version returns no error; got: %v", err)
	}
	if want := "a209f0333f5a"; version != want {
		t.Errorf("want: testdb.Open() makes the schema of revision %q; got: %q", want, version)
	}
}
