package auth

// Review-only complete owner manifest; separate from current hard-OFF
// constructor, never derives approved release hash from arbitrary live DB.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"time"
)

type ownerPresenceRelationReview struct{ Name, Persistence, Backup string }

// Stable sorted inventory of canonical unnumbered owner adapter, direct
// provider, app provider, effective mapping, and exact d5866e quiet tables.
// Volatile DATA excluded from pg_dump even though PostgreSQL unlogged tables
// may be dumped; schema/constraints retained. Durable replay state retained
// across ordinary restart; restore changes incarnation and retires old state.
var ownerPresenceReviewRelations = []ownerPresenceRelationReview{
	{"phara_draft_notification_quiet_policy", "p", "retain"}, {"phara_draft_notification_quiet_preferences", "p", "retain"},
	{"phara_draft_quiet_durable_permits", "p", "retain-terminal"}, {"phara_draft_quiet_fence_context", "p", "retain-reconcile"}, {"phara_draft_quiet_fence_outbox", "p", "retain-terminal"}, {"phara_draft_quiet_fence_receipt_nonces", "p", "retain-replay"}, {"phara_draft_quiet_fence_recipient", "p", "retain-reconcile"}, {"phara_draft_quiet_step_up_actions", "p", "retain-invalidate"},
	{"phara_presence_review_activity", "u", "exclude-data"}, {"phara_presence_review_app_presentations", "p", "retain-terminal"}, {"phara_presence_review_app_socket_bindings", "u", "exclude-data"}, {"phara_presence_review_catalog", "p", "retain"}, {"phara_presence_review_catalog_actions", "p", "retain-invalidate"}, {"phara_presence_review_channel_audience_nonces", "p", "retain-replay"}, {"phara_presence_review_checkpoint", "p", "retain-withhold"}, {"phara_presence_review_choices", "p", "retain"}, {"phara_presence_review_connection_handles", "u", "exclude-data"}, {"phara_presence_review_direct_budget", "p", "retain-replay"}, {"phara_presence_review_direct_requests", "p", "retain-replay"},
	{"phara_presence_review_effective_global", "p", "retain-reconcile"}, {"phara_presence_review_effective_permits", "p", "retain-terminal"}, {"phara_presence_review_effective_recipient", "p", "retain-reconcile"}, {"phara_presence_review_epoch", "p", "retain-reconcile"}, {"phara_presence_review_fences", "p", "retain-terminal"}, {"phara_presence_review_leases", "u", "exclude-data"}, {"phara_presence_review_notification_permits", "p", "retain-terminal"}, {"phara_presence_review_notification_policy", "p", "retain"}, {"phara_presence_review_notification_policy_actions", "p", "retain-invalidate"}, {"phara_presence_review_notification_pref_fences", "p", "retain-terminal"}, {"phara_presence_review_notification_preferences", "p", "retain"}, {"phara_presence_review_templates", "p", "retain"},
}

