import importlib.util
from pathlib import Path
import unittest
from unittest.mock import patch

spec=importlib.util.spec_from_file_location('topology',Path(__file__).with_name('workspace-postgres-topology.py'))
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
ROOT=Path(__file__).resolve().parents[1]
class Topology(unittest.TestCase):
 def setUp(self):
    self.r={'version':1,'oldContainer':'a'*64,'newContainer':'b'*64,'oldImage':'sha256:'+'c'*64,'newImage':'sha256:'+'c'*64}
 def view(self,i,f):
    old=i==self.r['oldContainer'];service=m.OLD if old else m.NEW;volume=m.OLD_VOLUME if old else m.NEW_VOLUME
    return {'.Id':i,'.Image':self.r['oldImage'],'.State.Running':not old,'(index .Config.Labels "com.docker.compose.project")':'phara','(index .Config.Labels "com.docker.compose.service")':service,'.Config.Image':'postgres:17.12','.HostConfig.PortBindings':{},'.Mounts':[{'Type':'volume','Name':volume,'Destination':'/var/lib/postgresql/data','RW':True}],'.NetworkSettings.Networks':{} if old else {'phara_default':{'Aliases':['postgres',m.NEW]}},'.HostConfig.RestartPolicy.Name':'no' if old else 'unless-stopped','.State.Health.Status':'healthy'}[f]
 def test_valid(self):
    self.assertEqual(m.parse(m.canonical(self.r)),self.r)
    with patch.object(m,'ids',side_effect=lambda s:[self.r['oldContainer' if s==m.OLD else 'newContainer']]),patch.object(m,'view',side_effect=self.view),patch.object(m,'invoke',return_value='t\n'):self.assertEqual(m.verify(self.r),m.NEW)
    with patch.object(m,'ids',side_effect=lambda s:[self.r['oldContainer' if s==m.OLD else 'newContainer']]),patch.object(m,'view',side_effect=self.view),patch.object(m,'invoke',return_value='f\n'),self.assertRaises(m.Refused):m.verify(self.r)
 def test_old_legacy(self):
    with patch.object(m,'ids',return_value=[]):self.assertEqual(m.verify(None),m.OLD)
    with patch.object(m,'ids',return_value=[self.r['newContainer']]),self.assertRaises(m.Refused):m.verify(None)
 def test_drift_denied(self):
    for field,replacement in (('.State.Running',True),('.NetworkSettings.Networks',{'phara_default':{}}),('.HostConfig.RestartPolicy.Name','always'),('.Mounts',[])):
      with patch.object(m,'ids',side_effect=lambda s:[self.r['oldContainer' if s==m.OLD else 'newContainer']]),patch.object(m,'view',side_effect=lambda i,f:replacement if f==field else self.view(i,f)),self.assertRaises(m.Refused):m.verify(self.r)
 def test_render(self):
    a,b=m.render(*((ROOT/n).read_bytes() for n in ('compose.yaml','compose.messenger.yaml')))
    m.selected(a,b)
    self.assertIn(b'      POSTGRES_USER: phara_cluster_admin\n',a)
    self.assertNotIn(b'      POSTGRES_PASSWORD:',a)
    self.assertIn(b'PGHOST: postgres\n',a);self.assertIn(b'PGHOST: postgres\n',b)
    self.assertIn(b'  messenger-postgres:\n',b);self.assertIn(b'      - messenger-postgres-data:',b)
    self.assertRaises(m.Refused,m.render,a,b)
 def test_marker_shape(self):
    for extra in ({'version':True},{'newContainer':'a'*64},{'service':'unknown'}):
      with self.assertRaises(m.Refused):m.parse(m.canonical(dict(self.r,**extra)))

if __name__=='__main__':unittest.main()

