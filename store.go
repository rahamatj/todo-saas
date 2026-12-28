package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const (
	roleOwner  = "owner"
	roleAdmin  = "admin"
	roleMember = "member"

	planFree = "free"
	planPro  = "pro"

	sessionLifetime    = 30 * 24 * time.Hour
	invitationLifetime = 7 * 24 * time.Hour
)

// planLimits caps what a workspace may hold. Zero means unlimited.
type planLimits struct {
	Tasks   int `json:"tasks"`
	Members int `json:"members"`
}

var limitsByPlan = map[string]planLimits{
	planFree: {Tasks: 50, Members: 3},
	planPro:  {},
}

var (
	errNotFound      = errors.New("not found")
	errEmailTaken    = errors.New("email already registered")
	errTaskLimit     = errors.New("task limit reached")
	errMemberLimit   = errors.New("member limit reached")
	errAlreadyMember = errors.New("already a member")
	errBadAssignee   = errors.New("assignee is not a member")
)

// migrations are applied in order; PRAGMA user_version records how many have
// run. Append new entries, never edit ones that have shipped.
var migrations = []string{`
CREATE TABLE users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	name          TEXT NOT NULL,
	email         TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at    INTEGER NOT NULL
);
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);
CREATE TABLE workspaces (
	id                     INTEGER PRIMARY KEY AUTOINCREMENT,
	name                   TEXT NOT NULL,
	plan                   TEXT NOT NULL DEFAULT 'free' CHECK (plan IN ('free', 'pro')),
	stripe_customer_id     TEXT NOT NULL DEFAULT '',
	stripe_subscription_id TEXT NOT NULL DEFAULT '',
	created_at             INTEGER NOT NULL
);
CREATE TABLE memberships (
	workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	role         TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
	created_at   INTEGER NOT NULL,
	PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX memberships_user ON memberships(user_id);
CREATE TABLE invitations (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	email        TEXT NOT NULL,
	role         TEXT NOT NULL CHECK (role IN ('admin', 'member')),
	token_hash   TEXT NOT NULL UNIQUE,
	expires_at   INTEGER NOT NULL,
	UNIQUE (workspace_id, email)
);
CREATE TABLE tasks (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
	title        TEXT NOT NULL,
	description  TEXT NOT NULL,
	status       TEXT NOT NULL CHECK (status IN ('todo', 'doing', 'done')),
	priority     TEXT NOT NULL CHECK (priority IN ('low', 'medium', 'high')),
	due_date     TEXT NOT NULL DEFAULT '',
	assignee_id  INTEGER REFERENCES users(id) ON DELETE SET NULL,
	created_by   INTEGER REFERENCES users(id) ON DELETE SET NULL,
	created_at   INTEGER NOT NULL
);
CREATE INDEX tasks_workspace ON tasks(workspace_id);
`}

type user struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	passwordHash string
}

// workspace is always loaded through a membership, so Role is the role of the
// user it was loaded for.
type workspace struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Plan           string `json:"plan"`
	Role           string `json:"role"`
	customerID     string
	subscriptionID string
}

func (w workspace) canManage() bool { return w.Role == roleOwner || w.Role == roleAdmin }

type member struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

type invitation struct {
	ID            int64  `json:"id"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	ExpiresAt     int64  `json:"expiresAt"`
	workspaceID   int64
	workspaceName string
}

type task struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Status       string `json:"status"`
	Priority     string `json:"priority"`
	DueDate      string `json:"dueDate"`
	AssigneeID   *int64 `json:"assigneeId"`
	AssigneeName string `json:"assigneeName"`
}

type store struct{ db *sql.DB }

func openStore(path string) (*store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	// One connection serializes transactions, which makes the count-then-insert
	// limit checks safe. Never run a query on s.db while inside a tx.
	db.SetMaxOpenConns(1)
	s := &store{db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for ; version < len(migrations); version++ {
		err := s.tx(context.Background(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(migrations[version]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, version+1))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// mustAffect turns "no rows changed" into errNotFound.
func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errNotFound
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	return err
}

// --- Users and sessions ---

// createUser registers a user, plus a workspace they own unless workspaceName
// is empty (people joining through an invitation do not need one).
func (s *store) createUser(ctx context.Context, name, email, hash, workspaceName string) (int64, error) {
	var id int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO users (name, email, password_hash, created_at)
			VALUES (?, ?, ?, ?) ON CONFLICT (email) DO NOTHING RETURNING id`,
			name, email, hash, time.Now().Unix()).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errEmailTaken
		}
		if err != nil || workspaceName == "" {
			return err
		}
		_, err = insertWorkspace(ctx, tx, id, workspaceName)
		return err
	})
	return id, err
}

