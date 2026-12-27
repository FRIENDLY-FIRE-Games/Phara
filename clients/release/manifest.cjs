const fs = require("node:fs/promises");
const {createReadStream} = require("node:fs");
const path = require("node:path");
const {createHash,createPrivateKey,createPublicKey,sign} = require("node:crypto");
const MAX_SIZE = 512*1024*1024;
const {mapFile,encodeBlocks,deltaPayload}=require("../desktop/delta-blockmap.cjs");

function signedPayload(r) {
  return `phara-release-v1\n${r.platform}\n${r.version}\n${r.build}\n${r.size}\n${r.sha256}\n`;
}
async function hashFile(file) {
  const sha=createHash("sha256");
  let size=0;
  for await (const chunk of createReadStream(file)) {
    size+=chunk.length;
    if(size>MAX_SIZE) throw new Error("release asset too large");
    sha.update(chunk);
  }
  if(!size) throw new Error("empty release asset");
  return {size,sha256:sha.digest("hex")};
}
async function prepare(directory,build,keyPem,publicSpki) {
  if(!Number.isInteger(build)||build<1||build>2100000000) throw new Error("invalid build number");
  const privateKey=createPrivateKey(keyPem);
  const publicKey=createPublicKey(privateKey).export({format:"der",type:"spki"}).toString("base64");
  if(privateKey.asymmetricKeyType!=="rsa"||privateKey.asymmetricKeyDetails.modulusLength<2048||publicKey!==publicSpki.trim()) {
    throw new Error("release private key does not match the shipped public key");
  }
  const catalog={};
  const sums=[];
  for(const [platform,name] of [["windows","Phara-Setup.exe"],["android","Phara.apk"]]) {
    const asset=await hashFile(path.join(directory,name));
    const r={platform,version:`1.0.${build}`,build,...asset};
    r.signature=sign("sha256",Buffer.from(signedPayload(r)),privateKey).toString("base64");
    if(platform==="windows"){const {blocks,sha256}=await mapFile(path.join(directory,name),r.size);if(sha256!==r.sha256)throw Error("release changed while mapping");const map=encodeBlocks(blocks);r.delta={version:1,map,signature:sign("sha256",Buffer.from(deltaPayload(r,map)),privateKey).toString("base64")};}
    catalog[platform]=r;
    sums.push(`${r.sha256}  ${name}`);
  }
  const text=JSON.stringify(catalog,null,2)+"\n";
  if(Buffer.byteLength(text)>16384)throw Error("release metadata too large");
  await fs.writeFile(path.join(directory,"latest.json"),text,{mode:0o644});
  sums.push(`${createHash("sha256").update(text).digest("hex")}  latest.json`);
  await fs.writeFile(path.join(directory,"SHA256SUMS"),sums.join("\n")+"\n",{mode:0o644});
  return catalog;
}
module.exports={prepare,signedPayload};
if(require.main===module) {
  prepare(process.argv[2],Number(process.argv[3]),process.env.PHARA_RELEASE_SIGNING_KEY,process.env.PHARA_RELEASE_PUBLIC_KEY||"")
    .then(({windows,android})=>console.log(`Signed ${windows.version}: Windows ${windows.size} bytes; Android ${android.size} bytes`))
    .catch(error=>{console.error(error.message);process.exitCode=1;});
}
