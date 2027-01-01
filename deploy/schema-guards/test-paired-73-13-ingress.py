"""Synthetic only: no Docker/production, no marker clear."""
import copy,importlib.util,pathlib,types,unittest
P=pathlib.Path(__file__).with_name('paired-73-13-ingress.py');S=importlib.util.spec_from_file_location('ingress',P);M=importlib.util.module_from_spec(S);S.loader.exec_module(M)
def anchors():
    a={k:{'id':f'{i:064x}','image':'sha256:'+f'{i+10:064x}','ports':{},'mounts':[],'networks':['phara_default']} for i,k in enumerate(('caddy','messenger','livekit','app','platform','postgres','messenger-postgres'),1)}
    def b(host,port):return [{'HostIp':host,'HostPort':port}]
    a['caddy'].update(ports={'80/tcp':b('192.168.0.101','80'),'443/tcp':b('192.168.0.101','443')},mounts=[['bind','','/opt/phara/deploy/Caddyfile.messenger','/etc/caddy/Caddyfile',False]])
    a['livekit'].update(ports={'7881/tcp':b('192.168.0.101','7881'),'7882/udp':b('192.168.0.101','7882')},networks=['phara_voice-regular-control','phara_voice-regular-media'])
    return a
class Test(unittest.TestCase):
    def test_exact_topology(self):self.assertEqual(M.ingress_shape(anchors()),'192.168.0.101')
    def test_denies_extra_public_or_external_sfu(self):
        for change in (lambda a:a['app']['ports'].update({'8080/tcp':[{}]}),lambda a:a['livekit']['ports'].update({'3478/udp':[{}]}),lambda a:a['caddy']['mounts'].clear(),lambda a:a['livekit']['ports']['7882/udp'][0].update(HostIp='0.0.0.0')):
            a=anchors();change(a)
            with self.assertRaises(M.Refused):M.ingress_shape(a)
    def test_drain_claim_precedes_and_order_is_exact(self):
        a=anchors();events=[];running=set(a[k]['id'] for k in a);state={k:True for k in a}
        def docker(*cmd,**kw):
            if cmd[:2]==('container','ls'):return types.SimpleNamespace(stdout=('\n'.join(running)).encode())
            if cmd[:2]==('container','stop'):
                self.assertEqual(events[0],'ingress-drain-dispatched');k=next(k for k in a if a[k]['id']==cmd[-1]);events.append(k);running.remove(cmd[-1]);state[k]=False
        v=types.SimpleNamespace(docker=docker,ids=lambda k:a[k]['id'],check_id=lambda *x:None,view=lambda kind,i,key:state[next(k for k in a if a[k]['id']==i)] if kind=='container' else {},config=lambda _:({},{}))
        h=types.SimpleNamespace(v=v,lock=lambda:None,anchor=lambda i,k,ready=False:a[k]);p=types.SimpleNamespace(host=h,runner=types.SimpleNamespace(writer_barrier=lambda:events.append('barrier')),stopped_evidence=lambda *x:{'barrier':True,'oldCatalogue':True,'at':11})
        def update(r,phase,**x):events.append(phase);return {**r,'phase':phase,**x}
        j=types.SimpleNamespace(exact=lambda r:None,update=update,drain_commands=lambda *x:tuple(('/usr/bin/docker','container','stop','--time','15',a[k]['id']) for k in M.SERVICE_ORDER))
        c=M.Ingress(p,j,types.SimpleNamespace(readback=lambda:'a'*64));c.source_identity=lambda a:None
        r={'phase':'hold-verified','holdIdentitySHA256':'a'*64,'sqlStarted':False,'approved':{'ingressInterruption':True,'voiceInterruption':True,'oldPresence':{'anchors':a},'plan':{'expiresAt':20}}}
        self.assertEqual(c.drain(r,10)['phase'],'writers-stopped');self.assertEqual(events,['ingress-drain-dispatched',*M.SERVICE_ORDER,'barrier','writers-stopped'])
        with self.assertRaisesRegex(M.Refused,'old-start-permanently'):c.no_rollback({'phase':'migration-started','sqlStarted':True})
    def test_unknown_project_writer_refused(self):
        a=anchors();c=object.__new__(M.Ingress);c.ids=lambda:{a[k]['id'] for k in ('postgres','messenger-postgres','app')}
        with self.assertRaisesRegex(M.Refused,'project-writer-barrier'):c.isolated(a)
if __name__=='__main__':unittest.main()
