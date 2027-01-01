import datetime
import hashlib
import importlib.util
import io
from pathlib import Path
import tempfile
import unittest
import zipfile

spec = importlib.util.spec_from_file_location("pull", Path(__file__).with_name("artifact-pull-review.py"))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
NOW = 1800000000
def url():
    expires = datetime.datetime.fromtimestamp(NOW+60, datetime.timezone.utc).isoformat().replace("+00:00", "Z")
    return "https://artifact001.blob.core.windows.net/c/a.zip?sp=r&sr=b&spr=https&sig=synthetic&se=" + expires
def sha(data):
    return hashlib.sha256(data).hexdigest()

class Connection:
    closed = False
    def close(self):
        self.closed = True

class Response(io.BytesIO):
    def __init__(self, data=b"", status=200, headers=None):
        super().__init__(data)
        self.status = status
        self.headers = headers or {}
    def getheaders(self):
        return list(self.headers.items())
    def getheader(self, name):
        return self.headers.get(name)

class Tests(unittest.TestCase):
    def test_scope_and_expiry(self):
        self.assertEqual(m.location_target(url(), NOW)[0], "artifact001.blob.core.windows.net")
        for bad in (url().replace("https:", "http:",1), url().replace(".windows.net", ".windows.net.example.com"),
                    url().replace("sp=r", "sp=rw"), url().replace("sr=b", "sr=c"), url()+"&sp=r",
                    url().replace("spr=https", "spr=http"), url()+"#fragment", url().replace("artifact001", "x@artifact001"),
                    url().replace("se=", "bad=")):
            with self.assertRaises((m.Refused, KeyError)):
                m.location_target(bad, NOW)
        for t in (NOW-31,NOW+60):
            with self.assertRaises(m.Refused):
                m.location_target(url(),t)

    def test_issuer_fixed_identity_and_no_follow(self):
        seen = []
        con=Connection()
        def get(host, path, headers):
            seen.append((host,path,headers))
            return con, Response(status=302,headers={"Location": url()})
        result=m.issue("123",12,"synthetic-api-token",get,lambda:NOW)
        self.assertEqual(seen[0][0:2],("api.github.com","/repos/FRIENDLY-FIRE-Games/Phara/actions/artifacts/123/zip"))
        self.assertEqual(seen[0][2]["Authorization"],"Bearer synthetic-api-token")
        self.assertNotIn("synthetic-api-token",str(result))
        self.assertTrue(con.closed)
        self.assertEqual(result["artifact"],"123")
        with self.assertRaises(m.Refused):
            m.issue("../x",12,"synthetic-api-token",get,lambda:NOW)

    def test_fetch_exact_and_no_auth_or_redirect(self):
        data = b"synthetic archive"
        envelope={"artifact":"123","size":len(data),"issued":NOW,"url":url()}
        con=Connection()
        seen=[]
        def get(host,path,headers):
            seen.append(headers)
            return con,Response(data,headers={"Content-Length":str(len(data))})
        with tempfile.TemporaryDirectory() as d:
            target=Path(d)/"zip"
            m.fetch(envelope,target,sha(data),get,lambda:NOW)
            self.assertEqual(target.read_bytes(),data)
            self.assertNotIn("Authorization",seen[0])
            self.assertTrue(con.closed)
            for i,(status,headers,checksum) in enumerate(((302,{"Location":url()},sha(data)),
                                 (200,{"Content-Length":str(len(data)+1)},sha(data)),
                                 (200,{"Content-Length":str(len(data))},sha(b"wrong")),
                                 (200,{"Content-Length":str(len(data)),"Content-Encoding":"gzip"},sha(data)))):
                with self.assertRaises(m.Refused):
                    m.fetch(envelope,Path(d)/str(i),checksum,lambda *_:(Connection(),Response(data,status,headers)),lambda:NOW)
            with self.assertRaises(m.Refused):
                m.fetch(envelope,Path(d)/"stale",sha(data),get,lambda:NOW+46)

    def test_zip_members_and_receipt(self):
        names={"app":"phara-image.tar.gz","backup":"phara-backup-image.tar.gz"}
        records={k:{"archiveBytes":len(k),"archiveSha256":sha(k.encode())} for k in names}
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)
            for i, bad in enumerate((None,"extra","wrong","symlink")):
                out=p/str(i); out.mkdir()
                archive=out/"a.zip"
                with zipfile.ZipFile(archive,"w") as z:
                    for k,n in names.items():
                        if bad=="symlink" and k=="app":
                            info=zipfile.ZipInfo(n); info.create_system=3; info.external_attr=0o120777<<16
                            z.writestr(info,k.encode())
                        else:
                            z.writestr(n,b"x"*len(k) if bad=="wrong" else k.encode())
                    if bad=="extra": z.writestr("../unexpected",b"bad")
                if bad:
                    with self.assertRaises(m.Refused):
                        m.unpack(archive,out,records,names)
                else:
                    m.unpack(archive,out,records,names)
                    self.assertEqual((out/names["app"]).read_bytes(),b"app")

if __name__=="__main__":
    unittest.main()
