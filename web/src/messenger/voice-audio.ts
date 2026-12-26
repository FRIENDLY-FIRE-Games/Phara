/** Local-only inbound gain. Never modifies outgoing audio or sends a gain
 * preference to the server. No audio context/device is created on import. */
export const clampVoiceGain=(value:number)=>Number.isFinite(value)?Math.min(200,Math.max(0,Math.round(value))):100;
type SinkContext=AudioContext&{setSinkId?:(id:string)=>Promise<void>};
type Input={participant:string;source:MediaStreamAudioSourceNode;gain:GainNode};
export class VoiceAudioMixer{
 private context?:SinkContext;private master?:GainNode;private compressor?:DynamicsCompressorNode;private limiter?:WaveShaperNode;private inputs=new Map<MediaStreamTrack,Input>();private gains=new Map<string,number>();private deafened=false;
 constructor(private readonly makeContext:()=>SinkContext=()=>new AudioContext(),private readonly makeStream:(track:MediaStreamTrack)=>MediaStream=track=>new MediaStream([track])){}
 private ensure(){if(this.context)return this.context;const ctx=this.makeContext();const master=ctx.createGain(),compressor=ctx.createDynamicsCompressor(),limiter=ctx.createWaveShaper();master.gain.value=this.deafened?0:1;compressor.threshold.value=-12;compressor.knee.value=6;compressor.ratio.value=20;compressor.attack.value=.003;compressor.release.value=.15;const curve=new Float32Array(2048);for(let i=0;i<curve.length;i++)curve[i]=Math.tanh((2*i/(curve.length-1)-1)*1.1)/Math.tanh(1.1);limiter.curve=curve;limiter.oversample="2x";master.connect(compressor);compressor.connect(limiter);limiter.connect(ctx.destination);this.context=ctx;this.master=master;this.compressor=compressor;this.limiter=limiter;return ctx;}
 attach(participant:string,track:MediaStreamTrack){if(this.inputs.has(track))return;const ctx=this.ensure();const source=ctx.createMediaStreamSource(this.makeStream(track)),gain=ctx.createGain();gain.gain.value=(this.gains.get(participant)??100)/100;source.connect(gain);gain.connect(this.master!);this.inputs.set(track,{participant,source,gain});}
 detach(track:MediaStreamTrack){const input=this.inputs.get(track);if(!input)return;input.source.disconnect();input.gain.disconnect();this.inputs.delete(track);}
 setGain(participant:string,value:number){const gain=clampVoiceGain(value);this.gains.delete(participant);this.gains.set(participant,gain);while(this.gains.size>64)this.gains.delete(this.gains.keys().next().value!);for(const input of this.inputs.values())if(input.participant===participant)input.gain.gain.value=gain/100;return gain;}
 setDeafened(value:boolean){this.deafened=value;if(this.master)this.master.gain.value=value?0:1;}
 async resume(){const ctx=this.ensure();if(ctx.state!=="running")await ctx.resume();if(ctx.state!=="running")throw new Error("voice-audio-suspended");}
 supportsSink(){return typeof this.ensure().setSinkId==="function";}
 async setSink(id:string){const ctx=this.ensure();if(typeof ctx.setSinkId!=="function")return false;await ctx.setSinkId(id);return true;}
 async dispose(){for(const track of [...this.inputs.keys()])this.detach(track);this.master?.disconnect();this.compressor?.disconnect();this.limiter?.disconnect();const ctx=this.context;this.context=undefined;this.master=undefined;this.compressor=undefined;this.limiter=undefined;if(ctx&&ctx.state!=="closed")await ctx.close();}
}
export interface VoiceStorage {getItem(key:string):string|null;setItem(key:string,value:string):void}
/** Local account+server scoped peer preferences. Device IDs never persist. */
export class VoiceGainPreferences{
 private readonly key:string;private values=new Map<number,number>();
 constructor(serverScope:string,accountId:number,private readonly storage?:VoiceStorage){if(!/^[a-zA-Z0-9_-]{1,100}$/.test(serverScope)||!Number.isSafeInteger(accountId)||accountId<=0)throw new Error("voice-scope");this.key=`phara.voice.gains.v1:${serverScope}:${accountId}`;try{const raw=storage?.getItem(this.key);if(raw&&raw.length<=32_768){const parsed=JSON.parse(raw);if(Array.isArray(parsed))for(const pair of parsed.slice(0,500)){if(Array.isArray(pair)&&pair.length===2&&Number.isSafeInteger(pair[0])&&pair[0]>0&&typeof pair[1]==="number"&&Number.isFinite(pair[1]))this.values.set(pair[0],clampVoiceGain(pair[1]));}}}catch{/* storage unavailable */}}
 get(accountId:number){return this.values.get(accountId)??100;}
 set(accountId:number,value:number){if(!Number.isSafeInteger(accountId)||accountId<=0)return 100;const gain=clampVoiceGain(value);this.values.delete(accountId);this.values.set(accountId,gain);while(this.values.size>500)this.values.delete(this.values.keys().next().value!);try{this.storage?.setItem(this.key,JSON.stringify([...this.values]));}catch{/* preference stays local in memory */}return gain;}
}
