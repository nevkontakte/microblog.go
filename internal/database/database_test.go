// Translated from app/database.py.

package database_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/database"
)

type note struct {
	ID        int64          `db:"id"`
	Name      string         `db:"name"`
	Kind      color          `db:"kind"`
	CreatedAt time.Time      `db:"created_at,default=now"`
	UpdatedAt *time.Time     `db:"updated_at,default=now"`
	SeenAt    *time.Time     `db:"seen_at"`
	Data      map[string]any `db:"data"`
	IsNew     bool           `db:"is_new,default=true"`
}

func (*note) TableName() string { return "note" }

var ctx = context.Background()

// setup opens a new database with the table note, in WAL mode as in production.
func setup(t *testing.T) {
	t.Helper()
	config.DBPath = filepath.Join(t.TempDir(), "test.db")
	if err := database.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.DB.Close() })
	for _, query := range []string{
		"PRAGMA journal_mode=WAL",
		`CREATE TABLE note (
			id INTEGER NOT NULL PRIMARY KEY,
			name VARCHAR NOT NULL UNIQUE,
			kind VARCHAR,
			created_at DATETIME NOT NULL,
			updated_at DATETIME,
			seen_at DATETIME,
			data JSON,
			is_new BOOLEAN)`,
	} {
		if err := database.ExecNoTx(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
}

// other opens a second connection to the database that does not wait for locks.
func other(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+config.DBPath+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func count(t *testing.T, s *database.Session) int {
	t.Helper()
	var n int
	if err := s.QueryRow(ctx, []any{&n}, "SELECT COUNT(*) FROM note"); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInsert(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()

	set := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	first := &note{Name: "first", Kind: "RED", Data: map[string]any{"a": 1}}
	second := &note{Name: "second", CreatedAt: set, UpdatedAt: &set}
	for _, n := range []*note{first, second} {
		if err := s.Insert(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if first.ID != 1 || second.ID != 2 {
		t.Errorf("ids: got %d and %d, want 1 and 2", first.ID, second.ID)
	}
	if first.CreatedAt.IsZero() || first.UpdatedAt == nil || time.Since(first.CreatedAt) > time.Minute {
		t.Errorf("default=now not set: %v %v", first.CreatedAt, first.UpdatedAt)
	}
	if !second.CreatedAt.Equal(set) || !second.UpdatedAt.Equal(set) {
		t.Errorf("a set time changed: %v %v", second.CreatedAt, second.UpdatedAt)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var got note
	var created time.Time
	var updated *time.Time
	var isNew bool
	err := s.QueryRow(ctx, []any{&isNew, &got.Name, &got.Kind, database.Time(&created), database.NullTime(&updated),
		database.NullTime(&got.SeenAt), database.JSON(&got.Data)},
		"SELECT is_new, name, kind, created_at, updated_at, seen_at, data FROM note WHERE id = ?", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "first" || got.Kind != "RED" || got.SeenAt != nil || got.Data["a"] != 1.0 || !isNew ||
		!created.Equal(first.CreatedAt) || !updated.Equal(*first.UpdatedAt) {
		t.Errorf("read back: %+v %v %v", got, created, updated)
	}
}

func TestUpdate(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()

	n := &note{Name: "old", Kind: "RED"}
	if err := s.Insert(ctx, n); err != nil {
		t.Fatal(err)
	}
	n.Name, n.Kind = "new", "BLUE"
	if err := s.Update(ctx, n, "name"); err != nil {
		t.Fatal(err)
	}
	var name, kind string
	if err := s.QueryRow(ctx, []any{&name, &kind}, "SELECT name, kind FROM note WHERE id = ?", n.ID); err != nil {
		t.Fatal(err)
	}
	if name != "new" || kind != "RED" {
		t.Errorf("got name %q and kind %q, want new and RED", name, kind)
	}

	if err := s.Update(ctx, n); err != nil {
		t.Errorf("Update with no columns: %v", err)
	}
	for _, column := range []string{"nope", "id"} {
		if err := s.Update(ctx, n, column); err == nil {
			t.Errorf("column %q: want an error", column)
		}
	}
	if err := s.Commit(ctx); err != nil {
		t.Errorf("a programming error must not fail the transaction: %v", err)
	}
}

func TestTransactionBeginsAtFirstWrite(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()
	db := other(t)
	insert := func(name string) error {
		_, err := db.Exec("INSERT INTO note (name, created_at) VALUES (?, '2024-01-01 00:00:00.000000')", name)
		return err
	}

	if n := count(t, s); n != 0 {
		t.Fatalf("before: got %d rows", n)
	}
	if err := insert("a"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("a read before the first write must see the other commit: got %d rows", n)
	}

	if err := s.Insert(ctx, &note{Name: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := insert("c"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("a write after the first write: got %v, want a locked error", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := insert("c"); err != nil {
		t.Errorf("a write after Commit: %v", err)
	}
}

func TestFailedTransaction(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()

	if err := s.Insert(ctx, &note{Name: "dup"}); err != nil {
		t.Fatal(err)
	}
	insertErr := s.Insert(ctx, &note{Name: "dup"})
	if insertErr == nil || !strings.Contains(insertErr.Error(), "UNIQUE") {
		t.Fatalf("got %v, want a UNIQUE error", insertErr)
	}
	// Later statements return the first error.
	if err := s.Insert(ctx, &note{Name: "other"}); err != insertErr {
		t.Errorf("Insert: got %v, want %v", err, insertErr)
	}
	if _, err := s.Exec(ctx, "DELETE FROM note"); err != insertErr {
		t.Errorf("Exec: got %v, want %v", err, insertErr)
	}
	if _, err := s.Query(ctx, "SELECT 1"); err != insertErr {
		t.Errorf("Query: got %v, want %v", err, insertErr)
	}
	if err := s.Commit(ctx); err != insertErr {
		t.Errorf("Commit: got %v, want %v", err, insertErr)
	}
	if err := s.Commit(ctx); err != insertErr {
		t.Errorf("Commit again: got %v, want %v", err, insertErr)
	}

	if err := s.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Insert(ctx, &note{Name: "dup"}); err != nil {
		t.Errorf("write after Rollback: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Errorf("Commit after Rollback: %v", err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("got %d rows, want 1", n)
	}
}

func TestCloseDiscardsWrites(t *testing.T) {
	setup(t)
	s := database.NewSession()
	if err := s.Insert(ctx, &note{Name: "lost"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	check := database.NewSession()
	defer check.Close()
	if n := count(t, check); n != 0 {
		t.Errorf("got %d rows after Close without Commit, want 0", n)
	}
	// The lock is gone too.
	query := "INSERT INTO note (name, created_at) VALUES ('x', '2024-01-01 00:00:00.000000')"
	if _, err := other(t).Exec(query); err != nil {
		t.Errorf("write after Close: %v", err)
	}
}

func TestExecNoTx(t *testing.T) {
	setup(t)
	if err := database.ExecNoTx(ctx, "INSERT INTO note (name, created_at) VALUES (?, ?)", "n", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := database.ExecNoTx(ctx, "VACUUM"); err != nil {
		t.Errorf("VACUUM: %v", err)
	}
}

func TestRollbackAfterCancel(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()
	if err := s.Insert(ctx, &note{Name: "lost"}); err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Rollback(cancelled); err != nil {
		t.Fatalf("Rollback with a cancelled context: %v", err)
	}
	if err := s.Insert(ctx, &note{Name: "kept"}); err != nil {
		t.Fatalf("write after Rollback: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("got %d rows, want 1", n)
	}
}

func TestInitEscapesPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a#b%20c?d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config.DBPath = filepath.Join(dir, "test.db")
	if err := database.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.DB.Close() })
	if err := database.ExecNoTx(ctx, "CREATE TABLE t (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config.DBPath); err != nil {
		t.Errorf("the database is not at its path: %v", err)
	}
}
