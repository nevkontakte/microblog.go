// Translated from app/database.py.
//
// These Python names have no Go equivalent: the sync `engine` and `SessionLocal` (no
// caller), `Base` and `metadata_obj` (the models are structs in internal/app/models.go),
// and `get_db_session` (inventory rows 329-330: the HTTP handler wrapper calls
// NewSession and closes the session).

// Package database opens the SQLite database and gives the session that the original
// gets from SQLAlchemy (ADR 0044).
//
// The query text of Query, QueryRow, Exec and ExecNoTx is a sqlConstant: a string
// constant, with a `?` placeholder for each value. The compiler refuses a string variable,
// so no call site can build the text from request, federated or configuration data. The
// arguments go through toDB, so no call site formats a value for the database.
// Scanning uses the helpers Time, NullTime and JSON. Enums, bools and ints scan directly
// with database/sql.
package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/nevkontakte/microblog.go/internal/config"
	"github.com/nevkontakte/microblog.go/internal/datetime"
)

// sqlConstant is the type of query text. It is unexported, so other packages cannot
// convert a string variable to it: they can give only an untyped string constant, such as
// a literal, a constant expression or a `const` without a type. This is the method of
// github.com/google/safehtml for its stringConstant.
//
// A query with a list of values of any length uses one JSON array argument:
// `WHERE id IN (SELECT value FROM json_each(?))`. A query with an optional filter has one
// constant for each form.
type sqlConstant string

// busyTimeout is how long a statement waits for a lock (connect_args timeout).
const busyTimeout = 15 * time.Second

// DB is the connection pool (async_engine).
//
// TODO(post-parity): pass the database to its users as a dependency
// (migration/post-parity/database-as-dependency.md).
var DB *sql.DB

// Init opens the database at config.DBPath.
func Init() error {
	path, err := filepath.Abs(config.DBPath)
	if err != nil {
		return fmt.Errorf("absolute path of %s: %w", config.DBPath, err)
	}
	// A file: URI, so that SQLite reads the path as the original does, with ?, # and %
	// escaped.
	dsn := url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(path),
		RawQuery: url.Values{"_pragma": {fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds())}}.Encode(),
	}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return fmt.Errorf("open %s: %w", dsn.String(), err)
	}
	DB = db
	return nil
}

// logQuery logs a statement when config.Debug is set (echo=DEBUG).
func logQuery(ctx context.Context, query sqlConstant, args []any) {
	if config.Debug {
		slog.InfoContext(ctx, string(query), "args", args)
	}
}

// Row is a model struct. Its fields have `db:"column"` tags. The field `db:"id"` is the
// primary key. The tag option `default=now` is SQLAlchemy's `default=now`. The tag option
// `default=true` is `default=True`: Insert sets a false bool to true, so it cannot write
// false. The original never inserts false in such a column (it sets
// `Notification.is_new` to False only with an update), and Update writes false.
type Row interface {
	TableName() string
}

// transaction is an open transaction. It keeps the first write error.
type transaction struct{ err error }

// Session is the session of the original (AsyncSession). It runs all its statements on
// one connection and begins a transaction at its first write. A Session is for one
// goroutine at a time. DB is safe for many.
//
// TODO(post-parity): use explicit transactions with retries
// (migration/post-parity/explicit-transactions.md).
type Session struct {
	conn *sql.Conn
	tx   *transaction
}

// NewSession returns a session (async_session()).
func NewSession() *Session {
	return &Session{}
}

// getConn takes the connection from the pool at the first statement.
func (s *Session) getConn(ctx context.Context) (*sql.Conn, error) {
	if s.conn == nil {
		conn, err := DB.Conn(ctx)
		if err != nil {
			return nil, err
		}
		s.conn = conn
	}
	return s.conn, nil
}

// failed returns the error of a failed transaction.
func (s *Session) failed() error {
	if s.tx != nil {
		return s.tx.err
	}
	return nil
}

// convertArgs passes each argument through toDB.
func convertArgs(args []any) ([]any, error) {
	converted := make([]any, len(args))
	for i, arg := range args {
		var err error
		if converted[i], err = toDB(arg); err != nil {
			return nil, err
		}
	}
	return converted, nil
}

