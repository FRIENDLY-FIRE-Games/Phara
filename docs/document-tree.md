# Document tree navigation

The Documents sidebar renders a lazy, paginated hierarchy of folders and documents. Names are labels, not identifiers; duplicate siblings are valid. Every node is addressed by its existing typed ID, preserving document URLs, links, drafts, versions and task relations.

## API and migration

Migration 062 adds mutually exclusive same-space folder/document parent references while keeping the original folder references and document IDs. The legacy library endpoint remains compatible for existing clients; the new tree endpoint provides the actual nested hierarchy.

- GET /api/spaces/{space}/library/tree?kind=root|folder|document&id=N&after=cursor lists direct visible children (up to 250).
- GET /api/spaces/{space}/library/tree/path?kind=folder|document&id=N resolves a visible node's ancestor chain.
- PUT /api/spaces/{space}/library/tree/move accepts node, parent and expectedParent, each a {kind,id}; root uses id 0. Only editors may mutate. Stale parent changes return 409; a self/descendant move returns 400.
- PUT /api/spaces/{space}/folders/{folder}/name renames a folder. Document names retain their normal draft/publication or collaborative editing semantics.
- Existing folder/document creation accepts parentDocumentId as an alternative to the existing folder parent.

Structural writes take a per-space transactional advisory lock, check space membership and visible nodes, reject mixed folder/document cycles, and retain every descendant's stable identity. Readers and other editors cannot see another account's unpublished document; visible descendants of private parents are shown at the visible root without exposing the private parent.

## Interaction

Root create actions follow the sidebar tree. Hover/focus (or touch) exposes nested create and actions. With the shared drag controller, a drag visually carries a node while keeping its original slot stable; a valid root/folder/document container is highlighted and closed compatible containers open after a short hover. The parent change takes effect only after the existing server move acknowledges, or returns to the source on cancellation or denial. The Move dialog supplies a keyboard/touch alternative navigating the same hierarchy. Siblings remain sorted by the server (kind, title, ID); arbitrary sibling reorder is not represented by this API. Arrow keys move focus and expand/collapse; expansion is retained per authenticated account and space on the device. Direct document links reveal their ancestor path even when outside the initial branch page. Private drafts are visually muted.

The rich editor can call Library.createChildPage(editor): it creates a collaborative child from selected text and inserts a stable internal link only if the underlying editor selection/document is still valid. No private draft is exposed, and normal child creation still offers manual mode.

Acceptance: real PostgreSQL fixture and Chromium exercise duplicate names, mixed nesting/moves, cycle/stale-parent validation, permissions/private-parent redaction, sidebar creation, drag and keyboard/touch alternatives and saved expansion. CI also runs the prior document/editor/search and load smoke suites.
