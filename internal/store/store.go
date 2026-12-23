// Package store persists hosts, credentials, profiles, terminals, tasks and
// audit entries in a SQLite database.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

// Store is the persistence layer.
type Store struct {
	db     *sql.DB
	events *events.Hub
}

// SetEventHub attaches the event hub that receives audit.created events. It
// is optional and must be called before the store is used concurrently.
func (s *Store) SetEventHub(h *events.Hub) { s.events = h }

// Open opens (and migrates) the database at path.
func Open(path string) (*Store, error) {
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	// A single connection makes writes serialized and avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	schema := []string{
		`CREATE TABLE IF NOT EXISTS hosts (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			address TEXT NOT NULL,
			port INTEGER NOT NULL,
			notes TEXT NOT NULL DEFAULT '',
			host_key TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS credentials (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			secret BLOB NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS profiles (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			host_id TEXT NOT NULL,
			username TEXT NOT NULL,
			credential_id TEXT NOT NULL,
			init_script TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_profiles_host ON profiles(host_id)`,
		`CREATE INDEX IF NOT EXISTS idx_profiles_credential ON profiles(credential_id)`,
		`CREATE TABLE IF NOT EXISTS terminals (
			id TEXT PRIMARY KEY,
			host_id TEXT NOT NULL,
			profile_id TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			last_activity TEXT NOT NULL,
			current_task_id TEXT NOT NULL DEFAULT '',
			last_error TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_terminals_host ON terminals(host_id)`,
		`CREATE INDEX IF NOT EXISTS idx_terminals_created ON terminals(created_at, id)`,
		`CREATE TABLE IF NOT EXISTS tasks (
			id TEXT PRIMARY KEY,
			terminal_id TEXT NOT NULL,
			host_id TEXT NOT NULL,
			command TEXT NOT NULL,
			purpose TEXT NOT NULL DEFAULT '',
			actor_id TEXT NOT NULL DEFAULT '',
			agent_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			exit_code INTEGER,
			created_at TEXT NOT NULL,
			started_at TEXT,
			finished_at TEXT,
			error TEXT,
			request_id TEXT NOT NULL DEFAULT '',
			payload_hash TEXT NOT NULL DEFAULT '',
			output_path TEXT NOT NULL DEFAULT '',
			output_truncated INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_terminal ON tasks(terminal_id)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_host ON tasks(host_id)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_created ON tasks(created_at, id)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_request_id ON tasks(request_id) WHERE request_id != ''`,
		`CREATE TABLE IF NOT EXISTS audit (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			type TEXT NOT NULL,
			actor_id TEXT NOT NULL,
			host_id TEXT,
			terminal_id TEXT,
			task_id TEXT,
			message TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_host ON audit(host_id)`,
		`CREATE TABLE IF NOT EXISTS settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			idle_timeout_minutes INTEGER NOT NULL DEFAULT 10,
			max_terminals_per_host INTEGER NOT NULL DEFAULT 10,
			task_output_limit_mib INTEGER NOT NULL DEFAULT 100
		)`,
		// The single settings row always exists; this insert is a no-op once it
		// does, so migrations stay idempotent and never reset tuned values.
		`INSERT INTO settings (id, idle_timeout_minutes, max_terminals_per_host, task_output_limit_mib)
		 SELECT 1, 10, 10, 100 WHERE NOT EXISTS (SELECT 1 FROM settings WHERE id = 1)`,
	}
	for _, stmt := range schema {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("store: migrate: %w", err)
		}
	}
	return nil
}

// NewID returns a prefixed random identifier, e.g. host_1f2e....
func NewID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand should never fail; fall back to time so IDs stay unique.
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// ---------- settings ----------

// GetSettings returns the single persisted settings row. migrate() guarantees
// the row exists.
func (s *Store) GetSettings(ctx context.Context) (core.RuntimeSettings, error) {
	var v core.RuntimeSettings
	err := s.db.QueryRowContext(ctx,
		`SELECT idle_timeout_minutes, max_terminals_per_host, task_output_limit_mib FROM settings WHERE id=1`).
		Scan(&v.IdleTimeoutMinutes, &v.MaxTerminalsPerHost, &v.TaskOutputLimitMiB)
	if err != nil {
		return v, fmt.Errorf("store: get settings: %w", err)
	}
	return v, nil
}

