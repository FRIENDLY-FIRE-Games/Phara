"""Exact image observation and owner directory creation; no CLI or admission."""
import os,pathlib,re,stat
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}')
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def backup_images(p,prepared):
    p.host.lock();images={}
    for w in ('old','target'):
        release=prepared['plan'][w+'Release'];need(HEX.fullmatch(release),'operator-backup-release');tag='phara-backup:'+release;image=p.runner.view('image',tag,'.Id');need(type(image) is str and IMAGE.fullmatch(image),'operator-backup-image');p.runner.image_pin(tag,image);need(p.runner.view('image',tag,'.Config.User')=='10001:10001' and p.runner.view('image',tag,'(index .Config.Labels "org.opencontainers.image.revision")')==release,'operator-backup-artifact-identity');images[w]={k:{'tag':tag,'image':image} for k in ('workspace','messenger')}
    return images
def prepare_directories(p,j,r):
    j.exact(r);p.host.lock();need(r['phase']=='approved-drain' and not r['sqlStarted'] and HEX.fullmatch(r['approvalSHA256']),'operator-directory-phase');base=ROOT/'.schema-maintenance';owner=os.geteuid()
    if not os.path.lexists(base):os.mkdir(base,0o700)
    s=base.lstat();need(base.resolve(strict=True)==base and stat.S_ISDIR(s.st_mode) and s.st_uid==owner and stat.S_IMODE(s.st_mode)==0o700,'operator-owned-maintenance-directory');dest=base/('paired-'+r['approvalSHA256']);need(not os.path.lexists(dest),'operator-maintenance-directory-collision');os.mkdir(dest,0o700)
    for name in ('age-material','verified-receipts','retained-controllers'):os.mkdir(dest/name,0o700)
    fd=os.open(base,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(fd)
    finally:os.close(fd)
    fd=os.open(dest,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(fd)
    finally:os.close(fd)
    return dest
