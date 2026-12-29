package games.friendlyfire.phara

import okhttp3.CookieJar
import okhttp3.OkHttpClient
import java.io.IOException
import java.net.Proxy
import java.time.Instant
import java.util.concurrent.TimeUnit

/** Dedicated SDK transport; no cloud requests, redirect, credential log, arbitrary origin or guest request. */
internal object VoiceSdkTransport {
    fun create(entry:VoiceSdkCallControl.Join,source:VoiceSdkCallControl.Source,current:()->Boolean):OkHttpClient =
        OkHttpClient.Builder().cookieJar(CookieJar.NO_COOKIES).followRedirects(false).followSslRedirects(false).retryOnConnectionFailure(false).proxy(Proxy.NO_PROXY).connectTimeout(7,TimeUnit.SECONDS).readTimeout(7,TimeUnit.SECONDS).addInterceptor { chain ->
            val req=chain.request()
            if(!current()||!entry.expires.isAfter(Instant.now())||!VoiceSdkCallControl.current(entry,source))throw IOException("voice-scope-ended")
            val plan=VoiceSdkSignalPolicy.plan(entry.scope,req.url.toString(),req.method,req.header("Authorization"),entry.token,entry.cookie,true)?:throw IOException("voice-signal-denied")
            val builder=req.newBuilder().url(plan.url)
            for(header in listOf("Authorization","Cookie","Host","Proxy-Authorization","Referer","X-Phara-Capability","X-Phara-Gateway-Key","X-Forwarded-Host","X-Forwarded-Proto","X-Forwarded-For","X-Forwarded-Uri"))builder.removeHeader(header)
            val request=builder.header("Cookie",plan.cookie).header("Origin",plan.origin).header("X-Phara-Account",plan.account).build()
            if(!current()||!VoiceSdkCallControl.current(entry,source))throw IOException("voice-scope-ended")
            try{chain.proceed(request)}catch(_:IOException){throw IOException("voice-signal-failed")}
        }.build()
}
