package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// User is a profile. The admin profile holds the household password; others may have a PIN.
type User struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"is_admin"`
	Color   string `json:"color"`
	HasPIN  bool   `json:"has_pin"`
	// The oldest age rating the profile may watch; 0 means no limit.
	MaxAge int `json:"max_age"`
	// The libraries the profile may see; nil for all of them.
	LibraryIDs []int64 `json:"library_ids"`
	// Titles with these labels are hidden from the profile.
	ExcludeLabels []string `json:"exclude_labels"`
	// Explicit download grant; administrators always have effective permission.
	AllowDownloads bool `json:"allow_downloads"`
	// A friend: someone outside the household who signs in with their own name and password.
	IsFriend        bool   `json:"is_friend"`
	PasswordHash    string `json:"-"`
	PINHash         string `json:"-"`
	CreatedAt       int64  `json:"created_at"`
	InviteExpiresAt int64  `json:"-"`
}

const userCols = `id, name, is_admin, color, pin_hash <> '', password_hash, pin_hash, created_at, max_age, library_ids, exclude_labels, is_friend, allow_downloads, invite_expires`

func scanUser(row interface{ Scan(...any) error }, u *User) error {
	var libs, labels string
	if err := row.Scan(&u.ID, &u.Name, &u.IsAdmin, &u.Color, &u.HasPIN, &u.PasswordHash, &u.PINHash, &u.CreatedAt, &u.MaxAge, &libs, &labels, &u.IsFriend, &u.AllowDownloads, &u.InviteExpiresAt); err != nil {
		return err
	}
	u.LibraryIDs = parseIDs(libs)
	u.ExcludeLabels = []string{}
	json.Unmarshal([]byte(labels), &u.ExcludeLabels)
	return nil
}

// parseIDs reads a comma-separated list of library ids; "" means all libraries (nil).
func parseIDs(s string) []int64 {
	if s == "" {
		return nil
	}
	out := []int64{}
	for _, part := range strings.Split(s, ",") {
		if id, err := strconv.ParseInt(part, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// ErrNameTaken means another profile already has the name.
var ErrNameTaken = errors.New("a profile with that name already exists")

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser adds a profile with default restrictions. Administrator profile creation uses
// CreateProfile so restrictions and invite state are never published as a later patch.
func (s *Store) CreateUser(ctx context.Context, name string, isAdmin bool, color, passwordHash, pinHash string) (*User, error) {
	return s.CreateProfile(ctx, User{Name: name, IsAdmin: isAdmin, Color: color, PasswordHash: passwordHash, PINHash: pinHash}, "", 0)
}

// CreateProfile inserts the complete profile in one SQLite statement. Its restriction/invite
// values are validated by the API before calling; no unrestricted intermediate row is visible.
func (s *Store) CreateProfile(ctx context.Context, u User, inviteHash string, inviteExpires int64) (*User, error) {
	u.ID, u.CreatedAt, u.HasPIN = NewID(), time.Now().Unix(), u.PINHash != ""
	labels := "[]"
	if u.ExcludeLabels != nil {
		encoded, err := json.Marshal(u.ExcludeLabels)
		if err != nil {
			return nil, err
		}
		labels = string(encoded)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users
 (id,name,password_hash,is_admin,created_at,pin_hash,color,max_age,library_ids,exclude_labels,is_friend,invite_hash,invite_expires,allow_downloads)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, u.ID, u.Name, u.PasswordHash, boolInt(u.IsAdmin), u.CreatedAt, u.PINHash, u.Color, u.MaxAge, libraryIDList(u.LibraryIDs), labels, boolInt(u.IsFriend), inviteHash, inviteExpires, boolInt(u.AllowDownloads))
	if isUniqueViolation(err) {
		return nil, ErrNameTaken
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func libraryIDList(ids []int64) string {
	if ids == nil {
		return ""
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, ",")
}

// GetUser returns nil when there's no such profile.
func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	var u User
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id), &u)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// AdminUser returns the household admin, or nil before setup.
func (s *Store) AdminUser(ctx context.Context) (*User, error) {
	var u User
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE is_admin = 1 ORDER BY created_at LIMIT 1`), &u)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ListUsers returns the profiles, admin first, then in the order they were added.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY is_admin DESC, created_at, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := scanUser(rows, &u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserUpdate changes a profile. Nil fields are left alone; an empty PINHash removes the PIN.
type UserUpdate struct {
	AllowDownloads *bool
	Name           *string
	Color          *string
	PINHash        *string
	PasswordHash   *string
	MaxAge         *int
	// The libraries the profile may see: set with a list (nil field leaves it alone); AllLibraries
	// lifts the restriction.
	LibraryIDs    *[]int64
	AllLibraries  bool
	ExcludeLabels *[]string
}

func (s *Store) UpdateUser(ctx context.Context, id string, up UserUpdate) error {
	sets, args := []string{}, []any{}
	add := func(col string, v *string) {
		if v != nil {
			sets = append(sets, col+" = ?")
			args = append(args, *v)
		}
	}
	add("name", up.Name)
	add("color", up.Color)
	add("pin_hash", up.PINHash)
	add("password_hash", up.PasswordHash)
	if up.AllowDownloads != nil {
		sets = append(sets, "allow_downloads = ?")
		args = append(args, boolInt(*up.AllowDownloads))
	}
	if up.MaxAge != nil {
		sets = append(sets, "max_age = ?")
		args = append(args, *up.MaxAge)
	}
	if up.AllLibraries {
		sets = append(sets, "library_ids = ''")
	} else if up.LibraryIDs != nil {
		sets = append(sets, "library_ids = ?")
		list := libraryIDList(*up.LibraryIDs)
		if list == "" {
			list = "0"
		} // AllLibraries is the explicit update that lifts restrictions.
		args = append(args, list)
	}
	if up.ExcludeLabels != nil {
		b, _ := json.Marshal(*up.ExcludeLabels)
		sets = append(sets, "exclude_labels = ?")
		args = append(args, string(b))
	}
	if len(sets) == 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE users SET `+strings.Join(sets, ", ")+` WHERE id = ?`, append(args, id)...)
	if isUniqueViolation(err) {
		return ErrNameTaken
	}
	return err
}

// DeleteUser removes a profile with its watch history and sessions.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND is_admin = 0`, id)
	return err
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// Session is a signed-in browser.
type Session struct {
	TokenHash      string
	UserID         string // "" until a profile is picked or unlocked
	BoundProfileID string // "" for ordinary sessions
	Via            string // password, local or friend
	CreatedAt      int64
	LastSeen       int64
	// An app's name for itself; "" for a browser.
	Device string
}

func (s *Store) CreateSession(ctx context.Context, tokenHash, userID, via, userAgent string) error {
	now := time.Now().Unix()
	var uid any
	if userID != "" {
		uid = userID
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, via, user_agent, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?)`,
		tokenHash, uid, via, userAgent, now, now)
	return err
}

// CreateFriendHandoffSession copies only a live friend browser session into a named device session.
func (s *Store) CreateFriendHandoffSession(ctx context.Context, browserHash, tokenHash, userAgent, device string) (bool, error) {
	now := time.Now().Unix()
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, via, user_agent, created_at, last_seen_at, device)
		SELECT ?, browser.user_id, 'friend', ?, ?, ?, ?
		FROM sessions browser JOIN users u ON u.id = browser.user_id
		WHERE browser.token_hash = ? AND browser.via = 'friend' AND browser.device = ''
		  AND browser.bound_profile_id IS NULL AND u.is_friend = 1`,
		tokenHash, userAgent, now, now, device, browserHash)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

// GetSession returns nil for an unknown token.
func (s *Store) GetSession(ctx context.Context, tokenHash string) (*Session, error) {
	var se Session
	err := s.db.QueryRowContext(ctx, `
		SELECT token_hash, COALESCE(user_id, ''), COALESCE(bound_profile_id, ''), via, created_at, last_seen_at, device FROM sessions WHERE token_hash = ?`,
		tokenHash).Scan(&se.TokenHash, &se.UserID, &se.BoundProfileID, &se.Via, &se.CreatedAt, &se.LastSeen, &se.Device)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &se, nil
}

// SetSessionUser sets (or with "" clears) the profile a session uses.
func (s *Store) SetSessionUser(ctx context.Context, tokenHash, userID string) error {
	var uid any
	if userID != "" {
		uid = userID
	}
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET user_id = ? WHERE token_hash = ? AND (bound_profile_id IS NULL OR ? = 1)`, uid, tokenHash, boolInt(userID == ""))
	return err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// DeletePasswordSessions signs out every browser that signed in with the password (e.g. after it
// changes), except the given one.
func (s *Store) DeletePasswordSessions(ctx context.Context, exceptTokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE via = 'password' AND token_hash <> ?`, exceptTokenHash)
	return err
}

