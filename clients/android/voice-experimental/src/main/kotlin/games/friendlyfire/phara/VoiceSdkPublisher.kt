package games.friendlyfire.phara

import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.os.Looper
import android.os.SystemClock
import io.livekit.android.ConnectOptions
import io.livekit.android.LiveKit
import io.livekit.android.LiveKitOverrides
import io.livekit.android.RoomOptions
import io.livekit.android.events.RoomEvent
import io.livekit.android.events.collect
import io.livekit.android.room.Room
import io.livekit.android.room.network.DefaultReconnectPolicy
import io.livekit.android.room.track.RemoteAudioTrack
import io.livekit.android.room.track.RemoteTrackPublication
import io.livekit.android.room.track.Track
import io.livekit.android.room.track.screencapture.ScreenCaptureParams
import io.livekit.android.util.LoggingLevel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import java.io.IOException
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean

/** Experimental native-only publisher, not included or reachable in the ordinary Java APK. All public actions below are trusted native UI only. */
internal class VoiceSdkPublisher(
    private val host: Activity,
    private val target: VoiceSdkCallControl.Target,
    private val source: VoiceSdkCallControl.Source,
    private val onState: (Snapshot) -> Unit,
) {
    enum class MediaKind { MICROPHONE,CAMERA,PROJECTION }
    data class Snapshot(val connected:Boolean,val muted:Boolean,val camera:Boolean,val sharing:Boolean,val deafened:Boolean,val adminMuted:Boolean)
    private val workers=CoroutineScope(SupervisorJob()+Dispatchers.Main.immediate)
    private val serial=Mutex()
    private val closed=AtomicBoolean(false)
    @Volatile private var joined:VoiceSdkCallControl.Join?=null
    private var room:Room?=null
    private var client:OkHttpClient?=null
    private var events:Job?=null
    private var guard:Job?=null
    private var heartbeat:Job?=null
    private var authenticated:VoiceSdkCallControl.Observation?=null
    private var deafened=false
    private var adminMuted=false
    private var screenNonce:String?=null
    private val gains=mutableMapOf<String,Int>()
    private val admission=VoiceMediaAdmission(object:VoiceMediaAdmission.Environment {
        override fun current(scope:VoiceMediaAdmission.Scope):Boolean = !closed.get() && joined?.let{it.scope==scope&&VoiceSdkCallControl.current(it,source)}==true
        override fun authorized(scope:VoiceMediaAdmission.Scope,kind:VoiceMediaAdmission.Kind):Boolean = current(scope)&&foreground()&&fresh()&&(kind!=VoiceMediaAdmission.Kind.MICROPHONE||!adminMuted&&!deafened)
        override fun publisherReady(kind:VoiceMediaAdmission.Kind):Boolean = room?.state==Room.State.CONNECTED && fresh() && foreground()
    },SystemClock::elapsedRealtime)
    private val consent=VoiceMediaConsent(host,admission)

    /** Single-use object. Join requires trusted click, not a WebView bridge, and uses a fresh per-native-tab nonce. */
    fun join(explicitNativeAction:Boolean) {
        main();if(!explicitNativeAction||closed.get()||joined!=null||room!=null||!foreground())return
        if(guard==null)guard=workers.launch {while(!closed.get()){delay(200);val entry=joined;val current=runCatching{!host.isDestroyed&&!host.isFinishing&&source.current(target)&&(entry==null||VoiceSdkCallControl.current(entry,source))}.getOrDefault(false);if(!current||authenticated!=null&&!fresh()){revoke();break};if(!foreground()&&!enforceBackground())break}}
        workers.launch {
            serial.withLock {
                if(closed.get()||joined!=null)return@withLock
                try {
                    val entry=withContext(Dispatchers.IO){ VoiceSdkCallControl.join(target,source,true)?.also{if(closed.get())VoiceSdkCallControl.leave(it,source)} }
                    if(entry==null||closed.get())throw IOException("voice-join-denied")
                    joined=entry;adminMuted=entry.adminMuted
                    val bound=VoiceSdkTransport.create(entry,source){!closed.get()&&joined===entry}
                    client=bound
                    LiveKit.loggingLevel=LoggingLevel.OFF;LiveKit.enableWebRTCLogging=false
                    val sdk=LiveKit.create(host.applicationContext,RoomOptions(adaptiveStream=true,dynacast=true,reconnectPolicy=DefaultReconnectPolicy(retryDelays=emptyList())),LiveKitOverrides(okHttpClient=bound))
                    room=sdk
                    events=workers.launch { sdk.events.collect { event -> when(event){
                        is RoomEvent.Disconnected,is RoomEvent.Reconnecting -> revoke()
                        is RoomEvent.TrackPublished -> (event.publication as? RemoteTrackPublication)?.let(::subscribeAuthorized)
                        is RoomEvent.TrackSubscribed -> applyRemoteAudio(sdk)
                        else -> Unit
                    } } }
                    withTimeout(15_000){sdk.connect(entry.signalUrl,entry.token,ConnectOptions(autoSubscribe=false,audio=false,video=false,singlePeerConnection=false))}
                    if(closed.get()||sdk.state!=Room.State.CONNECTED||sdk.localParticipant.identity?.value!=entry.participant)throw IOException("voice-peer-unconfirmed")
                    // Server checks actual ACTIVE participant, not just SDK signalling success. No published source until this lease exists.
                    val observation=withContext(Dispatchers.IO){VoiceSdkCallControl.refresh(entry,source,true,false,SystemClock::elapsedRealtime)}?:throw IOException("voice-peer-unconfirmed")
                    if(closed.get()||!VoiceSdkCallControl.current(entry,source))throw IOException("voice-scope-ended")
                    authenticated=observation;adminMuted=observation.view().adminMuted();subscribeAfterProof(sdk);applyRemoteAudio(sdk);emit();startMonitor(entry,sdk)
                }catch(_:Exception){revoke()}
            }
        }
    }
    private fun startMonitor(entry:VoiceSdkCallControl.Join,sdk:Room){
        heartbeat=workers.launch { while(!closed.get()){delay(2_000);serial.withLock {
            if(closed.get())return@withLock
            val muted=!published(sdk,Track.Source.MICROPHONE);val deaf=deafened;val observation=withContext(Dispatchers.IO){VoiceSdkCallControl.refresh(entry,source,muted,deaf,SystemClock::elapsedRealtime)}
            if(observation==null||closed.get()){revoke();return@withLock};authenticated=observation
            adminMuted=observation.view().adminMuted();if(adminMuted&&sdk.localParticipant.getTrackPublication(Track.Source.MICROPHONE)?.track!=null)stopTrack(sdk,Track.Source.MICROPHONE)
            if(closed.get())return@withLock;applyRemoteAudio(sdk);emit()
        }} }
    }
    private fun fresh():Boolean {val entry=joined?:return false;val lease=authenticated?.lease()?:return false;return !closed.get()&&room?.state==Room.State.CONNECTED&&lease.valid(entry.scope,SystemClock.elapsedRealtime(),VoiceSdkCallControl.leaseSource(entry,source))}
    private fun published(sdk:Room,kind:Track.Source):Boolean {val pub=sdk.localParticipant.getTrackPublication(kind);return pub?.track!=null&&!pub.muted}
    private fun emit(){val sdk=room;val connected=fresh();runCatching{onState(Snapshot(connected,!connected||sdk==null||!published(sdk,Track.Source.MICROPHONE),connected&&sdk!=null&&published(sdk,Track.Source.CAMERA),connected&&sdk!=null&&published(sdk,Track.Source.SCREEN_SHARE),connected&&deafened,connected&&adminMuted))}}

    /** Explicit native buttons invoke these, never an unsolicited permission or device capture. */
    fun requestMedia(kind:MediaKind,explicitNativeAction:Boolean){main();val entry=joined?:return;if(!fresh()||!explicitNativeAction||!foreground())return;val sdk=room?:return;if(sdk.localParticipant.getTrackPublication(trackFor(kind))?.track!=null)return;val grant=consent.begin(entry.scope,VoiceMediaAdmission.Kind.valueOf(kind.name),true);if(grant!=null)activate(grant,null)}
    fun permissionResult(code:Int,permissions:Array<String>,results:IntArray){main();val grant=consent.permissionResult(code,permissions,results)?:return;activate(grant,null)}
    fun projectionResult(code:Int,result:Int,data:Intent?){main();val grant=consent.projectionResult(code,result,data)?:return;activate(grant,data)}
    private fun activate(grant:VoiceMediaAdmission.Grant,projectionData:Intent?){
        workers.launch { serial.withLock {
            val sdk=room?:return@withLock;val entry=joined?:return@withLock
            if(!fresh()||!foreground()||grant.request.scope()!=entry.scope||!grant.claim(admission))return@withLock
            val kind=grant.request.kind();val trackSource=when(kind){VoiceMediaAdmission.Kind.MICROPHONE->Track.Source.MICROPHONE;VoiceMediaAdmission.Kind.CAMERA->Track.Source.CAMERA;VoiceMediaAdmission.Kind.PROJECTION->Track.Source.SCREEN_SHARE}
            if(published(sdk,trackSource))return@withLock
            try {
                val enabled=when(kind){
                    VoiceMediaAdmission.Kind.MICROPHONE->!adminMuted&&!deafened&&sdk.localParticipant.setMicrophoneEnabled(true)
                    VoiceMediaAdmission.Kind.CAMERA->sdk.localParticipant.setCameraEnabled(true)
                    VoiceMediaAdmission.Kind.PROJECTION->{
                        if(projectionData==null||screenNonce!=null)throw IOException("projection-consent-missing")
                        val id=UUID.randomUUID().toString();if(!VoiceSdkStopReceiver.arm(id){workers.launch{stopProjection(id)}})throw IOException("projection-already-active")
                        screenNonce=id
                        val notification=projectionNotice(id)
                        // SDK is the only owner of the one-shot projection. Do not start the separate VoiceProjectionService candidate.
                        sdk.localParticipant.setScreenShareEnabled(true,ScreenCaptureParams(projectionData,NOTICE_ID,notification){workers.launch{stopProjection(id)}})
                    }
                }
                if(!enabled||!fresh()||closed.get()||!foreground()&&kind!=VoiceMediaAdmission.Kind.PROJECTION||!published(sdk,trackSource)){stopTrack(sdk,trackSource);if(!fresh())revoke()};emit()
            }catch(_:Exception){stopTrack(sdk,trackSource);if(!fresh())revoke();emit()}
        }}
    }
    fun stopMedia(kind:MediaKind){main();consent.invalidate();workers.launch{serial.withLock{val sdk=room?:return@withLock;stopTrack(sdk,trackFor(kind));if(kind==MediaKind.PROJECTION&&!foreground())enforceBackground();emit()}}}
    private fun trackFor(kind:MediaKind)=when(kind){MediaKind.MICROPHONE->Track.Source.MICROPHONE;MediaKind.CAMERA->Track.Source.CAMERA;MediaKind.PROJECTION->Track.Source.SCREEN_SHARE}
    private suspend fun stopTrack(sdk:Room,kind:Track.Source){
        try{
            when(kind){Track.Source.MICROPHONE->sdk.localParticipant.setMicrophoneEnabled(false);Track.Source.CAMERA->sdk.localParticipant.setCameraEnabled(false);Track.Source.SCREEN_SHARE->{clearScreen();sdk.localParticipant.setScreenShareEnabled(false)};else->return}
            sdk.localParticipant.getTrackPublication(kind)?.track?.let{track->track.stop();sdk.localParticipant.unpublishTrack(track,true)}
            if(sdk.localParticipant.getTrackPublication(kind)?.track!=null)throw IOException("track-stop-failed")
        }catch(_:Exception){revoke()}
    }
    private suspend fun stopProjection(id:String){serial.withLock{if(screenNonce!=id)return@withLock;val sdk=room?:return@withLock;stopTrack(sdk,Track.Source.SCREEN_SHARE);if(!foreground())enforceBackground();emit()}}
    private fun clearScreen(){screenNonce?.let{VoiceSdkStopReceiver.clear(it)};screenNonce=null}
    private fun projectionNotice(id:String):Notification {
        val manager=host.getSystemService(NotificationManager::class.java);manager.createNotificationChannel(NotificationChannel(NOTICE_CHANNEL,"Phara screen sharing",NotificationManager.IMPORTANCE_LOW))
        val stop=PendingIntent.getBroadcast(host,NOTICE_ID,Intent(host,VoiceSdkStopReceiver::class.java).setAction(VoiceSdkStopReceiver.ACTION).putExtra("nonce",id),PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_CANCEL_CURRENT)
        return Notification.Builder(host,NOTICE_CHANNEL).setContentTitle("Phara: screen sharing").setContentText("Screen video is being shared. Stop at any time.").setSmallIcon(android.R.drawable.ic_menu_camera).setOngoing(true).setOnlyAlertOnce(true).addAction(Notification.Action.Builder(null,"Stop",stop).build()).build()
    }
    /** Listener-local actual SDK remote audio, capped 100 until amplification and limiter verified. */
    fun setGain(participantId:String,percent:Int){main();if(!fresh()||!participantId.matches(Regex("p-[a-f0-9]{32}"))||room?.remoteParticipants?.keys?.none{it.value==participantId}!=false)return;gains[participantId]=percent.coerceIn(0,100);room?.let(::applyRemoteAudio)}
    fun deafen(value:Boolean){main();workers.launch{serial.withLock{val sdk=room?:return@withLock;if(!fresh())return@withLock;deafened=value;if(value)stopTrack(sdk,Track.Source.MICROPHONE);applyRemoteAudio(sdk);for(person in sdk.remoteParticipants.values)for(publication in person.trackPublications.values){val remote=publication as? RemoteTrackPublication?:continue;if(remote.kind==Track.Kind.AUDIO)subscribeAuthorized(remote)};emit()}}}
    // Auto-subscribe is off during signaling. Only a fresh server ACTIVE lease
    // admits actual inbound tracks; the SDK starts audio before TrackSubscribed.
    private fun subscribeAuthorized(publication:RemoteTrackPublication){
        if(!fresh())return
        try{publication.setSubscribed(publication.kind!=Track.Kind.AUDIO||!deafened)}catch(_:Exception){revoke()}
    }
    private fun subscribeAfterProof(sdk:Room){
        for(person in sdk.remoteParticipants.values)for(publication in person.trackPublications.values){
            (publication as? RemoteTrackPublication)?.let(::subscribeAuthorized)
        }
    }
    private fun applyRemoteAudio(sdk:Room){try{for((identity,person) in sdk.remoteParticipants)for(publication in person.trackPublications.values){val track=publication.track as? RemoteAudioTrack?:continue;track.setVolume(if(deafened||!fresh())0.0 else (gains[identity.value]?:100)/100.0)};gains.keys.retainAll(sdk.remoteParticipants.keys.map{it.value}.toSet())}catch(_:Exception){revoke()}}
    private fun foreground():Boolean=runCatching{source.foreground(target)}.getOrDefault(false)
    /** Native Activity calls immediately when backgrounded. Only actual explicitly published screen and SDK-owned visible FGS may survive; no background mic/camera. */
    fun onHostBackground(){main();if(!foreground())enforceBackground()}
    private fun enforceBackground():Boolean {
        consent.invalidate();val sdk=room
        if(sdk==null||screenNonce==null||!fresh()||!published(sdk,Track.Source.SCREEN_SHARE)){revoke();return false}
        try{var changed=false;for(kind in listOf(Track.Source.MICROPHONE,Track.Source.CAMERA)){sdk.localParticipant.getTrackPublication(kind)?.track?.let{it.stop();sdk.localParticipant.unpublishTrack(it,true);changed=true};if(sdk.localParticipant.getTrackPublication(kind)?.track!=null)throw IOException("background-source-stop-failed")};if(changed)emit();return true}catch(_:Exception){revoke();return false}
    }
    /** Actual native host invokes revoke immediately on tab/navigation/logout/revoke; onHostBackground handles explicit active screen only. No background microphone/camera permission is enabled. */
    fun revoke(){main();if(!closed.compareAndSet(false,true))return;consent.invalidate();clearScreen();guard?.cancel();heartbeat?.cancel();events?.cancel();val entry=joined;joined=null;authenticated=null;val sdk=room;room=null;if(sdk!=null)for(kind in listOf(Track.Source.MICROPHONE,Track.Source.CAMERA,Track.Source.SCREEN_SHARE))runCatching{sdk.localParticipant.getTrackPublication(kind)?.track?.let{it.stop();sdk.localParticipant.unpublishTrack(it,true)}};runCatching{sdk?.release()};client?.dispatcher?.cancelAll();client?.connectionPool?.evictAll();client=null;workers.cancel();emit();if(entry!=null)CoroutineScope(Dispatchers.IO).launch{VoiceSdkCallControl.leave(entry,source)}}
    private fun main(){check(Looper.myLooper()==Looper.getMainLooper()){"native main-thread only"}}
    companion object {private const val NOTICE_ID=7832;private const val NOTICE_CHANNEL="phara_experimental_screen"}
}
