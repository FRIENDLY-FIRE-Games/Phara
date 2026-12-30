import importlib.util
import json
from pathlib import Path
import sys
import unittest

spec=importlib.util.spec_from_file_location('managed_voice_contract',Path(__file__).with_name('voice-regular-managed-contract.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

def raw(r): return json.dumps(r,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def fixture():
    anchors={}
    for i,name in enumerate(sorted(m.ANCHORS),1):
        anchors[name]={'id':str(i)*64,'image':'sha256:'+'a'*64,'mounts':[],'networks':['phara_default'],'ports':{}}
    anchors['caddy']['ports']={'443/tcp':[{'HostIp':'0.0.0.0','HostPort':'443'}]}
    return {'release':'a'*64,'image':'sha256:'+'b'*64,'messenger':'9'*64,'messengerMounts':[['volume','phara_attachment','/var/lib/docker/volumes/phara_attachment/_data','/run/attachment',False]],'anchors':anchors}

class ManagedContract(unittest.TestCase):
    def begin(self): return m.begin(m.parse_enabled_marker(raw(fixture())),'c'*64,'sha256:'+'d'*64)
    def test_exact_record(self):
        old=m.parse_enabled_marker(raw(fixture()))
        self.assertEqual(len(old.anchors),5)
        for bad in (b'{}',raw(fixture())+b'\n',b'{"release":"a","release":"b"}',b' '*32769):
            with self.assertRaises(m.Refused):m.parse_enabled_marker(bad)
        for change in ('wrong-anchor','duplicate-id','wrong-image','extra-port','bad-mount'):
            r=fixture()
            if change=='wrong-anchor':r['anchors']['extra']=r['anchors']['app']
            elif change=='duplicate-id':r['anchors']['app']['id']=r['messenger']
            elif change=='wrong-image':r['image']='tag'
            elif change=='extra-port':r['anchors']['postgres']['ports']={'5432/tcp':[]}
            elif change=='bad-mount':r['messengerMounts'][0][3]='relative'
            with self.assertRaises(m.Refused):m.parse_enabled_marker(raw(r))
    def test_only_ordered_progress(self):
        tx=self.begin()
        events=[m.Event.PRESTOP_VERIFIED,m.Event.OLD_VOICE_DRAINED,m.Event.TEXT_COMMITTED_READY,m.Event.NEW_CONFIG_VERIFIED,m.Event.NEW_VOICE_READY]
        for e in events:
            for other in events:
                if other!=e:
                    with self.assertRaises(m.Refused):m.transition(tx,other)
            tx=m.transition(tx,e)
        self.assertEqual(tx.phase,m.Phase.NEW_ENABLED)
        self.assertTrue(tx.text_committed)
        with self.assertRaises(m.Refused):m.transition(tx,m.Event.FAILURE)
    def test_failure_retains_old_or_sticky_recovery(self):
        tx=self.begin()
        self.assertIs(m.transition(tx,m.Event.FAILURE),tx)
        for e in (m.Event.PRESTOP_VERIFIED,m.Event.OLD_VOICE_DRAINED,m.Event.TEXT_COMMITTED_READY,m.Event.NEW_CONFIG_VERIFIED):
            tx=m.transition(tx,e)
            failed=m.transition(tx,m.Event.FAILURE)
            self.assertEqual(failed.phase,m.Phase.RECOVERY_REQUIRED)
            self.assertEqual(m.recovery_mode(failed),'new-text-baseline' if tx.text_committed else 'old-text-baseline')
            with self.assertRaises(m.Refused):m.transition(failed,m.Event.NEW_VOICE_READY)

if __name__=='__main__':unittest.main()
