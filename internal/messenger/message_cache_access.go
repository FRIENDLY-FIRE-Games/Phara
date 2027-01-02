package messenger

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

// A current access receipt is only a comparison value for a client disk
// namespace. It never authorizes a request, and is not a cache grant offline.
func messageCacheMembershipProof(key []byte, cap platform.Capability, channel string, access messageAccess) string {
	if len(key) != 32 || cap.Subject <= 0 || cap.SessionEpoch <= 0 || access.MembershipID <= 0 ||
		!platform.ValidID(cap.ServerScope) || !platform.ValidID(cap.SessionID) || !platform.ValidID(channel) {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	payload, _ := json.Marshal([]any{"messenger-cache-membership-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, channel, access.MembershipID, access.Visibility})
	mac.Write(payload)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func messageCacheIDs(q url.Values) ([]string, bool) {
	if len(q) == 0 {
		return nil, true
	}
	if len(q) != 1 || len(q["ids"]) != 1 {
		return nil, false
	}
	ids := strings.Split(q.Get("ids"), ",")
	return ids, validMessageIDs(ids)
}

func (s Store) cacheAccessMembership(ctx context.Context, cap platform.Capability, channel string) (messageAccess, error) {
	var access messageAccess
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		var err error
		access, err = messageChannelAccess(ctx, tx, cap.Subject, channel, false)
		if err != nil {
			return err
		}
		return s.checkActionSession(ctx, tx, cap)
	})
	return access, err
}

type messageCacheAccessResponse struct {
	AccountID       int64           `json:"accountId"`
	ServerScope     string          `json:"serverScope"`
	ChannelID       string          `json:"channelId"`
	MembershipProof string          `json:"membershipProof"`
	Statuses        []MessageStatus `json:"statuses"`
}

// Refreshes only authorization and compact metadata for cached rows. Whole
// message bodies are never sent. Current ACL, per-viewer hiding and private
// membership interval are checked by the existing receipt status query.
func (s Server) messageCacheAccess(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	ids, ok := messageCacheIDs(query)
	if queryErr != nil || !ok {
		channelError(w, errChannelInput)
		return
	}
	channel := r.PathValue("id")
	access, err := s.Store.cacheAccessMembership(r.Context(), cap, channel)
	if err != nil {
		channelError(w, err)
		return
	}
	proof := messageCacheMembershipProof(s.ReceiptKey, cap, channel, access)
	if proof == "" {
		unavailable(w)
		return
	}
	statuses := []MessageStatus{}
	if len(ids) != 0 {
		var membership int64
		statuses, membership, err = s.Store.ReceiptStatus(r.Context(), cap.Subject, channel, ids, access.MembershipID)
		if err != nil {
			channelError(w, err)
			return
		}
		if membership != access.MembershipID {
			channelError(w, errChannelNotFound)
			return
		}
		for i := range statuses {
			row := &statuses[i]
			if row.authorID != cap.Subject {
				row.ReceiptToken = receiptToken(s.ReceiptKey, cap, membership, channel, row.MessageID, row.sequence)
				if row.ReceiptToken == "" {
					unavailable(w)
					return
				}
			}
		}
	}
	// Recheck after status retrieval. A leave/rejoin or identity revocation
	// concurrent with this request must not produce a usable old proof.
	final, err := s.Store.cacheAccessMembership(r.Context(), cap, channel)
	if err != nil {
		channelError(w, err)
		return
	}
	if !hmac.Equal([]byte(proof), []byte(messageCacheMembershipProof(s.ReceiptKey, cap, channel, final))) {
		channelError(w, errChannelNotFound)
		return
	}
	response(w, http.StatusOK, messageCacheAccessResponse{cap.Subject, cap.ServerScope, channel, proof, statuses})
}
