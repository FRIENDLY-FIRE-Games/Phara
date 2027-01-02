# Explicit ordinary Workspace DND successor template (same M074/13)

Parent is exact DND-aware default-off bridge source
0166dd5545c769f7f376ceaff2fd1be376e9dd71714a37ed789e60524893f276.
This template adds only an app environment pass-through in base Compose:
PHARA_PRESENCE_DND_ENABLED defaults to 0; a literal explicit 1 is required.
No ordinary install, existing server, or unrelated module is enabled by
merging/building this source. No numbered migration, secret, mount, port,
private overlay, network, runtime notification/call enablement or host edit.

The existing managed same-schema release chain:
* The fixed sanitized deployment process uses .env first, then .messenger.env,
  exact regular-direct.env and, on private reapply, exact presence.env.
  Arbitrary shell exports are not a supported source of this setting.
* Base compose.yaml is tracked by SOURCE_PINS; it is not one of PRESENCE_PINS.
  The exact new source/artifact receipt must select the changed base SHA:
  bridge 675a17e89a7d7b34dd4a594795800665ea55ee0e92b0448acaf682f3edccdf73;
  successor 645b8f4d39cbd30947e6e103437926bb227f858c292b934769bbe4af7bee165b.
  The private Presence overlay, transition, contract and adapter remain exact
  unchanged pins; the existing Voice and 74/13 owner/catalogue/ACL checks
  must pass. This does not bypass the ordinary deploy or backup gates.
* The app flag is present identically during ordinary target baseline
  recreation and private Presence reapply. It cannot be delayed until the
  final overlay: the first successful target request may enter DND as soon
  as its normal owner service is available. Benefits and rollback protection
  must therefore be established before the target baseline starts.
* No independent notification, quiet, special mention or call policy flag
  is introduced. Existing protected regular Voice/Presence remains in place.
  This activates only the ordinary manual account choice, not delivery
  infrastructure or an independent incoming account-call signal; inbox
  and unread counts remain unchanged.

## Before any live explicit activation (not performed here)

1. Verify actual healthy deployed signed bridge binary/source provenance and
   actual 74/13 ledger, current encrypted backup, existing deployment mutex,
   regular Voice/private Presence topology and no unresolved transition.
   The bridge must already have been deployed and verified while entry OFF.
   Before first activation the old data invariant should still hold: no DND
   rows. A read-only predicate, returning only a boolean, can reuse the
   current exact owner connection and normal protected schema gates:
   SELECT current_database()='phara' AND current_user='phara'
      AND session_user=current_user
      AND (SELECT array_agg(version ORDER BY version)
           FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,74))
      AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_choices
                     WHERE mode NOT IN ('available','away'));
   This does not prove a binary revision or authorize an update.

2. Verify a DND-aware rollback candidate is actually recoverable, not just
   referenced in a plan. The normal vps.sh explicitly does NOT retain rollback
   images; post-commit prune can delete a canonical previous runtime image.
   Preserve/reverify exact signed bridge release source, immutable runtime
   and backup archive bytes and corresponding identity receipt in already
   approved retained artifact storage; prove reimportable by the unchanged
   exact artifact identity verifier. Do not invent a local tag or bypass
   accepted image-retention policy as a workaround. Once DND is allowed, an
   older non-DND-aware binary is not an eligible rollback target, even though
   its schema number is the same. Never clear user statuses to make it start.
   The bridge itself reads DND and permits exiting it with entry flag absent;
   if a signed optional owner epoch is active its authority/config must
   remain available to perform that signed mutation. Optional delivery is
   not enabled by this template.