// Query runs a read. It does not begin a transaction. The caller closes the rows before
// the next statement of the session, and before Close: open rows keep a read snapshot, so
// a later write can fail with SQLITE_BUSY_SNAPSHOT, and they block Close.
func (s *Session) Query(ctx context.Context, query sqlConstant, args ...any) (*sql.Rows, error) {
	if err := s.failed(); err != nil {
		return nil, err
	}
	conn, err := s.getConn(ctx)
	if err != nil {
		return nil, err
	}
	args, err = convertArgs(args)
	if err != nil {
		return nil, err
	}
	logQuery(ctx, query, args)
	return conn.QueryContext(ctx, string(query), args...)
}

// QueryRow runs a read of one row and scans its first row into dest. It returns
// sql.ErrNoRows when there is none. database/sql cannot make a *sql.Row that holds the
// error of a failed transaction, so it takes dest and returns the error itself.
func (s *Session) QueryRow(ctx context.Context, dest []any, query sqlConstant, args ...any) error {
	rows, err := s.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return rows.Scan(dest...)
}

// Exec runs a write. It begins the transaction if none is open. The first error of a
// write, or of the conversion of its arguments, stays in the transaction, and every later
// statement returns it, as a failed flush does in SQLAlchemy.
func (s *Session) Exec(ctx context.Context, query sqlConstant, args ...any) (sql.Result, error) {
	if err := s.failed(); err != nil {
		return nil, err
	}
	conn, err := s.getConn(ctx)
	if err != nil {
		return nil, err
	}
	if s.tx == nil {
		if _, err := conn.ExecContext(ctx, "BEGIN"); err != nil {
			return nil, err
		}
		s.tx = &transaction{}
	}
	args, err = convertArgs(args)
	if err != nil {
		s.tx.err = err
		return nil, err
	}
	logQuery(ctx, query, args)
	res, err := conn.ExecContext(ctx, string(query), args...)
	if err != nil {
		s.tx.err = err
	}
	return res, err
}

// column is a tagged field of a Row.
type column struct {
	name       string
	field      reflect.Value
	defaultOpt string // "now", "true" or ""
}

// columns lists the tagged fields of a row struct.
func columns(row Row) []column {
	v := reflect.ValueOf(row).Elem()
	var cols []column
	for i := range v.NumField() {
		tag, ok := v.Type().Field(i).Tag.Lookup("db")
		if !ok {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		cols = append(cols, column{name, v.Field(i), strings.TrimPrefix(opts, "default=")})
	}
	return cols
}

// setDefault applies the default option: `now` gives a zero time or a nil *time.Time
// the current time, and `true` gives a false bool true. The time has microseconds, as
// in the database.
func (c column) setDefault() {
	switch f := c.field.Addr().Interface().(type) {
	case *time.Time:
		if c.defaultOpt == "now" && f.IsZero() {
			*f = datetime.Now().Truncate(time.Microsecond)
		}
	case **time.Time:
		if c.defaultOpt == "now" && *f == nil {
			now := datetime.Now().Truncate(time.Microsecond)
			*f = &now
		}
	case *bool:
		if c.defaultOpt == "true" {
			*f = true
		}
	}
}

// Insert inserts the row, sets its defaults and fills its id.
func (s *Session) Insert(ctx context.Context, row Row) error {
	var names, marks []string
	var args []any
	var id reflect.Value
	for _, col := range columns(row) {
		if col.name == "id" {
			id = col.field
			continue
		}
		col.setDefault()
		names = append(names, col.name)
		marks = append(marks, "?")
		args = append(args, col.field.Interface())
	}
	// The table and column names come from code: TableName and the struct tags.
	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		row.TableName(), strings.Join(names, ", "), strings.Join(marks, ", "))
	res, err := s.Exec(ctx, sqlConstant(query), args...)
	if err != nil {
		return err
	}
	if !id.IsValid() {
		return nil
	}
	last, err := res.LastInsertId()
	if err != nil {
		return err
	}
	id.SetInt(last)
	return nil
}

