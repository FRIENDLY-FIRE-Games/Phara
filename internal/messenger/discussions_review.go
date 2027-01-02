package messenger

// Discussions runtime. Private flag is admitted exclusively by the explicit
// default-off startup guard or exact isolated tests, never by migration.
import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const discussionsReviewCapability = "discussions-review-v1"
const discussionPageSize = 50
const discussionMaxOffset = 5000

type DiscussionPreview struct {
	ChannelID string `json:"channelId"`
	RootID string `json:"rootId"`
	RootDeleted bool `json:"rootDeleted"`
	AuthorID int64 `json:"authorId,omitempty"`
	RootAt *time.Time `json:"rootAt,omitempty"`
	Text string `json:"text,omitempty"`
	ReplyCount int64 `json:"replyCount"`
	LastAt *time.Time `json:"lastAt,omitempty"`
	ParticipantIDs []int64 `json:"participantIds,omitempty"`
	Unread int64 `json:"unread"`
	ChannelVersion int64 `json:"channelVersion"`
	membershipID int64
}
type DiscussionPage struct {
	Rows []DiscussionPreview `json:"rows"`
	People []Person `json:"people"`
	More bool `json:"more"`
}

func discussionFollowTx(ctx context.Context, tx pgx.Tx, access messageAccess, account int64, channel, root string, follow bool) error {
	if follow {
		_, err := tx.Exec(ctx, `INSERT INTO messenger_discussion_follows(membership_id,channel_id,account_id,root_id) VALUES($1,$2::uuid,$3,$4::uuid) ON CONFLICT(membership_id,root_id) DO NOTHING`, access.MembershipID, channel, account, root)
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM messenger_discussion_follows WHERE membership_id=$1 AND channel_id=$2::uuid AND account_id=$3 AND root_id=$4::uuid`, access.MembershipID, channel, account, root)
	return err
}

func (s Store) setDiscussionFollow(ctx context.Context, cap platform.Capability, channel, root string, follow bool) error {
	if !s.discussionsReview || !cap.Has("messenger:access") || cap.ServerScope != s.Scope {
		return errChannelNotFound
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.ready(ctx, tx); err != nil { return err }
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, true)
		if err != nil { return err }
		if err = s.checkActionSession(ctx, tx, cap); err != nil { return err }
		m, err := actionVisible(ctx, tx, cap.Subject, channel, root, access, true)
		if err != nil { return err }
		if m.ThreadRootID != "" { return ErrMessageReference }
		return discussionFollowTx(ctx, tx, access, cap.Subject, channel, root, follow)
	})
}

// Unread is derived from the exact per-membership receipt multiranges, not an
// inferred channel watermark, and excludes own, hidden, deleted and prejoin
// replies. A deleted root is a neutral marker (no body, author or root time).
func (s Store) discussionPage(ctx context.Context, cap platform.Capability, unread bool, offset int) (DiscussionPage, error) {
	out := DiscussionPage{Rows: []DiscussionPreview{}, People: []Person{}}
	if !s.discussionsReview || !cap.Has("messenger:access") || cap.ServerScope != s.Scope || offset < 0 || offset > discussionMaxOffset { return out, errChannelInput }
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.ready(ctx, tx); err != nil { return err }
		if err := s.checkActionSession(ctx, tx, cap); err != nil { return err }
		// All currently followed channel memberships stay stable through this snapshot.
		// Order channel locks deterministically, identical channel lock discipline as history.
		locks, err := tx.Query(ctx, `SELECT c.id::text FROM messenger_channels c WHERE c.archived_at IS NULL AND EXISTS(
 SELECT 1 FROM messenger_discussion_follows f JOIN messenger_channel_members cm ON cm.id=f.membership_id AND cm.channel_id=f.channel_id AND cm.account_id=f.account_id AND cm.left_at IS NULL WHERE f.account_id=$1 AND f.channel_id=c.id) ORDER BY c.id FOR SHARE`, cap.Subject)
		if err != nil { return err }
		channels:=[]string{}
		for locks.Next() { var channel string; if err = locks.Scan(&channel); err != nil { locks.Close(); return err }; channels=append(channels,channel) }
		err = locks.Err(); locks.Close(); if err != nil { return err }
		rows, err := tx.Query(ctx, `SELECT f.channel_id::text,f.root_id::text,root.deleted_at IS NOT NULL,
 CASE WHEN root.deleted_at IS NULL THEN root.author_id ELSE 0 END,
 CASE WHEN root.deleted_at IS NULL THEN root.created_at END,
 CASE WHEN root.deleted_at IS NULL THEN left(root.plain_text,240) ELSE '' END,
 stats.reply_count,stats.last_at,stats.participants,stats.unread,c.version,cm.id
 FROM messenger_discussion_follows f
 JOIN messenger_channel_members cm ON cm.id=f.membership_id AND cm.channel_id=f.channel_id AND cm.account_id=f.account_id AND cm.left_at IS NULL
 JOIN messenger_channels c ON c.id=f.channel_id AND c.archived_at IS NULL
 JOIN messenger_messages root ON root.channel_id=f.channel_id AND root.id=f.root_id AND root.thread_root_id IS NULL
 LEFT JOIN messenger_receipt_checkpoints receipts ON receipts.membership_id=cm.id
 CROSS JOIN LATERAL (
  WITH visible AS MATERIALIZED (
   SELECT t.author_id,t.message_seq,t.created_at FROM messenger_messages t WHERE t.channel_id=f.channel_id AND t.thread_root_id=f.root_id AND t.deleted_at IS NULL
   AND (c.visibility<>'private' OR t.created_at>=cm.joined_at)
   AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=t.id AND h.account_id=f.account_id)
  )
  SELECT count(*) AS reply_count,max(created_at) AS last_at,
   ARRAY(SELECT author_id FROM visible GROUP BY author_id ORDER BY min(message_seq),author_id LIMIT 3) AS participants,
   count(*) FILTER(WHERE author_id<>f.account_id AND NOT COALESCE(receipts.read_ranges @> message_seq,false)) AS unread
  FROM visible
 ) stats
 WHERE f.account_id=$1 AND f.channel_id=ANY($5::uuid[]) AND (c.visibility<>'private' OR root.created_at>=cm.joined_at)
 AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=f.account_id)
 AND (NOT $2::boolean OR stats.unread>0)
 ORDER BY COALESCE(stats.last_at,f.followed_at) DESC,f.root_id DESC LIMIT $3 OFFSET $4`, cap.Subject, unread, discussionPageSize+1, offset, channels)
		if err != nil { return err }
		defer rows.Close()
		for rows.Next() {
			var item DiscussionPreview
			if err = rows.Scan(&item.ChannelID,&item.RootID,&item.RootDeleted,&item.AuthorID,&item.RootAt,&item.Text,&item.ReplyCount,&item.LastAt,&item.ParticipantIDs,&item.Unread,&item.ChannelVersion,&item.membershipID); err != nil { return err }
			if len(out.Rows)==discussionPageSize { out.More=true; break }
			out.Rows=append(out.Rows,item)
		}
		return rows.Err()
	})
	return out, err
}

func (s Server) registerDiscussionReview(mux *http.ServeMux) {
	if !s.Store.discussionsReview { return }
	const base="/api/messenger/v1"
	mux.HandleFunc("GET "+base+"/discussions", s.discussionsReviewList)
	mux.HandleFunc("PUT "+base+"/channels/{id}/threads/{root}/follow", s.discussionsReviewToggle)
	mux.HandleFunc("DELETE "+base+"/channels/{id}/threads/{root}/follow", s.discussionsReviewToggle)
}
func (s Server) discussionsReviewToggle(w http.ResponseWriter,r *http.Request) {
	cap,ok:=s.interactionRequest(w,r);if !ok{return}
	if r.URL.RawQuery!=""||r.URL.ForceQuery||r.ContentLength!=0 { messageError(w,ErrMessageReference);return }
	if err:=s.Store.setDiscussionFollow(r.Context(),cap,r.PathValue("id"),r.PathValue("root"),r.Method==http.MethodPut);err!=nil {messageError(w,err);return}
	response(w,http.StatusOK,map[string]bool{"followed":r.Method==http.MethodPut})
}
func (s Server) discussionsReviewList(w http.ResponseWriter,r *http.Request) {
	cap,ok:=s.interactionRequest(w,r);if !ok{return}
	q:=r.URL.Query()
	if len(q)!=2||len(q["unread"])!=1||len(q["offset"])!=1||(q.Get("unread")!="0"&&q.Get("unread")!="1") {messageError(w,ErrMessageCursor);return}
	offset,err:=strconv.Atoi(q.Get("offset"))
	if err!=nil||offset<0||offset>discussionMaxOffset||strconv.Itoa(offset)!=q.Get("offset") {messageError(w,ErrMessageCursor);return}
	unread:=q.Get("unread")=="1"
	page,err:=s.Store.discussionPage(r.Context(),cap,unread,offset)
	if err!=nil {messageError(w,err);return}
	ids:=[]int64{}
	for _,item:=range page.Rows{if item.AuthorID>0{ids=append(ids,item.AuthorID)};ids=append(ids,item.ParticipantIDs...)}
	people,err:=resolvePeople(r.Context(),s.channelIdentity(),r.Header.Get("X-Phara-Capability"),ids)
	if err!=nil{if errors.Is(err,errIdentityDenied){denied(w)}else{unavailable(w)};return}
	// The internal identity round trip may overlap a membership change. Recheck
	// session and exact current projection including membership IDs before returning.
	currentCap,ok:=s.channelRequest(w,r);if !ok{return}
	if currentCap.Subject!=cap.Subject||currentCap.SessionID!=cap.SessionID||currentCap.SessionEpoch!=cap.SessionEpoch{denied(w);return}
	current,err:=s.Store.discussionPage(r.Context(),currentCap,unread,offset)
	if err!=nil{messageError(w,err);return}
	if current.More!=page.More||!reflect.DeepEqual(current.Rows,page.Rows){messageError(w,ErrMessageConflict);return}
	seen:=map[int64]bool{}
	for _,id:=range ids{if p,exists:=people[id];exists&&p.AccountID==id&&!seen[id]{page.People=append(page.People,p);seen[id]=true}}
	s.writeDiscussionPage(w,r,currentCap,unread,offset,page)
}