func (s *store) userByEmail(ctx context.Context, email string) (user, error) {
	var u user
	err := s.db.QueryRowContext(ctx, `SELECT id, name, email, password_hash FROM users WHERE email = ?`, email).
		Scan(&u.ID, &u.Name, &u.Email, &u.passwordHash)
	return u, notFound(err)
}

func (s *store) updateUserName(ctx context.Context, id int64, name string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE users SET name = ? WHERE id = ?`, name, id))
}

// updatePassword also signs out every session except the current one.
func (s *store) updatePassword(ctx context.Context, id int64, hash, keepTokenHash string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := mustAffect(tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, id, keepTokenHash)
		return err
	})
}

func (s *store) createSession(ctx context.Context, userID int64, tokenHash string) error {
	now := time.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		tokenHash, userID, now.Add(sessionLifetime).Unix())
	return err
}

func (s *store) userBySession(ctx context.Context, tokenHash string) (user, error) {
	var u user
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.name, u.email, u.password_hash
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, time.Now().Unix()).
		Scan(&u.ID, &u.Name, &u.Email, &u.passwordHash)
	return u, notFound(err)
}

func (s *store) deleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// --- Workspaces ---

func insertWorkspace(ctx context.Context, tx *sql.Tx, ownerID int64, name string) (int64, error) {
	now := time.Now().Unix()
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO workspaces (name, created_at) VALUES (?, ?) RETURNING id`, name, now).Scan(&id); err != nil {
		return 0, err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO memberships (workspace_id, user_id, role, created_at) VALUES (?, ?, ?, ?)`,
		id, ownerID, roleOwner, now)
	return id, err
}

func (s *store) createWorkspace(ctx context.Context, ownerID int64, name string) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		id, err = insertWorkspace(ctx, tx, ownerID, name)
		return err
	})
	return id, err
}

func (s *store) workspacesFor(ctx context.Context, userID int64) ([]workspace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT w.id, w.name, w.plan, m.role, w.stripe_customer_id, w.stripe_subscription_id
		FROM memberships m JOIN workspaces w ON w.id = m.workspace_id
		WHERE m.user_id = ? ORDER BY m.created_at, w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []workspace{}
	for rows.Next() {
		var w workspace
		if err := rows.Scan(&w.ID, &w.Name, &w.Plan, &w.Role, &w.customerID, &w.subscriptionID); err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

func (s *store) renameWorkspace(ctx context.Context, id int64, name string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE workspaces SET name = ? WHERE id = ?`, name, id))
}

// syncSubscription records a subscription's current state. An ended
// subscription is ignored when the workspace has since moved to another one.
func (s *store) syncSubscription(ctx context.Context, workspaceID int64, customerID, subscriptionID string, active bool) error {
	if active {
		return mustAffect(s.db.ExecContext(ctx, `UPDATE workspaces
			SET plan = ?, stripe_customer_id = ?, stripe_subscription_id = ? WHERE id = ?`,
			planPro, customerID, subscriptionID, workspaceID))
	}
	_, err := s.db.ExecContext(ctx, `UPDATE workspaces
		SET plan = ?, stripe_customer_id = ?, stripe_subscription_id = ''
		WHERE id = ? AND stripe_subscription_id IN ('', ?)`,
		planFree, customerID, workspaceID, subscriptionID)
	return err
}