// DeleteStaleSessions removes sessions unused since before.
func (s *Store) DeleteStaleSessions(ctx context.Context, before int64) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE last_seen_at < ?`, before)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// UserPrefs returns a profile's preferences JSON ("{}" when none are set).
func (s *Store) UserPrefs(ctx context.Context, userID string) (string, error) {
	var p string
	err := s.db.QueryRowContext(ctx, `SELECT prefs FROM users WHERE id = ?`, userID).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "{}", nil
	}
	return p, err
}

// SetUserPrefs replaces a profile's preferences JSON.
func (s *Store) SetUserPrefs(ctx context.Context, userID, prefs string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET prefs = ? WHERE id = ?`, prefs, userID)
	return err
}

// UpdateUserPrefs reads, transforms and saves one profile's preferences in the writer
// transaction. The transform must do only bounded local validation/JSON work, never IO or
// another store call. Request bodies must be read before acquiring this transaction.
func (s *Store) UpdateUserPrefs(ctx context.Context, userID string, update func(string) (string, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	if err = tx.QueryRowContext(ctx, `SELECT prefs FROM users WHERE id = ?`, userID).Scan(&raw); err != nil {
		return err
	}
	next, err := update(raw)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET prefs = ? WHERE id = ?`, next, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetInvite makes a profile a friend with an invite link (its token's hash) that works until a time.
func (s *Store) SetInvite(ctx context.Context, userID, tokenHash string, expires int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET is_friend = 1, invite_hash = ?, invite_expires = ? WHERE id = ?`,
		tokenHash, expires, userID)
	return err
}

