package auth

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"time"
)

const ownCurrentSessionRoute = "/api/auth/personal/current-session"

type ownCurrentSessionMetadata struct {
	AccountID int64     `json:"accountId"`
	AsOf      time.Time `json:"asOf"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Require exactly the existing canonical actor binding. A route parameter,
// target account, session identifier or optional query is never accepted.
func ownCurrentSessionActor(headers []string) int64 {
	if len(headers) != 1 {
		return 0
	}
	id, err := strconv.ParseInt(headers[0], 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != headers[0] {
		return 0
	}
	return id
}

func ownCurrentSessionSnapshot(account int64, asOf, expiry time.Time) (ownCurrentSessionMetadata, bool) {
	if account <= 0 || asOf.IsZero() || expiry.IsZero() || !expiry.After(asOf) || expiry.Year() > 9999 || asOf.Year() > 9999 {
		return ownCurrentSessionMetadata{}, false
	}
	return ownCurrentSessionMetadata{AccountID: account, AsOf: asOf.UTC(), ExpiresAt: expiry.UTC()}, true
}

func (s *Service) ownCurrentSessionMetadata(w http.ResponseWriter, r *http.Request) {
	bound := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if bound == 0 {
		invalidCredentials(w)
		return
	}
	if r.URL.RawQuery != "" {
		respond(w, http.StatusBadRequest, map[string]string{"error": "session-metadata-query"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if account.ID != bound {
		invalidCredentials(w)
		return
	}
	// Only the already authenticated current cookie's existing hash is used
	// internally for the indexed row lookup; it is never returned, stored or
	// logged. Recheck the active account and exact current unexpired row at the
	// final read, so this is not a listing or a query for another session.
	var expiresAt time.Time
	now := s.now().UTC()
	err := s.db.QueryRow(ctx, `SELECT w.expires_at FROM phara_web_sessions w
 JOIN phara_accounts a ON a.id=w.account_id
 WHERE w.token_hash=$1 AND w.account_id=$2 AND w.expires_at>$3
 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`, hashToken(s.cookieToken(r, "phara_session")), account.ID, now).Scan(&expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		invalidCredentials(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	data, ok := ownCurrentSessionSnapshot(account.ID, s.now().UTC(), expiresAt)
	if !ok {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "session-metadata-unavailable"})
		return
	}
	respond(w, http.StatusOK, data)
}