// --- Members and invitations ---

func (s *store) members(ctx context.Context, workspaceID int64) ([]member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.name, u.email, m.role
		FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.workspace_id = ? ORDER BY m.created_at, u.id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []member{}
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.ID, &m.Name, &m.Email, &m.Role); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *store) setRole(ctx context.Context, workspaceID, userID int64, role string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE memberships SET role = ?
		WHERE workspace_id = ? AND user_id = ? AND role <> 'owner'`, role, workspaceID, userID))
}

// removeMember never removes an owner. When onlyRole is set, the target must
// hold that role. The person's tasks stay behind, unassigned.
func (s *store) removeMember(ctx context.Context, workspaceID, userID int64, onlyRole string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		err := mustAffect(tx.ExecContext(ctx, `DELETE FROM memberships
			WHERE workspace_id = ? AND user_id = ? AND role <> 'owner' AND (? = '' OR role = ?)`,
			workspaceID, userID, onlyRole, onlyRole))
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE tasks SET assignee_id = NULL WHERE workspace_id = ? AND assignee_id = ?`,
			workspaceID, userID)
		return err
	})
}

func (s *store) invitations(ctx context.Context, workspaceID int64) ([]invitation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, email, role, expires_at FROM invitations
		WHERE workspace_id = ? AND expires_at > ? ORDER BY id`, workspaceID, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []invitation{}
	for rows.Next() {
		var i invitation
		if err := rows.Scan(&i.ID, &i.Email, &i.Role, &i.ExpiresAt); err != nil {
			return nil, err
		}
		list = append(list, i)
	}
	return list, rows.Err()
}

func workspaceLimits(ctx context.Context, tx *sql.Tx, workspaceID int64) (planLimits, error) {
	var plan string
	err := tx.QueryRowContext(ctx, `SELECT plan FROM workspaces WHERE id = ?`, workspaceID).Scan(&plan)
	return limitsByPlan[plan], notFound(err)
}

// invite creates an invitation, replacing any earlier one for the same email.
// Pending invitations reserve a seat.
func (s *store) invite(ctx context.Context, workspaceID int64, email, role, tokenHash string) error {
	now := time.Now()
	return s.tx(ctx, func(tx *sql.Tx) error {
		var existing int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM memberships m JOIN users u ON u.id = m.user_id
			WHERE m.workspace_id = ? AND u.email = ?`, workspaceID, email).Scan(&existing); err != nil {
			return err
		}
		if existing > 0 {
			return errAlreadyMember
		}
		limits, err := workspaceLimits(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		var seats int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM memberships WHERE workspace_id = ?1)
			+ (SELECT COUNT(*) FROM invitations WHERE workspace_id = ?1 AND expires_at > ?2 AND email <> ?3)`,
			workspaceID, now.Unix(), email).Scan(&seats); err != nil {
			return err
		}
		if limits.Members > 0 && seats >= limits.Members {
			return errMemberLimit
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO invitations (workspace_id, email, role, token_hash, expires_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (workspace_id, email) DO UPDATE
			SET role = excluded.role, token_hash = excluded.token_hash, expires_at = excluded.expires_at`,
			workspaceID, email, role, tokenHash, now.Add(invitationLifetime).Unix())
		return err
	})
}

