package messenger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"phara/internal/platform"
)

// Narrow internal façade only; the messenger database never queries platform
// account/workspace tables. Each people call carries a fresh capability.
type ChannelIdentity interface {
	People(context.Context, string, string, []int64) ([]Person, error)
	EmojiAvailable(context.Context, string) (bool, error)
}

var errIdentityDenied = errors.New("identity session denied")

func (i *RemoteIdentity) People(ctx context.Context, ticket, query string, ids []int64) ([]Person, error) {
	result := make([]Person, 0)
	if len(ids) > 50 {
		return nil, errChannelInput
	}
	endpoint, err := platform.InternalEndpoint(i.origin, "platform", "/internal/platform/people")
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(struct {
		Ticket     string  `json:"ticket"`
		Query      string  `json:"query"`
		AccountIDs []int64 `json:"accountIds,omitempty"`
	}{ticket, query, ids})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+i.secret)
	res, err := i.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return nil, errIdentityDenied
	}
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("identity people unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return nil, errors.New("invalid identity people response")
	}
	var reply struct {
		People []Person `json:"people"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&reply) != nil || dec.Decode(new(any)) != io.EOF || len(reply.People) > 50 {
		return nil, errors.New("invalid identity people response")
	}
	expected := map[int64]bool{}
	for _, id := range ids {
		expected[id] = true
	}
	seen := map[int64]bool{}
	for _, p := range reply.People {
		if p.AccountID <= 0 || seen[p.AccountID] || (len(ids) > 0 && !expected[p.AccountID]) || !plainText(p.DisplayName, 200, true) || !plainText(p.Handle, 100, true) || p.AvatarURL != "" {
			return nil, errors.New("invalid identity person")
		}
		seen[p.AccountID] = true
		result = append(result, p)
	}
	return result, nil
}
func (i *RemoteIdentity) EmojiAvailable(ctx context.Context, id string) (bool, error) {
	path, err := platform.SnapshotPath("emoji:" + id)
	if err != nil {
		return false, err
	}
	endpoint, err := platform.InternalEndpoint(i.origin, "platform", path)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+i.secret)
	res, err := i.client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, errors.New("identity emoji unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(raw) > 4096 {
		return false, errors.New("invalid identity emoji")
	}
	var reply struct {
		EmojiID  string `json:"emojiId"`
		Version  int64  `json:"version"`
		Exists   bool   `json:"exists"`
		Archived bool   `json:"archived"`
		Name     string `json:"name,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&reply) != nil || dec.Decode(new(any)) != io.EOF || reply.EmojiID != id || reply.Version < 0 {
		return false, errors.New("invalid identity emoji")
	}
	return reply.Exists && !reply.Archived, nil
}

var customChannelEmoji = regexp.MustCompile(`^:emoji:([A-Za-z0-9_-]{22}):$`)

const emojiComponent = `(?:[\p{So}\x{2600}-\x{27BF}\x{1F300}-\x{1FAFF}\x{203C}\x{2049}\x{2139}\x{2194}\x{25FB}-\x{25FE}\x{2934}\x{2935}\x{3030}\x{303D}]\x{FE0F}?[\x{1F3FB}-\x{1F3FF}]?)`

var channelEmoji = regexp.MustCompile(`^(?:\x{1F3F4}(?:\x{E0067}\x{E0062}\x{E0065}\x{E006E}\x{E0067}|\x{E0067}\x{E0062}\x{E0073}\x{E0063}\x{E0074}|\x{E0067}\x{E0062}\x{E0077}\x{E006C}\x{E0073})\x{E007F}|[\x{1F1E6}-\x{1F1FF}]{2}|[0-9#*]\x{FE0F}?\x{20E3}|` + emojiComponent + `(?:\x{200D}` + emojiComponent + `)*)$`)

func validateChannelEmoji(ctx context.Context, identity ChannelIdentity, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if m := customChannelEmoji.FindStringSubmatch(value); len(m) == 2 {
		if identity == nil {
			return errors.New("identity unavailable")
		}
		ok, err := identity.EmojiAvailable(ctx, m[1])
		if err != nil {
			return err
		}
		if !ok {
			return errChannelInput
		}
		return nil
	}
	if utf8.RuneCountInString(value) > 32 || !channelEmoji.MatchString(value) {
		return errChannelInput
	}
	return nil
}
func resolvePeople(ctx context.Context, identity ChannelIdentity, ticket string, ids []int64) (map[int64]Person, error) {
	result := map[int64]Person{}
	if len(ids) == 0 {
		return result, nil
	}
	if identity == nil {
		return nil, errors.New("identity unavailable")
	}
	seen := map[int64]bool{}
	unique := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	for start := 0; start < len(unique); start += 50 {
		end := min(start+50, len(unique))
		people, err := identity.People(ctx, ticket, "", unique[start:end])
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			result[p.AccountID] = p
		}
	}
	return result, nil
}
