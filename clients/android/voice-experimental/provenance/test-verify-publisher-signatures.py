"""Synthetic exact-proof policy tests; never download or verify actual package bytes."""
import copy
import hashlib
import base64
import importlib.util
import pathlib
import tempfile
import unittest
from unittest.mock import patch

ROOT=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('proof',ROOT/'verify-publisher-signatures.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)

class ProofTest(unittest.TestCase):
    def test_exact_manifest_and_scope(self):
        data=m.load_manifest();self.assertEqual(len(data['artifacts']),35);self.assertEqual(sum(r['size'] for r in data['artifacts']),90718157)
        for mutate in (lambda x:x['artifacts'][0].update(url='https://example.test/a.jar'), lambda x:x['artifacts'][0].update(hashAlgorithm=2), lambda x:x['artifacts'][0].update(size=999999999), lambda x:x['keys']['kotlin'].update(primary='A'*40), lambda x:x['artifacts'].__setitem__(1,x['artifacts'][0])):
            bad=copy.deepcopy(data);mutate(bad)
            with self.assertRaises(ValueError):m.validate_manifest(bad)
    def test_fixed_raw_manifest_digest(self):
        with tempfile.TemporaryDirectory() as temp:
            p=pathlib.Path(temp);(p/'signature-proof-candidate.json').write_text('{}')
            with patch.object(m,'ROOT',p),self.assertRaisesRegex(ValueError,'manifest drift'):m.load_manifest()
    def test_actual_status_shape_and_fail_closed(self):
        data=m.load_manifest();row=next(x for x in data['artifacts'] if x['key']=='kotlin');key=data['keys']['kotlin']
        ok=f"[GNUPG:] VALIDSIG {key['signer']} 2024-01-01 1704067200 0 4 0 1 10 00 {key['primary']}"
        self.assertEqual(m.validate_status(ok,key,row)['primary'],key['primary'])
        for bad in (ok.replace(key['primary'],'A'*40),ok.replace(key['signer'],'B'*40),ok.replace(' 10 00 ',' 2 00 '),ok+'\n[GNUPG:] EXPKEYSIG x',ok+'\n'+ok,ok.replace(' 00 ',' 01 '),'[GNUPG:] GOODSIG x'):
            with self.assertRaises(ValueError):m.validate_status(bad,key,row)
        commons=next(x for x in data['artifacts'] if x['key']=='commons');ck=data['keys']['commons']
        primary=f"[GNUPG:] VALIDSIG {ck['signer']} 2020-01-01 1577836800 0 4 0 1 10 00"
        self.assertEqual(m.validate_status(primary,ck,commons)['primary'],ck['primary'])
    def test_binary_gpg_uid_does_not_change_fingerprint_or_status_checks(self):
        data=m.load_manifest();key=data['keys']['kotlin'];row=next(r for r in data['artifacts'] if r['key']=='kotlin')
        def key_record(kind,valid=b"-",caps=b"sc"):
            return b":".join([kind,valid,b"",b"",b"",b"",b"",b"",b"",b"",b"",caps,b""])
        def fpr(value):return b"fpr:::::::::"+value.encode("ascii")+b":"
        listing=b"\n".join([key_record(b"pub"),fpr(key['primary']),b"uid:::::::::arbitrary-\xc3-byte-\xff:",key_record(b"sub"),fpr(key['signer'])])
        m.validate_key_listing(listing,key)
        for bad in (listing.replace(key['primary'].encode(),b"A"*40),listing.replace(key['signer'].encode(),b"B"*40),listing.replace(key_record(b"sub"),key_record(b"sub",valid=b"e")),listing.replace(key_record(b"sub"),key_record(b"sub",caps=b"e")),listing.replace(fpr(key['signer']),b"fpr:::::::::\xff:"),listing+b"\n"+fpr(key['signer'])):
            with self.assertRaises((ValueError,UnicodeDecodeError)):m.validate_key_listing(bad,key)
        ok=f"[GNUPG:] VALIDSIG {key['signer']} 2024-01-01 1704067200 0 4 0 1 10 00 {key['primary']}".encode("ascii")
        non_utf8=b"[GNUPG:] GOODSIG 1234 arbitrary-\xc3-\xff-user-id\n"
        self.assertEqual(m.validate_status(non_utf8+ok,key,row)['signer'],key['signer'])
        for bad in (non_utf8+ok+b"\n[GNUPG:] REVKEYSIG 1234 \xff",non_utf8+ok+b"\n[GNUPG:] EXPKEYSIG 1234 \xc3",ok.replace(key['signer'].encode(),b"\xff"*40),ok+b"\n"+ok):
            with self.assertRaises((ValueError,UnicodeDecodeError)):m.validate_status(bad,key,row)

    def test_only_exact_known_key_armor_header_order_can_vary(self):
        packets=b"123456789"  # CRC-24 known test vector 0x21cf02
        begin=b"-----BEGIN PGP PUBLIC KEY BLOCK-----\n"
        h1=b"Comment: Hostname: \nVersion: Hockeypuck 2.2\n\n"
        h2=b"Version: Hockeypuck 2.2\nComment: Hostname: \n\n"
        tail=base64.b64encode(packets)+b"\n=Ic8C\n-----END PGP PUBLIC KEY BLOCK-----\n"
        original=begin+h1+tail;other=begin+h2+tail
        rawpin=hashlib.sha256(original).hexdigest();packetpin=hashlib.sha256(packets).hexdigest()
        for raw in (original,other):
            self.assertEqual(m.verify_keyserver_armor(raw,rawpin,packetpin,len(packets)),original)
        for bad in (other.replace(b"MTIz",b"NTIz"),other+original,other.replace(b"Hockeypuck 2.2",b"Hockeypuck 2.3"),other.replace(b"=Ic8C",b"=AAAA"),other.replace(b"Comment: Hostname: ",b"Comment: arbitrary")):
            with self.assertRaises(ValueError):m.verify_keyserver_armor(bad,rawpin,packetpin,len(packets))
        wrongcrc=original.replace(b"=Ic8C",b"=AAAA")
        with self.assertRaisesRegex(ValueError,"checksum"):
            m.verify_keyserver_armor(wrongcrc,hashlib.sha256(wrongcrc).hexdigest(),packetpin,len(packets))
        with self.assertRaisesRegex(ValueError,"packet drift"):
            m.verify_keyserver_armor(original,rawpin,"0"*64,len(packets))

    def test_non_hosted_cannot_download(self):
        with patch.object(m.sys,'platform','win32'),self.assertRaisesRegex(ValueError,'hosted isolated proof only'):
            m.proof(m.load_manifest(),pathlib.Path('never-created'))

if __name__=='__main__':unittest.main()