// UpdateSettings replaces the whole settings row.
func (s *Store) UpdateSettings(ctx context.Context, v core.RuntimeSettings) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE settings SET idle_timeout_minutes=?, max_terminals_per_host=?, task_output_limit_mib=? WHERE id=1`,
		v.IdleTimeoutMinutes, v.MaxTerminalsPerHost, v.TaskOutputLimitMiB)
	if err != nil {
		return fmt.Errorf("store: update settings: %w", err)
	}
	return requireAffected(res)
}

// ---------- hosts ----------

func (s *Store) CreateHost(ctx context.Context, h *core.Host) error {
	if h.ID == "" {
		h.ID = NewID("host")
	}
	if h.CreatedAt == "" {
		h.CreatedAt = core.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO hosts (id, name, address, port, notes, host_key, created_at) VALUES (?,?,?,?,?,?,?)`,
		h.ID, h.Name, h.Address, h.Port, h.Notes, h.HostKey, h.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: create host: %w", err)
	}
	return nil
}

func (s *Store) UpdateHost(ctx context.Context, h core.Host) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE hosts SET name=?, address=?, port=?, notes=? WHERE id=?`,
		h.Name, h.Address, h.Port, h.Notes, h.ID)
	if err != nil {
		return fmt.Errorf("store: update host: %w", err)
	}
	return requireAffected(res)
}

func (s *Store) SetHostKey(ctx context.Context, id, fingerprint string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE hosts SET host_key=? WHERE id=?`, fingerprint, id)
	if err != nil {
		return fmt.Errorf("store: set host key: %w", err)
	}
	return requireAffected(res)
}

func (s *Store) DeleteHost(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete host: %w", err)
	}
	defer tx.Rollback()
	// Refuse to delete a host that still has live terminals. The API checks
	// the manager too, but this check closes the race with terminal creation.
	var active int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM terminals WHERE host_id=? AND status IN (?,?,?)`,
		id, core.TerminalStarting, core.TerminalIdle, core.TerminalRunning).Scan(&active); err != nil {
		return fmt.Errorf("store: delete host: %w", err)
	}
	if active > 0 {
		return core.Errorf(409, "host_in_use", "host %s has active terminals; close them first", id)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM profiles WHERE host_id=?`, id); err != nil {
		return fmt.Errorf("store: delete host profiles: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM hosts WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("store: delete host: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) GetHost(ctx context.Context, id string) (core.Host, error) {
	var h core.Host
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, address, port, notes, host_key, created_at FROM hosts WHERE id=?`, id).
		Scan(&h.ID, &h.Name, &h.Address, &h.Port, &h.Notes, &h.HostKey, &h.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return h, core.ErrNotFound
	}
	if err != nil {
		return h, fmt.Errorf("store: get host: %w", err)
	}
	return h, nil
}

func (s *Store) ListHosts(ctx context.Context) ([]core.Host, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, address, port, notes, host_key, created_at FROM hosts ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list hosts: %w", err)
	}
	defer rows.Close()
	out := make([]core.Host, 0)
	for rows.Next() {
		var h core.Host
		if err := rows.Scan(&h.ID, &h.Name, &h.Address, &h.Port, &h.Notes, &h.HostKey, &h.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan host: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ---------- credentials ----------

func (s *Store) CreateCredential(ctx context.Context, c *core.Credential, sealed []byte) error {
	if c.ID == "" {
		c.ID = NewID("cred")
	}
	if c.CreatedAt == "" {
		c.CreatedAt = core.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO credentials (id, name, type, secret, created_at) VALUES (?,?,?,?,?)`,
		c.ID, c.Name, c.Type, sealed, c.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: create credential: %w", err)
	}
	return nil
}

