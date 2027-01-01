package messenger

import (
    "context"
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
    "time"

    "github.com/gorilla/websocket"
    "phara/internal/platform"
)

func TestActualRingReceiverV2SocketExchange(t *testing.T){
    for _,wrong:=range []bool{false,true}{
        result:=make(chan error,1)
        server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
            conn,e:=(&websocket.Upgrader{}).Upgrade(w,r,nil);if e!=nil{result<-e;return};defer conn.Close()
            conn.SetReadLimit(2048);_ =conn.SetReadDeadline(time.Now().Add(4*time.Second))
            in:=startRingReceiverSocketReader(conn)
            c,e:=exchangeRingReceiverV2(context.Background(),conn,in,platform.RandomID())
            if e==nil{
                if !c.consumed||c.echoed.IsZero(){e=errRingReceiverSocket}else{
                    frame:=ringReceiverDeliveryV2{Type:"ring.receiver.delivery.v2",Connection:c.frame.Connection,Challenge:c.frame.Challenge,Dispatch:platform.RandomID(),Nonce:platform.RandomID()}
                    if e=conn.WriteJSON(frame);e==nil{raw,readErr:=in.next(context.Background(),c.deadline);if readErr!=nil{e=readErr}else if _,ok:=decodeRingReceiverAckV2(raw,frame);!ok{e=errRingReceiverSocket}}
                }
            }
            result<-e
        }))
        conn,_,e:=websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL,"http"),nil);if e!=nil{server.Close();t.Fatal(e)}
        _=conn.SetReadDeadline(time.Now().Add(4*time.Second))
        var c ringReceiverV2Frame
        if e=conn.ReadJSON(&c);e!=nil{t.Fatal(e)}
        echo:=ringReceiverV2Echo{Type:"ring.receiver.echo.v2",Connection:c.Connection,Challenge:c.Challenge}
        if wrong{echo.Challenge=platform.RandomID()}
        raw,_:=json.Marshal(echo);if e=conn.WriteMessage(websocket.TextMessage,raw);e!=nil{t.Fatal(e)}
        if !wrong{
            var frame ringReceiverDeliveryV2
            if e=conn.ReadJSON(&frame);e!=nil{t.Fatal(e)}
            ack:=ringReceiverAckV2{Type:"ring.receiver.ack.v2",Connection:frame.Connection,Challenge:frame.Challenge,Dispatch:frame.Dispatch,Nonce:frame.Nonce}
            raw,_=json.Marshal(ack);if e=conn.WriteMessage(websocket.TextMessage,raw);e!=nil{t.Fatal(e)}
        }
        select{case e=<-result:if (e!=nil)!=wrong{t.Fatal("actual socket exchange mismatch",e)};case <-time.After(5*time.Second):t.Fatal("socket exchange timeout")}
        conn.Close();server.Close()
    }
    t.Log("PASS actual serial WebSocket challenge/echo and bound ACK framing; synthetic application acceptance only")
}
