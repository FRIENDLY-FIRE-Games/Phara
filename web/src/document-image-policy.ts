// JSON/Yjs nodes and recovered drafts can bypass parseHTML. Never render an image URL
// unless it names an authenticated attachment of this exact document.
export function documentImageAttributes(path:string,attrs:Record<string,unknown>):Record<string,string|number>|undefined {
  if(!/^\/api\/spaces\/[1-9]\d*\/documents\/[1-9]\d*$/.test(path))return;
  const prefix=path+"/images/",src=attrs.src;
  if(typeof src!=="string"||src.length!==prefix.length+43||!src.startsWith(prefix)||!/^[A-Za-z0-9_-]{43}$/.test(src.slice(prefix.length)))return;
  const safe:Record<string,string|number>={src};
  for(const name of ["alt","title"])if(typeof attrs[name]==="string"&&(attrs[name] as string).length<=500&&!/\u0000/.test(attrs[name] as string))safe[name]=attrs[name] as string;
  for(const name of ["width","height"])if(Number.isInteger(attrs[name])&&Number(attrs[name])>=1&&Number(attrs[name])<=8192)safe[name]=Number(attrs[name]);
  return safe;
}