// UpdateCredential updates name/type and, when sealed is non-nil, the secret.
func (s *Store) UpdateCredential(ctx context.Context, c core.Credential, sealed []byte) error {
	var res sql.Result
	var err error
	if sealed != nil {
		res, err = s.db.ExecContext(ctx,
			`UPDATE credentials SET name=?, type=?, secret=? WHERE id=?`,
			c.Name, c.Type, sealed, c.ID)
	} else {
		res, err = s.db.ExecContext(ctx,
			`UPDATE credentials SET name=?, type=? WHERE id=?`,
			c.Name, c.Type, c.ID)
	}
	if err != nil {
		return fmt.Errorf("store: update credential: %w", err)
	}
	return requireAffected(res)
}

func (s *Store) DeleteCredential(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete credential: %w", err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM profiles WHERE credential_id=?`, id).Scan(&n); err != nil {
		return fmt.Errorf("store: delete credential: %w", err)
	}
	if n > 0 {
		return core.Errorf(409, "credential_in_use", "credential %s is referenced by profiles; update or delete those profiles first", id)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM credentials WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("store: delete credential: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) GetCredential(ctx context.Context, id string) (core.Credential, error) {
	var c core.Credential
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, type, created_at FROM credentials WHERE id=?`, id).
		Scan(&c.ID, &c.Name, &c.Type, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, core.ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("store: get credential: %w", err)
	}
	return c, nil
}

// GetCredentialSecret returns the sealed secret blob for a credential.
func (s *Store) GetCredentialSecret(ctx context.Context, id string) ([]byte, error) {
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT secret FROM credentials WHERE id=?`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get credential secret: %w", err)
	}
	return sealed, nil
}

func (s *Store) ListCredentials(ctx context.Context) ([]core.Credential, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, type, created_at FROM credentials ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list credentials: %w", err)
	}
	defer rows.Close()
	out := make([]core.Credential, 0)
	for rows.Next() {
		var c core.Credential
		if err := rows.Scan(&c.ID, &c.Name, &c.Type, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan credential: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CountProfilesByCredential(ctx context.Context, credentialID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM profiles WHERE credential_id=?`, credentialID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count profiles by credential: %w", err)
	}
	return n, nil
}

// ---------- profiles ----------

func (s *Store) CreateProfile(ctx context.Context, p *core.Profile) error {
	if p.ID == "" {
		p.ID = NewID("prof")
	}
	if p.CreatedAt == "" {
		p.CreatedAt = core.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO profiles (id, name, host_id, username, credential_id, init_script, created_at) VALUES (?,?,?,?,?,?,?)`,
		p.ID, p.Name, p.HostID, p.Username, p.CredentialID, p.InitScript, p.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: create profile: %w", err)
	}
	return nil
}

func (s *Store) UpdateProfile(ctx context.Context, p core.Profile) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE profiles SET name=?, host_id=?, username=?, credential_id=?, init_script=? WHERE id=?`,
		p.Name, p.HostID, p.Username, p.CredentialID, p.InitScript, p.ID)
	if err != nil {
		return fmt.Errorf("store: update profile: %w", err)
	}
	return requireAffected(res)
}

func (s *Store) DeleteProfile(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete profile: %w", err)
	}
	defer tx.Rollback()
	// Refuse to delete a profile with live terminals; see DeleteHost.
	var active int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM terminals WHERE profile_id=? AND status IN (?,?,?)`,
		id, core.TerminalStarting, core.TerminalIdle, core.TerminalRunning).Scan(&active); err != nil {
		return fmt.Errorf("store: delete profile: %w", err)
	}
	if active > 0 {
		return core.Errorf(409, "profile_in_use", "profile %s has active terminals; close them first", id)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM profiles WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("store: delete profile: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) GetProfile(ctx context.Context, id string) (core.Profile, error) {
	var p core.Profile
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, host_id, username, credential_id, init_script, created_at FROM profiles WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.HostID, &p.Username, &p.CredentialID, &p.InitScript, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.ErrNotFound
	}
	if err != nil {
		return p, fmt.Errorf("store: get profile: %w", err)
	}
	return p, nil
}

