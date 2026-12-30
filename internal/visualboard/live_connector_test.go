package visualboard

import (
    "errors"
    "testing"
)

func TestLiveConnectorExactEndpointCAS(t *testing.T) {
    frame := ID("10000000-0000-4000-8000-000000000001")
    shape := ID("10000000-0000-4000-8000-000000000002")
    root := ID("10000000-0000-4000-8000-000000000003")
    line := ID("10000000-0000-4000-8000-000000000004")
    q := LiveConnectorRequest{
        Operation: OperationIdentity{Protocol: SchemaVersion, BoardID: frame, ClientID: shape, OpID: root, Generation: 1, BaseSeq: 1},
        LineID: line, From: Anchor{ObjectID: frame, Side: Top}, To: Anchor{ObjectID: shape, Side: Bottom}, FromExpected: 2, ToExpected: 3, Color: Sky, Arrow: true,
    }
    digest, err := liveConnectorDigest(q)
    if err != nil { t.Fatal(err) }
    objects := map[ID]Object{
        frame: {ID: frame, Kind: Frame, Revision: 2},
        shape: {ID: shape, ParentID: frame, Kind: Shape, Revision: 3},
        root: {ID: root, Kind: Text, Revision: 1},
    }
    targets, err := connectorLeaseVersions(objects, q)
    if err != nil || len(targets) != 1 || targets[0].ID != frame || targets[0].Expected != 2 { t.Fatalf("ancestor lease: %v %v", targets,err) }
    reverse := q
    reverse.From, reverse.To = q.To, q.From
    reverse.FromExpected, reverse.ToExpected = q.ToExpected, q.FromExpected
    targets, err = connectorLeaseVersions(objects, reverse)
    if err != nil || len(targets) != 1 || targets[0].ID != frame { t.Fatalf("reverse ancestor lease: %v %v",targets,err) }
    unrelated := q
    unrelated.To = Anchor{ObjectID: root, Side: Left}; unrelated.ToExpected = 1
    targets, err = connectorLeaseVersions(objects, unrelated)
    if err != nil || len(targets) != 2 { t.Fatalf("distinct branch leases: %v %v",targets,err) }
    stale := q; stale.ToExpected--
    if _, err := connectorLeaseVersions(objects, stale); !errors.Is(err, ErrConflict) { t.Fatalf("descendant stale CAS: %v",err) }
    ref := objects[shape]; ref.Kind = Reference; objects[shape]=ref
    if _, err := connectorLeaseVersions(objects,q); !errors.Is(err, ErrForbidden) { t.Fatalf("reference anchor: %v",err) }
    for _, change := range []LiveConnectorRequest{reverse, unrelated, stale, func() LiveConnectorRequest { x:=q; x.Arrow=false; return x }(), func() LiveConnectorRequest { x:=q; x.Color=Rose; return x }()} {
        changed, err := liveConnectorDigest(change)
        if err != nil || changed==digest { t.Fatalf("digest did not bind exact operation: %v",err) }
    }
    for _, change := range []LiveConnectorRequest{func() LiveConnectorRequest { x:=q; x.To=x.From; return x }(), func() LiveConnectorRequest { x:=q; x.To.Side="injected"; return x }(), func() LiveConnectorRequest { x:=q; x.Color="invalid"; return x }(),func() LiveConnectorRequest { x:=q; x.ToExpected=0; return x }()} {
        if err := change.Validate(); !errors.Is(err,ErrInvalid) { t.Fatalf("invalid connector admitted: %v",err) }
    }
}

