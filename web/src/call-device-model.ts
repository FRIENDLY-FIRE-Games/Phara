export type CallDeviceKind="audioinput"|"audiooutput";
export type CallDevice={kind:CallDeviceKind;deviceId:string;label:string};
export type CallDeviceState={input:boolean;output:boolean;muted:boolean;microphone:string;speaker:string};
export type CallDeviceController={snapshot():CallDeviceState|undefined;subscribe(fn:()=>void):()=>void;devices():Promise<MediaDeviceInfo[]>;select(kind:CallDeviceKind,id:string):Promise<boolean>};
export function callDeviceList(raw:readonly MediaDeviceInfo[]):CallDevice[]{const out:CallDevice[]=[],seen=new Set<string>();for(const d of raw.slice(0,200)){if(d.kind!=="audioinput"&&d.kind!=="audiooutput"||typeof d.deviceId!=="string"||!d.deviceId||d.deviceId.length>512||/[\u0000-\u001f\u007f]/.test(d.deviceId)||d.deviceId==="default")continue;const key=d.kind+":"+d.deviceId;if(seen.has(key))continue;seen.add(key);out.push({kind:d.kind,deviceId:d.deviceId,label:typeof d.label==="string"?d.label.slice(0,200):""});if(out.length>=100)break;}return out;}
export function canSelectCallDevice(state:CallDeviceState|undefined,kind:CallDeviceKind){return !!state&&(kind==="audioinput"?state.input&&state.muted:state.output);}
// Capability check without constructing/resuming an AudioContext or requesting
// permission. Mixed and fallback sinks must both be supported if mixer is used.
export function supportsCallOutput(gain:boolean,mediaSink:boolean,contextSink:boolean){return mediaSink&&(!gain||contextSink);}
