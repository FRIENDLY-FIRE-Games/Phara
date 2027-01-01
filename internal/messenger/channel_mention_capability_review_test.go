package messenger

import (
 "bytes"
 "context"
 "encoding/json"
 "testing"
)
func TestOrdinaryMentionCapabilityAndLiteralHistory(t *testing.T){
 if caps:=(Server{}).ordinaryMentionCapabilities(context.Background(),7);len(caps)!=0{t.Fatal("ordinary default capability")}
 const scope="11111111-1111-1111-1111-111111111111"
 raw:=json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hi "},{"type":"channelMention","attrs":{"kind":"here","serverScope":"11111111-1111-1111-1111-111111111111"}}]}]}`)
 normalized,e:=normalizeChannelMentionReviewBody(raw,scope);if e!=nil{t.Fatal(e)}
 original:=bytes.Clone(normalized.JSON);m:=Message{Body:normalized.JSON,PlainText:normalized.PlainText,Version:1,Seq:1}
 if e=projectChannelMentionRead(&m,scope,false);e!=nil{t.Fatal(e)}
 if bytes.Contains(m.Body,[]byte("\"channelMention\""))||m.PlainText!="Hi @here"||m.Version!=1||m.Seq!=1||!bytes.Equal(original,normalized.JSON){t.Fatal("literal projection changed persisted identity or text")}
 normal,e:=NormalizeMessageBody(m.Body,scope);if e!=nil||len(normal.ChannelMentions)!=0||normal.PlainText!=m.PlainText{t.Fatal("ordinary parser must accept literal history",e)}
 if _,e=NormalizeMessageBody(original,scope);e==nil{t.Fatal("ordinary new sender accepted typed atom")}
 normalRaw:=json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"@all @here channelMention"}]}]}`)
 n:=Message{Body:normalRaw,PlainText:"@all @here channelMention"}
 if e=projectChannelMentionRead(&n,scope,false);e!=nil||!bytes.Equal(n.Body,normalRaw){t.Fatal("ordinary history not untouched",e)}
}
