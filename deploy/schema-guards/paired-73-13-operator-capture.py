"""Narrow exact capture-only extension of existing QuiescentCapture.
No CLI, no runtime service, no original recipient mutation.
"""
import hashlib,json
PINS={'workspace': ('paired-73-13-operator-recipient-workspace.compose.yaml', '442a83c9b9c674dc326db3b58f6ed4ab2da3b93badf6016cd46d4488c9596335'), 'messenger': ('paired-73-13-operator-recipient-messenger.compose.yaml', '8f0fd04420d17640ed9a6689a536fbe500360086645ed2eacc0de3d91803396b')}
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def capture_class(base,recipient,recipient_approval):
    class IsolatedRecipientCapture(base):
        def check_inputs(self,r,which,kind,backup):
            stack,path,inode,plan=super().check_inputs(r,which,kind,backup);copy,identity,pin=recipient.verify(r,backup,recipient_approval);need(sha(canonical(pin))==recipient_approval and r.get('recipientApprovalSHA256')==recipient_approval,'recipient-capture-approval');del identity
            name,digest=PINS[kind];overlay=self.host.stage/'deploy/schema-guards'/name;need(sha(self.host.read_source(overlay))==digest,'recipient-capture-overlay-pin')
            def bind(argv):
                need(type(argv) is tuple and argv[0]=='compose' and argv.count('run')==1,'recipient-fixed-capture-argv');i=argv.index('run');return argv[:i]+('--file',str(overlay))+argv[i:]
            return stack,path,inode,{**plan,'env':{**plan['env'],'PHARA_PAIRED_RECIPIENT_COPY':str(copy)},'capture':bind(plan['capture']),'status':bind(plan['status'])}
        def capture_pair(self,r,which,images,approval_sha):
            need(r.get('recipientApprovalSHA256')==recipient_approval,'recipient-pair-approval');out=super().capture_pair(r,which,images,approval_sha);need(out['combinedApprovalSHA256']==r['approvalSHA256'],'recipient-pair-scope');return {**out,'recipientApprovalSHA256':recipient_approval}
    return IsolatedRecipientCapture
