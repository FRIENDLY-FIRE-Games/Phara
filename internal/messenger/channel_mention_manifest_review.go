package messenger

// Review-only manifest. The ordinary constructor still requires compiled pins
// and approved numbered schema. The separate transaction helper is callable by
// the disposable fixture, never an authorization or current-DB self-pin.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

var mentionMessengerReviewRelations = [...]string{
	"messenger_channel_mention_review_dispatch",
	"messenger_channel_mention_review_intent",
	"messenger_channel_mention_review_rate",
	"messenger_draft_quiet_fence_context",
	"messenger_draft_quiet_fence_expected",
	"messenger_draft_quiet_fence_inbox",
	"messenger_draft_quiet_fence_nonces",
	"messenger_draft_quiet_fence_recipient",
	"messenger_draft_quiet_receiver_leases",
	"messenger_draft_quiet_writer_claims",
}

type mentionSchemaRelationReview struct{ Name, Shape string }

func (s Store) mentionRuntimeManifestReview(ctx context.Context, expected int) (string, error) {
	if expected <= 9 || expected != schemaVersion || s.DB == nil || !platform.ValidID(s.Scope) {
		return "", errMentionReviewOwnerOracleRequired
	}
	tx, e := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	digest, e := s.mentionManifestInTxReview(ctx, tx, expected)
	if e != nil {
		return "", e
	}
	if e = tx.Commit(ctx); e != nil {
		return "", e
	}
	return digest, nil
}

func (s Store) mentionManifestInTxReview(ctx context.Context, tx pgx.Tx, expected int) (string, error) {
	// Pin catalog lookup and expression rendering to a fixed search path. All
	// baseline tables below are explicitly public. No caller-supplied identifiers.
	if expected < 9 || !platform.ValidID(s.Scope) {
		return "", errMentionReviewOwnerOracleRequired
	}
	if _, e := tx.Exec(ctx, "SET LOCAL search_path=pg_catalog,public"); e != nil {
		return "", e
	}
	var valid bool
	if e := tx.QueryRow(ctx, `SELECT (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,$1::integer)) FROM public.messenger_schema_migrations) AND EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=$2::uuid)`, expected, s.Scope).Scan(&valid); e != nil || !valid {
		return "", errMentionReviewOwnerOracleRequired
	}
	// Default ACL can create future non-owner grants even if the existing tables
	// happen to be private; reject those grants for this exact owner and schema.
	if e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=(SELECT oid FROM pg_roles WHERE rolname=current_user) AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))`).Scan(&valid); e != nil || !valid {
		return "", errMentionReviewOwnerOracleRequired
	}
	// Reject unexpected private objects and membership-based owner authority too.
	if e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND (starts_with(c.relname,'messenger_channel_mention_review_') OR starts_with(c.relname,'messenger_draft_quiet_')) AND c.relkind NOT IN ('i','I','t') AND NOT(c.relname=ANY($1::text[]))) AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND (starts_with(p.proname,'messenger_channel_mention_review_') OR starts_with(p.proname,'messenger_draft_quiet_')))`, mentionMessengerReviewRelations[:]).Scan(&valid); e != nil || !valid {
		return "", errMentionReviewOwnerOracleRequired
	}
	relations := make([]mentionSchemaRelationReview, 0, len(mentionMessengerReviewRelations))
	for _, name := range mentionMessengerReviewRelations {
		var private bool
		var shape string
		e := tx.QueryRow(ctx, `SELECT c.relpersistence='p' AND c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user) AND NOT c.relispartition AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity AND NOT EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=c.oid OR h.inhparent=c.oid) AND NOT EXISTS(SELECT 1 FROM aclexplode(COALESCE(c.relacl,acldefault('r',c.relowner))) a WHERE a.grantee<>c.relowner OR a.grantor<>c.relowner) AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) AND NOT EXISTS(SELECT 1 FROM pg_roles candidate_role WHERE candidate_role.rolcanlogin AND NOT candidate_role.rolsuper AND candidate_role.oid<>c.relowner AND (pg_has_role(candidate_role.oid,c.relowner,'MEMBER') OR has_table_privilege(candidate_role.oid,c.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(candidate_role.oid,c.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) AND NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal) AND NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=c.oid AND t.tgisinternal AND t.tgenabled<>'O') AND NOT EXISTS(SELECT 1 FROM pg_rewrite w WHERE w.ev_class=c.oid) AND NOT EXISTS(SELECT 1 FROM pg_policy p WHERE p.polrelid=c.oid) AND EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND k.contype='p') AND NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND NOT k.convalidated) AND NOT EXISTS(SELECT 1 FROM pg_index i WHERE i.indrelid=c.oid AND (NOT i.indisvalid OR NOT i.indisready OR NOT i.indislive)),
 jsonb_build_object('persistence',c.relpersistence::text,'columns',(SELECT jsonb_agg(jsonb_build_array(a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,COALESCE(pg_get_expr(d.adbin,d.adrelid),''),a.attidentity::text,a.attgenerated::text) ORDER BY a.attnum) FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),'constraints',(SELECT jsonb_agg(jsonb_build_array(k.conname,pg_get_constraintdef(k.oid),k.convalidated,k.condeferrable,k.condeferred) ORDER BY k.conname) FROM pg_constraint k WHERE k.conrelid=c.oid),'indexes',(SELECT jsonb_agg(jsonb_build_array(pg_get_indexdef(i.indexrelid),i.indisvalid,i.indisready,i.indislive) ORDER BY i.indexrelid::regclass::text) FROM pg_index i WHERE i.indrelid=c.oid),'triggers',(SELECT COALESCE(jsonb_agg(jsonb_build_array(t.tgname,pg_get_triggerdef(t.oid),t.tgenabled::text) ORDER BY t.tgname),'[]'::jsonb) FROM pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal))::text
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=$1 AND c.relkind='r'`, name).Scan(&private, &shape)
		if e != nil || !private || shape == "" {
			return "", errMentionReviewOwnerOracleRequired
		}
		relations = append(relations, mentionSchemaRelationReview{Name: name, Shape: shape})
	}
	raw, e := json.Marshal(relations)
	if e != nil {
		return "", e
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}
