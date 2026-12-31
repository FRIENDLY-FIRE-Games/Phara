# Injected as literal source into the exact review-only target helpers.
# No production import, runtime activation or fallback. Pins are externally
# independently measured from canonical disposable source BEFORE capture.
QUIET_SCOPE='72727272-7272-4272-8272-727272727272'
QUIET_PIN_PATH=Path('/run/phara-quiet-schema-pins.json')
QUIET_OWNER_VOLATILE=('phara_presence_review_activity','phara_presence_review_app_socket_bindings','phara_presence_review_connection_handles','phara_presence_review_leases')
QUIET_OWNER_DURABLE=('phara_draft_notification_quiet_policy','phara_draft_notification_quiet_preferences','phara_draft_quiet_durable_permits','phara_draft_quiet_fence_context','phara_draft_quiet_fence_outbox','phara_draft_quiet_fence_receipt_nonces','phara_draft_quiet_fence_recipient','phara_draft_quiet_step_up_actions','phara_presence_review_app_presentations','phara_presence_review_catalog','phara_presence_review_catalog_actions','phara_presence_review_channel_audience_nonces','phara_presence_review_checkpoint','phara_presence_review_choices','phara_presence_review_direct_budget','phara_presence_review_direct_requests','phara_presence_review_effective_global','phara_presence_review_effective_permits','phara_presence_review_effective_recipient','phara_presence_review_epoch','phara_presence_review_fences','phara_presence_review_notification_permits','phara_presence_review_notification_policy','phara_presence_review_notification_policy_actions','phara_presence_review_notification_pref_fences','phara_presence_review_notification_preferences','phara_presence_review_templates')
QUIET_MESSENGER_DURABLE=('messenger_channel_mention_review_dispatch','messenger_channel_mention_review_intent','messenger_channel_mention_review_rate','messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_expected','messenger_draft_quiet_fence_inbox','messenger_draft_quiet_fence_nonces','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_writer_claims')

def quiet_review_guard():
    require(os.environ.get('PHARA_QUIET_SCHEMA_SYNTHETIC')=='1','explicit isolated quiet review required')
    require(not any(line.split()[1]=='00000000' for line in Path('/proc/net/route').read_text(encoding='ascii').splitlines()[1:] if len(line.split())>1),'quiet review network must be isolated')

def quiet_pins():
    quiet_review_guard()
    st=QUIET_PIN_PATH.lstat()
    require(stat.S_ISREG(st.st_mode) and not QUIET_PIN_PATH.is_symlink() and st.st_size<=1024 and not st.st_mode & 0o022,'invalid fixture catalogue pin file')
    matches=[line.split(' - ',1)[0].split() for line in Path('/proc/self/mountinfo').read_text(encoding='ascii').splitlines()]
    require(sum(len(x)>=6 and x[4]==str(QUIET_PIN_PATH) and 'ro' in x[5].split(',') for x in matches)==1,'fixture pin must be separate read-only mount')
    raw=QUIET_PIN_PATH.read_bytes();p=json.loads(raw)
    require(type(p) is dict and set(p)=={'format','scope','ownerSchema','messengerSchema','ownerCatalog','messengerCatalog'} and p['format']==1 and p['scope']==QUIET_SCOPE and p['ownerSchema']==72 and p['messengerSchema']==10 and all(type(p[k]) is str and re.fullmatch('[0-9a-f]{64}',p[k]) and p[k]!='0'*64 for k in ('ownerCatalog','messengerCatalog')),'invalid independently measured fixture pins')
    require(raw==(json.dumps(p,sort_keys=True,separators=(',',':'))+'\n').encode('ascii'),'noncanonical fixture pin file')
    return p

def quiet_query(sql,snapshot=None,public=False):
    quiet_review_guard()
    command='BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n'
    if snapshot is not None:
        require(isinstance(snapshot,str) and re.fullmatch(r'[0-9A-Fa-f]{8}-[0-9A-Fa-f]{8}-[0-9]{1,10}',snapshot),'invalid fixture snapshot')
        command+="SET TRANSACTION SNAPSHOT '"+snapshot+"';\n"
    command+='SET LOCAL search_path='+('public,pg_catalog' if public else 'pg_catalog')+';\n'+sql+'\nCOMMIT;'
    return subprocess.check_output(common.PSQL+['-c',command],text=True,encoding='utf-8',stderr=subprocess.DEVNULL).strip()

def quiet_inventory(kind):
    require(kind in ('owner','messenger'),'invalid fixture service')
    names=QUIET_OWNER_DURABLE+QUIET_OWNER_VOLATILE if kind=='owner' else QUIET_MESSENGER_DURABLE
    prefix=('phara_presence_review_','phara_draft_quiet_','phara_draft_notification_quiet_') if kind=='owner' else ('messenger_draft_quiet_','messenger_channel_mention_review_')
    return names,prefix

