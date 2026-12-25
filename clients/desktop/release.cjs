const { createHash, createPublicKey, verify } = require("node:crypto");
const { createWriteStream } = require("node:fs");
const fs = require("node:fs/promises");
const path = require("node:path");
const { Readable, Transform } = require("node:stream");
const { pipeline } = require("node:stream/promises");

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

async function downloadVerified(fetcher, release, directory, report = () => {}, origin = ORIGIN) {
  if (canonicalOrigin(origin) !== origin || release.downloadPath !== `/api/client-releases/windows/${release.version}/download`) throw new Error("invalid-download-origin");
  const output = path.join(directory, "Phara-Setup.exe");
  report({stage:"downloading",received:0,total:release.size});
  const response = await fetcher(origin + release.downloadPath);
  if (response.status !== 200 || !response.body) throw new Error("download-failed");
  const length = response.headers.get("content-length");
  if (length !== null && Number(length) !== release.size) throw new Error("invalid-size");
  const sha = createHash("sha256");
  let size = 0;
  const guard = new Transform({ transform(chunk, _encoding, done) {
    size += chunk.length;
    if (size > release.size) return done(new Error("invalid-size"));
    sha.update(chunk);
    report({stage:"downloading",received:size,total:release.size});
    done(null,chunk);
  } });
  try {
    await pipeline(Readable.fromWeb(response.body),guard,createWriteStream(output,{flags:"wx",mode:0o600}));
    report({stage:"verifying"});
    if (size !== release.size || sha.digest("hex") !== release.sha256) throw new Error("invalid-package");
    return output;
  } catch (error) {
    await fs.rm(output,{force:true});
    throw error;
  }
}
module.exports = { ORIGIN, signedPayload, validateRelease, jsonResponse, downloadVerified };
