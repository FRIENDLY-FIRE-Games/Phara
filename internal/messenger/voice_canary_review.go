package messenger

// Review-only constructor: deliberately unexported and not called by any
// production entry point. The trusted observation collector, owner permission
// verification and real WAN integration are separate blockers. Default voice
// route/configuration is untouched.
import (
    "net/netip"
    "sync"
    "sync/atomic"
    "time"

    "phara/internal/platform"
)

const canaryFreshness = time.Minute

type voiceCanaryPermit struct {
    scope, channel string
    accounts [2]int64
    start, end time.Time
}

type voiceCanaryObservation struct {
    observedAt, siteAt, turnAt time.Time
    router, external, node netip.Addr
    // Trusted collector must independently verify two resolvers per name,
    // one matching A and no AAAA; addresses are normalized before collection.
    site, turn [2]netip.Addr
    dnsVerified, certificateHealthy, runtimeIdentityVerified, revocationHealthy bool
}

type voiceCanaryGate struct {
    permit voiceCanaryPermit
    mu sync.Mutex
    observation atomic.Pointer[voiceCanaryObservation]
    closed atomic.Bool
    requireStatus bool // immutable after construction
    statusDeadline atomic.Pointer[time.Time]
    direct *voiceDirectGateState // distinct immutable owner-supervised policy; nil for strict mode
}

func newVoiceCanaryReviewController(permit voiceCanaryPermit, key string, secret []byte, authorize VoiceAuthorization, transport VoiceRoomTransport) (*VoiceController, *voiceCanaryGate, error) {
    if !platform.ValidID(permit.scope) || !platform.ValidID(permit.channel) || permit.accounts[0] <= 0 || permit.accounts[1] <= 0 || permit.accounts[0] == permit.accounts[1] || !permit.end.After(permit.start) || permit.end.Sub(permit.start) > time.Hour {
        return nil, nil, errVoiceDenied
    }
    v, err := NewVoiceController(permit.scope, key, secret, authorize, transport, 1, 2)
    if err != nil { return nil, nil, err }
    g := &voiceCanaryGate{permit: permit}
    v.canary = g
    return v, g, nil
}

// A value snapshot is immutable once published. No input from HTTP clients can
// set observations; only synthetic tests use this seam until a trusted
// collector has been implemented and independently reviewed.
func (v *VoiceController) observeCanaryReview(o voiceCanaryObservation) bool {
    g := v.canary
    if g == nil || g.requireStatus || g.direct!=nil { return false }
    return v.observeCanaryAndStatusReview(o,nil)
}

// A status-gated controller accepts observations only from the verified paired
// watchdog path. Publish both immutable snapshots while holding one mutex.
func (v *VoiceController) observeCanaryAndStatusReview(o voiceCanaryObservation,status *time.Time) bool {
    g:=v.canary
    if g==nil || g.direct!=nil || g.requireStatus!=(status!=nil) {return false}
    now := v.now()
    g.mu.Lock()
    old := g.observation.Load()
    _, valid := g.observationDeadline(&o, now)
    if g.requireStatus {
        prior:=g.statusDeadline.Load()
        valid=valid && status.After(now) && (prior==nil || prior.After(now))
    }
    if old != nil {
        _, oldValid := g.observationDeadline(old, now)
        valid = valid && oldValid && old.router == o.router && !o.observedAt.Before(old.observedAt) && !o.siteAt.Before(old.siteAt) && !o.turnAt.Before(old.turnAt)
    }
    if !valid || g.closed.Load() || !now.Before(g.permit.end) {
        g.closed.Store(true)
        g.mu.Unlock()
        v.closeCanaryReview()
        return false
    }
    g.observation.Store(&o)
    if status!=nil {deadline:=*status;g.statusDeadline.Store(&deadline)}
    g.mu.Unlock()
    return !g.closed.Load()
}

func canaryPublicIPv4(a netip.Addr) bool {
    if !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() { return false }
    for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3"} {
        if netip.MustParsePrefix(s).Contains(a) { return false }
    }
    return true
}

// Expiry is the earlier of the exact approved window or freshness of any
// independently observed DNS/WAN fact. Never grant a token past that point.
func (g *voiceCanaryGate) deadline(cap platform.Capability, channel string, now time.Time) (time.Time, bool) {
    p := g.permit
    if g.closed.Load() || now.Before(p.start) || !now.Before(p.end) || cap.ServerScope != p.scope || channel != p.channel || (cap.Subject != p.accounts[0] && cap.Subject != p.accounts[1]) { return time.Time{}, false }
    if g.direct!=nil { return g.directDeadline(now) }
    o := g.observation.Load()
    if o == nil { return time.Time{}, false }
    expires, ok := g.observationDeadline(o, now)
    if !ok { g.closed.Store(true); return time.Time{}, false }
    if g.requireStatus {
        status:=g.statusDeadline.Load()
        if status==nil{return time.Time{},false}
        if !now.Before(*status){g.closed.Store(true);return time.Time{},false}
        if status.Before(expires){expires=*status}
    }
    return expires, !g.closed.Load()
}

func (g *voiceCanaryGate) observationDeadline(o *voiceCanaryObservation, now time.Time) (time.Time, bool) {
    if !o.dnsVerified || !o.certificateHealthy || !o.runtimeIdentityVerified || !o.revocationHealthy || !canaryPublicIPv4(o.router) || o.external != o.router || o.node != o.router || o.site != ([2]netip.Addr{o.router,o.router}) || o.turn != ([2]netip.Addr{o.router,o.router}) { return time.Time{}, false }
    expires := g.permit.end
    for _, t := range []time.Time{o.observedAt, o.siteAt, o.turnAt} {
        if t.IsZero() || t.After(now) || !now.Before(t.Add(canaryFreshness)) { return time.Time{}, false }
        if d := t.Add(canaryFreshness); d.Before(expires) { expires = d }
    }
    return expires, true
}

// Sticky operator close: revoke both exact accounts, cancel signaling and
// queue actual private SFU removal, allowing the existing bounded retries.
// A new controller/permit (never an observation refresh) is required to reopen.
func (v *VoiceController) closeCanaryReview() {
    if v.canary == nil { return }
    v.canary.closed.Store(true)
    for _, account := range v.canary.permit.accounts { v.Invalidate(account, v.canary.permit.channel, "", 0) }
}

func (v *VoiceController) canaryAllowed(cap platform.Capability, channel string) bool {
    if v.regularAudioOnly() && v.regular.closed.Load() { return false }
    if v.canary == nil { return true }
    _, ok := v.canary.deadline(cap, channel, v.now()); return ok
}

func (v *VoiceController) publication(muted bool) (bool, []string) {
    if v.canary == nil && !v.regularAudioOnly() { return true, voicePublishSources(muted) }
    if muted { return false, []string{} } // false, never empty-list wildcard publish
    return true, []string{"microphone"}
}
func (v *VoiceController) matchesPublication(grant voiceGrant, muted bool) bool {
    publish, sources := v.publication(muted)
    return grant.CanPublish == publish && sameVoiceSources(grant.CanPublishSources, sources)
}