def quiet_catalog_sql(kind,acl=True):
    names,prefix=quiet_inventory(kind)
    values=','.join("('%s','%s')"%(n,'u' if n in QUIET_OWNER_VOLATILE else 'p') for n in names)
    prefixes=' OR '.join("starts_with(c.relname,'%s')"%p for p in prefix)
    functions=' OR '.join("starts_with(p.proname,'%s')"%p for p in prefix)
    role,database,ledger,scope,owner=('phara','phara','phara_schema_migrations','phara_platform_config','phara') if kind=='owner' else ('phara_messenger','messenger','messenger_schema_migrations','messenger_platform_config','phara_messenger_bootstrap')
    version=72 if kind=='owner' else 10
    sql=f'''WITH names(name,persistence) AS (VALUES {values}),
 rel AS (SELECT c.*,e.persistence FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN names e ON e.name=c.relname WHERE n.nspname='public'),
 idx AS (SELECT i.* FROM pg_index i JOIN rel r ON r.oid=i.indrelid),
 entries AS (
 SELECT jsonb_build_array('table',relname,relkind,relpersistence,relrowsecurity,relforcerowsecurity,relispartition)::text line FROM rel
 UNION ALL SELECT jsonb_build_array('column',r.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attidentity,a.attgenerated,coalesce(a.attcollation::regcollation::text,''),coalesce(pg_get_expr(d.adbin,d.adrelid),''))::text FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attnum>0 AND NOT a.attisdropped
 UNION ALL SELECT jsonb_build_array('constraint',r.relname,k.conname,k.convalidated,k.condeferrable,k.condeferred,k.connoinherit,pg_get_constraintdef(k.oid,false))::text FROM rel r JOIN pg_constraint k ON k.conrelid=r.oid
 UNION ALL SELECT jsonb_build_array('index',r.relname,i.indisvalid,i.indisready,i.indislive,i.indisunique,i.indisprimary,i.indisexclusion,pg_get_indexdef(i.indexrelid))::text FROM rel r JOIN idx i ON i.indrelid=r.oid),
 exact AS (SELECT current_database()='{database}' AND current_user='{role}' AND current_user=session_user
 AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))
 AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)
 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba='{owner}'::regrole)
 AND (SELECT array_agg(version ORDER BY version) FROM public.{ledger})=ARRAY(SELECT generate_series(1,{version}))
 AND EXISTS(SELECT 1 FROM public.{scope} WHERE singleton AND server_scope='{QUIET_SCOPE}'::uuid)
 AND (SELECT count(*) FROM rel)={len(names)}
 AND NOT EXISTS(SELECT 1 FROM rel WHERE relkind<>'r' OR relpersistence::text<>persistence OR relowner<>current_user::regrole OR relrowsecurity OR relforcerowsecurity OR relispartition)
 AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND ({prefixes}) AND c.oid NOT IN(SELECT oid FROM rel) AND c.oid NOT IN(SELECT indexrelid FROM idx))
 AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND ({functions}))
 AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN rel r ON r.oid=t.tgrelid WHERE NOT t.tgisinternal OR t.tgenabled<>'O')
 AND NOT EXISTS(SELECT 1 FROM pg_policy p JOIN rel r ON r.oid=p.polrelid)
 AND NOT EXISTS(SELECT 1 FROM pg_rewrite w JOIN rel r ON r.oid=w.ev_class)
 AND NOT EXISTS(SELECT 1 FROM pg_constraint k JOIN rel r ON r.oid=k.conrelid WHERE NOT k.convalidated)
 AND NOT EXISTS(SELECT 1 FROM idx WHERE NOT indisvalid OR NOT indisready OR NOT indislive)
 AND NOT EXISTS(SELECT 1 FROM rel r WHERE NOT EXISTS(SELECT 1 FROM pg_constraint k WHERE k.conrelid=r.oid AND k.contype='p'))
 AND NOT EXISTS(SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE d.defaclrole=current_user::regrole AND d.defaclobjtype='r' AND d.defaclnamespace IN(0,(SELECT oid FROM pg_namespace WHERE nspname='public')) AND (a.grantee<>d.defaclrole OR a.grantor<>d.defaclrole))
 AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN LATERAL aclexplode(COALESCE(r.relacl,acldefault('r',r.relowner))) a WHERE a.grantee<>r.relowner OR a.grantor<>r.relowner)
 AND NOT EXISTS(SELECT 1 FROM rel r JOIN pg_attribute a ON a.attrelid=r.oid WHERE a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM rel r CROSS JOIN pg_roles candidate WHERE candidate.rolcanlogin AND NOT candidate.rolsuper AND candidate.oid<>r.relowner AND (pg_has_role(candidate.oid,r.relowner,'MEMBER') OR has_table_privilege(candidate.oid,r.oid,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(candidate.oid,r.oid,'SELECT,INSERT,UPDATE,REFERENCES'))) AS ok)
 SELECT CASE WHEN (SELECT ok FROM exact) THEN encode(sha256(convert_to(string_agg(line,chr(10) ORDER BY line COLLATE "C"),'UTF8')),'hex') ELSE 'refused' END FROM entries;'''
    return sql

def quiet_verify(kind,snapshot=None):
    pins=quiet_pins();value=quiet_query(quiet_catalog_sql(kind),snapshot)
    require(value==pins['ownerCatalog' if kind=='owner' else 'messengerCatalog'],'quiet fixture exact canonical catalog or ACL mismatch')

def quiet_dump_inventory(path,kind,additional_durable=()):
    raw=subprocess.check_output(['pg_restore','--list',str(path)],text=True,encoding='utf-8',stderr=subprocess.DEVNULL)
    require(len(raw)<=4*1024*1024,'quiet archive inventory exceeds bound')
    tables=re.findall(r'^\d+; \d+ \d+ TABLE public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    data=re.findall(r'^\d+; \d+ \d+ TABLE DATA public ([a-z0-9_]+) [^\r\n]+$',raw,re.M)
    durable=(QUIET_OWNER_DURABLE if kind=='owner' else QUIET_MESSENGER_DURABLE)+tuple(additional_durable)
    volatile=QUIET_OWNER_VOLATILE if kind=='owner' else ()
    require(all(tables.count(t)==1 and data.count(t)==0 for t in volatile) and all(tables.count(t)==1 and data.count(t)==1 for t in durable),'quiet exact durable/volatile archive inventory mismatch')