func (s *store) revokeInvitation(ctx context.Context, workspaceID, id int64) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM invitations WHERE workspace_id = ? AND id = ?`, workspaceID, id))
}

func (s *store) invitationByToken(ctx context.Context, tokenHash string) (invitation, error) {
	var i invitation
	err := s.db.QueryRowContext(ctx, `SELECT i.id, i.email, i.role, i.expires_at, w.id, w.name
		FROM invitations i JOIN workspaces w ON w.id = i.workspace_id
		WHERE i.token_hash = ? AND i.expires_at > ?`, tokenHash, time.Now().Unix()).
		Scan(&i.ID, &i.Email, &i.Role, &i.ExpiresAt, &i.workspaceID, &i.workspaceName)
	return i, notFound(err)
}

func (s *store) acceptInvitation(ctx context.Context, inv invitation, userID int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// Deleting first makes acceptance single-use. The role comes from the
		// deleted row so a concurrent re-invite cannot leave a stale one.
		var role string
		if err := tx.QueryRowContext(ctx, `DELETE FROM invitations WHERE id = ? RETURNING role`, inv.ID).Scan(&role); err != nil {
			return notFound(err)
		}
		limits, err := workspaceLimits(ctx, tx, inv.workspaceID)
		if err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM memberships WHERE workspace_id = ?`, inv.workspaceID).Scan(&count); err != nil {
			return err
		}
		if limits.Members > 0 && count >= limits.Members {
			return errMemberLimit
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO memberships (workspace_id, user_id, role, created_at)
			VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, inv.workspaceID, userID, role, time.Now().Unix())
		return err
	})
}

// --- Tasks ---
//
// Every task query is scoped by workspace ID; keep it that way.

const taskColumns = `t.id, t.title, t.description, t.status, t.priority, t.due_date, t.assignee_id, COALESCE(u.name, '')
	FROM tasks t LEFT JOIN users u ON u.id = t.assignee_id`

func scanTask(row interface{ Scan(...any) error }) (task, error) {
	var t task
	err := row.Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.Priority, &t.DueDate, &t.AssigneeID, &t.AssigneeName)
	return t, err
}

func (s *store) tasks(ctx context.Context, workspaceID int64) ([]task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` WHERE t.workspace_id = ?
		ORDER BY CASE t.priority WHEN 'high' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END,
			t.due_date = '', t.due_date, t.id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

func (s *store) task(ctx context.Context, workspaceID, id int64) (task, error) {
	t, err := scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` WHERE t.workspace_id = ? AND t.id = ?`, workspaceID, id))
	return t, notFound(err)
}

func (s *store) countTasks(ctx context.Context, workspaceID int64) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE workspace_id = ?`, workspaceID).Scan(&n)
	return n, err
}

func checkAssignee(ctx context.Context, tx *sql.Tx, workspaceID int64, assignee *int64) error {
	if assignee == nil {
		return nil
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM memberships WHERE workspace_id = ? AND user_id = ?`,
		workspaceID, *assignee).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return errBadAssignee
	}
	return nil
}

func (s *store) createTask(ctx context.Context, workspaceID, userID int64, in taskInput) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		limits, err := workspaceLimits(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE workspace_id = ?`, workspaceID).Scan(&count); err != nil {
			return err
		}
		if limits.Tasks > 0 && count >= limits.Tasks {
			return errTaskLimit
		}
		if err := checkAssignee(ctx, tx, workspaceID, in.AssigneeID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO tasks
			(workspace_id, title, description, status, priority, due_date, assignee_id, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			workspaceID, in.Title, in.Description, in.Status, in.Priority, in.DueDate, in.AssigneeID, userID, time.Now().Unix())
		return err
	})
}

func (s *store) updateTask(ctx context.Context, workspaceID, id int64, in taskInput) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkAssignee(ctx, tx, workspaceID, in.AssigneeID); err != nil {
			return err
		}
		return mustAffect(tx.ExecContext(ctx, `UPDATE tasks
			SET title = ?, description = ?, status = ?, priority = ?, due_date = ?, assignee_id = ?
			WHERE workspace_id = ? AND id = ?`,
			in.Title, in.Description, in.Status, in.Priority, in.DueDate, in.AssigneeID, workspaceID, id))
	})
}

func (s *store) setTaskStatus(ctx context.Context, workspaceID, id int64, status string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE tasks SET status = ? WHERE workspace_id = ? AND id = ?`, status, workspaceID, id))
}

func (s *store) deleteTask(ctx context.Context, workspaceID, id int64) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM tasks WHERE workspace_id = ? AND id = ?`, workspaceID, id))
}
