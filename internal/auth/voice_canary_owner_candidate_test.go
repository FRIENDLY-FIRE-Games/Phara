package auth

import (
	"strings"
	"testing"
	"time"
)

func voiceCanaryOwnerTestAction(t *testing.T) (voiceCanaryPreparedAction, freshOwnerAuthority, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC)
	a := freshOwnerAuthority{id: 7, epoch: 5, revision: 12, scope: "11111111-1111-4111-8111-111111111111", sessionDigest: [32]byte{4}, expires: now.Add(time.Hour)}
	i := voiceCanaryOwnerIntent{Scope: a.scope, Channel: "22222222-2222-4222-8222-222222222222", Accounts: [2]int64{8, 9}, ManifestSHA256: strings.Repeat("a",64), MembershipSHA256: strings.Repeat("b",64), MaintenanceSHA256: strings.Repeat("c",64), StartUnix: now.Add(30*time.Second).Unix(), EndUnix: now.Add(30*time.Minute).Unix()}
	digest, ok := voiceCanaryOwnerDigest(i)
	if !ok { t.Fatal("invalid fixture intent") }
	p := voiceCanaryPreparedAction{id:"33333333-3333-4333-8333-333333333333", purpose:voiceCanaryOwnerPurpose, state:"prepared", actor:a.id, epoch:a.epoch, revision:a.revision, session:append([]byte(nil),a.sessionDigest[:]...), digest: append([]byte(nil),digest[:]...), issued:now.Add(-time.Second), deadline:now.Add(time.Minute), intent:i}
	return p,a,now
}

func TestVoiceCanaryOwnerReviewExactBinding(t *testing.T) {
	p,a,now := voiceCanaryOwnerTestAction(t)
	if !p.matches(a,now) { t.Fatal("valid prepared binding rejected") }
	if label, ok := freshOwnerVoiceCanary.auditAction(); !ok || label != "messenger.voice-canary-approve" { t.Fatal("unapproved audit purpose") }
	// Presence catalogue deliberately registered a third distinct typed purpose.
	// Verify the entire uint8 namespace: all five exact labels, no unknowns.
	known := map[freshOwnerPurpose]string{
		freshOwnerMandatoryQuiet: "settings.notification-quiet-hours-mandatory",
		freshOwnerVoiceCanary: "messenger.voice-canary-approve",
		freshOwnerPresenceCatalogue: "settings.presence-catalogue",
		freshOwnerProspectiveQuietEpoch: "settings.notification-quiet-prospective-epoch",
		freshOwnerVirginQuietEpoch: "settings.notification-quiet-virgin-closure",
	}
	if len(known) != 5 { t.Fatal("owner purpose collision") }
	for n := 0; n <= 255; n++ {
		purpose := freshOwnerPurpose(n)
		want, allowed := known[purpose]
		label, ok := purpose.auditAction()
		if ok != allowed || label != want { t.Fatalf("owner purpose %d not exact", n) }
	}
	for _, tc := range []struct { name string; change func(*voiceCanaryPreparedAction,*freshOwnerAuthority,*time.Time) }{
		{"actor",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){a.id++}},
		{"scope",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){a.scope=p.intent.Channel}},
		{"session",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){a.sessionDigest[0]++}},
		{"epoch",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){a.epoch++}},
		{"role-ABA-revision",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){a.revision++}},
		{"wrong-purpose",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.purpose="phara.settings.quiet-hours.mandatory.v1"}},
		{"already-approved",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.state="approved"}},
		{"revoked",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.state="revoked"}},
		{"changed-digest",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.digest[0]++}},
		{"changed-channel",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.Channel=p.intent.Scope}},
		{"changed-account",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.Accounts[1]++}},
		{"changed-manifest",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.ManifestSHA256=p.intent.MembershipSHA256}},
		{"changed-membership",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.MembershipSHA256=p.intent.ManifestSHA256}},
		{"changed-maintenance",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.MaintenanceSHA256=p.intent.ManifestSHA256}},
		{"changed-window",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.EndUnix++}},
		{"future-issued",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.issued=n.Add(time.Second)}},
		{"expired-action",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){*n=p.deadline}},
		{"expired-session",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){a.expires=*n}},
		{"oversized-challenge",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.deadline=p.issued.Add(freshOwnerActionTTL+time.Second)}},
		{"past-start",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){*n=time.Unix(p.intent.StartUnix+1,0)}},
		{"future-start-too-far",func(p *voiceCanaryPreparedAction,a *freshOwnerAuthority,n *time.Time){p.intent.StartUnix=n.Add(time.Hour+time.Second).Unix();p.intent.EndUnix=p.intent.StartUnix+3600;d,_:=voiceCanaryOwnerDigest(p.intent);p.digest=d[:]}},
	} {
		t.Run(tc.name,func(t *testing.T){ p,a,now:=voiceCanaryOwnerTestAction(t); tc.change(&p,&a,&now); if p.matches(a,now){ t.Fatal("invalid binding accepted") } })
	}
}

func TestVoiceCanaryOwnerReviewCanonicalIntent(t *testing.T) {
	p,_,_:=voiceCanaryOwnerTestAction(t)
	if d,ok:=voiceCanaryOwnerDigest(p.intent); !ok || d==([32]byte{}) { t.Fatal("digest failed") }
	for _,tc:=range []struct{name string;change func(*voiceCanaryOwnerIntent)}{
		{"zero-account",func(i *voiceCanaryOwnerIntent){i.Accounts[0]=0}},
		{"same-account",func(i *voiceCanaryOwnerIntent){i.Accounts[1]=i.Accounts[0]}},
		{"unordered-account",func(i *voiceCanaryOwnerIntent){i.Accounts=[2]int64{9,8}}},
		{"bad-scope",func(i *voiceCanaryOwnerIntent){i.Scope="not-a-scope"}},
		{"bad-channel",func(i *voiceCanaryOwnerIntent){i.Channel="00000000-0000-0000-0000-000000000000"}},
		{"upper-hash",func(i *voiceCanaryOwnerIntent){i.ManifestSHA256=strings.ToUpper(i.ManifestSHA256)}},
		{"zero-hash",func(i *voiceCanaryOwnerIntent){i.MembershipSHA256=strings.Repeat("0",64)}},
		{"short-hash",func(i *voiceCanaryOwnerIntent){i.MaintenanceSHA256="aa"}},
		{"long-window",func(i *voiceCanaryOwnerIntent){i.EndUnix=i.StartUnix+3601}},
		{"zero-window",func(i *voiceCanaryOwnerIntent){i.EndUnix=i.StartUnix}},
	} { t.Run(tc.name,func(t *testing.T){i:=p.intent;tc.change(&i);if _,ok:=voiceCanaryOwnerDigest(i);ok{t.Fatal("bad intent accepted")}}) }
}
