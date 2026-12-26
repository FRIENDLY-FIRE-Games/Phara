package messenger

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

type Snapshot struct {
	AggregateID string
	Version     int64
	EventType   string
	Payload     json.RawMessage
}
type SnapshotReader interface {
	Snapshot(context.Context, string) (Snapshot, error)
}

// Fetch only the exact stable aggregate requested by the durable inbox. The
// authoritative version may advance past undelivered events. Stage B stores
// minimal invalidation markers, not copies of people's profiles or media.
func (i *RemoteIdentity) Snapshot(ctx context.Context, aggregate string) (Snapshot, error) {
	var result Snapshot
	path, err := platform.SnapshotPath(aggregate)
	if err != nil {
		return result, err
	}
	endpoint, err := platform.InternalEndpoint(i.origin, "platform", path)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+i.secret)
	response, err := i.client.Do(req)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result, errors.New("identity snapshot unavailable")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, platform.MaxEventBytes+1))
	if err != nil || len(body) > platform.MaxEventBytes {
		return result, platform.ErrEvent
	}
	decode := func(target any) bool {
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.DisallowUnknownFields()
		return dec.Decode(target) == nil && dec.Decode(new(any)) == io.EOF
	}
	kind, id, _ := strings.Cut(aggregate, ":")
	result.AggregateID = aggregate
	switch kind {
	case "account":
		var value struct {
			AccountID      int64  `json:"accountId"`
			Version        int64  `json:"version"`
			Active         bool   `json:"active"`
			DisplayName    string `json:"displayName,omitempty"`
			Handle         string `json:"handle,omitempty"`
			AvatarRevision int64  `json:"avatarRevision,omitempty"`
		}
		if !decode(&value) || strconv.FormatInt(value.AccountID, 10) != id || value.Version < 0 {
			return Snapshot{}, platform.ErrEvent
		}
		result.Version = value.Version
		result.EventType = "identity.profile.updated"
		if !value.Active {
			result.EventType = "identity.account.disabled"
		}
		result.Payload, _ = json.Marshal(platform.AccountPayload{AccountID: value.AccountID})
	case "team":
		var value struct {
			TeamID  int64 `json:"teamId"`
			Version int64 `json:"version"`
			Exists  bool  `json:"exists"`
		}
		if !decode(&value) || strconv.FormatInt(value.TeamID, 10) != id || value.Version < 0 {
			return Snapshot{}, platform.ErrEvent
		}
		result.Version = value.Version
		result.EventType = "identity.team.updated"
		result.Payload, _ = json.Marshal(platform.TeamPayload{TeamID: value.TeamID})
	case "emoji":
		var value struct {
			EmojiID  string `json:"emojiId"`
			Version  int64  `json:"version"`
			Exists   bool   `json:"exists"`
			Archived bool   `json:"archived"`
			Name     string `json:"name,omitempty"`
		}
		if !decode(&value) || value.EmojiID != id || value.Version < 0 {
			return Snapshot{}, platform.ErrEvent
		}
		result.Version = value.Version
		result.EventType = "platform.emoji.updated"
		result.Payload, _ = json.Marshal(platform.EmojiPayload{EmojiID: value.EmojiID})
	default:
		return Snapshot{}, platform.ErrEvent
	}
	return result, nil
}

// A gap never blocks webhook acknowledgement. The committed pending marker
// survives process restarts, and a later authoritative snapshot reconciles it.
// Concurrent/out-of-order results cannot regress or erase a newer projection.
func (s Store) ReconcileOne(ctx context.Context, identity SnapshotReader) (bool, error) {
	var aggregate string
	var revision int64
	var attempts int
	err := s.DB.QueryRow(ctx, `SELECT aggregate_id,aggregate_version,snapshot_attempts FROM messenger_identity_projection
 WHERE needs_snapshot AND next_snapshot_at<=clock_timestamp() ORDER BY next_snapshot_at,aggregate_id LIMIT 1`).Scan(&aggregate, &revision, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if identity == nil {
		return true, errors.New("identity snapshot reader unavailable")
	}
	snapshot, err := identity.Snapshot(ctx, aggregate)
	if err != nil || snapshot.AggregateID != aggregate || snapshot.Version < revision || !(platform.Event{EventID: platform.RandomID(), Version: 1, Source: "identity", Audience: "messenger", ServerScope: s.Scope, Type: snapshot.EventType, AggregateID: snapshot.AggregateID, AggregateVersion: snapshot.Version, OccurredAt: time.Now(), Payload: snapshot.Payload}).Valid(s.Scope, time.Now()) {
		seconds := float64(int64(1) << min(attempts, 8))
		_, updateErr := s.DB.Exec(ctx, `UPDATE messenger_identity_projection SET snapshot_attempts=LEAST(snapshot_attempts+1,8),next_snapshot_at=clock_timestamp()+make_interval(secs=>$3)
  WHERE aggregate_id=$1 AND aggregate_version=$2 AND needs_snapshot`, aggregate, revision, seconds)
		return true, updateErr
	}
	_, err = s.DB.Exec(ctx, `UPDATE messenger_identity_projection SET aggregate_version=$2,event_type=$3,payload=$4,updated_at=clock_timestamp(),needs_snapshot=false,snapshot_attempts=0
 WHERE aggregate_id=$1 AND aggregate_version<=$2 AND needs_snapshot`, aggregate, snapshot.Version, snapshot.EventType, snapshot.Payload)
	return true, err
}
func (s Store) RunReconcile(ctx context.Context, identity SnapshotReader) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		for i := 0; i < 16 && ctx.Err() == nil; i++ {
			processed, err := s.ReconcileOne(ctx, identity)
			if err != nil {
				log.Print("messenger snapshot reconciliation deferred")
				break
			}
			if !processed {
				break
			}
		}
	}
}