// Update writes the named columns of the row, found by its id. It returns an error when a
// name is not a column of the row, when a name is id, and when the row has no id column.
// The names are constants of the caller, so these errors are defects of the caller.
func (s *Session) Update(ctx context.Context, row Row, names ...string) error {
	byName := map[string]column{}
	for _, col := range columns(row) {
		byName[col.name] = col
	}
	var sets []string
	var args []any
	for _, name := range names {
		if name == "id" {
			return fmt.Errorf("update %s: the id column cannot change", row.TableName())
		}
		col, ok := byName[name]
		if !ok {
			return fmt.Errorf("update %s: unknown column %q", row.TableName(), name)
		}
		sets = append(sets, name+" = ?")
		args = append(args, col.field.Interface())
	}
	if len(sets) == 0 {
		return nil // SQLAlchemy writes nothing when nothing changed.
	}
	id, ok := byName["id"]
	if !ok {
		return fmt.Errorf("update %s: no id column", row.TableName())
	}
	// The table and column names come from code: TableName and the struct tags.
	query := fmt.Sprintf("UPDATE %s SET %s WHERE id = ?", row.TableName(), strings.Join(sets, ", "))
	_, err := s.Exec(ctx, sqlConstant(query), append(args, id.field.Interface())...)
	return err
}

// Commit ends the transaction. A failed transaction returns its error and stays open
// until Rollback.
func (s *Session) Commit(ctx context.Context) error {
	if err := s.failed(); err != nil {
		return err
	}
	if s.tx == nil {
		return nil
	}
	if _, err := s.conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	s.tx = nil
	return nil
}

// Rollback ends the transaction and drops its changes. After it, the session can run
// statements again.
func (s *Session) Rollback(ctx context.Context) {
	if s.tx == nil {
		return
	}
	s.tx = nil
	// ROLLBACK must run when ctx is done (the 60 s timeout).
	if _, err := s.conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); err != nil {
		// After some errors (a full disk, an I/O error, an interrupt), SQLite ends the
		// transaction itself, and then ROLLBACK fails. Python's sqlite3 sends no ROLLBACK
		// when no transaction is open, but the driver does not tell. Closing the
		// connection ends any transaction, so the changes are dropped either way. The
		// session takes a new connection at its next statement.
		slog.WarnContext(ctx, "rollback failed, so the connection is discarded", "error", err)
		s.discardConn()
	}
}

// discardConn closes the connection of the session, and keeps it out of the pool.
func (s *Session) discardConn() {
	// Raw reports the ErrBadConn that it is asked to return. Ignore it.
	_ = s.conn.Raw(func(any) error { return driver.ErrBadConn })
	s.conn = nil
}

// Close rolls back an open transaction and gives the connection back to the pool.
func (s *Session) Close() error {
	if s.conn == nil {
		return nil
	}
	// The rollback must run also after a cancel, so it does not use a context that the
	// caller can cancel (rulebook, "Each wait ends on a cancel").
	s.Rollback(context.Background())
	if s.conn == nil {
		return nil // Rollback discarded it.
	}
	err := s.conn.Close()
	s.conn = nil
	return err
}

// ExecNoTx runs a statement on the pool, outside a transaction (VACUUM).
func ExecNoTx(ctx context.Context, query sqlConstant, args ...any) error {
	args, err := convertArgs(args)
	if err != nil {
		return err
	}
	logQuery(ctx, query, args)
	_, err = DB.ExecContext(ctx, string(query), args...)
	return err
}

// sessionKey is the key of the database session of a request in its context.
type sessionKey struct{}

// SessionMiddleware gives each HTTP request one session, as get_db_session gives one
// session to all the FastAPI dependencies and the handler of a request. It puts the
// session in the request context, where SessionFromContext finds it, and closes the
// session after the response.
//
// The request context is the only value that all the middleware of a request and its
// handler share, so the session goes there and not into an argument.
func SessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		s := NewSession()
		defer func() {
			// The response is already written, so a log line is the only report left.
			if err := s.Close(); err != nil {
				slog.ErrorContext(ctx, "close the database session of the request",
					"path", r.URL.Path, "error", err)
			}
		}()
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, sessionKey{}, s)))
	})
}

// SessionFromContext returns the session that SessionMiddleware put in ctx. It panics
// when ctx has none: a handler that needs a session must run inside SessionMiddleware.
func SessionFromContext(ctx context.Context) *Session {
	s, ok := ctx.Value(sessionKey{}).(*Session)
	if !ok {
		panic("database.SessionFromContext: no session in the context; " +
			"wrap the handler in database.SessionMiddleware")
	}
	return s
}

// PORT STATUS: confidence=high todos=0