func (s *Store) ListProfiles(ctx context.Context) ([]core.Profile, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, host_id, username, credential_id, init_script, created_at FROM profiles ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list profiles: %w", err)
	}
	defer rows.Close()
	out := make([]core.Profile, 0)
	for rows.Next() {
		var p core.Profile
		if err := rows.Scan(&p.ID, &p.Name, &p.HostID, &p.Username, &p.CredentialID, &p.InitScript, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan profile: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---------- terminals ----------

func (s *Store) CreateTerminal(ctx context.Context, t *core.Terminal) error {
	fillTerminal(t)
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO terminals (id, host_id, profile_id, title, status, created_at, last_activity) VALUES (?,?,?,?,?,?,?)`,
		t.ID, t.HostID, t.ProfileID, t.Title, t.Status, t.CreatedAt, t.LastActivity)
	if err != nil {
		return fmt.Errorf("store: create terminal: %w", err)
	}
	return nil
}

func fillTerminal(t *core.Terminal) {
	if t.ID == "" {
		t.ID = NewID("term")
	}
	now := core.Now()
	if t.CreatedAt == "" {
		t.CreatedAt = now
	}
	if t.LastActivity == "" {
		t.LastActivity = now
	}
}

// CreateTerminalIfAttached inserts a terminal only if its host and profile
// still exist, checked in the same transaction. A configuration change that
// commits while a terminal is connecting therefore cannot leave a persisted
// terminal pointing at deleted configuration.
func (s *Store) CreateTerminalIfAttached(ctx context.Context, t *core.Terminal) error {
	fillTerminal(t)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: create terminal: %w", err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hosts WHERE id=?`, t.HostID).Scan(&n); err != nil {
		return fmt.Errorf("store: create terminal: %w", err)
	}
	if n == 0 {
		return core.Errorf(409, "host_not_found", "host %s was deleted while the terminal was connecting", t.HostID)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM profiles WHERE id=? AND host_id=?`, t.ProfileID, t.HostID).Scan(&n); err != nil {
		return fmt.Errorf("store: create terminal: %w", err)
	}
	if n == 0 {
		return core.Errorf(409, "profile_not_found", "profile %s was deleted while the terminal was connecting", t.ProfileID)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO terminals (id, host_id, profile_id, title, status, created_at, last_activity) VALUES (?,?,?,?,?,?,?)`,
		t.ID, t.HostID, t.ProfileID, t.Title, t.Status, t.CreatedAt, t.LastActivity); err != nil {
		return fmt.Errorf("store: create terminal: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: create terminal: %w", err)
	}
	return nil
}

func (s *Store) SetTerminalStatus(ctx context.Context, id, status, lastError string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE terminals SET status=?, last_error=?, last_activity=?, current_task_id='' WHERE id=?`,
		status, lastError, core.Now(), id)
	if err != nil {
		return fmt.Errorf("store: set terminal status: %w", err)
	}
	return requireAffected(res)
}

// SetTerminalIdleIfTask marks the terminal idle only when it still points at
// taskID. A task that finished just as a new task started must not overwrite
// the newer terminal status; the update is then a no-op and changed is false.
func (s *Store) SetTerminalIdleIfTask(ctx context.Context, id, taskID string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE terminals SET status=?, last_error='', last_activity=?, current_task_id=''
		 WHERE id=? AND current_task_id=?`,
		core.TerminalIdle, core.Now(), id, taskID)
	if err != nil {
		return false, fmt.Errorf("store: set terminal idle: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: rows affected: %w", err)
	}
	return n > 0, nil
}

func (s *Store) SetTerminalTask(ctx context.Context, id, taskID string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE terminals SET current_task_id=?, last_activity=? WHERE id=?`,
		taskID, core.Now(), id)
	if err != nil {
		return fmt.Errorf("store: set terminal task: %w", err)
	}
	return requireAffected(res)
}

func (s *Store) TouchTerminal(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE terminals SET last_activity=? WHERE id=?`, core.Now(), id)
	return err
}

