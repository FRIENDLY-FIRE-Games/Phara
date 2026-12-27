const { createHash, createPublicKey, verify } = require("node:crypto");
const fs = require("node:fs/promises");
const path = require("node:path");
const { setTimeout: delay } = require("node:timers/promises");

const { OFFICIAL_ORIGIN: ORIGIN, canonicalOrigin } = require("./server-url.cjs");
const MAX_SIZE = 512 * 1024 * 1024;

function signedPayload(release) {
  return `phara-release-v1\n${release.platform}\n${release.version}\n${release.build}\n${release.size}\n${release.sha256}\n`;
}

function validateRelease(release, expectedVersion, currentBuild, keyBytes) {
  if (!release || release.platform !== "windows" || !Number.isInteger(release.build) ||
      release.build <= currentBuild || release.build > 2100000000 ||
      release.version !== `1.0.${release.build}` || release.version !== expectedVersion ||
      !Number.isInteger(release.size) || release.size < 1 || release.size > MAX_SIZE ||
      typeof release.sha256 !== "string" || !/^[a-f0-9]{64}$/.test(release.sha256) ||
      typeof release.signature !== "string" ||
      release.downloadPath !== `/api/client-releases/windows/${release.version}/download`) {
    throw new Error("invalid-release");
  }
  const key = createPublicKey({key:keyBytes,format:"der",type:"spki"});
  if (key.asymmetricKeyType !== "rsa" || !verify("sha256", Buffer.from(signedPayload(release)), key, Buffer.from(release.signature,"base64"))) {
    throw new Error("invalid-signature");
  }
  return release;
}

async function jsonResponse(response) {
  if (!response.ok || !response.body) throw new Error("release-unavailable");
  const parts = [];
  let size = 0;
  for await (const chunk of response.body) {
    size += chunk.length;
    if (size > 16384) throw new Error("metadata-too-large");
    parts.push(Buffer.from(chunk));
  }
  return JSON.parse(Buffer.concat(parts).toString("utf8"));
}

const DOWNLOAD_IDLE_MS = 60_000, DOWNLOAD_TOTAL_MS = 2 * 60 * 60 * 1000, DOWNLOAD_ATTEMPTS = 4;
class TransferInterrupted extends Error {}

function checkTransfer(source, deadline) {
  if(source?.aborted)throw new Error("session-expired");
  if(deadline.aborted)throw new Error("download-timeout");
}
function transient(error) {
  if(["session-expired","invalid-release-path","untrusted-release-origin","invalid-download-range"].includes(error?.message))throw error;
  return new TransferInterrupted("download-interrupted",{cause:error});
}
function responseRange(response, offset, total) {
  if(response.status===401||response.status===403)throw new Error("session-expired");
  if(response.status===404||response.status===410)throw new Error("release-unavailable");
  if(response.status===408||response.status===429||response.status>=500)throw new TransferInterrupted("download-interrupted");
  const encoding=response.headers.get("content-encoding");
  if(encoding&&encoding.toLowerCase()!=="identity")throw new Error("invalid-download-encoding");
  // An old/proxy server may ignore Range. Restart from zero safely, never
  // append a full response to a partial package; progress will reflect this.
  const restart=offset>0&&response.status===200;
  if(response.status===206){
    if(!offset||response.headers.get("content-range")!==`bytes ${offset}-${total-1}/${total}`)throw new Error("invalid-download-range");
  }else if(response.status!==200||response.headers.has("content-range"))throw new Error("invalid-download-range");
  const remaining=restart?total:total-offset;
  const length=response.headers.get("content-length");
  if(length!==null&&(!/^\d+$/.test(length)||Number(length)!==remaining))throw new Error("invalid-size");
  if(!response.body)throw new TransferInterrupted("download-interrupted");
  return restart;
}

