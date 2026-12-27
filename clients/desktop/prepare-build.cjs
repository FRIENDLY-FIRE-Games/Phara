const sharp = require("sharp");
const fs = require("node:fs/promises");
const path = require("node:path");
const { createPublicKey } = require("node:crypto");
const { execFileSync }=require("node:child_process");

async function prepare() {
  const key = Buffer.from(process.env.PHARA_RELEASE_PUBLIC_KEY || "", "base64");
  const parsed = createPublicKey({key,format:"der",type:"spki"});
  if (parsed.asymmetricKeyType !== "rsa" || parsed.asymmetricKeyDetails.modulusLength < 2048) throw new Error("RSA release key required");
  const build = path.join(__dirname, "build");
  await fs.mkdir(build, {recursive:true});
  if(![undefined,"0","1"].includes(process.env.PHARA_BUNDLED_UI))throw Error("invalid PHARA_BUNDLED_UI");
  const bundled=process.env.PHARA_BUNDLED_UI==="1";
  if(bundled)execFileSync(process.execPath,[path.resolve(__dirname,"../../web/stage-native-ui.mjs"),"desktop"],{stdio:"inherit"});
  else if(await fs.stat(path.join(build,"native-ui")).then(()=>true,e=>{if(e.code==="ENOENT")return false;throw e;}))throw Error("stale native UI in legacy build");
  await fs.writeFile(path.join(build,"native-ui-mode.json"),JSON.stringify({bundled}));
  await fs.writeFile(path.join(build,"release-key.spki"),key);
  const svg = path.resolve(__dirname,"../../web/src/phara-icon.svg");
  const sizes = [16,24,32,48,64,128,256];
  const images = await Promise.all(sizes.map(size => sharp(svg).resize(size,size).png().toBuffer()));
  const header = Buffer.alloc(6 + sizes.length * 16);
  header.writeUInt16LE(1,2);
  header.writeUInt16LE(sizes.length,4);
  let offset = header.length;
  sizes.forEach((size,i) => {
    const pos = 6+i*16;
    header[pos] = header[pos+1] = size === 256 ? 0 : size;
    header.writeUInt16LE(1,pos+4);
    header.writeUInt16LE(32,pos+6);
    header.writeUInt32LE(images[i].length,pos+8);
    header.writeUInt32LE(offset,pos+12);
    offset += images[i].length;
  });
  await fs.writeFile(path.join(build,"icon.ico"),Buffer.concat([header,...images]));
}
prepare().catch(error => { console.error(error.message); process.exitCode = 1; });
