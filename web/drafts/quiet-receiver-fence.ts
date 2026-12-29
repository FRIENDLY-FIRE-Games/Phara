// TEST-ONLY receiver fence prototype; never imported from web/src or packaged
// clients. Acknowledgement attests local callback completion, not physical sound
// cancellation, exactly-once presentation, or owner transaction atomicity.
export type QuietReceiverFrame={type:"sync"|"candidate"|"fence";connection:string;epoch:number;id?:string};
const token=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v);
function frame(raw:unknown):QuietReceiverFrame|undefined{
 if(typeof raw!=="string"||raw.length>256)return;
 let v:Record<string,unknown>;try{v=JSON.parse(raw)}catch{return;}
 if(!v||typeof v!=="object"||Array.isArray(v)||!token(v.connection)||!Number.isSafeInteger(v.epoch)||Number(v.epoch)<=0)return;
 const keys=Object.keys(v).sort().join(",");
 if(v.type==="sync"&&keys==="connection,epoch,type")return v as QuietReceiverFrame;
 if((v.type==="candidate"||v.type==="fence")&&keys==="connection,epoch,id,type"&&token(v.id))return v as QuietReceiverFrame;
}
export function attachQuietReceiver(socket:WebSocket,callbacks:{start:(id:string)=>void;stop:()=>void;ack?:(frame:string)=>void;ignored:()=>void}){
 let connection:string|undefined,epoch=0,dead=false;
 const seen=new Set<string>();
 const stop=()=>{dead=true;seen.clear();callbacks.stop();};
 socket.addEventListener("close",stop);socket.addEventListener("error",stop);
 socket.addEventListener("message",ev=>{
  if(dead)return;const x=frame(ev.data);
  if(!x){callbacks.ignored();return;}
  if(x.type==="sync"){
   if(connection!==undefined){callbacks.ignored();return;}
   connection=x.connection;epoch=x.epoch;return;
  }
  if(connection!==x.connection||!connection){callbacks.ignored();return;}
  if(x.type==="fence"){
   if(x.epoch<=epoch){callbacks.ignored();return;}
   // Advance and clear before ACK. If stopping fails or socket is unavailable,
   // do not send ACK; server must report unconfirmed drain.
   epoch=x.epoch;seen.clear();
   try{callbacks.stop();if(socket.readyState!==WebSocket.OPEN)return;
    const ack=JSON.stringify({type:"ack",connection,epoch,id:x.id});
    if(callbacks.ack)callbacks.ack(ack);else socket.send(ack);
   }catch{stop();socket.close();}
   return;
  }
  if(x.type!=="candidate"||x.epoch!==epoch||!x.id||seen.has(x.id)||seen.size>=64){callbacks.ignored();return;}
  seen.add(x.id);callbacks.start(x.id);
 });
 return {dispose(){stop();socket.close();}};
}
