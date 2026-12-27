# Mounted Messenger channel authority

The current verified account retains its already mounted chat when the
fresh session and member list report the same exact channel authority:
channel ID, active membership, positive version, kind, visibility, creator,
management scope and direct peer. Unread count, names and layout changes
alone do not rebuild the timeline or composer.

The server increments the channel's global version for member additions and
removals as well as metadata changes. When the same currently selected
channel returns with a changed authority/version, the client cannot infer
that its own membership interval is unchanged. It removes the former
timeline, receipts, thread, search/reference context, participants and
transport immediately, then requests the normal current authorized history.
The same actor's manually typed top-level draft may remain for the same
audience, with the editor disabled until the history is authorized; no
stale queued sends, thread drafts or transition references are replayed.
A denied history or missing member list clears the corresponding scope.
Late old-generation reads and sends cannot repopulate the new view.

This is not a cache of detached channels. When switching away and back,
message history is read from the server; a reload uses the current exact
channel URL only after fresh session/member admission. The current public
channel DTO exposes a global version, not the membership ID/joined-at
interval. The server filters private history and event replay by the current
membership interval and hides/deletes; an event cursor or member=true alone
cannot authorize earlier detached messages. Rendering them before a
current membership/content receipt would wrongly reveal pre-rejoin
history. No disk cache, IPC, offline grant, new route or migration is
introduced by this correction.

Unit tests exercise exact authority comparisons and malformed list rejection.
The existing compiled-browser fixture retains its unchanged-version delayed
preferences/DOM/scroll/draft proof and adds a synthetic private rejoin with
new version, old marker and delayed history response. It requires the old
row removed and new history absent while the actual request is held, then
only the newly authorized marker, preserved disabled-to-enabled typed draft,
and no automated send. Actual server ACL/interval behavior remains covered
by the independent Messenger PostgreSQL/gateway contract.
