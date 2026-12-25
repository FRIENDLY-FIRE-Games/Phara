import { readFile,writeFile,copyFile,appendFile } from "node:fs/promises";
const pkg = new URL("./node_modules/emojibase-data/",import.meta.url);
const json = async name=>JSON.parse(await readFile(new URL(name,pkg),"utf8"));
const [english,russian,enAliases,ruAliases,license] = await Promise.all([
  json("en/compact.json"),json("ru/compact.json"),json("en/shortcodes/github.json"),json("ru/shortcodes/cldr-native.json"),readFile(new URL("LICENSE",pkg),"utf8")
]);
const ru = new Map(russian.map(item=>[item.hexcode,item]));
const aliases = value=>Array.isArray(value)?value:typeof value==="string"?[value]:[];
const entries = english.filter(item=>item.group!==undefined).sort((a,b)=>a.order-b.order).map(item=>{
  const translated=ru.get(item.hexcode);
  const variants=(item.skins??[]).map(skin=>({ value:skin.unicode,label:translated?.skins?.find(v=>v.hexcode===skin.hexcode)?.label??skin.label }));
  return {
    value:item.unicode, label:translated?.label??item.label, group:item.group===2?1:item.group,
    keywords:[...new Set([item.label,...(item.tags??[]),...(translated?.tags??[]),...aliases(enAliases[item.hexcode]),...aliases(ruAliases[item.hexcode])])].join(" "),
    ...(variants.length?{variants}:{}),
  };
});
if(entries.length<1500||entries.some(item=>!item.value||!item.label||item.group===undefined))throw new Error("Incomplete Unicode emoji catalog");
const fonts = new URL("./node_modules/@fontsource/noto-color-emoji/",import.meta.url);
const fontLicense=await readFile(new URL("LICENSE",fonts),"utf8");
let css=await readFile(new URL("400.css",fonts),"utf8");
css=css.replaceAll("'Noto Color Emoji'","'Phara Emoji'").replace(/url[(][.]\/files\/noto-color-emoji-([0-9]+)-400-normal[.]woff2[)] format[(]'woff2'[)], url[(][.]\/files\/noto-color-emoji-\1-400-normal[.]woff[)] format[(]'woff'[)]/g, "url(/emoji-font/$1) format('woff2')");
if(css.includes("./files/"))throw new Error("Unrecognised emoji font asset");
for(let subset=0;subset<=10;subset++)await copyFile(new URL("files/noto-color-emoji-"+subset+"-400-normal.woff2",fonts),new URL("./dist/emoji-font-"+subset+".woff2",import.meta.url));
await appendFile(new URL("./dist/app.css",import.meta.url),"\n"+css);
await writeFile(new URL("./dist/emoji-catalog.json",import.meta.url),JSON.stringify({license,fontLicense,entries}));
