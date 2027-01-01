"""Bounded private socket-pair transport for one reviewed maintenance operation.
No CLI, listener, arbitrary commands, privilege acquisition or live startup.
Root-side Transport itself re-observes exact original FD9/journal/host.
"""
import json,re,socket
HEX=re.compile('[a-f0-9]{64}');MAX=1024
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
    out={}
    for k,v in items:need(k not in out,'broker-duplicate-json');out[k]=v
    return out
def read(stream):
    raw=stream.readline(MAX+1);need(type(raw) is bytes and 0<len(raw)<=MAX and raw.endswith(b'\n'),'broker-frame-bound');v=json.loads(raw,object_pairs_hook=unique);need(type(v) is dict and canonical(v)+b'\n'==raw,'broker-canonical-frame');return v
def write(stream,v):
    raw=canonical(v)+b'\n';need(len(raw)<=MAX,'broker-frame-bound');stream.write(raw);stream.flush()
def channel():
    # Anonymous connected pair only. No path, network listener or other client.
    a,b=socket.socketpair();a.settimeout(None);b.settimeout(45);return a,b
def serve(sock,transport):
    seq=0
    with sock, sock.makefile('rwb',buffering=0) as stream:
        while True:
            try:
                request=read(stream);seq+=1;need(type(request.get('seq')) is int and request['seq']==seq,'broker-sequence');op=request.get('op');need(type(op) is str and op in ('preflight','prepare_stores','keys','apply','readback','delete_exact','absent_exact','finish'),'broker-operation')
                identity=request.get('identity');needs_identity=op in ('delete_exact','absent_exact');need(set(request)==({'seq','op','identity'} if needs_identity else {'seq','op'}) and (not needs_identity or type(identity) is str and HEX.fullmatch(identity)),'broker-request-shape')
                if op=='finish':write(stream,{'seq':seq,'ok':True,'result':True});return
                # Explicit immutable dispatch map. No getattr or caller argv.
                if op=='preflight':result=transport.preflight()
                elif op=='prepare_stores':result=transport.prepare_stores()
                elif op=='keys':result=transport.keys()
                elif op=='apply':result=transport.apply()
                elif op=='readback':result=transport.readback()
                elif op=='delete_exact':transport.delete_exact(identity);result=True
                else:result=transport.absent_exact(identity)
                need((type(result) is str and HEX.fullmatch(result)) if op in ('preflight','keys','apply','readback') else type(result) is bool,'broker-result-shape');write(stream,{'seq':seq,'ok':True,'result':result})
            except Exception:
                # No raw exception or root command output crosses boundary.
                try:write(stream,{'seq':seq,'ok':False,'result':'root-transport-refused'})
                except Exception:pass
                return
class Client:
    def __init__(self,sock):self.sock=sock;self.stream=sock.makefile('rwb',buffering=0);self.seq=0;self.failed=False
    def _call(self,op,identity=None):
        need(not self.failed,'broker-sticky-refusal');self.seq+=1;q={'seq':self.seq,'op':op}
        if identity is not None:q['identity']=identity
        try:
            write(self.stream,q);r=read(self.stream);need(set(r)=={'seq','ok','result'} and type(r['seq']) is int and r['seq']==self.seq and r['ok'] is True,'broker-root-refused');v=r['result'];need((type(v) is str and HEX.fullmatch(v)) if op in ('preflight','keys','apply','readback') else type(v) is bool,'broker-result-shape');return v
        except Exception:self.failed=True;raise
    def preflight(self):return self._call('preflight')
    def prepare_stores(self):return self._call('prepare_stores')
    def keys(self):return self._call('keys')
    def apply(self):return self._call('apply')
    def readback(self):return self._call('readback')
    def delete_exact(self,identity):need(self._call('delete_exact',identity) is True,'broker-delete-refused')
    def absent_exact(self,identity):return self._call('absent_exact',identity)
    def close(self):
        try:
            if not self.failed:self._call('finish')
        finally:self.stream.close();self.sock.close()
class KeyWitness:
    def __init__(self,client):self.client=client
    def readback(self):return self.client.keys()
