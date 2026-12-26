package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxAttempts = 12

type Outbox struct{ DB *pgxpool.Pool }
type Delivery struct {
	Event    Event
	LeaseID  string
	Attempts int
}

func (o Outbox) Claim(ctx context.Context) (Delivery, bool, error) {
	var d Delivery
	d.Event.Version = 1
	d.Event.Source = "identity"
	d.Event.Audience = "messenger"
	err := o.DB.QueryRow(ctx, `WITH exhausted AS (
    UPDATE phara_platform_outbox SET lease_id=NULL,lease_until=NULL,dead_at=clock_timestamp()
    WHERE delivered_at IS NULL AND dead_at IS NULL AND attempts >= $1 AND (lease_until IS NULL OR lease_until<=clock_timestamp()) RETURNING event_id
 ),candidate AS (
    SELECT event_id FROM phara_platform_outbox
    WHERE delivered_at IS NULL AND dead_at IS NULL AND attempts < $1 AND next_attempt_at <= clock_timestamp() AND (lease_until IS NULL OR lease_until <= clock_timestamp())
    ORDER BY next_attempt_at,event_id FOR UPDATE SKIP LOCKED LIMIT 1
 )
 UPDATE phara_platform_outbox o SET lease_id=gen_random_uuid(),lease_until=clock_timestamp()+interval '30 seconds',attempts=attempts+1
 FROM candidate c WHERE o.event_id=c.event_id
 RETURNING o.event_id::text,o.server_scope::text,o.event_type,o.aggregate_id,o.aggregate_version,o.occurred_at,o.payload,o.lease_id::text,o.attempts`, maxAttempts).
		Scan(&d.Event.EventID, &d.Event.ServerScope, &d.Event.Type, &d.Event.AggregateID, &d.Event.AggregateVersion, &d.Event.OccurredAt, &d.Event.Payload, &d.LeaseID, &d.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	d.Event.OccurredAt = d.Event.OccurredAt.UTC()
	return d, err == nil, err
}

func retryDelay(attempts int) time.Duration {
	exponent := min(max(attempts-1, 0), 10)
	base := time.Duration(1<<exponent) * time.Second
	return base + time.Duration(rand.Int64N(int64(base/2)+1))
}

func (o Outbox) finish(ctx context.Context, d Delivery, success, permanent bool) error {
	dead := !success && (permanent || d.Attempts >= maxAttempts)
	_, err := o.DB.Exec(ctx, `UPDATE phara_platform_outbox SET lease_id=NULL,lease_until=NULL,
 delivered_at=CASE WHEN $3::boolean THEN clock_timestamp() ELSE NULL END,
 dead_at=CASE WHEN $4::boolean THEN clock_timestamp() ELSE NULL END,
 next_attempt_at=clock_timestamp()+make_interval(secs=>$5)
 WHERE event_id=$1::uuid AND lease_id=$2::uuid AND delivered_at IS NULL AND dead_at IS NULL`,
		d.Event.EventID, d.LeaseID, success, dead, retryDelay(d.Attempts).Seconds())
	return err
}
func (o Outbox) Replay(ctx context.Context, eventID string) (bool, error) {
	if !ValidID(eventID) {
		return false, ErrEvent
	}
	tag, err := o.DB.Exec(ctx, `UPDATE phara_platform_outbox SET dead_at=NULL,attempts=0,next_attempt_at=clock_timestamp()
 WHERE event_id=$1::uuid AND dead_at IS NOT NULL AND delivered_at IS NULL AND lease_id IS NULL`, eventID)
	return err == nil && tag.RowsAffected() == 1, err
}

type OutboxStats struct {
	Pending              int64 `json:"pending"`
	Dead                 int64 `json:"dead"`
	Delivered            int64 `json:"delivered"`
	OldestPendingSeconds int64 `json:"oldestPendingSeconds"`
}

func (o Outbox) Stats(ctx context.Context) (OutboxStats, error) {
	var stats OutboxStats
	err := o.DB.QueryRow(ctx, `SELECT count(*) FILTER(WHERE delivered_at IS NULL AND dead_at IS NULL),count(*) FILTER(WHERE dead_at IS NOT NULL),
 count(*) FILTER(WHERE delivered_at IS NOT NULL),
 COALESCE(GREATEST(0,EXTRACT(EPOCH FROM clock_timestamp()-MIN(occurred_at) FILTER(WHERE delivered_at IS NULL AND dead_at IS NULL))::bigint),0)
 FROM phara_platform_outbox`).Scan(&stats.Pending, &stats.Dead, &stats.Delivered, &stats.OldestPendingSeconds)
	return stats, err
}

type Sender struct {
	outbox   Outbox
	endpoint string
	key      WebhookKey
	client   *http.Client
	scope    string
}

func NewSender(outbox Outbox, origin, scope string, key WebhookKey) (*Sender, error) {
	endpoint, err := InternalEndpoint(origin, "messenger", "/internal/webhooks/v1/events")
	if err != nil {
		return nil, err
	}
	if !ValidID(scope) || !ValidKeyID(key.ID) || len(key.Secret) != 32 {
		return nil, ErrEvent
	}
	return &Sender{outbox: outbox, endpoint: endpoint, key: key, client: InternalClient(5 * time.Second), scope: scope}, nil
}

func (s *Sender) SendOne(ctx context.Context, now time.Time) (bool, error) {
	d, ok, err := s.outbox.Claim(ctx)
	if err != nil || !ok {
		return ok, err
	}
	var success, permanent bool
	if !d.Event.Valid(s.scope, now) {
		permanent = true
	} else {
		body, marshalErr := json.Marshal(d.Event)
		if marshalErr != nil {
			permanent = true
		} else {
			header, signErr := s.key.Sign(body, now)
			if signErr != nil {
				permanent = true
			} else {
				req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
				if reqErr != nil {
					permanent = true
				} else {
					req.Header = header
					if response, sendErr := s.client.Do(req); sendErr == nil {
						_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
						response.Body.Close()
						success = response.StatusCode >= 200 && response.StatusCode < 300
						permanent = response.StatusCode >= 300 && response.StatusCode < 500 && response.StatusCode != http.StatusTooManyRequests && response.StatusCode != http.StatusRequestTimeout
					}
				}
			}
		}
	}
	// The lease remains recoverable if this process stops between delivery and commit.
	return true, s.outbox.finish(ctx, d, success, permanent)
}

func (s *Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		for i := 0; i < 32 && ctx.Err() == nil; i++ {
			ok, err := s.SendOne(ctx, time.Now())
			if err != nil {
				log.Print("platform webhook worker retrying after database error")
				break
			}
			if !ok {
				break
			}
		}
	}
}