func TestLiveConnectorMutationCAS(t *testing.T) {
    frame := ID("10000000-0000-4000-8000-000000000001")
    shape := ID("10000000-0000-4000-8000-000000000002")
    line := ID("10000000-0000-4000-8000-000000000003")
    q := LiveConnectorMutationRequest{Connector: LiveConnectorRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:frame,ClientID:shape,OpID:line,Generation:1,BaseSeq:3},LineID:line,From:Anchor{ObjectID:frame,Side:Top},To:Anchor{ObjectID:shape,Side:Bottom},FromExpected:1,ToExpected:2,Color:Mint,Arrow:false},Action:Updated,Expected:1}
    original := Line{ID:line,From:Endpoint{Anchor:&q.Connector.From},To:Endpoint{Anchor:&q.Connector.To},Color:Sky,Arrow:true}
    old := PresentationSnapshot{Lines:[]VersionedLine{{Line:original,Revision:1}}}
    digest,e := liveConnectorMutationDigest(q); if e != nil {t.Fatal(e)}
    c,e := connectorChange(old,q); if e!=nil || c.Action!=Updated || c.Line==nil || c.Line.Color!=Mint || c.Line.Arrow || *c.Line.From.Anchor!=*original.From.Anchor || *c.Line.To.Anchor!=*original.To.Anchor {t.Fatalf("style-only mutation: %v %v",c,e)}
    stale := q;stale.Expected=2;if _,e=connectorChange(old,stale);!errors.Is(e,ErrConflict){t.Fatalf("stale revision admitted: %v",e)}
    moved:=q;moved.Connector.From.Side=Left;if _,e=connectorChange(old,moved);!errors.Is(e,ErrConflict){t.Fatalf("anchor substitution admitted: %v",e)}
    erase:=q;erase.Action=Deleted;erase.Confirm=true;erase.Connector.Color=Sky;erase.Connector.Arrow=true
    deletionHash,e:=liveConnectorMutationDigest(erase);if e!=nil||deletionHash==digest{t.Fatal("distinct mutation digest",e)}
    c,e=connectorChange(old,erase);if e!=nil||c.Action!=Deleted||c.Line!=nil{t.Fatalf("explicit tombstone: %v %v",c,e)}
    erase.Confirm=false;if _,e=liveConnectorMutationDigest(erase);!errors.Is(e,ErrInvalid){t.Fatalf("unconfirmed delete admitted: %v",e)}
    if _,e=connectorChange(PresentationSnapshot{},q);!errors.Is(e,ErrConflict){t.Fatalf("missing/tombstoned connector admitted: %v",e)}
}

func TestLiveConnectorReanchorCAS(t *testing.T) {
    frame:=ID("10000000-0000-4000-8000-000000000001"); child:=ID("10000000-0000-4000-8000-000000000002"); root:=ID("10000000-0000-4000-8000-000000000003"); line:=ID("10000000-0000-4000-8000-000000000004")
    q:=LiveConnectorReanchorRequest{Connector:LiveConnectorRequest{Operation:OperationIdentity{Protocol:SchemaVersion,BoardID:frame,ClientID:child,OpID:line,Generation:1,BaseSeq:3},LineID:line,From:Anchor{ObjectID:child,Side:Top},To:Anchor{ObjectID:root,Side:Bottom},FromExpected:2,ToExpected:3,Color:Rose,Arrow:true},Expected:1,End:"from",New:Anchor{ObjectID:frame,Side:Left},NewExpected:1}
    objects:=map[ID]Object{frame:{ID:frame,Kind:Frame,Revision:1},child:{ID:child,Kind:Sticky,ParentID:frame,Revision:2},root:{ID:root,Kind:Text,Revision:3}}
    digest,e:=liveConnectorReanchorDigest(q);if e!=nil{t.Fatal(e)}
    lease,e:=reanchorLeaseVersions(objects,q);if e!=nil||len(lease)!=2||lease[0].ID!=frame||lease[1].ID!=root{t.Fatalf("union collapse: %v %v",lease,e)}
    stale:=q;stale.NewExpected++;if _,e=reanchorLeaseVersions(objects,stale);!errors.Is(e,ErrConflict){t.Fatalf("stale destination: %v",e)}
    same:=q;same.New=Anchor{ObjectID:child,Side:Left};same.NewExpected=2;lease,e=reanchorLeaseVersions(objects,same);if e!=nil||len(lease)!=2||lease[0].ID!=child{t.Fatalf("same-object side dedup: %v %v",lease,e)}
    invalid:=q;invalid.New.ObjectID=root;if _,e=liveConnectorReanchorDigest(invalid);!errors.Is(e,ErrInvalid){t.Fatalf("self endpoint: %v",e)}
    changed,e:=liveConnectorReanchorDigest(same);if e!=nil||changed==digest{t.Fatal("new anchor digest missing",e)}
    old:=PresentationSnapshot{Lines:[]VersionedLine{{Line:Line{ID:line,From:Endpoint{Anchor:&q.Connector.From},To:Endpoint{Anchor:&q.Connector.To},Color:Rose,Arrow:true},Revision:1}}}
    c,e:=reanchorChange(old,q);if e!=nil||c.Line==nil||c.Line.ID!=line||*c.Line.From.Anchor!=q.New||*c.Line.To.Anchor!=q.Connector.To||c.Line.Color!=Rose||!c.Line.Arrow{t.Fatalf("exact mutation: %v %v",c,e)}
    attack:=q;attack.Connector.Color=Mint;if _,e=reanchorChange(old,attack);!errors.Is(e,ErrConflict){t.Fatalf("arbitrary style replacement: %v",e)}
    attack=q;attack.Connector.From.Side=Bottom;if _,e=reanchorChange(old,attack);!errors.Is(e,ErrConflict){t.Fatalf("old anchor substitution: %v",e)}
}
