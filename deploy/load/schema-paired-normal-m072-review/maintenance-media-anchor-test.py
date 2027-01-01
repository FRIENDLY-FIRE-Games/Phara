#!/usr/bin/env python3
import copy,importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('active',pathlib.Path(__file__).with_name('maintenance-media-active.py'));active=importlib.util.module_from_spec(spec);spec.loader.exec_module(active)
class Fake:
    def __init__(self):self.container={'Id':'container','Image':'image','Mounts':[{'Destination':'/data','Source':'volume','RW':True,'Type':'volume'},{'Destination':'/config','Source':'key','RW':False,'Type':'bind'}],'NetworkSettings':{'Networks':{'n2':{},'n1':{}}},'HostConfig':{'PortBindings':None}}
    def inspect(self,kind,name):return copy.deepcopy(self.container) if kind=='container' else {'Id':name+'-id'}
class Anchor(unittest.TestCase):
    def setUp(self):self.fixture=Fake();self.media=active.Media.__new__(active.Media);self.media.f=self.fixture
    def digest(self):return active.sha(active.canonical(self.media.anchor('container')))
    def test_order_only_is_not_identity(self):
        exact=self.digest();self.fixture.container['Mounts'].reverse();self.assertEqual(exact,self.digest())
        self.fixture.container['NetworkSettings']['Networks']={'n1':{},'n2':{}};self.assertEqual(exact,self.digest())
    def test_real_mutations_are_not_collapsed(self):
        exact=self.digest();original=copy.deepcopy(self.fixture.container)
        for field,new in [('Source','other'),('RW',True),('Type','volume'),('Destination','/new')]:
            self.fixture.container=copy.deepcopy(original);self.fixture.container['Mounts'][1][field]=new;self.assertNotEqual(exact,self.digest(),field)
        self.fixture.container=copy.deepcopy(original);self.fixture.container['Mounts'].pop();self.assertNotEqual(exact,self.digest())
        self.fixture.container=copy.deepcopy(original);self.fixture.container['NetworkSettings']['Networks']['foreign']={};self.assertNotEqual(exact,self.digest())
        self.fixture.container=copy.deepcopy(original);self.fixture.container['HostConfig']['PortBindings']={'443/tcp':[{'HostPort':'443'}]};self.assertNotEqual(exact,self.digest())
    def test_duplicate_destination_refuses(self):
        self.fixture.container['Mounts'].append(copy.deepcopy(self.fixture.container['Mounts'][0]));self.assertRaises(active.IntegratedRefused,self.digest)
if __name__=='__main__':unittest.main()
