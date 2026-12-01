package store

import (
	"context"
	"time"
)

// CreateBoundSession assigns a device to one non-admin household profile. A PIN-protected
// profile starts locked. Inserting from the profile row makes both checks part of issuance.
func (s *Store) CreateBoundSession(ctx context.Context, tokenHash, profileID, userAgent, device string) (bool, error) {
	now := time.Now().Unix()
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, bound_profile_id, via, user_agent, created_at, last_seen_at, device)
		SELECT ?, CASE WHEN pin_hash = '' THEN id END, id, 'password', ?, ?, ?, ?
		FROM users WHERE id = ? AND is_admin = 0 AND is_friend = 0
	`, tokenHash, userAgent, now, now, device, profileID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

// UnlockBoundSession activates the assigned profile after the API verifies its PIN. Recheck
// the hash checked by the API so a concurrent PIN change cannot unlock with an obsolete PIN.
func (s *Store) UnlockBoundSession(ctx context.Context, tokenHash, profileID, verifiedPINHash string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE sessions SET user_id = bound_profile_id
		WHERE token_hash = ? AND bound_profile_id = ?
		AND EXISTS (SELECT 1 FROM users WHERE id = sessions.bound_profile_id
		    AND pin_hash = ? AND is_admin = 0 AND is_friend = 0)
	`, tokenHash, profileID, verifiedPINHash)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