3. Explicit operator configuration: the standard release pipeline has no
   DND-specific setter; setting a workflow shell variable alone does not reach
   the managed app. The existing deploy owner can update .env without root
   if its actual owner/write permissions and parent-directory access match
   the current successful deployment contract; verify rather than infer
   from the repository. The protected existing smallfile reader requires
   regular nonlinked owned file, one link, bounded size, no group/world write.
   Read only the presence of the literal key in-memory and return only the
   decision; never print .env/private values. Require no DND key or implicit
   reference in later protected env files. Keep those files bit-identical.
   The pure test plan demonstrates deterministic absent/0/1 literal editing
   and rejects duplicate, malformed, multiline, or indirect references.
   Under the exact existing deployment FD9 lock, after verified bridge and
   separate opt-in approval, prepare a same-directory exclusive temporary
   file, preserving uid/gid/mode and all unrelated bytes, with only the
   literal PHARA_PRESENCE_DND_ENABLED=1 value changed/appended. Recheck
   original inode/size/content digest immediately before atomic replacement;
   fsync file and directory. No output of private bytes, no arbitrary source
   path or new secret configuration. Refuse ambiguous grammar/permissions,
   interrupted states, or failed exact-only proof. No such host update is
   performed here. The ordinary later vps.sh next.env operation preserves
   all existing unrelated lines and only replaces its normal image key.

4. With same exact live input set render old bridge and successor using their
   protected ordinary+Voice+Presence chains: before/after configs should
   differ only by app flag (apart from separately verified release image
   identity); verify target ordinary normalization and reapply both have
   literal 1 and all optional alert/ring/mention/quiet flags absent or OFF.
   The existing actual Linux managed private topology guard still applies.
   Apply the normal trusted same-schema deployment and actual readiness,
   and inspect only allowlisted nonsecret flags/current image identity.
   The existing managed adapter collects private Presence flags but does NOT
   collect this new DND flag: separate filtered read-only actual verification
   is needed. Verify app flag 1 only, optional flags absent/OFF, no other
   config/topology drift and authenticated DND capability header/ordinary
   mode action when appropriate. Do not claim activation from built source,
   a successful image upload, or an unverified environment change.

## Local review evidence

Real six canonical Docker Compose renders with sanitized process env and
synthetic env files prove exact bridge (flag ignored even when supplied),
successor default-OFF, explicit owner-only ON, both ordinary and managed
private configurations. Entire model difference is the app flag, all
optional modes absent/OFF; negative service/image/optional/Presence changes
refuse. Windows Compose 2.31 canonical interpolation omits the explicit
false bind option for both original and target; no-interpolate confirms
create_host_path:false on the unchanged exact 12 protected mounts. This
local renderer quirk is NOT a passed actual Linux topology guard, and no
production guard was relaxed. Existing four pure managed contract tests
passed unchanged. Pure literal env plan tests preserve unrelated bytes
and refuse ambiguous syntax. No daemon, production env or host action.

## One-purpose operator helper (prepared source only)

`deploy/presence-dnd-activation.py` is intentionally **not** an ordinary deploy
command or general config editor. It is fixed to actual signed bridge
`a4313ce1efc8db8183962b00b9167ea1714288ef22536284f0edc28521fc4cd4`,
its 74/13 startup semantics, exact checked-in controller and backup helper
hashes, and the existing deployment owner and `/opt/phara/.deploy.lock` FD9.
It must be reviewed and staged independently before use; no live invocation
has been performed. The DND and prospective discussion/M013 changes have
separate settings and authority, even when the owner coordinates a single
release window. This helper never changes `.messenger.env`.

