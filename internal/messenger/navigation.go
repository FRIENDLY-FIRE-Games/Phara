package messenger

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"phara/internal/platform"
)

const defaultText = "default-text"
const defaultVoice = "default-voice"
const maxChannelsPerAccount = 1000

var categoryIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type Category struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Collapsed  bool     `json:"collapsed"`
	ChannelIDs []string `json:"channelIds"`
}
type Preferences struct {
	Version     int64      `json:"version"`
	Categories  []Category `json:"categories"`
	DirectOrder []string   `json:"directOrder"`
}
type placement struct{ id, kind string }

func defaults() []Category {
	return []Category{{ID: defaultText, Name: "Каналы", ChannelIDs: []string{}}, {ID: defaultVoice, Name: "Голосовые", ChannelIDs: []string{}}}
}
func lockNavigation(ctx context.Context, tx pgx.Tx, account int64) (int64, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO messenger_navigation_preferences(account_id) VALUES($1) ON CONFLICT DO NOTHING`, account); err != nil {
		return 0, err
	}
	var version int64
	err := tx.QueryRow(ctx, `SELECT version FROM messenger_navigation_preferences WHERE account_id=$1 FOR UPDATE`, account).Scan(&version)
	return version, err
}
func bumpNavigation(ctx context.Context, tx pgx.Tx, account int64) error {
	// A membership transaction owns the nav row before incrementing its version.
	// Concurrent preference writes cannot erase or conceal a newly joined channel.
	if _, err := lockNavigation(ctx, tx, account); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM messenger_channel_members m JOIN messenger_channels c ON c.id=m.channel_id WHERE m.account_id=$1 AND m.left_at IS NULL AND c.archived_at IS NULL`, account).Scan(&count); err != nil {
		return err
	}
	if count > maxChannelsPerAccount {
		return errChannelConflict
	}
	_, err := tx.Exec(ctx, `UPDATE messenger_navigation_preferences SET version=version+1 WHERE account_id=$1`, account)
	return err
}
func accessiblePlacements(ctx context.Context, tx pgx.Tx, account int64) ([]placement, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text,c.kind FROM messenger_channels c JOIN messenger_channel_members m ON m.channel_id=c.id AND m.account_id=$1 AND m.left_at IS NULL WHERE c.archived_at IS NULL ORDER BY c.created_at,c.id`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]placement, 0)
	for rows.Next() {
		var p placement
		if err = rows.Scan(&p.id, &p.kind); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Reconcile only the IDs supplied by the membership-filtered query. Never
// expose archived/revoked/foreign channels even if a stale preference row or
// a malicious client references them. Omitted newly joined channels return in
// their deterministic default group without overwriting user arrangements.
func reconcilePreferences(p Preferences, allowed []placement, strict bool) (Preferences, error) {
	byID := map[string]string{}
	for _, c := range allowed {
		byID[c.id] = c.kind
	}
	if p.Categories == nil {
		p.Categories = []Category{}
	}
	if p.DirectOrder == nil {
		p.DirectOrder = []string{}
	}
	if len(p.Categories) > 100 || len(p.DirectOrder) > maxChannelsPerAccount {
		return p, errChannelInput
	}
	catIDs := map[string]int{}
	placed := map[string]bool{}
	for i := range p.Categories {
		c := &p.Categories[i]
		c.Name = strings.TrimSpace(c.Name)
		if !categoryIDPattern.MatchString(c.ID) || !plainText(c.Name, 80, false) || len(c.ChannelIDs) > maxChannelsPerAccount {
			return p, errChannelInput
		}
		if _, ok := catIDs[c.ID]; ok {
			return p, errChannelInput
		}
		catIDs[c.ID] = i
		filtered := make([]string, 0, len(c.ChannelIDs))
		for _, id := range c.ChannelIDs {
			kind, ok := byID[id]
			if !platform.ValidID(id) || !ok || kind == "direct" || placed[id] {
				if strict {
					return p, errChannelInput
				}
				continue
			}
			placed[id] = true
			filtered = append(filtered, id)
		}
		c.ChannelIDs = filtered
	}
	for _, c := range defaults() {
		if _, ok := catIDs[c.ID]; !ok {
			catIDs[c.ID] = len(p.Categories)
			p.Categories = append(p.Categories, c)
		}
	}
	if len(p.Categories) > 100 {
		return p, errChannelInput
	}
	direct := make([]string, 0, len(p.DirectOrder))
	for _, id := range p.DirectOrder {
		if !platform.ValidID(id) || byID[id] != "direct" || placed[id] {
			if strict {
				return p, errChannelInput
			}
			continue
		}
		placed[id] = true
		direct = append(direct, id)
	}
	p.DirectOrder = direct
	for _, c := range allowed {
		if placed[c.id] {
			continue
		}
		placed[c.id] = true
		if c.kind == "direct" {
			p.DirectOrder = append(p.DirectOrder, c.id)
		} else {
			group := defaultText
			if c.kind == "voice" {
				group = defaultVoice
			}
			i := catIDs[group]
			p.Categories[i].ChannelIDs = append(p.Categories[i].ChannelIDs, c.id)
		}
	}
	return p, nil
}
func readPreferences(ctx context.Context, tx pgx.Tx, account, version int64) (Preferences, error) {
	result := Preferences{Version: version, Categories: []Category{}, DirectOrder: []string{}}
	rows, err := tx.Query(ctx, `SELECT id,name,collapsed FROM messenger_categories WHERE account_id=$1 ORDER BY position`, account)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		c := Category{ChannelIDs: []string{}}
		if err = rows.Scan(&c.ID, &c.Name, &c.Collapsed); err != nil {
			rows.Close()
			return result, err
		}
		result.Categories = append(result.Categories, c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	index := map[string]int{}
	for i, c := range result.Categories {
		index[c.ID] = i
	}
	rows, err = tx.Query(ctx, `SELECT category_id,channel_id::text FROM messenger_category_items WHERE account_id=$1 ORDER BY category_id,position`, account)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var category, id string
		if err = rows.Scan(&category, &id); err != nil {
			rows.Close()
			return result, err
		}
		if i, ok := index[category]; ok {
			result.Categories[i].ChannelIDs = append(result.Categories[i].ChannelIDs, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	rows, err = tx.Query(ctx, `SELECT channel_id::text FROM messenger_direct_preferences WHERE account_id=$1 ORDER BY position`, account)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return result, err
		}
		result.DirectOrder = append(result.DirectOrder, id)
	}
	return result, rows.Err()
}
func (s Store) Navigation(ctx context.Context, account int64) (Preferences, error) {
	var out Preferences
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		v, e := lockNavigation(ctx, tx, account)
		if e != nil {
			return e
		}
		out, e = readPreferences(ctx, tx, account, v)
		if e != nil {
			return e
		}
		allowed, e := accessiblePlacements(ctx, tx, account)
		if e != nil {
			return e
		}
		out, e = reconcilePreferences(out, allowed, false)
		return e
	})
	return out, err
}
func (s Store) PutNavigation(ctx context.Context, account int64, in Preferences) (Preferences, error) {
	var out Preferences
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		version, e := lockNavigation(ctx, tx, account)
		if e != nil {
			return e
		}
		if in.Version != version {
			return errChannelConflict
		}
		allowed, e := accessiblePlacements(ctx, tx, account)
		if e != nil {
			return e
		}
		out, e = reconcilePreferences(in, allowed, true)
		if e != nil {
			return e
		}
		// Replace only this account's layout; channel membership is never mutated.
		if _, e = tx.Exec(ctx, `DELETE FROM messenger_categories WHERE account_id=$1`, account); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `DELETE FROM messenger_direct_preferences WHERE account_id=$1`, account); e != nil {
			return e
		}
		categoryRows := make([][]any, 0, len(out.Categories))
		itemRows := make([][]any, 0)
		directRows := make([][]any, 0, len(out.DirectOrder))
		for i, c := range out.Categories {
			categoryRows = append(categoryRows, []any{account, c.ID, c.Name, c.Collapsed, i})
			for j, id := range c.ChannelIDs {
				var uuid pgtype.UUID
				if e = uuid.Scan(id); e != nil {
					return errChannelInput
				}
				itemRows = append(itemRows, []any{account, c.ID, uuid, j})
			}
		}
		for i, id := range out.DirectOrder {
			var uuid pgtype.UUID
			if e = uuid.Scan(id); e != nil {
				return errChannelInput
			}
			directRows = append(directRows, []any{account, uuid, i})
		}
		for _, batch := range []struct {
			table   string
			columns []string
			rows    [][]any
		}{
			{"messenger_categories", []string{"account_id", "id", "name", "collapsed", "position"}, categoryRows},
			{"messenger_category_items", []string{"account_id", "category_id", "channel_id", "position"}, itemRows},
			{"messenger_direct_preferences", []string{"account_id", "channel_id", "position"}, directRows},
		} {
			if len(batch.rows) > 0 {
				if _, e = tx.CopyFrom(ctx, pgx.Identifier{batch.table}, batch.columns, pgx.CopyFromRows(batch.rows)); e != nil {
					return e
				}
			}
		}
		return tx.QueryRow(ctx, `UPDATE messenger_navigation_preferences SET version=version+1 WHERE account_id=$1 RETURNING version`, account).Scan(&out.Version)
	})
	return out, err
}
