//go:build phara_presence_managed_fixture

package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

// Synthetic fixed human only, actual owner session and existing signing
// authority. Reissues a short ticket from the same current persisted
// session across container recreations, no real account or data.
func IssuePresenceManagedFixtureTicket(ctx context.Context, db *pgxpool.Pool) (string, error) {
	if !platform.PresenceManagedFixtureApproved("owner") {
		return "", errors.New("not disposable presence fixture")
	}
	const email = "presence-managed-fixture@fixture.invalid"
	var id int64
	e := db.QueryRow(ctx, "SELECT id FROM phara_accounts WHERE email=$1", email).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if e := tx.QueryRow(ctx, "INSERT INTO phara_accounts(email,activated_at) VALUES($1,clock_timestamp()) RETURNING id", email).Scan(&id); e != nil {
				return e
			}
			_, digest := newToken()
			return createSession(ctx, tx, id, digest, time.Now(), false, sessionLifetime)
		})
	}
	if e != nil {
		return "", e
	}
	var scope string
	var cap platform.Capability
	var expiry time.Time
	e = db.QueryRow(ctx, "SELECT p.server_scope::text,s.platform_session_id::text,s.platform_session_epoch,s.expires_at FROM phara_platform_config p CROSS JOIN phara_web_sessions s WHERE p.singleton AND s.account_id=$1 AND s.expires_at>now()", id).Scan(&scope, &cap.SessionID, &cap.SessionEpoch, &expiry)
	if e != nil {
		return "", e
	}
	cap.Subject = id
	cap.Permissions = []string{"messenger:access"}
	signer, e := platform.SigningKey()
	if e != nil {
		return "", e
	}
	return signer.Issue(cap, time.Now(), scope, expiry)
}
