import test from "node:test";
import assert from "node:assert/strict";
import { createRoom } from "../core/room.mjs";
import { roomState } from "../core/room-state.mjs";
import { Session } from "../core/client.mjs";

function boardWith(name, x = 10) {
  return { spread: 0, bounds: { x: 0, y: 0, width: 500, height: 400 },
    layers: [{ parent: -1, kind: "ShapeNode", group: false, movable: true, locked: false, x, y: 20, width: 100, height: 50, name, visible: true }] };
}

function snapOf(board, title = "房主工程") {
  return { documentId: "doc-" + Math.random().toString(36).slice(2, 8), title, spreadIndex: board.spread,
    bounds: board.bounds, selected: [],
    appVersion: "3.3.4", appBuild: "5118", platform: "macOS",
    layers: board.layers.map((l, i) => ({ ...l, id: "id" + i, path: [i], parentId: l.parent === -1 ? null : "id" + l.parent, depth: 1, childCount: 0, supportedChanges: l.movable ? ["name", "visible", "x", "y"] : ["name", "visible"] })) };
}

test("strict room rejects relaxed join and keeps exact original baseline error message", () => {
  const b = boardWith("A");
  const room = createRoom(b, { allowAnyBaseline: false });
  assert.throws(() => room.handle({ op: "join", invite: room.roomKey, name: "来宾", baseline: "different", relaxed: true }), e => {
    assert.equal(e.code, "BASELINE_MISMATCH");
    assert.match(e.message, /基线不同/);
    return true;
  });
});

test("allowAnyBaseline room accepts relaxed spectator and cleanses version/view/fonts fields", () => {
  const b = boardWith("A");
  const room = createRoom(b, { allowAnyBaseline: true });
  const owner = room.handle({ op: "join", invite: room.roomKey, name: "房主", baseline: room.snapshot().base,
    affinityVersion: { version: "3.3.4", build: "5118", platform: "macOS", evil: "<script>" } });
  const guest = room.handle({ op: "join", invite: room.roomKey, name: "对象", baseline: "totally-different", relaxed: true,
    fonts: Array.from({ length: 200 }, (_, i) => "Font" + i).concat(["Font0", "x".repeat(200)]) });

  assert.equal(guest.spectator, true);
  assert.equal(owner.spectator, undefined);

  // Spectator chat works
  const after = room.handle({ op: "say", kind: "chat", text: "工程不一样也能聊天", requestId: "r1" }, guest.key);
  assert.ok(after.entries.some(e => e.body === "工程不一样也能聊天"));

  // Version and view sync on owner
  room.handle({ op: "sync", view: { spread: 1, zoom: 75.555, cx: 120.12345, cy: -40, hack: true } }, owner.key);
  room.handle({ op: "sync", affinityVersion: { version: "3.3.4", build: "5118", platform: "macOS", extra: "no" } }, owner.key);

  // Invalid view rejected (removed from peer)
  room.handle({ op: "sync", view: { spread: 0, zoom: 999999, cx: 0, cy: 0 } }, guest.key);

  const peersForOwner = room.read({ rev: -1, feedSeq: -1 }, owner.key).peers;
  const guestPeer = peersForOwner.find(p => p.id === guest.id);
  assert.equal(guestPeer.spectator, true);
  assert.equal(guestPeer.view, undefined, "invalid zoom must not be published");
  assert.equal(guestPeer.fonts.length, 150);
  assert.ok(guestPeer.fonts.every(n => n.length <= 80));

  const peersForGuest = room.read({ rev: -1, feedSeq: -1 }, guest.key).peers;
  const ownerPeer = peersForGuest.find(p => p.id === owner.id);
  assert.deepEqual(ownerPeer.affinityVersion, { version: "3.3.4", build: "5118", platform: "macOS" });
  assert.deepEqual(ownerPeer.view, { spread: 1, zoom: 75.56, cx: 120.123, cy: -40 });

  // Snapshot roundtrip preserves allowAnyBaseline
  const snap = room.snapshot();
  const restored = roomState(b, { roomKey: room.roomKey, base: room.snapshot().base, saved: snap });
  assert.equal(restored.snapshot().allowAnyBaseline, true);
});

