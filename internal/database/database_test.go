// Translated from app/database.py.

package database_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"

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

// noID is a row without an id column.
type noID struct {
	Name string `db:"name"`
}

func (*noID) TableName() string { return "note" }

var ctx = context.Background()

// setup opens a new database with the table note, in WAL mode as in production.
func setup(t *testing.T) {
	t.Helper()
	config.DBPath = filepath.Join(t.TempDir(), "test.db")
	if err := database.Init(); err != nil {
		t.Fatalf("want: database.Init() returns no error; got: %v", err)
	}
	t.Cleanup(func() { database.DB.Close() })
	if err := database.ExecNoTx(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		t.Fatalf("want: database.ExecNoTx() sets WAL mode with no error; got: %v", err)
	}
	if err := database.ExecNoTx(ctx, `CREATE TABLE note (
		id INTEGER NOT NULL PRIMARY KEY,
		name VARCHAR NOT NULL UNIQUE,
		kind VARCHAR,
		created_at DATETIME NOT NULL,
		updated_at DATETIME,
		seen_at DATETIME,
		data JSON,
		is_new BOOLEAN)`); err != nil {
		t.Fatalf("want: database.ExecNoTx() creates the table note with no error; got: %v", err)
	}
}

// other opens a second connection to the database that does not wait for locks.
func other(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+config.DBPath+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatalf("want: sql.Open() opens a second connection with no error; got: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func count(t *testing.T, s *database.Session) int {
	t.Helper()
	var n int
	if err := s.QueryRow(ctx, []any{&n}, "SELECT COUNT(*) FROM note"); err != nil {
		t.Fatalf("want: Session.QueryRow() counts the notes with no error; got: %v", err)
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
	notes := []*note{first, second}
	for _, n := range notes {
		if err := s.Insert(ctx, n); err != nil {
			t.Fatalf("want: Session.Insert() of %q returns no error; got: %v", n.Name, err)
		}
	}
	if first.ID != 1 || second.ID != 2 {
		t.Errorf("want: Session.Insert() sets the ids 1 and 2; got: %d and %d", first.ID, second.ID)
	}
	if first.CreatedAt.IsZero() || first.UpdatedAt == nil || time.Since(first.CreatedAt) > time.Minute {
		t.Errorf("want: Session.Insert() sets the default=now fields to now; got: %v and %v", first.CreatedAt, first.UpdatedAt)
	}
	if !second.CreatedAt.Equal(set) || !second.UpdatedAt.Equal(set) {
		t.Errorf("want: Session.Insert() keeps the set times %v; got: %v and %v", set, second.CreatedAt, second.UpdatedAt)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
	}

	var got note
	var created time.Time
	var updated *time.Time
	var isNew bool
	err := s.QueryRow(ctx, []any{&isNew, &got.Name, &got.Kind, database.Time(&created), database.NullTime(&updated),
		database.NullTime(&got.SeenAt), database.JSON(&got.Data)},
		"SELECT is_new, name, kind, created_at, updated_at, seen_at, data FROM note WHERE id = ?", first.ID)
	if err != nil {
		t.Fatalf("want: Session.QueryRow() reads the note with no error; got: %v", err)
	}
	if got.Name != "first" || got.Kind != "RED" || got.SeenAt != nil || got.Data["a"] != 1.0 || !isNew ||
		!created.Equal(first.CreatedAt) || !updated.Equal(*first.UpdatedAt) || created.Location() != time.UTC {
		t.Errorf("want: the note reads back as Session.Insert() wrote it, with UTC times; got: %+v, is_new %v, created_at %v, updated_at %v",
			got, isNew, created, updated)
	}
}

func TestUpdate(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()

	n := &note{Name: "old", Kind: "RED"}
	if err := s.Insert(ctx, n); err != nil {
		t.Fatalf("want: Session.Insert() returns no error; got: %v", err)
	}
	n.Name, n.Kind = "new", "BLUE"
	if err := s.Update(ctx, n, "name"); err != nil {
		t.Fatalf(`want: Session.Update() of "name" returns no error; got: %v`, err)
	}
	var name, kind string
	if err := s.QueryRow(ctx, []any{&name, &kind}, "SELECT name, kind FROM note WHERE id = ?", n.ID); err != nil {
		t.Fatalf("want: Session.QueryRow() reads the note with no error; got: %v", err)
	}
	if name != "new" || kind != "RED" {
		t.Errorf(`want: Session.Update() of "name" writes the name "new" and keeps the kind "RED"; got: %q and %q`, name, kind)
	}

	if err := s.Update(ctx, n); err != nil {
		t.Errorf("want: Session.Update() with no columns returns no error; got: %v", err)
	}
	badColumns := []string{"nope", "id"}
	for _, column := range badColumns {
		if err := s.Update(ctx, n, column); err == nil {
			t.Errorf("want: Session.Update() of the column %q returns an error; got: no error", column)
		}
	}
	if err := s.Update(ctx, &noID{Name: "x"}, "name"); err == nil {
		t.Errorf("want: Session.Update() of a row without an id column returns an error; got: no error")
	}
}

func TestBadArgumentFailsTransaction(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()

	bad := &note{Name: "bad", Data: map[string]any{"a": make(chan int)}}
	if err := s.Insert(ctx, bad); err == nil {
		t.Fatal("want: Session.Insert() of a value that JSON cannot encode returns an error; got: no error")
	}
	if err := s.Insert(ctx, &note{Name: "next"}); err == nil {
		t.Error("want: Session.Insert() after a failed write returns the error of the transaction; got: no error")
	}
	if err := s.Commit(ctx); err == nil {
		t.Error("want: Session.Commit() of a failed transaction returns an error; got: no error")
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
		t.Fatalf("want: a new database has 0 rows; got: %d", n)
	}
	if err := insert("a"); err != nil {
		t.Fatalf("want: the other connection inserts with no error; got: %v", err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("want: a read before the first write sees the commit of the other connection (1 row); got: %d rows", n)
	}

	if err := s.Insert(ctx, &note{Name: "b"}); err != nil {
		t.Fatalf("want: Session.Insert() returns no error; got: %v", err)
	}
	if err := insert("c"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("want: the other connection cannot write after the first write of the session (locked error); got: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
	}
	if err := insert("c"); err != nil {
		t.Errorf("want: the other connection writes after Session.Commit() with no error; got: %v", err)
	}
}

func TestFailedTransaction(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()

	if err := s.Insert(ctx, &note{Name: "dup"}); err != nil {
		t.Fatalf("want: the first Session.Insert() returns no error; got: %v", err)
	}
	insertErr := s.Insert(ctx, &note{Name: "dup"})
	if insertErr == nil || !strings.Contains(insertErr.Error(), "UNIQUE") {
		t.Fatalf("want: Session.Insert() of a duplicate name returns a UNIQUE error; got: %v", insertErr)
	}
	// Later statements return the first error.
	if err := s.Insert(ctx, &note{Name: "other"}); err != insertErr {
		t.Errorf("want: Session.Insert() returns the first error %v; got: %v", insertErr, err)
	}
	if _, err := s.Exec(ctx, "DELETE FROM note"); err != insertErr {
		t.Errorf("want: Session.Exec() returns the first error %v; got: %v", insertErr, err)
	}
	if _, err := s.Query(ctx, "SELECT 1"); err != insertErr {
		t.Errorf("want: Session.Query() returns the first error %v; got: %v", insertErr, err)
	}
	if err := s.Commit(ctx); err != insertErr {
		t.Errorf("want: Session.Commit() returns the first error %v; got: %v", insertErr, err)
	}
	if err := s.Commit(ctx); err != insertErr {
		t.Errorf("want: a second Session.Commit() returns the first error %v; got: %v", insertErr, err)
	}

	s.Rollback(ctx)
	if err := s.Insert(ctx, &note{Name: "dup"}); err != nil {
		t.Errorf("want: Session.Insert() after Session.Rollback() returns no error; got: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Errorf("want: Session.Commit() after Session.Rollback() returns no error; got: %v", err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("want: the table has 1 row; got: %d", n)
	}
}

func TestExecNoTx(t *testing.T) {
	setup(t)
	if err := database.ExecNoTx(ctx, "INSERT INTO note (name, created_at) VALUES (?, ?)", "n", time.Now()); err != nil {
		t.Fatalf("want: database.ExecNoTx() of an INSERT returns no error; got: %v", err)
	}
	if err := database.ExecNoTx(ctx, "VACUUM"); err != nil {
		t.Errorf("want: database.ExecNoTx() of VACUUM returns no error; got: %v", err)
	}
}

func TestRollbackAfterCancel(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()
	if err := s.Insert(ctx, &note{Name: "lost"}); err != nil {
		t.Fatalf("want: Session.Insert() returns no error; got: %v", err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	s.Rollback(cancelled)
	if err := s.Insert(ctx, &note{Name: "kept"}); err != nil {
		t.Fatalf("want: Session.Insert() after Session.Rollback() returns no error; got: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("want: the table has 1 row; got: %d", n)
	}
}

// TestRollbackAfterSQLiteEndedTransaction checks that a session works again after a
// Rollback whose ROLLBACK fails, as when SQLite ended the transaction itself after an
// error. Here an explicit ROLLBACK ends it behind the session.
func TestRollbackAfterSQLiteEndedTransaction(t *testing.T) {
	setup(t)
	s := database.NewSession()
	defer s.Close()
	if err := s.Insert(ctx, &note{Name: "lost"}); err != nil {
		t.Fatalf("want: Session.Insert() returns no error; got: %v", err)
	}
	if _, err := s.Exec(ctx, "ROLLBACK"); err != nil {
		t.Fatalf("want: Session.Exec() of ROLLBACK returns no error; got: %v", err)
	}

	s.Rollback(ctx)
	if err := s.Insert(ctx, &note{Name: "kept"}); err != nil {
		t.Fatalf("want: Session.Insert() after Session.Rollback() returns no error; got: %v", err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatalf("want: Session.Commit() returns no error; got: %v", err)
	}
	if n := count(t, s); n != 1 {
		t.Errorf("want: the table has 1 row; got: %d", n)
	}
	if err := s.Close(); err != nil {
		t.Errorf("want: Session.Close() returns no error; got: %v", err)
	}
}

// TestClose checks that Close drops the writes of the session and gives back the write
// lock. Close does not use the context of the request, so it does both even after that
// context is cancelled.
func TestClose(t *testing.T) {
	tests := []struct {
		name   string
		cancel bool
	}{
		{"without Commit", false},
		{"after the context is cancelled", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup(t)
			reqCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			s := database.NewSession()
			if err := s.Insert(reqCtx, &note{Name: "lost"}); err != nil {
				t.Fatalf("want: Session.Insert() returns no error; got: %v", err)
			}
			if tt.cancel {
				cancel()
			}
			if err := s.Close(); err != nil {
				t.Fatalf("want: Session.Close() returns no error; got: %v", err)
			}

			// Another connection that does not wait for locks can write, and sees no row
			// of the closed session.
			db := other(t)
			if _, err := db.Exec("INSERT INTO note (name, created_at) VALUES ('kept', '2024-01-01 00:00:00.000000')"); err != nil {
				t.Errorf("want: the other connection writes after Session.Close() with no error; got: %v", err)
			}
			var n int
			if err := db.QueryRow("SELECT COUNT(*) FROM note WHERE name = 'lost'").Scan(&n); err != nil {
				t.Fatalf("want: the other connection counts the rows with no error; got: %v", err)
			}
			if n != 0 {
				t.Errorf("want: 0 rows of the closed session; got: %d", n)
			}
		})
	}
}

// TestConcurrentSessions runs sessions in parallel goroutines, each with a read before
// its first write, as a handler does. Each session waits for the write lock of the
// others (busy timeout), and none fails. Run it with -race.
func TestConcurrentSessions(t *testing.T) {
	setup(t)
	const sessions = 8
	var g errgroup.Group
	for i := range sessions {
		g.Go(func() error {
			s := database.NewSession()
			defer s.Close()
			var n int
			if err := s.QueryRow(ctx, []any{&n}, "SELECT COUNT(*) FROM note"); err != nil {
				return err
			}
			if err := s.Insert(ctx, &note{Name: fmt.Sprint("note", i)}); err != nil {
				return err
			}
			return s.Commit(ctx)
		})
	}
	if err := g.Wait(); err != nil {
		t.Errorf("want: all the sessions write with no error; got: %v", err)
	}
	s := database.NewSession()
	defer s.Close()
	if n := count(t, s); n != sessions {
		t.Errorf("want: the table has %d rows; got: %d", sessions, n)
	}
}

func TestInitEscapesPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a#b%20c?d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("want: os.Mkdir() returns no error; got: %v", err)
	}
	config.DBPath = filepath.Join(dir, "test.db")
	if err := database.Init(); err != nil {
		t.Fatalf("want: database.Init() returns no error; got: %v", err)
	}
	t.Cleanup(func() { database.DB.Close() })
	if err := database.ExecNoTx(ctx, "CREATE TABLE t (id INTEGER)"); err != nil {
		t.Fatalf("want: database.ExecNoTx() creates a table with no error; got: %v", err)
	}
	if _, err := os.Stat(config.DBPath); err != nil {
		t.Errorf("want: the database file is at %q; got: %v", config.DBPath, err)
	}
}
