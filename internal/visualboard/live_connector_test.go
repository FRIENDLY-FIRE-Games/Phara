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