Require actual signed official bridge artifact and original receipt, both
exact app/backup archives independently retained in authorized rollback
storage, and a private owner-only `/opt/phara/.release.dndbridge` (0700)
read-only verification copy of those archives, receipt and exact original
source. Its two Compose files must be the exact topology-transformed live
pair (compose.yaml `61f5d789...`, compose.messenger.yaml `6b333162...`); keep
the two original signed raw Compose files separately in the fixed owned
0700 `raw-signed-compose` child. The helper pins actual transformed source map
`f8132893...`, raw signed source map `9fc13053...`, every actual map path
including vps.sh, verifies the exact topology selector and deterministically
renders raw to the transformed pair in memory. All 12 installed live paths
must match the transformed map in the original Presence marker. Raw source
must never be used in place of transformed live Compose or vice versa. The
staged receipt adapter must be regular 0644 (the backup tool runs UID10001);
no group/world-writable source. Do not expose retained
archives or private config to unapproved destinations. The fixed helper uses
existing `verify-current` and exact archive verifier to check present tags,
archive bytes, live marker/anchors and actual current health under FD9. It
also verifies exact installed backup helper/Compose sources, owner/ledger and
zero DND rows, current app ordinary Presence=1 and optional delivery OFF,
and reobtains both current authenticated backup status receipts through the
existing status-only adapters. Those checks use their existing bounded
short-lived backup containers; they do not capture/restore or recreate live
services. The previous independently verified recovery point and retained
bridge reimportability remain an operator prerequisite, not self-approved by
this helper.

A separate authenticated operator preparation must produce canonical no-LF
JSON `/opt/phara/.dnd-activation-review/approved.json` (private directory
0700, file 0400) only after validating the exact official immutable deployed
bridge artifact and future target source/reviewed controller, exact receipts,
actual current backup images and verified retention. Required fields:
`format:1`, `intent:"enable-ordinary-workspace-dnd"`, `bridge`, `target`
(exact reviewed new source), `createdAt` (Unix, maximum 15 minutes),
`artifactReceiptSHA256`, `artifact:{run,buildAttempt,id,sha256}` (the original
bridge artifact identity), `envSHA256` (private digest of current ordinary
.env bytes, never shown), `markerSHA256:{presence,voice}`, `backupImages`
(workspace and messenger each `{tag,image}`), `backupStatusSHA256` (workspace
and messenger each SHA256 of exact canonical status JSON without LF).
No env values, secrets, account data or arbitrary paths are accepted. This
is not an artifact/backup generator or a way to self-approve a plan. The
operator must bind `target` to the exact protected successor before granting
activation. Keep the approved plan and private original .env evidence under
existing operator restrictions; do not print or transfer private data.

Invocation, only after review and exact explicit approval:
`cd /opt/phara && python3 -B -I <reviewed-helper-path> <approved-plan-sha256>`
(default preflight) and then, if it succeeds and still current,
`python3 -B -I <reviewed-helper-path> --apply <approved-plan-sha256>`.
Outputs only true or false; rechecks all live predicates and all original
bytes under lock in the apply invocation. The helper requires current owned
0600 `.env`, stable inode/content and unchanged later env files, no hidden
interpolation of this key, no duplicate, no pending transition, no preexisting
opt-in. It writes one exclusive same-directory temporary file, preserves
owner/group/mode/other bytes, fsyncs, atomically replaces the exact `.env`,
and rereads exact bytes. No root needed if existing deploy ownership and
writable parent satisfy the guard; otherwise refuse instead of changing
ownership or invoking sudo. On failure after atomic replace, do not assume
nothing changed: inspect only filtered literal state under the same lock.
Never rerun blindly. The current bridge ignores the flag. If the separately
approved successor fails before startup, the flag is latent; retain one
explicit pending activation plan or separately review exact removal/reversion
to the original flag/bytes under FD9 while bridge remains live. Do not
reset any account DND choice to recover an older binary. No other update or
native publication should compete for the same lock/window.

Current synthetic unit evidence: strict intent/digest/freshness, exact
literal edits, ambiguous or later overrides denied, same-directory atomic
replacement retaining exact unrelated bytes and 0600, stale inode and wrong
mode/link denial, cleanup of owned temporary file. No production invocation,
no actual backup/restore or actual managed host acceptance claimed.


### Coordinated DND and M013 successor (review-only order)