func (s *Store) GetTerminal(ctx context.Context, id string) (core.Terminal, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, host_id, profile_id, title, status, created_at, last_activity, current_task_id, last_error FROM terminals WHERE id=?`, id)
	return scanTerminal(row)
}

// Terminal scopes accepted by TerminalFilter.Scope.
const (
	TerminalScopeAll    = "all"
	TerminalScopeOpen   = "open"
	TerminalScopeClosed = "closed"
)

// TerminalFilter selects terminals for the paginated list endpoint.
// BeforeCreatedAt/BeforeID define an optional cursor: only terminals strictly
// older than that (created_at, id) pair are returned.
type TerminalFilter struct {
	Scope           string
	Limit           int
	BeforeCreatedAt string
	BeforeID        string
}

func (s *Store) ListTerminals(ctx context.Context) ([]core.Terminal, error) {
	return s.ListTerminalsFiltered(ctx, TerminalFilter{})
}

// ListTerminalsFiltered lists terminals newest first, optionally filtered by
// scope, limited and starting after a cursor.
func (s *Store) ListTerminalsFiltered(ctx context.Context, f TerminalFilter) ([]core.Terminal, error) {
	q := `SELECT id, host_id, profile_id, title, status, created_at, last_activity, current_task_id, last_error FROM terminals WHERE 1=1`
	args := []any{}
	switch f.Scope {
	case TerminalScopeOpen:
		q += ` AND status != ?`
		args = append(args, core.TerminalClosed)
	case TerminalScopeClosed:
		q += ` AND status = ?`
		args = append(args, core.TerminalClosed)
	}
	if f.BeforeCreatedAt != "" || f.BeforeID != "" {
		q += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, f.BeforeCreatedAt, f.BeforeCreatedAt, f.BeforeID)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list terminals: %w", err)
	}
	defer rows.Close()
	out := make([]core.Terminal, 0)
	for rows.Next() {
		t, err := scanTerminal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTerminal(row rowScanner) (core.Terminal, error) {
	var t core.Terminal
	var taskID string
	err := row.Scan(&t.ID, &t.HostID, &t.ProfileID, &t.Title, &t.Status, &t.CreatedAt,
		&t.LastActivity, &taskID, &t.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return t, core.ErrNotFound
	}
	if err != nil {
		return t, fmt.Errorf("store: scan terminal: %w", err)
	}
	if taskID != "" {
		id := taskID
		t.CurrentTaskID = &id
	}
	return t, nil
}

// RecoverAfterRestart marks previously live terminals as disconnected and
// unfinished tasks as unknown.
func (s *Store) RecoverAfterRestart(ctx context.Context) (int64, int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	now := core.Now()
	res, err := tx.ExecContext(ctx,
		`UPDATE terminals SET status=?, current_task_id='', last_activity=? WHERE status IN (?,?,?)`,
		core.TerminalDisconnected, now, core.TerminalStarting, core.TerminalIdle, core.TerminalRunning)
	if err != nil {
		return 0, 0, fmt.Errorf("store: recover terminals: %w", err)
	}
	terms, _ := res.RowsAffected()
	res, err = tx.ExecContext(ctx,
		`UPDATE tasks SET status=?, finished_at=?, error=? WHERE status IN (?,?,?,?)`,
		core.TaskUnknown, now, "server restarted before the task completed",
		core.TaskQueued, core.TaskEvaluating, core.TaskAwaitingApproval, core.TaskRunning)
	if err != nil {
		return 0, 0, fmt.Errorf("store: recover tasks: %w", err)
	}
	tasks, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return terms, tasks, nil
}

// ---------- tasks ----------

// CreateTask inserts a task. When reqID is set and already present, it
// returns the existing task and created=false.
func (s *Store) CreateTask(ctx context.Context, t *core.Task) (created bool, existing *core.Task, err error) {
	if t.RequestID != "" {
		prev, err := s.GetTaskByRequestID(ctx, t.RequestID)
		if err == nil {
			return false, &prev, nil
		}
		if !errors.Is(err, core.ErrNotFound) {
			return false, nil, err
		}
	}
	if t.ID == "" {
		t.ID = NewID("task")
	}
	if t.CreatedAt == "" {
		t.CreatedAt = core.Now()
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO tasks (id, terminal_id, host_id, command, purpose, actor_id, agent_id, status,
			created_at, request_id, payload_hash, output_path)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.TerminalID, t.HostID, t.Command, t.Purpose, t.ActorID, t.AgentID, t.Status,
		t.CreatedAt, t.RequestID, t.PayloadHash, t.OutputPath)
	if err != nil {
		// A concurrent insert may have won the unique request_id race.
		if t.RequestID != "" {
			if prev, gerr := s.GetTaskByRequestID(ctx, t.RequestID); gerr == nil {
				return false, &prev, nil
			}
		}
		return false, nil, fmt.Errorf("store: create task: %w", err)
	}
	return true, nil, nil
}

func (s *Store) StartTask(ctx context.Context, id string) error {
	now := core.Now()
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET status=?, started_at=? WHERE id=?`, core.TaskRunning, now, id)
	if err != nil {
		return fmt.Errorf("store: start task: %w", err)
	}
	return requireAffected(res)
}

