package games.friendlyfire.phara

import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate
import org.junit.Assert.*
import org.junit.Test
import java.time.Instant
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/** Future actual OkHttp TLS + WebSocket interceptor proof. Synthetic certificate and tokens only. No Room or devices. */
class VoiceSdkTransportTest {
    @Test fun exactTlsWebSocketAndDenyUnapprovedPath() {
        val cert=HeldCertificate.Builder().commonName("localhost").addSubjectAlternativeName("localhost").build()
        val serverCert=HandshakeCertificates.Builder().heldCertificate(cert).build()
        val clientCert=HandshakeCertificates.Builder().addTrustedCertificate(cert.certificate).build()
        MockWebServer().use { server ->
            server.useHttps(serverCert.sslSocketFactory(),false);server.start()
            val origin=server.url("/").toString().removeSuffix("/")
            val target=VoiceSdkCallControl.Target(origin,"11111111-2222-3333-4444-555555555555",5,7,"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","b".repeat(32))
            val token="synthetic.header.signature";val cookie="__Host-phara_session="+"A".repeat(43)
            val signal="wss:"+origin.substring("https:".length)+"/api/messenger/v1/voice/signal"
            val now=Instant.now();val payload=VoiceSdkCallControl.JoinPayload(VoiceSdkCallControl.View("a".repeat(32),target.room(),7,"p-"+"c".repeat(32),true,false,false,false),signal,token,now.plusSeconds(60))
            val entry=VoiceSdkCallControl.validateJoin(target,payload,cookie,now)!!
            val active=AtomicBoolean(true);val source=object:VoiceSdkCallControl.Source{override fun current(t:VoiceSdkCallControl.Target)=active.get()&&target==t;override fun foreground(t:VoiceSdkCallControl.Target)=current(t);override fun cookieHeader(t:VoiceSdkCallControl.Target)=cookie}
            val client=VoiceSdkTransport.create(entry,source){active.get()}.newBuilder().sslSocketFactory(clientCert.sslSocketFactory(),clientCert.trustManager).build()
            val opened=CountDownLatch(1);val failed=CountDownLatch(1);val closed=CountDownLatch(1)
            server.enqueue(MockResponse().withWebSocketUpgrade(object:WebSocketListener(){override fun onClosing(webSocket:WebSocket,code:Int,reason:String){webSocket.close(code,reason)}}))
            val route=signal+"/rtc?protocol=13&sdk=android&version=2.32.0&capabilities=CAP_PACKET_TRAILER%2CCAP_COMPRESSION_DEFLATE_RAW"
            val socket=client.newWebSocket(Request.Builder().url(route).header("Authorization","Bearer $token").build(),object:WebSocketListener(){override fun onOpen(webSocket:WebSocket,response:Response){opened.countDown()};override fun onClosed(webSocket:WebSocket,code:Int,reason:String){closed.countDown()}})
            assertTrue(opened.await(5,TimeUnit.SECONDS));val request=server.takeRequest(5,TimeUnit.SECONDS)!!
            assertEquals(cookie,request.getHeader("Cookie"));assertEquals(origin,request.getHeader("Origin"));assertEquals("7",request.getHeader("X-Phara-Account"));assertNull(request.getHeader("Authorization"));assertEquals(token,request.requestUrl!!.queryParameter("access_token"));assertEquals(target.client(),request.requestUrl!!.queryParameter("phara_client_id"));assertEquals(VoiceSdkSignalPolicy.CAPABILITIES,request.requestUrl!!.queryParameter("capabilities"))
            socket.close(1000,"synthetic done");closed.await(2,TimeUnit.SECONDS);socket.cancel()
            client.newWebSocket(Request.Builder().url(route.replace("/voice/signal/rtc","/private/rtc")).header("Authorization","Bearer $token").build(),object:WebSocketListener(){override fun onFailure(webSocket:WebSocket,t:Throwable,response:Response?){failed.countDown()}})
            assertTrue(failed.await(5,TimeUnit.SECONDS));assertEquals(1,server.requestCount);active.set(false);client.dispatcher.cancelAll();client.connectionPool.evictAll()
        }
    }
}