After the current native releases complete against original a4313 markers,
prepare one exact protected signed successor source containing the reviewed
canonical M013 controller update and this DND Compose mapping. Do not mix
live source promotion with native publication. Preserve separate approvals,
receipts and FD9 transaction boundaries. First use the exact DND helper on
original a4313, source map f813 and original marker, before M013 promotion.
It only prepares the ordinary `.env` flag; the bridge's existing Compose has
no mapping and cannot activate DND. Then separately review and run the exact
M013 same-image Messenger-only controller promotion/rebind. Its pre-successor
Compose also ignores the ordinary DND flag. It changes the private
`.messenger.env` flag, three controller files, new Messenger anchor and
Presence marker to the measured new controller source map `005e2223...`;
Voice marker remains unchanged. This DND helper intentionally refuses that
post-M013 source/marker and must never be reordered/repinned implicitly.

Only after both configuration stages are actually verified and the exact
M013 transition has closed, run one protected ordinary `same_schema_release`
deploy of the combined successor. Its canonical controller sources must
match the promoted M013 pins; the only additional base Compose change is
the DND app env mapping, transformed by the existing topology selector.
Preserve exact current backup and retained bridge image, all 74/13 owner,
ledger, source, marker, private topology and artifact proofs. Both feature
flags are verified independently after actual deployment; optional delivery
stays OFF. The final target SHA and marker are not prescribed here; the
operator binds actual protected current source and receipts. If DND stage,
M013 stage, or ordinary deploy refuses, stop and retain exact evidence; the
latent DND flag must not flow into an unrelated successor. Any cleanup/revert
requires separately reviewed exact old bytes, current source/marker and FD9
proof, not an automatic retry. Once DND has been persisted, no older
non-DND-aware binary or silent row reset is eligible.


### Combined source integration review

The source-only combined successor includes the exact canonical M013
controller promotion artifacts and the app-only DND Compose mapping; no
native package, web, migration, optional delivery/runtime or production
release workflow input changes. Preserve all independent current discussion
native review/compatibility pins on the actual protected merged base. This
local source branch is not that future signed main and must be forward
integrated onto the actual final native-registration merge after both native
publications complete. Never fabricate that merge SHA.

One original a4313 archive transfer (two immutable archives totaling
242,886,280 bytes,-plus exact 3,129-byte receipt) to the owned retained
`.release.DiscussionArchivesA4313`, then separately reviewed `grouped` local
archive-stage copies to OLD, NEW and `.release.dndbridge` under original FD9.
Allow storage for four complete owner-only archive/receipt pairs, plus source,
current encrypted recovery and official future release staging. Check actual
free space first; no additional network transfer of the old archives, no hard
links or stage reuse after corruption. Supply the exact transformed source
maps and the DND raw-signed-compose child along with the required staged
adapter 0644. The retained original pair is independent of ordinary image
pruning; verify actual reimportability before enabling DND.

Focused local source evidence for the combined revision: exact M013 source
map, operator and archive staging synthetic tests; the DND operator's five
synthetic tests; original controller alignment and mocked deployment suite.
The latter now also exercises absent/inherited or invalid M013 flags,
wrong/partial/future ledger, maintenance markers and exact successful M013
admission without a service command. Actual local Compose config renders of
ordinary/private models preserve already enabled M013 while adding only
DND app flag; an accidental M013 reset is refused. No real Docker daemon,
service starts, secrets, live identity or production flags used. Keep normal
protected CI for this combined source, including `deploy/test-messenger-vps.sh`
with the new M013 cases, dependencies/media/restore checks as triggered, and
exact official pre-SSH `test-controller-alignment-74-13.py`. A Linux-only
synthetic Compose render of the ordinary/private combined model is a
focused acceptance requirement if not covered by its protected runner;
actual Linux managed operator `render_guard` and exact live marker/ledger/
health remain mandatory. No additional native rebuild or package proof is
needed merely for these unchanged product inputs. No actual activation
permission follows from these local source tests.
