// Test-only independent SDK URL capture. Never constructs a native socket.
// A normal pre-open close event is handled by pinned LiveKit WebSocketStream;
// throwing in the constructor instead escapes its async Promise executor.
export function installProbeCapture(target){
 const Native=target.WebSocket,state={attempts:0,closed:0};let resolveCapture;
 const captured=new Promise(resolve=>{resolveCapture=resolve;});
 target.WebSocket=new Proxy(Native,{construct(_native,args){
  state.attempts++;if(state.attempts===1)resolveCapture(typeof args[0]==="string"?args[0]:undefined);
  const socket=new EventTarget();socket.readyState=Native.CONNECTING;
  socket.close=()=>{
   if(socket.readyState===Native.CLOSED)return;
   socket.readyState=Native.CLOSED;state.closed++;
   const event=new Event("close");Object.defineProperties(event,{code:{value:1006},reason:{value:""},wasClean:{value:false}});socket.dispatchEvent(event);
  };
  socket.send=()=>{throw Error("fixture-capture-socket-never-open");};
  queueMicrotask(()=>socket.close());return socket;
 }});
 return{captured,state};
}

export function expectedProbeOutcome(status,state,disconnected){
 return status?.connected===false&&status.kind==="ConnectionError"&&status.reason===6&&state.attempts===1&&state.closed===1&&disconnected===true;
}
