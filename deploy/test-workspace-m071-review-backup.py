"""Offline source-only tests; no PG, Docker, keys, archive or network."""
import ast
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile
import unittest
from unittest.mock import patch, Mock

ROOT=Path(__file__).parent
NEW=ast.parse((ROOT/'workspace-m071-review-backup.py').read_text(encoding='utf-8'))
OLD=ast.parse((ROOT/'workspace-local-backup.py').read_text(encoding='utf-8'))

def constants(tree):
    out={}
    for n in tree.body:
        if isinstance(n,ast.Assign) and isinstance(n.targets[0],ast.Name):
            try:out[n.targets[0].id]=ast.literal_eval(n.value)
            except (ValueError,TypeError):pass
    return out

def require(ok,message):
    if not ok:raise ValueError(message)


def namespace():
    ns=dict(constants(NEW),os=os,re=re,stat=stat,json=json,subprocess=subprocess,require=require)
    wanted={'m071_pins','m071_query','verify_m071_dump_inventory','m071_dump_snapshot','restore_m071_acl','require_reviewed_restore_schema'}
    defs=[n for n in NEW.body if isinstance(n,ast.FunctionDef) and n.name in wanted]
    exec(compile(ast.Module(body=defs,type_ignores=[]),'<review-test>','exec'),ns)
    return ns


class ReviewTests(unittest.TestCase):
    def test_old_voice_body_and_pin_exact(self):
        def assignments(tree):
            return {n.targets[0].id:ast.dump(n.value) for n in tree.body if isinstance(n,ast.Assign) and isinstance(n.targets[0],ast.Name)}
        a,b=assignments(OLD),assignments(NEW)
        for k in ('VOICE_M069_RESTORE','VOICE_M069_CATALOG_PIN','VOICE_M069_CATALOG_QUERY','VOICE_M069_OWNER_ACL_QUERY','RESTORE_ACL_CONTEXT','RESTORE_ACL_M066','RESTORE_ACL_RANK68'):
            self.assertEqual(a[k],b[k])

    def test_pins_missing_duplicate_unknown_and_exact(self):
        ns=namespace(); f=Mock(); f.lstat.return_value=Mock(st_mode=stat.S_IFREG|0o400,st_nlink=1,st_size=250)
        ns['M071_PIN_FILE']=f
        exact={'schema':71,'voice':ns['VOICE_M069_CATALOG_PIN'],'presence':'1'*64,'board':'2'*64}
        def contents(raw):
            f.open.return_value.__enter__=Mock(return_value=Mock(read=Mock(return_value=raw)))
            f.open.return_value.__exit__=Mock(return_value=False)
        with patch.dict(os.environ,{},clear=True):
            with self.assertRaises(ValueError):ns['m071_pins']()
            os.environ['PHARA_SCHEMA_M071_SYNTHETIC_REVIEW']='1'
            for bad in [dict(exact,schema=70),dict(exact,board='0'*64),dict(exact,other='x'),dict(exact,voice='3'*64)]:
                contents(json.dumps(bad).encode())
                with self.assertRaises(ValueError):ns['m071_pins']()
            contents((json.dumps(exact)[:-1]+',"schema":71}').encode())
            with self.assertRaises(ValueError):ns['m071_pins']()
            contents(json.dumps(exact).encode());self.assertEqual(ns['m071_pins'](),exact)
            ns['require_reviewed_restore_schema'](69);ns['require_reviewed_restore_schema'](71)
            for bad in (70,72,'71',True):
                with self.assertRaises(ValueError):ns['require_reviewed_restore_schema'](bad)

    def test_exact_archive_inventory(self):
        ns=namespace();volatile=ns['M071_VOLATILE'];durable=ns['M071_DURABLE']
        self.assertEqual(len(volatile),3);self.assertEqual(len(durable),25)
        base='\n'.join('1; 0 1 TABLE public '+t+' phara' for t in (*volatile,*durable))+'\n'
        base+='\n'.join('2; 0 1 TABLE DATA public '+t+' phara' for t in durable)+'\n'
        with patch.object(subprocess,'check_output',return_value=base):ns['verify_m071_dump_inventory']('synthetic')
        for bad in (base+'3; 0 1 TABLE DATA public '+volatile[0]+' different_owner\n',base.replace('2; 0 1 TABLE DATA public '+durable[0]+' phara\n',''),base+'3; 0 1 TABLE public '+volatile[0]+' phara\n'):
            with patch.object(subprocess,'check_output',return_value=bad):
                with self.assertRaises(ValueError):ns['verify_m071_dump_inventory']('synthetic')

    def test_no_old_to_new_snapshot_fallback(self):
        ns=namespace();ns['shared']=Mock(query=Mock(return_value='69'));ns['common']=Mock(dump_snapshot=Mock(return_value=({'schema':71},[])))
        with self.assertRaises(ValueError):ns['m071_dump_snapshot']('synthetic')
        ns['common'].dump_snapshot.return_value=({'schema':69},[])
        self.assertEqual(ns['m071_dump_snapshot']('synthetic'),({'schema':69},[]))
        ns['shared'].query.return_value='70'
        with self.assertRaises(ValueError):ns['m071_dump_snapshot']('synthetic')

    def test_review_restore_historical_exact_predicates(self):
        ns=namespace();ns['verify_m071_catalog']=Mock();ns['common']=Mock(PSQL=['psql'])
        with patch.object(subprocess,'run') as run:
            ns['restore_m071_acl']()
        sql=run.call_args.kwargs['input'].decode()
        self.assertIn('generate_series(1,71)',sql);self.assertNotIn('generate_series(1,69)',sql)
        self.assertIn('isolated-m071-recovery-only',sql);self.assertIn("phase='retired'",sql)
        self.assertIn("state='invalidated'",sql);self.assertIn("state='revoked'",sql)
        self.assertIn('DELETE FROM public.phara_web_sessions',sql)
        self.assertIn('REVOKE EXECUTE ON FUNCTION public.phara_board_require_runtime_authority()',sql)
        revoke='REVOKE ALL ON TABLE public.phara_board_references FROM PUBLIC;'
        self.assertEqual(sql.count(revoke),1)
        self.assertLess(sql.index("coalesce(c.relacl,acldefault('r',c.relowner)) IS DISTINCT FROM acldefault('r',c.relowner)"),sql.index(revoke))
        self.assertLess(sql.index("private reference table ACL mismatch"),sql.index(revoke))
        self.assertLess(sql.index(revoke),sql.index("c.relacl IS NOT NULL"))
        self.assertIn("AND c.relacl=acldefault('r',c.relowner)",sql)
        self.assertNotIn('UPDATE public.phara_board_runtime_authority',sql)
        self.assertEqual(ns['verify_m071_catalog'].call_count,2)

if __name__=='__main__':unittest.main()