function samePath(a,b){const x=path.resolve(a),y=path.resolve(b);return process.platform==="win32"?x.toLowerCase()===y.toLowerCase():x===y;}
// Check the complete canonical path, not only the leaf lstat; on Windows
// a junction in a parent can redirect even an ordinary-looking child file.
async function realDirectory(directory){
  const absolute=path.resolve(directory),root=path.parse(absolute).root;let current=root,canonical=await fs.realpath(root),info=await fs.lstat(root);
  if(!info.isDirectory()||info.isSymbolicLink()||!samePath(canonical,root))throw Error("unsafe-update-path");
  // Walk each component to reject junctions even in ancestors, and verify
  // that each canonical child really has the preceding canonical parent.
  // This permits legitimate case and Windows 8.3 basename aliases only.
  for(const name of path.relative(root,absolute).split(path.sep).filter(Boolean)){
    current=path.join(current,name);info=await fs.lstat(current);if(!info.isDirectory()||info.isSymbolicLink())throw Error("unsafe-update-path");
    const resolved=await fs.realpath(current);if(!samePath(path.dirname(resolved),canonical))throw Error("unsafe-update-path");canonical=resolved;
  }
  return info;
}
async function ordinaryFile(filename){const parent=path.dirname(filename);await realDirectory(parent);const info=await fs.lstat(filename);if(!info.isFile()||info.isSymbolicLink()||info.nlink!==1||!samePath(await fs.realpath(filename),path.join(await fs.realpath(parent),path.basename(filename))))throw Error("unsafe-update-path");return info;}
async function removeOwnedFile(filename,created,parent){
  if(!created||!parent)return;
  try{const dir=await realDirectory(path.dirname(filename)),file=await ordinaryFile(filename);if(dir.dev===parent.dev&&dir.ino===parent.ino&&file.dev===created.dev&&file.ino===created.ino)await fs.unlink(filename);}catch{/* Never follow or delete a replaced path. */}
}
async function downloadVerified(fetcher, release, directory, report = () => {}, origin = ORIGIN,
  {signal, idleMs=DOWNLOAD_IDLE_MS, totalMs=DOWNLOAD_TOTAL_MS, attempts=DOWNLOAD_ATTEMPTS, backoffMs=1000} = {}) {
  if (canonicalOrigin(origin) !== origin || release.downloadPath !== `/api/client-releases/windows/${release.version}/download`) throw new Error("invalid-download-origin");
  const parent=await realDirectory(directory);
  const output = path.join(directory, "Phara-Setup.exe");
  const deadline=AbortSignal.timeout(totalMs), overall=signal?AbortSignal.any([signal,deadline]):deadline;
  let size=0, sha=createHash("sha256"), file, created, owned=false, complete=false;
  try {
    file=await fs.open(output,"wx",0o600);owned=true;created=await file.stat();
    report({stage:"downloading",received:0,total:release.size});
    for(let attempt=1;attempt<=attempts;attempt++){
      checkTransfer(signal,deadline);
      if(attempt>1){
        report({stage:"retrying",received:size,total:release.size,attempt,maxAttempts:attempts});
        try{await delay(backoffMs*2**(attempt-2),undefined,{signal:overall});}catch{checkTransfer(signal,deadline);throw new Error("download-failed");}
      }
      const controller=new AbortController(), requestSignal=AbortSignal.any([overall,controller.signal]);
      let timer, reader, response;
      const watchdog=()=>{clearTimeout(timer);timer=setTimeout(()=>controller.abort(),idleMs);timer.unref?.();};
      try {
        watchdog();
        try{response=await fetcher(origin+release.downloadPath,{offset:size,signal:requestSignal});}catch(error){throw transient(error);}
        checkTransfer(signal,deadline);
        if(responseRange(response,size,release.size)){
          await file.truncate(0);size=0;sha=createHash("sha256");
          report({stage:"downloading",received:0,total:release.size});
        }
        reader=response.body.getReader();
        while(true){
          let part;
          try{part=await reader.read();}catch(error){throw transient(error);}
          checkTransfer(signal,deadline);
          if(part.done)break;
          if(!part.value?.length)continue; // No progress does not reset inactivity.
          clearTimeout(timer);
          const bytes=Buffer.from(part.value);
          if(size+bytes.length>release.size)throw new Error("invalid-size");
          let written=0;
          while(written<bytes.length){
            const result=await file.write(bytes,written,bytes.length-written,size+written);
            if(!result.bytesWritten)throw new Error("download-storage-failed");
            written+=result.bytesWritten;
          }
          sha.update(bytes);size+=bytes.length;
          report({stage:"downloading",received:size,total:release.size});
          // No live response deadline is consumed by disk backpressure.
          watchdog();
        }
        if(size!==release.size)throw new TransferInterrupted("download-interrupted");
        break;
      }catch(error){
        checkTransfer(signal,deadline);
        if(!(error instanceof TransferInterrupted))throw error;
        if(size===release.size)break; // Signed exact bytes are complete despite a final transport reset.
        if(attempt===attempts)throw new Error("download-retries-exhausted",{cause:error});
      }finally{
        clearTimeout(timer);controller.abort();
        if(reader){await reader.cancel().catch(()=>{});reader.releaseLock();}
        else if(response?.body)await response.body.cancel().catch(()=>{});
      }
    }
    checkTransfer(signal,deadline);
    report({stage:"verifying"});
    // Manifest was RSA-verified before downloading; only complete bytes with
    // its signed length and digest may leave this routine.
    if(size!==release.size||sha.digest("hex")!==release.sha256)throw new Error("invalid-package");
    await file.close();file=undefined;complete=true;return output;
  }finally{
    await file?.close().catch(()=>{});
    if(owned&&!complete)await removeOwnedFile(output,created,parent);
  }
}
module.exports = { ORIGIN, signedPayload, validateRelease, jsonResponse, downloadVerified, realDirectory, ordinaryFile, removeOwnedFile };