// FinishTask sets a terminal state for a task. exit may be nil for states
// without a meaningful exit code.
func (s *Store) FinishTask(ctx context.Context, id, status string, exit *int, errMsg string) error {
	now := core.Now()
	res, err := s.db.ExecContext(ctx,
		`UPDATE tasks SET status=?, exit_code=?, finished_at=?, error=? WHERE id=?`,
		status, exit, now, nullableString(errMsg), id)
	if err != nil {
		return fmt.Errorf("store: finish task: %w", err)
	}
	return requireAffected(res)
}

// SetTaskStatus updates only the status column (used for queued/rejected/etc).
func (s *Store) SetTaskStatus(ctx context.Context, id, status string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET status=? WHERE id=?`, status, id)
	if err != nil {
		return fmt.Errorf("store: set task status: %w", err)
	}
	return requireAffected(res)
}

func (s *Store) MarkTaskTruncated(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tasks SET output_truncated=1 WHERE id=?`, id)
	return err
}

func (s *Store) GetTask(ctx context.Context, id string) (core.Task, error) {
	row := s.db.QueryRowContext(ctx, taskSelect+` WHERE id=?`, id)
	return scanTask(row)
}

func (s *Store) GetTaskByRequestID(ctx context.Context, requestID string) (core.Task, error) {
	row := s.db.QueryRowContext(ctx, taskSelect+` WHERE request_id=?`, requestID)
	return scanTask(row)
}

// TaskFilter selects tasks for the list endpoint. BeforeCreatedAt/BeforeID
// define an optional cursor: only tasks strictly older than that
// (created_at, id) pair are returned.
type TaskFilter struct {
	TerminalID      string
	HostID          string
	Status          string
	Limit           int
	BeforeCreatedAt string
	BeforeID        string
}

func (s *Store) ListTasks(ctx context.Context, f TaskFilter) ([]core.Task, error) {
	q := taskSelect + ` WHERE 1=1`
	args := []any{}
	if f.TerminalID != "" {
		q += ` AND terminal_id=?`
		args = append(args, f.TerminalID)
	}
	if f.HostID != "" {
		q += ` AND host_id=?`
		args = append(args, f.HostID)
	}
	if f.Status != "" {
		q += ` AND status=?`
		args = append(args, f.Status)
	}
	if f.BeforeCreatedAt != "" || f.BeforeID != "" {
		q += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, f.BeforeCreatedAt, f.BeforeCreatedAt, f.BeforeID)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list tasks: %w", err)
	}
	defer rows.Close()
	out := make([]core.Task, 0)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

const taskSelect = `SELECT id, terminal_id, host_id, command, purpose, actor_id, agent_id, status,
	exit_code, created_at, started_at, finished_at, error, request_id, payload_hash,
	output_path, output_truncated FROM tasks`

