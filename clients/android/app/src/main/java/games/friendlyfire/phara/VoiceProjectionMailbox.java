package games.friendlyfire.phara;

/** A one-use in-process service handoff. No Android objects are required to test the lifetime. */
final class VoiceProjectionMailbox<T> {
    private record Entry<T>(VoiceMediaAdmission.Scope scope,String nonce,T payload,long deadline) {}
    private Entry<T> pending;
    private VoiceMediaAdmission.Scope running;
    synchronized boolean available(long now){if(pending!=null&&pending.deadline()<=now)pending=null;return pending==null&&running==null;}
    synchronized boolean offer(VoiceMediaAdmission.Scope scope,String nonce,T payload,long now,long deadline){if(scope==null||nonce==null||payload==null||deadline<=now||!available(now))return false;pending=new Entry<>(scope,nonce,payload,deadline);return true;}
    synchronized T take(String nonce,long now){if(pending==null||!pending.nonce().equals(nonce))return null;Entry<T> entry=pending;pending=null;if(entry.deadline()<=now||running!=null)return null;running=entry.scope();return entry.payload();}
    synchronized void cancel(String nonce){if(pending!=null&&pending.nonce().equals(nonce))pending=null;}
    synchronized boolean invalidate(String origin,String tab){if(pending!=null&&matches(pending.scope(),origin,tab))pending=null;return matches(running,origin,tab);}
    synchronized void complete(VoiceMediaAdmission.Scope scope){if(running!=null&&running.equals(scope))running=null;}
    private static boolean matches(VoiceMediaAdmission.Scope scope,String origin,String tab){return scope!=null&&scope.origin().equals(origin)&&scope.tab().equals(tab);}
}
