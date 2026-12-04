# Affinity 3.3.1 local host adapter

Node >=22, ESM, no added dependencies. Import `createHost` from `host/index.mjs`.
This is an optional local read/write bridge for the native companion. It does not
create a browser interface, an MCP server, or an in-app dockable extension panel.

```js
const host = createHost();
const snapshot = await host.snapshot({ preview: false });
const layer = snapshot.layers[0];
const fresh = await host.apply({
  documentId: snapshot.documentId,
  layerId: layer.id,
  changes: { name: 'New layer name' },
  expected: { name: layer.name }
});
host.close();
```

The connection is lazy and uses the existing trusted Affinity MCP service at
`http://127.0.0.1:6767/sse`, falling back to IPv6 loopback. It reads the SDK preamble
before executing application-owned scripts. Optional `createHost({url,
requestTimeout})` configures a local endpoint/timeout; HTTP loopback is mandatory,
redirects are rejected. No remote request can supply JavaScript. When the user creates a file-sharing room, the adapter uses Affinity’s
`saveAsPackage` to export an editable copy within its permitted Desktop location.
Joining opens a verified native file with `Document.load` and selects the host’s
spread. The owner keeps the original working path and unsaved state.

## Snapshot

`snapshot()` reads the current document and current spread, and attempts a preview.
`snapshot({preview:false})` makes one script call after initial handshake, without
rendering. With no current document: `documentId:null`, empty title/layers/selected.
Errors have a `code` and message; no synthetic document is returned on disconnection.

The result includes:

- `documentId`: Affinity's **session UUID**, distinguishing open documents even if
  their titles match. It changes on reopen. It is local to this running document;
  do not compare it between two machines or use titles for document identity.
- `title`, `revision` (native history position), `spreadIndex` (zero based), `dpi`.
- `coordinateSpace:'spread-points'`: all geometry is in current spread space,
  measured in points, including nested children. This is not screen pixels or
  ruler units. Rotated layers report axis-aligned spread base boxes.
- `bounds:{x,y,width,height}`: native spread extents, including the spread itself,
  excluding bleed and additional off-spread child extents.
- `layers`: preorder traversal of the current spread's main child lists, maximum
  2000 layers. An oversized spread fails explicitly instead of returning a partial
  writable snapshot. Effects/masks in other native child lists are excluded.
- Each layer has `id`, `name`, `x`, `y`, `width`, `height`, `visible`, `locked`,
  native `type`, `path:number[]` (zero-based sibling indices), `parentId` or null,
  `depth`, `childCount`, and `supportedChanges`.
- `selected`: layer IDs from the current native selection within the supported
  traversal. The adapter does not change selection.
- `capabilities`: overall change keys, preview availability, layer limit,
  identity and geometry policy.

`path` permits mapping **structurally identical baselines** on two machines. It is
not a persistent native object identifier: insertions/reordering invalidate paths.
The SDK exposes no public Node UUID in 3.3.1 and each execute_script has a separate
global context. Opaque `id`s bind to one adapter snapshot and its entire layer /
history guard. Repeated identical snapshots preserve IDs; successful adapter
writes preserve IDs; other document edits invalidate them on the next snapshot.
Refresh and remap after a conflict. The full guard reduces wrong-path writes but
cannot establish persistent identity for indistinguishable nodes after an undo /
replacement that reproduces identical history and observable state.

`preview` is a JPEG data URL from official `render_spread`, maximum dimension
1024px (the service does not promise PNG). `previewMime`, `previewMaxDimension`,
and `previewStatus` describe it. The adapter rechecks metadata after rendering;
if it changed, it returns fresh metadata without a potentially mismatched image.
A rendering failure keeps metadata available with `previewStatus` explaining that
preview is unavailable. Rendering/transparency and complex multi-artboard spreads
have not been separately verified; the tested case is one ordinary spread.

## Apply

Only `{documentId,layerId,changes,expected}` is accepted. `changes` supports:

- `name`: nonempty string, maximum 512 UTF-16 code units.
- `visible`: boolean native layer visibility flag. Effective child visibility
  can still depend on ancestors.
- `x`, `y`: absolute spread-space positions, finite numbers within ±10,000,000.
  Translation preserves width/height/rotation. Only unlocked **top-level leaf**
  ShapeNode, PolyCurveNode, ArtTextNode, FrameTextNode, ImageNode and RasterNode
  objects permit geometry writes; check each layer's `supportedChanges`.

Locked/noneditable layers reject all changes. Groups, artboards, nested objects,
filters and containers do not permit geometry writes. This prevents parent/child
movements from being replayed twice. There is no resize, rotate, text-content,
create, delete, reorder, or arbitrary command interface. Only the current spread
can be written; the adapter never switches a document or spread automatically.

`expected` must include every changed key and may additionally include `width`,
`height`, `locked` or `type`. Comparisons use exact snapshot values. The adapter
checks them before dispatch, and the script rechecks the document session UUID,
spread, whole snapshot guard, layer path and expected values before any command.
Writes run sequentially and are read back; a synchronous apply failure undoes only
commands issued since that apply's starting history position. The returned fresh
snapshot omits preview to keep synchronization inexpensive. Request a preview
separately when required. Successful multi-property applies may create multiple
native undo entries.

Common error codes: `HOST_UNAVAILABLE`, `HOST_CLOSED`, `DOCUMENT_CHANGED`,
`LAYER_CHANGED`, `STALE_SNAPSHOT`, `EXPECTED_MISMATCH`, `EXPECTED_REQUIRED`,
`LAYER_LOCKED`, `UNSUPPORTED_CHANGE`, `INVALID_REQUEST`, `INVALID_CHANGE`,
`INVALID_EXPECTED`, `VERIFY_FAILED`, `ROLLBACK_FAILED`, `DOCUMENT_TOO_LARGE`.

## Verification and sources

Verified live against Affinity 3.3.1.4940 on macOS: loopback handshake, metadata,
selection traversal, real JPEG rendering, rename, hide/show, precise fractional
translation, expected conflicts, wrong document/layer rejection, unknown script
field rejection, and inside-script stale guard rejection after an external edit.
All writes used an isolated unsaved document created for the test. It was closed
without saving; existing user documents were not edited. Probes and rendered
images remain outside this project in the originating chat's `work/host-qa`.
Only ShapeNode geometry has live mutation coverage so far; the other leaf types
use the same SDK translation command but have not had type-specific live tests.

The 3.3.1 public SDK exposes modal `DialogApi.runModal` and simple `UiApi` dialogs.
The reviewed DocumentApi/UiApi/JSLib API lists provide no document-to-screen /
viewport conversion or persistent dockable panel API. The native companion must
supply its own UI/coordinate calibration; this adapter does not report guessed
screen coordinates.

- [Affinity SDK 3.3.1](https://sdk.affinity.studio/33001/)
- [Node API](https://sdk.affinity.studio/33001/js/apis/NodeApi/index.html)
- [Document API](https://sdk.affinity.studio/33001/js/apis/DocumentApi/index.html)
- [Dialog API](https://sdk.affinity.studio/33001/js/apis/DialogApi/index.html)
- [UI API](https://sdk.affinity.studio/33001/js/apis/UiApi/index.html)

`affinity-mcp.cjs` is adapted from the preexisting MIT-licensed local
`affinity-font-manage` transport. Its required notice is in
`LICENSE.affinity-mcp`. SDK JavaScript library files are not redistributed here;
application-owned scripts load the library bundled with Affinity at runtime.