func scanTask(row rowScanner) (core.Task, error) {
	var t core.Task
	var exit sql.NullInt64
	var started, finished, errMsg sql.NullString
	var truncated int
	err := row.Scan(&t.ID, &t.TerminalID, &t.HostID, &t.Command, &t.Purpose, &t.ActorID, &t.AgentID,
		&t.Status, &exit, &t.CreatedAt, &started, &finished, &errMsg, &t.RequestID, &t.PayloadHash,
		&t.OutputPath, &truncated)
	if errors.Is(err, sql.ErrNoRows) {
		return t, core.ErrNotFound
	}
	if err != nil {
		return t, fmt.Errorf("store: scan task: %w", err)
	}
	if exit.Valid {
		v := int(exit.Int64)
		t.ExitCode = &v
	}
	if started.Valid {
		v := started.String
		t.StartedAt = &v
	}
	if finished.Valid {
		v := finished.String
		t.FinishedAt = &v
	}
	if errMsg.Valid {
		v := errMsg.String
		t.Error = &v
	}
	t.Truncated = truncated != 0
	return t, nil
}

// TaskWindow is the age window used for the abnormal task count in
// SummarizeTasks.
const TaskAbnormalWindow = 24 * time.Hour

// SummarizeTasks counts active tasks, tasks awaiting approval and tasks in an
// abnormal state created within the 24 hours before now.
func (s *Store) SummarizeTasks(ctx context.Context, now time.Time) (core.TaskSummary, error) {
	since := core.FormatTime(now.UTC().Add(-TaskAbnormalWindow))
	var v core.TaskSummary
	err := s.db.QueryRowContext(ctx,
		`SELECT
			COALESCE(SUM(CASE WHEN status IN (?,?,?,?) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status=? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status IN (?,?,?) AND created_at >= ? THEN 1 ELSE 0 END), 0)
		 FROM tasks`,
		core.TaskQueued, core.TaskEvaluating, core.TaskAwaitingApproval, core.TaskRunning,
		core.TaskAwaitingApproval,
		core.TaskFailed, core.TaskRejected, core.TaskUnknown, since).
		Scan(&v.Active, &v.AwaitingApproval, &v.Abnormal24h)
	if err != nil {
		return v, fmt.Errorf("store: summarize tasks: %w", err)
	}
	return v, nil
}

// ---------- audit ----------

func (s *Store) AddAudit(ctx context.Context, e *core.AuditEntry) error {
	if e.CreatedAt == "" {
		e.CreatedAt = core.Now()
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO audit (type, actor_id, host_id, terminal_id, task_id, message, created_at)
		 VALUES (?,?,?,?,?,?,?)`,
		e.Type, e.ActorID, e.HostID, e.TerminalID, e.TaskID, e.Message, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: add audit: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("store: audit id: %w", err)
	}
	e.ID = id
	if s.events != nil {
		s.events.Publish(events.TypeAuditCreated, *e)
	}
	return nil
}

func (s *Store) ListAudit(ctx context.Context, limit int, hostID string, beforeID int64) ([]core.AuditEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	q := `SELECT id, type, actor_id, host_id, terminal_id, task_id, message, created_at FROM audit WHERE 1=1`
	args := []any{}
	if hostID != "" {
		q += ` AND host_id=?`
		args = append(args, hostID)
	}
	if beforeID > 0 {
		q += ` AND id < ?`
		args = append(args, beforeID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list audit: %w", err)
	}
	defer rows.Close()
	out := make([]core.AuditEntry, 0)
	for rows.Next() {
		var e core.AuditEntry
		var host, term, task sql.NullString
		if err := rows.Scan(&e.ID, &e.Type, &e.ActorID, &host, &term, &task, &e.Message, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan audit: %w", err)
		}
		e.HostID = nullStringPtr(host)
		e.TerminalID = nullStringPtr(term)
		e.TaskID = nullStringPtr(task)
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullStringPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: rows affected: %w", err)
	}
	if n == 0 {
		return core.ErrNotFound
	}
	return nil
}