test("Session auto-fallback joins chat-only without downloading or overwriting different local document", async () => {
  // Direct transport uses AT1. token (LAN serve) — emulate via AT2 relay invite of roomKey using origin.
  // Simpler: drive Session.start against our in-memory relay with explicit AT2 token directly via relaxedJoin.
  const hostBoard = boardWith("房主图层", 10);
  const guestBoard = boardWith("对象自己的工程", 77);
  const guestSnap = snapOf(guestBoard, "对象的文档");
  const room = createRoom(hostBoard, { allowAnyBaseline: true });
  const origin = "https://relay.local";
  const roomId = "r".repeat(24);
  const token = "AT2." + Buffer.from(JSON.stringify({ origin, room: roomId, key: room.roomKey })).toString("base64url");
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (input, init = {}) => {
    const url = new URL(typeof input === "string" ? input : input.url);
    if (!url.pathname.endsWith("/together/v1")) return new Response("nf", { status: 404 });
    const body = JSON.parse(init.body);
    const auth = (init.headers?.Authorization || "").replace(/^Bearer /, "");
    try {
      const out = body.op === "leave" ? (room.handle(body, auth), { ok: true }) : room.handle(body, auth);
      return new Response(JSON.stringify(out), { status: 200, headers: { "content-type": "application/json" } });
    } catch (e) {
      return new Response(JSON.stringify({ error: e.message, code: e.code }), { status: 400, headers: { "content-type": "application/json" } });
    }
  };
  try {
    let guestApplied = 0, downloaded = false;
    const guestMock = {
      snapshot: async () => structuredClone(guestSnap),
      openDocument: async () => { downloaded = true; },
      apply: async () => { guestApplied++; return structuredClone(guestSnap); },
      close() {},
    };
    const events = [];
    const g = new Session(guestMock, e => events.push(e));
    g.scheduleHost = () => {}; g.schedulePresence = () => {};
    await g.start({ mode: "join", name: "对象", token, transport: "direct", allowSpectatorFallback: true, relaxedJoin: false });
    assert.equal(g.spectator, true, "mismatched local document auto-falls-back to spectator on allowAnyBaseline room");
    assert.equal(downloaded, false, "spectator join must never download or open a remote copy");
    assert.equal(guestApplied, 0, "spectator must never write to local document");
    assert.equal(g.local.layers[0].name, "对象自己的工程", "local board stays the user's own document");
    assert.equal(g.paused, "");
    await g.say("chat", "我在自己的工程里也能聊");
    const lastState = [...events].reverse().find(e => e.type === "state");
    assert.ok(lastState.entries.some(e => e.body === "我在自己的工程里也能聊"));
    assert.equal(lastState.spectator, true);
    assert.equal(lastState.paused, "");
    await g.close({ silent: true });
  } finally {
    globalThis.fetch = realFetch;
  }
});

test("Session version mismatch tag is attached to peer action only when versions differ", () => {
  const events = [];
  const hostBoard = boardWith("A");
  const g = new Session({ snapshot: async () => snapOf(hostBoard) }, e => events.push(e));
  g.local = hostBoard; g.remote = structuredClone(hostBoard);
  g.affinityVersion = { version: "3.3.4", build: "5118", platform: "macOS" };
  g.peers = [{ id: "p1", name: "对象", color: "#fff", selection: [], action: "移动图层", affinityVersion: { version: "3.3.1", build: "4940" } },
             { id: "p2", name: "同版", color: "#fff", selection: [], action: "在线", affinityVersion: { version: "3.3.4" } }];
  g.publish();
  const st = events.at(-1);
  assert.ok(st.peers[0].action.includes("版本 3.3.1"), st.peers[0].action);
  assert.equal(st.peers[1].action, "在线");
});
