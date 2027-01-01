#!/usr/bin/env python3
"""Integrated actual paired recovery and ordinary media, hosted synthetic only.
Reuse exact proven 9b9caa6d inherited runner without replacing its checks.
"""
import importlib.util,os,pathlib,signal,sys
HERE=pathlib.Path(__file__).resolve().parent
def load(name,p):
    s=importlib.util.spec_from_file_location(name,p);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
r=load('paired_rehearsal_integrated',HERE/'run-maintenance-paired-hosted-review.py');media=load('paired_actual_media',HERE/'maintenance-media-active.py')
class Integrated(r.Rehearsal):
    def __init__(self,*args):super().__init__(*args);self.actual_media=None;self.media_data=None
    def resources(self,suffix,kind,keys,recipients):
        value=super().resources(suffix,kind,keys,recipients)
        if suffix=='prepoint-workspace' and kind=='workspace':self.media_data=value['data']
        return value
    def probe(self,pair,vol,schemas,inc,phase):
        # Inherited exact scope/current schema and sticky refusal run first.
        # In partial SQL state it raises before any actual product process.
        super().probe(pair,vol,schemas,inc,phase)
        r.need(phase in ('old','target') and self.media_data is not None,'integrated-current-media-phase')
        self.phase='maintenance-'+phase+'-ordinary-real-media'
        if self.actual_media is None:self.actual_media=media.Media(self,r.base)
        try:self.actual_media.active(pair,phase,inc,self.media_data)
        except media.IntegratedRefused as e:
            # This exception's fields originate only from fixed source-owned
            # refusal labels; never emit subprocess/DB/API error strings.
            label=str(e)
            if r.re.fullmatch(r'integrated-[a-z0-9-]{1,70}',label):print('Integrated actual media refused '+phase+' check='+label,flush=True)
            raise
    def run(self):
        result=super().run();r.need(self.actual_media is not None and set(self.actual_media.summaries)=={'old','target'} and self.actual_media.old_anchor is not None,'integrated-both-real-media')
        result['actualMedia']=self.actual_media.summaries;result['sameIngressIdentityAndKeys']=True;result['result']='actual-single-pair-registry-encrypted-recovery-private-readiness-and-ordinary-media-before-after';result['limitations']=['synthetic common marker only; no real production marker promotion','isolated HTTPS and direct literal loopback, not WAN ICE or uninterrupted calls','no DND/discussions activation'];return result
    def cleanup(self):
        try:super().cleanup()
        finally:
            if self.actual_media is not None:self.actual_media.cleanup()
if __name__=='__main__':
    r.need(os.environ.get('PHARA_PAIRED_MAINTENANCE_MEDIA_SYNTHETIC')=='1','integrated-hosted-only')
    r.Rehearsal=Integrated
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:r.main()
    except Exception as e:sys.exit('Integrated hosted paired maintenance refused/incomplete: '+r.base.failure_code(e)+'; no production action')
