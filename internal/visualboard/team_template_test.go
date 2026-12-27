package visualboard

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestTeamTemplateNativeCapture(t *testing.T) {
	b := Board{ID: testID(1), SpaceID: 9, Schema: 1, Generation: 1, Revision: 3}
	root, a, z, hidden, outside := testID(22), testID(23), testID(24), testID(25), testID(26)
	g := Geometry{X: 18, Y: 29, Width: 100, Height: 100, Rotation: 30}
	objects := map[ID]Object{
		root:    {ID: root, BoardID: b.ID, Kind: Frame, Revision: 1, Geometry: g},
		a:       {ID: a, BoardID: b.ID, ParentID: root, Kind: Sticky, Revision: 1, Geometry: g},
		z:       {ID: z, BoardID: b.ID, ParentID: root, Kind: Shape, Revision: 1, Geometry: g},
		hidden:  {ID: hidden, BoardID: b.ID, ParentID: root, Kind: Reference, Revision: 1, Geometry: g, ReferenceSlot: testID(27)},
		outside: {ID: outside, BoardID: b.ID, Kind: Shape, Revision: 1, Geometry: g},
	}
	p := PresentationSnapshot{Board: b, Labels: []LabelStyle{{a, "Literal <img>", Sky}, {outside, "PRIVATE OUTSIDE", Mint}}, Lines: []VersionedLine{
		{Line: Line{ID: testID(31), From: Endpoint{Anchor: &Anchor{a, Right}}, To: Endpoint{Anchor: &Anchor{z, Left}}, Color: Sky, Arrow: true}, Revision: 1},
		{Line: Line{ID: testID(32), From: Endpoint{Anchor: &Anchor{a, Right}}, To: Endpoint{Anchor: &Anchor{outside, Left}}, Color: Mint}, Revision: 1},
		{Line: Line{ID: testID(33), From: Endpoint{Anchor: &Anchor{z, Top}}, To: Endpoint{Point: &Point{9999, 9999}}, Color: Rose}, Revision: 1},
	}}
	capture, e := captureTeamTemplate(b, objects, p, root, true)
	wantErr(t, e, nil)
	if !capture.Omitted || len(capture.Objects) != 3 || len(capture.Lines) != 1 || len(capture.Labels) != 1 || capture.Labels[0].Label != "Literal <img>" || capture.Objects[0].Geometry.X != 0 || capture.Objects[0].Geometry.Rotation != 0 || capture.Objects[1].Geometry != g {
		t.Fatal(capture)
	}
	raw, digest, e := encodeTeamTemplate(capture, true)
	wantErr(t, e, nil)
	for _, secret := range []string{string(root), string(a), string(z), string(hidden), string(outside), string(b.ID), "PRIVATE OUTSIDE", "9999", "referenceSlot"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("source data survived anonymous payload", secret)
		}
	}
	decoded, e := decodeTeamTemplate(raw, digest[:], true)
	wantErr(t, e, nil)
	if !reflect.DeepEqual(decoded, capture) {
		t.Fatal("capture changed")
	}
	noText, e := captureTeamTemplate(b, objects, p, root, false)
	wantErr(t, e, nil)
	if noText.Labels[0].Label != "" || noText.Labels[0].Color != Sky || !noText.Omitted {
		t.Fatal(noText)
	}
	_, e = captureTeamTemplate(b, objects, p, hidden, true)
	wantErr(t, e, ErrForbidden)
	corrupt := capture
	corrupt.Lines = append([]TeamTemplateLine(nil), capture.Lines...)
	corrupt.Lines[0].To = 99
	wantErr(t, corrupt.Validate(true), ErrInvalid)
	wantErr(t, capture.Validate(false), ErrInvalid)
}
func testHostedTeamTemplate(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, scope Scope) {
	t.Helper()
	page, e := repo.ReadSnapshot(ctx, scope, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	b := page.Board
	root := testID(961)
	q := TeamTemplateRequest{BoardID: b.ID, FrameID: root, TemplateID: testID(970), TeamID: 1, Generation: b.Generation, Revision: b.Revision, Name: "Workflow team starter", ShareNativeContent: true, IncludeText: true}
	reader := Scope{AccountID: 2, SpaceID: 1}
	for _, denied := range []Scope{reader, {AccountID: 7, SpaceID: 1}, {AccountID: 5, SpaceID: 1}, {AccountID: 3, SpaceID: 2}} {
		_, e = repo.SaveTeamTemplate(ctx, denied, q)
		wantErr(t, e, ErrForbidden)
	}
	unconfirmed := q
	unconfirmed.ShareNativeContent = false
	_, e = repo.SaveTeamTemplate(ctx, scope, unconfirmed)
	wantErr(t, e, ErrInvalid)
	stale := q
	stale.Revision--
	_, e = repo.SaveTeamTemplate(ctx, scope, stale)
	wantErr(t, e, ErrConflict)
	otherTeam := q
	otherTeam.TeamID = 2
	_, e = repo.SaveTeamTemplate(ctx, scope, otherTeam)
	wantErr(t, e, ErrForbidden)
	pins := TeamTemplatePreviewRequest{BoardID: b.ID, FrameID: root, Generation: b.Generation, Revision: b.Revision, TeamID: 1}
	noText, e := repo.PreviewTeamTemplate(ctx, scope, pins)
	wantErr(t, e, nil)
	if noText.IncludeText || !noText.Omitted {
		t.Fatal(noText)
	}
	for _, l := range noText.Layout.Labels {
		if l.Label != "" {
			t.Fatal("default preview text leaked")
		}
	}
	_, e = repo.PreviewTeamTemplate(ctx, reader, pins)
	wantErr(t, e, ErrForbidden)
	pins.IncludeText = true
	reviewed, e := repo.PreviewTeamTemplate(ctx, scope, pins)
	wantErr(t, e, nil)
	if reviewed.Omitted || reviewed.LayoutSHA256 == noText.LayoutSHA256 {
		t.Fatal(reviewed)
	}
	badDigest := q
	badDigest.ExpectedLayoutSHA256 = noText.LayoutSHA256
	_, e = repo.SaveTeamTemplate(ctx, scope, badDigest)
	wantErr(t, e, ErrConflict)
	q.ExpectedLayoutSHA256 = reviewed.LayoutSHA256
	var wg sync.WaitGroup
	var metas [2]TeamTemplateMeta
	var errs [2]error
	for i := range metas {
		wg.Add(1)
		go func(i int) { defer wg.Done(); metas[i], errs[i] = repo.SaveTeamTemplate(ctx, scope, q) }(i)
	}
	wg.Wait()
	for _, e := range errs {
		wantErr(t, e, nil)
	}
	if metas[0] != metas[1] || metas[0].Omitted {
		t.Fatal(metas)
	}
	shared, e := repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, q.TemplateID)
	wantErr(t, e, nil)
	if len(shared.Layout.Objects) != 3 || len(shared.Layout.Labels) != 3 || len(shared.Layout.Lines) != 1 || shared.Layout.Labels[1].Label != "Start" || shared.Layout.Labels[2].Label != "Finish" {
		t.Fatal(shared)
	}
	raw, e := json.Marshal(shared)
	wantErr(t, e, nil)
	for _, secret := range []string{string(root), string(b.ID), string(testID(962)), string(testID(963)), string(testID(964)), "source_frame_id", "creator_id"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private source ID projected")
		}
	}
	var count, revision int64
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM phara_board_team_templates WHERE source_board_id=$1::uuid),revision FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID)).Scan(&count, &revision)
	wantErr(t, e, nil)
	if count != 1 || revision != b.Revision {
		t.Fatal("duplicate capture or structural mutation", count, revision)
	}
	changed := q
	changed.IncludeText = false
	_, e = repo.SaveTeamTemplate(ctx, scope, changed)
	wantErr(t, e, ErrConflict)
	changed.TemplateID = testID(971)
	changed.ExpectedLayoutSHA256 = noText.LayoutSHA256
	meta, e := repo.SaveTeamTemplate(ctx, scope, changed)
	wantErr(t, e, nil)
	if !meta.Omitted {
		t.Fatal("omitted text not signalled")
	}
	silent, e := repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, changed.TemplateID)
	wantErr(t, e, nil)
	for _, l := range silent.Layout.Labels {
		if l.Label != "" {
			t.Fatal("unshared label leaked")
		}
	}
	for _, denied := range []Scope{{AccountID: 7, SpaceID: 1}, {AccountID: 5, SpaceID: 1}, {AccountID: 3, SpaceID: 2}} {
		_, e = repo.ReadTeamTemplate(ctx, denied, b.ID, b.Generation, 1, q.TemplateID)
		wantErr(t, e, ErrForbidden)
	}
	_, e = repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 2, q.TemplateID)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2`)
	wantErr(t, e, nil)
	_, e = repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, q.TemplateID)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_team_members VALUES(1,2); DELETE FROM phara_space_teams WHERE space_id=1 AND team_id=1`)
	wantErr(t, e, nil)
	_, e = repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, q.TemplateID)
	wantErr(t, e, ErrForbidden)
	_, e = repo.SaveTeamTemplate(ctx, scope, q)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_space_teams VALUES(1,1,'reader'); UPDATE fixture_members SET role='' WHERE space_id=1 AND account_id=2`)
	wantErr(t, e, nil)
	_, e = repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, q.TemplateID)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=1 AND account_id=2`)
	wantErr(t, e, nil)
	_, e = repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, q.TemplateID)
	wantErr(t, e, nil)
	if _, e = pool.Exec(ctx, `UPDATE phara_board_team_templates SET name='changed' WHERE source_board_id=$1::uuid`, string(b.ID)); e == nil {
		t.Fatal("immutable template directly updated")
	}
}