// UserByInvite finds the friend an invite link is for, or nil when it's unknown or has run out.
func (s *Store) UserByInvite(ctx context.Context, tokenHash string) (*User, error) {
	var u User
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users
		WHERE invite_hash = ? AND invite_hash <> '' AND invite_expires > ? AND is_friend = 1`, tokenHash, time.Now().Unix()), &u)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// AcceptInvite consumes the still-current invite, sets the password and ends prior sessions.
func (s *Store) AcceptInvite(ctx context.Context, userID, tokenHash, passwordHash string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, invite_hash = '', invite_expires = 0
		WHERE id = ? AND is_friend = 1 AND invite_hash = ? AND invite_expires > ?`,
		passwordHash, userID, tokenHash, time.Now().Unix())
	if err != nil {
		return false, err
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, deleteUserSessionsSQL, userID, userID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// FriendByName finds a friend by name (any case), or nil.
func (s *Store) FriendByName(ctx context.Context, name string) (*User, error) {
	var u User
	err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE name = ? COLLATE NOCASE AND is_friend = 1`, name), &u)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

const deleteUserSessionsSQL = `DELETE FROM sessions WHERE user_id = ? OR bound_profile_id = ?`

// DeleteUserSessions signs a profile out everywhere.
func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, deleteUserSessionsSQL, userID, userID)
	return err
}

// SetSessionDevice names the app a session belongs to.
func (s *Store) SetSessionDevice(ctx context.Context, tokenHash, device string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET device = ? WHERE token_hash = ?`, device, tokenHash)
	return err
}

// SessionInfo is a signed-in browser or app, for Settings > Devices.
type SessionInfo struct {
	IsTool    bool   `json:"is_tool"`
	TokenHash string `json:"id"`
	Device    string `json:"device,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	Via       string `json:"via"`
	UserID    string `json:"profile_id,omitempty"`
	UserName  string `json:"profile,omitempty"`
	CreatedAt int64  `json:"created_at"`
	LastSeen  int64  `json:"last_seen_at"`
}

// ListSessions lists every signed-in browser and app, most recently used first.
func (s *Store) ListSessions(ctx context.Context) ([]SessionInfo, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT se.token_hash, se.device, se.user_agent, se.via, COALESCE(se.bound_profile_id, se.user_id, ''), COALESCE(u.name, ''), se.created_at, se.last_seen_at, se.is_tool
		FROM sessions se LEFT JOIN users u ON u.id = COALESCE(se.bound_profile_id, se.user_id)
		ORDER BY se.last_seen_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionInfo
	for rows.Next() {
		var si SessionInfo
		if err := rows.Scan(&si.TokenHash, &si.Device, &si.UserAgent, &si.Via, &si.UserID, &si.UserName, &si.CreatedAt, &si.LastSeen, &si.IsTool); err != nil {
			return nil, err
		}
		out = append(out, si)
	}
	return out, rows.Err()
}