// Manifest is computed from a single exact catalog snapshot under pinned
// search_path. Query identifiers are fixed and relation names parameters;
// callers cannot supply arbitrary relation definitions or ready booleans.
func ownerPresenceManifestInTxReview(ctx context.Context, tx pgx.Tx, expected int, scope, owner string) (string, error) {
	if tx == nil || expected < 68 || !platform.ValidID(scope) || owner == "" {
		return "", errPresenceOwnerProductionReview
	}
	if _, e := tx.Exec(ctx, `SET LOCAL search_path=pg_catalog,public,pg_temp`); e != nil {
		return "", errPresenceOwnerProductionReview
	}
	var valid bool
	if e := tx.QueryRow(ctx, `SELECT current_user=$3 AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,$1::integer)) FROM public.phara_schema_migrations) AND EXISTS(SELECT 1 FROM public.phara_platform_config WHERE singleton AND server_scope=$2::uuid)`, expected, scope, owner).Scan(&valid); e != nil || !valid {
		return "", errPresenceOwnerProductionReview
	}
	if e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=(SELECT oid FROM pg_roles WHERE rolname=current_user) AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))`).Scan(&valid); e != nil || !valid {
		return "", errPresenceOwnerProductionReview
	}
	// Reject additional private relation or routine definitions, RLS/rules or
	// user triggers; baseline M068/rank functions and ACLs are separate and
	// untouched by this review. No source owner functions are required here.
	names := make([]string, 0, len(ownerPresenceReviewRelations))
	for _, r := range ownerPresenceReviewRelations {
		names = append(names, r.Name)
	}
	if e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND (starts_with(c.relname,'phara_presence_review_') OR starts_with(c.relname,'phara_draft_quiet_') OR starts_with(c.relname,'phara_draft_notification_quiet_')) AND c.relkind NOT IN ('i','I','t') AND NOT(c.relname=ANY($1::text[]))) AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND (starts_with(p.proname,'phara_presence_review_') OR starts_with(p.proname,'phara_draft_quiet_') OR starts_with(p.proname,'phara_draft_notification_quiet_')))`, names).Scan(&valid); e != nil || !valid {
		return "", errPresenceOwnerProductionReview
	}
	type manifestRow struct{ Name, Persistence, Backup, Shape string }
	rows := make([]manifestRow, 0, len(names))
	for _, r := range ownerPresenceReviewRelations {
		var shape string
		var private bool
		e := tx.QueryRow(ctx, `SELECT c.relpersistence::text=$2 AND c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user) AND c.oid=to_regclass('public.'||$1) AND c.oid=to_regclass($1) AND NOT c.relispartition AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity AND NOT EXISTS(SELECT 1 FROM pg_inherits h WHERE h.inhrelid=c.oid OR h.inhparent=c.oid) AND NOT EXISTS(SELECT 1 FROM aclexplode(COALESCE(c.relacl,acldefault('r',c.relowner))) a WHERE a.grantee<>c.relowner OR a.grantor<>c.relowner) AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL) AND NOT EXISTS(SELECT 1 FROM pg_roles candidate_role WHERE candidate_role.rolcanlogin AND NOT candidate_role.rolsuper AND candidate_role.oid<>c.relowner AND (pg_has_role(candidate_role.oid,c.relowner,'MEMBER') OR has_table_privilege(candidate_role.oid,c.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(candidate_role.oid,c.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) AND EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND k.contype='p') AND NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND NOT k.convalidated) AND NOT EXISTS(SELECT 1 FROM pg_index i WHERE i.indrelid=c.oid AND (NOT i.indisvalid OR NOT i.indisready OR NOT i.indislive)) AND NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal) AND NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgrelid=c.oid AND t.tgisinternal AND t.tgenabled<>'O') AND NOT EXISTS(SELECT 1 FROM pg_rewrite w WHERE w.ev_class=c.oid) AND NOT EXISTS(SELECT 1 FROM pg_policy p WHERE p.polrelid=c.oid),jsonb_build_object('columns',(SELECT jsonb_agg(jsonb_build_array(a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity::text,a.attgenerated::text,COALESCE(a.attcollation::regcollation::text,''),COALESCE(pg_get_expr(d.adbin,d.adrelid),'')) ORDER BY a.attnum) FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),'constraints',(SELECT COALESCE(jsonb_agg(jsonb_build_array(k.conname,pg_get_constraintdef(k.oid),k.condeferrable,k.condeferred,k.convalidated) ORDER BY k.conname),'[]'::jsonb) FROM pg_constraint k WHERE k.conrelid=c.oid),'indexes',(SELECT COALESCE(jsonb_agg(jsonb_build_array(i.indexrelid::regclass::text,pg_get_indexdef(i.indexrelid),i.indisunique,i.indisprimary) ORDER BY i.indexrelid::regclass::text),'[]'::jsonb) FROM pg_index i WHERE i.indrelid=c.oid))::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=$1 AND c.relkind='r'`, r.Name, r.Persistence).Scan(&private, &shape)
		if e != nil || !private || shape == "" {
			return "", errPresenceOwnerProductionReview
		}
		rows = append(rows, manifestRow{r.Name, r.Persistence, r.Backup, shape})
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		return "", errPresenceOwnerProductionReview
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}
func (o *ownerPresenceProductionReview) ready(parent context.Context) error {
	if o == nil || o.service == nil || o.service.db == nil {
		return errPresenceOwnerProductionReview
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	c := o.config
	tx, e := o.service.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return errPresenceOwnerProductionReview
	}
	defer tx.Rollback(ctx)
	digest, e := ownerPresenceManifestInTxReview(ctx, tx, c.SchemaVersion, c.Scope, o.service.db.Config().ConnConfig.User)
	if e != nil || digest != c.Manifest {
		return errPresenceOwnerProductionReview
	}
	var actual bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.phara_platform_config p CROSS JOIN public.phara_presence_review_epoch pe CROSS JOIN public.phara_draft_quiet_fence_context q CROSS JOIN public.phara_draft_notification_quiet_policy qp CROSS JOIN public.phara_presence_review_notification_policy np CROSS JOIN public.phara_presence_review_effective_global eg WHERE p.singleton AND pe.singleton AND pe.phase='open' AND q.singleton AND qp.singleton AND np.singleton AND eg.singleton AND p.server_scope=$1::uuid AND pe.incarnation=$2::uuid AND q.server_scope=$1::uuid AND q.incarnation=$2::uuid AND q.phase='open' AND eg.server_scope=$1::uuid AND eg.incarnation=$2::uuid AND q.global_generation=eg.generation AND eg.quiet_revision=qp.version AND eg.preference_policy_revision=np.version AND np.initialized AND np.version>0)`, c.Scope, c.Incarnation).Scan(&actual)
	if e != nil || !actual {
		return errPresenceOwnerProductionReview
	}
	if e = tx.Commit(ctx); e != nil {
		return errPresenceOwnerProductionReview
	}
	return nil
}
