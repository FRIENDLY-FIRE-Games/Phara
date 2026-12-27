# Messenger message attachments (M008, backend contract)

## API for clients

`GET /api/messenger/v1/session` advertises `message-attachments-v1` only when new uploads are enabled with a verified disk guard. The original JSON message API and old idempotency hash are unchanged.

To send files, use `POST /api/messenger/v1/channels/{channelId}/messages` with browser `FormData`:

```ts
const form = new FormData();
form.append("message", JSON.stringify({clientMessageId, schemaVersion: 1, body, /* optional reference, threadRootId */}));
for (const file of files) form.append("files", file, file.name);
// Use existing exact account/server scope; do not set Content-Type manually.
await fetch(`/api/messenger/v1/channels/${channelId}/messages`, {
  method: "POST", credentials: "same-origin", redirect: "error", cache: "no-store",
  headers: {Accept: "application/json", "X-Phara-Account": String(accountId)}, body: form
});
```

First field **must** be message JSON, then 1–4 `files` binary parts. Attachment-only message body is the existing canonical empty doc `{"type":"doc","content":[{"type":"paragraph"}]}`. Selection stays client-local until Send; no preupload API or orphan state. A retry uses the same client message UUID, canonical draft, file order, names and bytes: exact retry returns original message/attachment IDs (HTTP 200); different content under same ID returns 409. Successful new send 201. Existing response/history/replay/thread/search/pins carry optional `message.attachments: [{id,filename,size,contentType}]` with stable server UUIDs, size bytes and informational server-sniffed type. No inline file bytes in realtime/history, no arbitrary URL or source copy. A forwarded reference stays subject to original source visibility; it does not duplicate attachments or grant their bytes to another channel.

Download only after explicit user action: authenticated `GET /api/messenger/v1/channels/{channelId}/messages/{messageId}/attachments/{attachmentId}` with the same active `X-Phara-Account` header, exact server origin, same-origin cookies and redirect denied. Response is `application/octet-stream`, constant `Content-Disposition: attachment; filename="attachment"`, `nosniff`, CSP sandbox/no default source, `private, no-store`, same-origin resource policy. Actual validated filename comes from authenticated message metadata (not response headers, which may be logged). Save a short-lived Blob/ObjectURL with that name through the client’s trusted download action; revoke object URL afterwards. Do not mount Blob as executable HTML, SVG, iframe, image preview or navigation; no anonymous links, public sharing, server-side remote fetch or executable inline. No automatic extraction or malware scan is claimed.

Errors: 400 invalid metadata/file name/empty file, 413 too large/many, 409 idempotency conflict, 429 rate/concurrency (Retry-After), 507 attachment quota/physical DB/free disk unavailable, 503 new uploads disabled, ordinary 401/403/404 for current auth/channel/message restrictions. Existing stored files remain downloadable by authorized members while new uploads are disabled.

## Small bounded first release

- 5 MiB/file, 4 files and 8 MiB total per message; 16 MiB/128 files per account, 24 MiB/256 per channel, 32 MiB/512 total across the messenger DB. These are deliberately conservative initial limits given the independent recovery scratch/ciphertext cap; not a large-media service.
- Two concurrent upload bodies and four concurrent downloads per single existing messenger process, account-specific rate buckets bounded to 4096 accounts and existing message rate. Existing server read/write timeouts remain. Strict multipart length limit, no `ParseMultipartForm`/plaintext spool, no trust in declared MIME.
- One transactional message + attachment rows + outbox; quota serialized using an independent advisory transaction lock. Exact body/file hashes bind idempotency; rollback never leaves staged attachments. Payloads are in the independent messenger DB, not workspace storage or a public file directory.
- Existing exact active channel membership, private membership interval, hide, thread visibility and deletion predicates are reused. Scope/session revocation checked before upload body, after read and in transaction; current authorization before download. Global message delete purges payload in the same DB transaction. Hide/member leave/session revocation deny that viewer without deleting shared content for other members; archived channel data is not accessible and is retained until explicit deletion. No silent auto-deletion of other members' files; encrypted retained older backups may contain previously deleted data until rotation.
- Physical `pg_database_size` must leave a conservative 4× new payload margin within 64 MiB before a new upload; logical quotas are enforced separately. Existing text growth and external writes remain independent and can eventually consume capacity, so quotas never promise unlimited retention or a permanent recovery guarantee. Backup still fails closed at existing 96 MiB ciphertext cap/256 MiB non-swappable scratch.

## Deployment and recovery gate (default OFF)

Normal Compose creates a separate **empty read-only** named `messenger-attachment-space-probe` volume, not a mount of DB files. Only an explicit validated `PHARA_MESSENGER_ATTACHMENTS_ENABLED=true` in the protected `.messenger.env` can activate new uploads; inherited shell/base env cannot override. The deployment verifies exact Compose-owned local DB and probe volumes, no driver options/bind mounts, canonical volume paths and same backing device, available disk ≥1 GiB + 64 MiB. Runtime verifies that `/run/phara-messenger-space` is the exact read-only mount and checks its available filesystem blocks before body read and inside serialized write transaction. Unknown/insufficient storage fails closed; no DB superuser/host filesystem grant or raw DB volume mount. Non-Linux runtime remains upload-disabled.

First deploy M008 with flag false; existing M007 recovery point authenticates rollback before migration. Existing M007 encrypted archives and HMAC format remain supported: M008's manifest additionally records exact attachment table count and total bytes from the same exported snapshot; restore query selects matching schema inventory, and bytes are in the full `pg_dump`. The new hosted-only `deploy/load/messenger-attachment-recovery.sh` uses actual existing pinned PostgreSQL/backup image, two labelled internal isolated databases and full 32 MiB incompressible synthetic attachment payload, actual age/HMAC local create/status/restore and exact SHA-256 aggregate/count/bytes equality, with the original 256 MiB no-swap/512 MiB memory bounds and no public ports. The Go hosted fixture independently tests authenticated multipart, exact retries, ACL, hide/revoke/delete, safe binary download and concurrent final quota slot. **Do not enable on VPS until both actual hosted gates pass, M008 fresh encrypted backup and isolated restoration verified, disk probe is aligned and current capacity remains safe.** Existing local-only backup disaster limitation is unchanged. Set flag true only in a separately reviewed activation/maintenance or normal verified deploy; rollback sets it false while authorized existing downloads still work. No voice flags/ports or workspace Caddy config are changed.
