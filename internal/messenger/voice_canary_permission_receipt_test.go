package messenger

// Review-only normalization of actual RoomService JSON receipt. LiveKit
// v1.14.1 pins protocol 74479d5d92ba; Twirp defaults to original proto names
// (snake_case) and emitted defaults. Never infer denied/allowed from an absent
// bool, a null, conflicting aliases or unknown TrackSource. No raw fields or
// identities are logged by this helper.
import (
    "bytes"
    "encoding/json"
    "errors"
    "io"
    "testing"
)

type canaryPermissionReceipt struct {
    publish, subscribe, data bool
    sources [5]int // pinned TrackSource enumerations; zero reserved/unknown
    snakeFields, camelFields int
}

func (r canaryPermissionReceipt) audioOnly() bool {
    return r.publish && r.subscribe && !r.data && r.sources == [5]int{0,0,1,0,0}
}

func canaryReceiptObject(raw json.RawMessage) (map[string]json.RawMessage,error) {
    d:=json.NewDecoder(bytes.NewReader(raw));tok,err:=d.Token()
    if err!=nil || tok!=json.Delim('{'){return nil,errors.New("permission-not-object")}
    out:=map[string]json.RawMessage{}
    for d.More(){key,err:=d.Token();if err!=nil{return nil,errors.New("permission-key-invalid")};name,ok:=key.(string);if !ok{return nil,errors.New("permission-key-invalid")}
        if _,ok=out[name];ok{return nil,errors.New("permission-duplicate-key")}
        var value json.RawMessage;if d.Decode(&value)!=nil{return nil,errors.New("permission-value-invalid")};out[name]=value
    }
    if tok,err=d.Token();err!=nil || tok!=json.Delim('}'){return nil,errors.New("permission-object-incomplete")}
    if _,err=d.Token();err!=io.EOF{return nil,errors.New("permission-trailing-data")}
    return out,nil
}

func canaryReceiptAlias[T comparable](fields map[string]json.RawMessage,camel,snake string,decode func(json.RawMessage)(T,error),r *canaryPermissionReceipt)(T,error){
    var result T;found:=false
    for i,name:=range []string{camel,snake}{
        raw,ok:=fields[name];if !ok{continue}
        if i==0{r.camelFields++}else{r.snakeFields++}
        value,err:=decode(raw);if err!=nil{return result,err}
        if found&&result!=value{return result,errors.New("permission-alias-conflict")}
        result=value;found=true
    }
    if !found{return result,errors.New("permission-required-field-missing")}
    return result,nil
}

func canaryReceiptBool(raw json.RawMessage)(bool,error){
    switch string(bytes.TrimSpace(raw)){case "true":return true,nil;case "false":return false,nil;default:return false,errors.New("permission-boolean-invalid")}
}
func canaryReceiptSources(raw json.RawMessage)([5]int,error){
    var counts [5]int
    if raw=bytes.TrimSpace(raw);len(raw)==0||raw[0]!='['{return counts,errors.New("permission-sources-not-array")}
    var sources []json.RawMessage;if json.Unmarshal(raw,&sources)!=nil||len(sources)>4{return counts,errors.New("permission-sources-invalid")}
    for _,source:=range sources{number:=voiceSourceNumber(bytes.TrimSpace(source));if number<1||number>4{return counts,errors.New("permission-source-unknown")};counts[number]++;if counts[number]>1{return counts,errors.New("permission-source-duplicate")}}
    return counts,nil
}

func normalizeCanaryPermissionReceipt(raw json.RawMessage)(canaryPermissionReceipt,error){
    var r canaryPermissionReceipt
    fields,err:=canaryReceiptObject(raw);if err!=nil{return r,err}
    if r.publish,err=canaryReceiptAlias(fields,"canPublish","can_publish",canaryReceiptBool,&r);err!=nil{return r,err}
    if r.subscribe,err=canaryReceiptAlias(fields,"canSubscribe","can_subscribe",canaryReceiptBool,&r);err!=nil{return r,err}
    if r.data,err=canaryReceiptAlias(fields,"canPublishData","can_publish_data",canaryReceiptBool,&r);err!=nil{return r,err}
    if r.sources,err=canaryReceiptAlias(fields,"canPublishSources","can_publish_sources",canaryReceiptSources,&r);err!=nil{return r,err}
    return r,nil
}

func TestVoiceCanaryPermissionReceipt(t *testing.T){
    for _,raw:=range []string{
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":["MICROPHONE"],"hidden":false}`,
        `{"canPublish":true,"canSubscribe":true,"canPublishData":false,"canPublishSources":[2]}`,
        `{"canPublish":true,"can_subscribe":true,"canPublishData":false,"can_publish_sources":[2]}`,
        `{"canPublish":true,"can_publish":true,"canSubscribe":true,"can_subscribe":true,"canPublishData":false,"can_publish_data":false,"canPublishSources":[2],"can_publish_sources":["MICROPHONE"]}`,
    }{r,err:=normalizeCanaryPermissionReceipt(json.RawMessage(raw));if err!=nil||!r.audioOnly(){t.Fatal("valid pinned permission schema rejected",err)}}
    for _,raw:=range []string{
        `null`, `[]`, `{}`, `{"can_publish":true,"can_subscribe":true,"can_publish_sources":[2]}`,
        `{"can_publish":true,"canPublish":false,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"canPublishData":true,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2],"canPublishSources":[1]}`,
        `{"can_publish":true,"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":null,"can_publish_sources":[2]}`,
        `{"can_publish":1,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":null}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2,2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[0]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":["unknown"]}`,
    }{if _,err:=normalizeCanaryPermissionReceipt(json.RawMessage(raw));err==nil{t.Fatal("invalid or ambiguous permission receipt accepted")}}
    for _,raw:=range []string{
        `{"can_publish":false,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":false,"can_publish_data":false,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":true,"can_publish_sources":[2]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[1]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2,3]}`,
        `{"can_publish":true,"can_subscribe":true,"can_publish_data":false,"can_publish_sources":[2,4]}`,
    }{r,err:=normalizeCanaryPermissionReceipt(json.RawMessage(raw));if err!=nil||r.audioOnly(){t.Fatal("valid but forbidden permission did not fail gate",err)}}
}
