import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { createRoom } from "../core/room.mjs";
import { Session } from "../core/client.mjs";
import { serveRelay } from "../relay/server.mjs";
import { maxDocumentBytes } from "../core/document-protocol.mjs";
import { maxAssetBytes } from "../core/assets.mjs";

const sha256 = bytes => createHash("sha256").update(bytes).digest("hex");

function boardWith(name = "A", x = 10) {
  return { spread: 0, bounds: { x: 0, y: 0, width: 500, height: 400 },
    layers: [{ parent: -1, kind: "ShapeNode", group: false, movable: true, locked: false, x, y: 20, width: 100, height: 50, name, visible: true }] };
}

function mockSession(room, hostOverrides = {}) {
  const events = [];
  const board = room.snapshot().board;
  const session = new Session({ snapshot: async () => ({ ...structuredClone(board), documentId: "doc", selected: [] }), apply: async () => { throw Error("unexpected apply"); }, close() {}, ...hostOverrides }, e => events.push(e));
  session.local = structuredClone(board);
  session.remote = structuredClone(board);
  return { session, events };
}

test("v6 strict defaults reject relaxed while allowed rooms isolate spectator cursor/selection/view/edit and allow chat", async () => {
  const b = boardWith();
  const strict = createRoom(b);
  assert.throws(() => strict.handle({ op: "join", invite: strict.roomKey, name: "S", baseline: "other", relaxed: true }),
    e => e.code === "BASELINE_MISMATCH");

  const room = createRoom(b, { allowAnyBaseline: true });
  const owner = room.handle({ op: "join", invite: room.roomKey, name: "房主", baseline: room.snapshot().base });
  const guest = room.handle({ op: "join", invite: room.roomKey, name: "对象", baseline: "diff", relaxed: true });
  assert.equal(guest.spectator, true);
  assert.equal(guest.spread, 0);

  const poisoned = room.handle({ op: "sync", cursor: { x: 0.5, y: 0.5 }, selection: [0], interaction: true,
    view: { spread: 0, zoom: 100, cx: 1, cy: 2, ts: 99 } }, guest.key);
  const guestPeer = poisoned.peers.find(p => p.id === guest.id);
  assert.equal(guestPeer.spectator, true);
  assert.equal(guestPeer.relaxed, true);
  assert.equal(guestPeer.cursor, null);
  assert.deepEqual(guestPeer.selection, []);
  assert.ok(!guestPeer.actionActive);
  assert.equal(guestPeer.view, undefined);

  const ownerPeer = room.read({ rev: -1, feedSeq: -1 }, guest.key).peers.find(p => p.id === owner.id);
  assert.equal(ownerPeer.relaxed, false);
  assert.equal(ownerPeer.spectator, undefined);

  const revBefore = room.read({ rev: -1, feedSeq: -1 }, owner.key).rev;
  assert.throws(() => room.handle({ op: "edit", ops: [{ index: 0, before: { x: 10 }, after: { x: 99 } }] }, guest.key),
    e => e.code === "SPECTATOR_READONLY");
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, owner.key).rev, revBefore);
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, owner.key).board.layers[0].x, 10);

  // Chat, point comment, reply and reaction remain available to chat-only members.
  room.handle({ op: "say", kind: "chat", text: "闲聊" }, guest.key);
  const commented = room.handle({ op: "say", kind: "comment", text: "点位评论", anchor: "point", at: { x: 0.2, y: 0.3 } }, guest.key);
  const comment = commented.entries.find(e => e.kind === "comment" && e.body === "点位评论");
  assert.ok(comment);
  room.handle({ op: "say", kind: "reply", text: "回复", target: comment.id }, guest.key);
  room.handle({ op: "say", kind: "reaction", text: "👍", target: comment.id }, guest.key);
  assert.ok(room.read({ rev: -1, feedSeq: -1 }, owner.key).entries.some(e => e.body === "回复"));
});

test("view cleansing enforces zoom 10..2000, optional ts, no-ts legacy shape and explicit null clear", () => {
  const room = createRoom(boardWith(), { allowAnyBaseline: true });
  const owner = room.handle({ op: "join", invite: room.roomKey, name: "O", baseline: room.snapshot().base });
  const joinSync = room.handle({ op: "sync", view: { spread: 2, zoom: 75.555, cx: 120.12345, cy: -40 } }, owner.key);
  assert.deepEqual(joinSync.peers.find(p => p.id === owner.id).view, { spread: 2, zoom: 75.56, cx: 120.123, cy: -40 });

  for (const bad of [
    { spread: 0, zoom: 9.99, cx: 0, cy: 0 },
    { spread: 0, zoom: 2000.01, cx: 0, cy: 0 },
    { spread: 1.5, zoom: 100, cx: 0, cy: 0 },
    { spread: -1, zoom: 100, cx: 0, cy: 0 },
    { spread: 0, zoom: 100, cx: 1e7 + 1, cy: 0 },
    { spread: 0, zoom: 100, cx: 0, cy: -1e7 - 1 },
    { spread: 0, zoom: 100, cx: 0, cy: 0, ts: -1 },
    { spread: 0, zoom: 100, cx: 0, cy: 0, ts: 1.5 },
    { spread: 0, zoom: 100, cx: 0, cy: 0, ts: "123" },
  ]) {
    const r = room.handle({ op: "sync", view: bad }, owner.key);
    assert.equal(r.peers.find(p => p.id === owner.id).view, undefined, JSON.stringify(bad));
  }

  const boundary = room.handle({ op: "sync", view: { spread: 100000, zoom: 10, cx: 1e7, cy: -1e7, ts: 1700000000000 } }, owner.key);
  assert.deepEqual(boundary.peers.find(p => p.id === owner.id).view,
    { spread: 100000, zoom: 10, cx: 1e7, cy: -1e7, ts: 1700000000000 });
  const maxZoom = room.handle({ op: "sync", view: { spread: 0, zoom: 2000, cx: 0, cy: 0 } }, owner.key);
  assert.equal(maxZoom.peers.find(p => p.id === owner.id).view.zoom, 2000);

  const cleared = room.handle({ op: "sync", view: null }, owner.key);
  assert.equal(cleared.peers.find(p => p.id === owner.id).view, undefined);
});

test("spectator Session blocks manual step/resume/scheduleHost, local view publishing and view follow reporting", async () => {
  const b = boardWith();
  let hostReads = 0, hostApplies = 0, requests = 0;
  const host = {
    snapshot: async () => { hostReads++; return { documentId: "doc", bounds: b.bounds, selected: [], spreadIndex: 0, layers: b.layers.map((l, i) => ({ ...l, id: "l" + i })) }; },
    apply: async () => { hostApplies++; },
    close() {},
  };
  const events = [];
  const s = new Session(host, e => events.push(e));
  s.spectator = true; s.key = "k"; s.local = b; s.remote = structuredClone(b); s.paused = "手动暂停";
  s.request = async () => { requests++; return {}; };
  await s.step();
  await s.resume();
  s.scheduleHost();
  assert.equal(s.hostTimer, undefined);
  s.setLocalView({ spread: 0, zoom: 100, cx: 1, cy: 2 });
  s.setViewReporting(true);
  s.accept({ clock: 10, peers: [{ id: "other", selection: [], view: { spread: 0, zoom: 120, cx: 5, cy: 6 } }] });
  await new Promise(r => setTimeout(r, 10));
  assert.equal(hostReads, 0, "spectator step/resume never reads document for sync");
  assert.equal(hostApplies, 0, "spectator never writes document");
  assert.equal(requests, 0, "spectator never publishes view or resume sync");
  assert.equal(s.viewReporting, false, "spectator cannot enable follow reporting");
  assert.equal(events.filter(e => e.type === "view").length, 0);
  assert.equal(s.paused, "");
  s.publish();
  const st = events.findLast(e => e.type === "state");
  assert.equal(st.spectator, true);
  assert.equal(st.paused, "");
  assert.equal(st.calibratable, false);
});

test("setViewReporting emits existing peer views immediately, dedupes unchanged heartbeats, ignores own and stops when disabled", () => {
  const { session: s, events } = mockSession(createRoom(boardWith()));
  s.id = "me";
  s.peers = [
    { id: "stationary", view: { spread: 0, zoom: 88, cx: 10, cy: 20, ts: 500 } },
    { id: "me", view: { spread: 0, zoom: 50, cx: 0, cy: 0 } },
    { id: "no-view" },
  ];
  s.setViewReporting(true);
  const initial = events.filter(e => e.type === "view");
  assert.equal(initial.length, 1, "first subscribe immediately delivers stationary peer's existing view");
  assert.deepEqual(initial[0], { type: "view", from: "stationary", view: { spread: 0, zoom: 88, cx: 10, cy: 20, ts: 500 } });

  // Heartbeat carrying the same view must not re-emit or loop.
  s.accept({ clock: 2, peers: [...s.peers] });
  assert.equal(events.filter(e => e.type === "view").length, 1);

  const changed = { spread: 0, zoom: 120, cx: 30, cy: 40, ts: 600 };
  s.accept({ clock: 3, peers: [{ id: "stationary", view: changed }] });
  assert.equal(events.filter(e => e.type === "view").length, 2);
  assert.equal(events.filter(e => e.type === "view")[1].view.zoom, 120);

  s.setViewReporting(false);
  s.accept({ clock: 4, peers: [{ id: "stationary", view: { ...changed, zoom: 130 } }] });
  assert.equal(events.filter(e => e.type === "view").length, 2, "disabled reporting emits nothing");

  s.setViewReporting(true);
  assert.equal(events.filter(e => e.type === "view").length, 3, "re-subscribing delivers latest view again");
});

test("setLocalView coalesces rapid bursts to at most one in-flight request and publishes explicit null revoke", async () => {
  const { session: s } = mockSession(createRoom(boardWith()));
  s.key = "k";
  let inFlight = 0, maxInFlight = 0, totalCalls = 0, release;
  const sent = [];
  s.request = async data => {
    totalCalls++; inFlight++;
    maxInFlight = Math.max(maxInFlight, inFlight);
    sent.push(data.view);
    if (data.view && data.view.zoom < 500) await new Promise(r => { release = r; });
    inFlight--;
    return { clock: 1 };
  };
  for (let i = 1; i <= 40; i++) s.setLocalView({ spread: 0, zoom: i === 40 ? 900 : i, cx: i, cy: 0 });
  await new Promise(r => setTimeout(r, 5));
  release?.();
  await s.viewPush;
  assert.equal(maxInFlight, 1, "never runs overlapping local view uploads");
  assert.ok(totalCalls <= 2, "40 rapid updates coalesce to at most 2 network calls, got " + totalCalls);
  assert.equal(sent.at(-1).zoom, 900, "latest value wins after burst");

  await new Promise(r => { s.request = async data => { sent.push(data.view); r(); return {}; }; s.setLocalView(null); });
  assert.equal(sent.at(-1), null, "null revoke reaches server explicitly");
});

test("Session joined event carries 0-based spread", async () => {
  const b = boardWith();
  const room = createRoom(b, { allowAnyBaseline: true });
  const origin = "https://relay.local";
  const roomId = "r".repeat(24);
  const token = "AT2." + Buffer.from(JSON.stringify({ origin, room: roomId, key: room.roomKey })).toString("base64url");
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (input, init = {}) => {
    const url = new URL(typeof input === "string" ? input : input.url);
    if (!url.pathname.endsWith("/together/v1")) return new Response("nf", { status: 404 });
    const body = JSON.parse(init.body);
    const auth = (init.headers?.Authorization || "").replace(/^Bearer /, "");
    try { return new Response(JSON.stringify(room.handle(body, auth)), { status: 200 }); }
    catch (e) { return new Response(JSON.stringify({ error: e.message, code: e.code }), { status: 400 }); }
  };
  try {
    const localLayers = b.layers.map((l, i) => ({ ...l, id: "id" + i }));
    const host = { snapshot: async () => ({ documentId: "own-doc", title: "本地", spreadIndex: 0, bounds: b.bounds, selected: [], layers: localLayers }), close() {} };
    const events = [];
    const s = new Session(host, e => events.push(e));
    s.scheduleHost = () => {}; s.schedulePresence = () => {};
    await s.start({ mode: "join", name: "甲", token, transport: "direct" });
    const joined = events.find(e => e.type === "joined");
    assert.equal(joined.spread, 0);
    assert.deepEqual(joined.bounds, b.bounds);
    await s.close({ silent: true });
  } finally { globalThis.fetch = realFetch; }
});

async function postJSON(origin, path, body, key) {
  const res = await fetch(origin + path, {
    method: "POST",
    headers: { "Content-Type": "application/json", ...(key ? { Authorization: "Bearer " + key } : {}) },
    body: JSON.stringify(body),
  });
  return { status: res.status, data: await res.json() };
}

test("Node relay asset routes: Bearer/Origin auth, handler limits, idempotency and legacy prefix routing", async t => {
  const relay = await serveRelay({ publicURL: "https://relay.example/prefix" });
  t.after(() => relay.close());
  const base = "http://127.0.0.1:" + relay.server.address().port + "/prefix";
  const created = (await postJSON(base, "/together/v1", { op: "create", board: boardWith() })).data;
  const token = JSON.parse(Buffer.from(created.token.slice(4), "base64url"));
  const roomPath = `/rooms/${token.room}/assets`;
  const bytes = Buffer.from("layer-preview-bytes");
  const hash = sha256(bytes);
  const url = base + roomPath + "/" + hash;
  const put = (auth, body = bytes, extraHeaders = {}, method = "PUT") => fetch(url, {
    method, headers: { Authorization: "Bearer " + auth, "Content-Length": String(body.length), ...extraHeaders }, body: method === "GET" ? undefined : body,
  });

  assert.equal((await put(token.key)).status, 403, "guest roomKey cannot PUT");
  assert.equal((await put(created.ownerKey, bytes, { Origin: "https://evil.example" })).status, 403, "browser Origin rejected on PUT");
  assert.equal((await fetch(url, { headers: { Authorization: "Bearer " + token.key, Origin: "https://evil.example" } })).status, 403, "browser Origin rejected on GET");
  assert.equal((await put(created.ownerKey, bytes, {}, "POST")).status, 405);

  assert.equal((await put(created.ownerKey)).status, 201);
  assert.equal((await put(created.ownerKey)).status, 201, "repeat PUT same digest is idempotent");

  const get = await fetch(url, { headers: { Authorization: "Bearer " + token.key } });
  assert.equal(get.status, 200);
  assert.equal(get.headers.get("content-type"), "application/octet-stream");
  assert.deepEqual(Buffer.from(await get.arrayBuffer()), bytes);

  assert.equal((await fetch(url, { headers: { Authorization: "Bearer " + created.ownerKey } })).status, 403, "GET requires roomKey");
  assert.equal((await fetch(base + `/rooms/${token.room}/assets/${"0".repeat(64)}`, { headers: { Authorization: "Bearer " + token.key } })).status, 404);
  assert.equal((await put(created.ownerKey, Buffer.from("bad"), { "Content-Length": "3" })).status, 400, "hash mismatch rejected");
  assert.equal((await put(created.ownerKey, Buffer.alloc(maxAssetBytes + 1, 1))).status, 413, "oversize resource rejected");

  // Non-prefixed asset path does not leak assets from a prefixed relay.
  assert.notEqual((await fetch("http://127.0.0.1:" + relay.server.address().port + roomPath + "/" + hash, { headers: { Authorization: "Bearer " + token.key } })).status, 200);
});

test("Node relay serializes concurrent asset quota including document size, releases failures and reclaims on expiry/destroy", async t => {
  let clockNow = Date.now();
  const relay = await serveRelay({ publicURL: "https://relay.example", ownerTimeout: 10000, now: () => clockNow });
  t.after(() => relay.close());
  const base = "http://127.0.0.1:" + relay.server.address().port;

  const docSize = maxDocumentBytes - 600;
  const created = (await postJSON(base, "/together/v1", {
    op: "create", board: boardWith(),
    document: { name: "Design.afpackage", size: docSize, sha256: "1".repeat(64) },
  })).data;
  const token = JSON.parse(Buffer.from(created.token.slice(4), "base64url"));
  const assetsBase = `${base}/rooms/${token.room}/assets/`;
  const putAsset = (body, auth = created.ownerKey) => fetch(assetsBase + sha256(body), {
    method: "PUT", headers: { Authorization: "Bearer " + auth, "Content-Length": String(body.length) }, body,
  });

  // A rejected 650B upload must not reserve or leak quota: 600B room budget stays intact.
  assert.equal((await putAsset(Buffer.alloc(650, 77))).status, 413);
  assert.equal(relay.rooms.get(token.room).assets.size, 0, "413 asset never enters room storage");

  // 20 concurrent 50-byte PUTs compete for only 600 remaining bytes: exactly 12 fit.
  const payloads = Array.from({ length: 20 }, (_, i) => Buffer.alloc(50, i + 1));
  const statuses = (await Promise.all(payloads.map(b => putAsset(b)))).map(r => r.status);
  assert.equal(statuses.filter(s => s === 201).length, 12, JSON.stringify(statuses));
  assert.equal(statuses.filter(s => s === 413).length, 8);

  assert.equal((await putAsset(Buffer.alloc(50, 99))).status, 413);
  assert.equal((await putAsset(payloads[0])).status, 201, "idempotent overwrite still allowed at full quota");

  const internal = relay.rooms.get(token.room);
  assert.equal(internal.assets.size, 12);

  // Concurrent same-digest PUTs all succeed idempotently.
  const shared = Buffer.alloc(50, 123);
  // Free nothing: full quota allows same-size overwrite; use fresh room to test concurrent identical PUT.
  const fresh = (await postJSON(base, "/together/v1", { op: "create", board: boardWith() })).data;
  const ft = JSON.parse(Buffer.from(fresh.token.slice(4), "base64url"));
  const sharedStatuses = (await Promise.all(Array.from({ length: 8 }, () => fetch(`${base}/rooms/${ft.room}/assets/${sha256(shared)}`, {
    method: "PUT", headers: { Authorization: "Bearer " + fresh.ownerKey, "Content-Length": String(shared.length) }, body: shared,
  })))).map(r => r.status);
  assert.ok(sharedStatuses.every(s => s === 201), JSON.stringify(sharedStatuses));
  assert.equal(relay.rooms.get(ft.room).assets.size, 1);

  // Protocol traffic and asset storage coexist.
  const joined = (await postJSON(base, `/rooms/${token.room}/together/v1`, { op: "join", invite: token.key, name: "成员", baseline: internal.base })).data;
  await postJSON(base, `/rooms/${token.room}/together/v1`, { op: "say", kind: "chat", text: "资源同步中" }, joined.key);
  assert.equal(internal.assets.size, 12);

  // Destroy reclaims immediately (before advancing clock past room expiry).
  assert.equal(relay.rooms.get(ft.room).assets.size, 1);
  assert.equal((await postJSON(base, `/rooms/${ft.room}/together/v1`, { op: "destroy" }, fresh.ownerKey)).status, 200);
  assert.equal(relay.rooms.has(ft.room), false);

  // Expiry sweep reclaims room asset storage.
  clockNow += 20000;
  relay.sweep();
  assert.equal(relay.rooms.has(token.room), false);
  assert.equal(internal.assets.size, 0, "expired room asset map cleared");
});

test("schedulePresence omits unchanged affinityVersion/view so hosted heartbeat stays on fast path", async () => {
  const { session: s } = mockSession(createRoom(boardWith()));
  s.key = "k";
  s.affinityVersion = { version: "3.3.4", build: "5118", platform: "macOS" };
  s.sentAffinityVersionJson = JSON.stringify(s.affinityVersion);
  s.localView = { spread: 0, zoom: 100, cx: 5, cy: 6 };
  s.sentViewJson = JSON.stringify(s.localView);

  const payloads = [];
  s.request = async data => { payloads.push(data); return { clock: 1, peers: [] }; };
  const realSetTimeout = globalThis.setTimeout;
  let tick;
  globalThis.setTimeout = (fn) => { tick = fn; return 1; };
  try {
    s.schedulePresence();
    await tick();
    await tick();
  } finally { globalThis.setTimeout = realSetTimeout; s.ended = true; clearTimeout(s.presenceTimer); }

  assert.equal(payloads.length, 2);
  for (const p of payloads) {
    assert.equal("affinityVersion" in p, false, "unchanged affinityVersion not re-sent every 85ms");
    assert.equal("view" in p, false, "unchanged view not re-sent every 85ms");
  }

  // When localView changes once, one sync carries it and subsequent ticks omit it again.
  s.ended = false;
  globalThis.setTimeout = (fn) => { tick = fn; return 1; };
  try {
    s.setLocalView({ spread: 0, zoom: 150, cx: 7, cy: 8 });
    await s.viewPush;
    s.schedulePresence();
    await tick();
  } finally { globalThis.setTimeout = realSetTimeout; s.ended = true; clearTimeout(s.presenceTimer); }
  const last = payloads.at(-1);
  assert.equal("view" in last, false, "pump already confirmed latest view, presence does not duplicate it");
});

test("view revoke retries after transient network failure via pump and presence dirty fallback", async () => {
  const { session: s } = mockSession(createRoom(boardWith()));
  s.key = "k";
  const oldView = { spread: 0, zoom: 100, cx: 5, cy: 6 };

  // 1) Pump transient failures recover on retry and revoke view:null.
  s.localView = oldView; s.sentViewJson = JSON.stringify(oldView);
  let calls = 0;
  const seen = [];
  s.request = async data => {
    calls++; seen.push(data.view);
    if (calls <= 2) throw Object.assign(Error("net down"), { transient: true });
    return { clock: calls };
  };
  s.setLocalView(null);
  await s.viewPush;
  assert.equal(calls, 3, "two transient failures retried, third succeeded");
  assert.ok(seen.every(v => v === null));
  assert.equal(s.sentViewJson, "null");

  // 2) Pump exhausts retries during sustained outage; once network recovers, presence retries view:null until acked.
  s.localView = oldView; s.sentViewJson = JSON.stringify(oldView);
  let outage = true;
  s.request = async data => {
    if (outage) throw Object.assign(Error("still down"), { transient: true });
    return { clock: 1 };
  };
  s.setLocalView(null);
  await s.viewPush;
  assert.equal(s.sentViewJson, JSON.stringify(oldView), "unacknowledged revoke remains dirty");

  const presencePayloads = [];
  s.request = async data => {
    if (outage) throw Object.assign(Error("still down"), { transient: true });
    presencePayloads.push(data);
    return { clock: 2 };
  };
  const realSetTimeout = globalThis.setTimeout;
  let tick;
  globalThis.setTimeout = (fn) => { tick = fn; return 1; };
  try {
    outage = false; // network recovers; presence must carry pending view:null revoke
    s.schedulePresence();
    await tick();
    await tick();
  } finally { globalThis.setTimeout = realSetTimeout; s.ended = true; clearTimeout(s.presenceTimer); }
  assert.equal(presencePayloads.length, 2, "two presence ticks ran");
  assert.ok("view" in presencePayloads[0] && presencePayloads[0].view === null, "dirty revoke tick sends view:null");
  assert.equal("view" in presencePayloads[1], false, "next tick omits view once revoke confirmed");
  assert.equal(s.sentViewJson, "null");
});

import { serve } from "../core/room.mjs";

test("R1 P1-1 spectator say strips forged index/anchors and requires point for comments on both server and Session", async () => {
  const room = createRoom(boardWith(), { allowAnyBaseline: true });
  const guest = room.handle({ op: "join", invite: room.roomKey, name: "看客", baseline: "other", relaxed: true });
  // Forged chat with layer index + point -> index must become null.
  const afterChat = room.handle({ op: "say", kind: "chat", text: "hello", index: 0, at: { x: 0.5, y: 0.5 } }, guest.key);
  const chat = afterChat.entries.find(e => e.kind === "chat" && e.body === "hello");
  assert.equal(chat.index, null, "spectator chat index forced null despite forged body.index");
  assert.ok(!room.snapshot().board.layers.some(() => false));

  // Forged comment with index (no anchor) or non-point anchor -> rejected.
  assert.throws(() => room.handle({ op: "say", kind: "comment", text: "锚图层", index: 0 }, guest.key), /点位/);
  assert.throws(() => room.handle({ op: "say", kind: "comment", text: "错锚点", anchor: "other", at: { x: 0.3, y: 0.3 } }, guest.key));
  const okComment = room.handle({ op: "say", kind: "comment", text: "合法点位", anchor: "point", at: { x: 0.3, y: 0.4 } }, guest.key);
  const cm = okComment.entries.find(e => e.kind === "comment" && e.body === "合法点位");
  assert.equal(cm.index, null);
  assert.deepEqual(cm.at, { x: 0.3, y: 0.4 });

  // Session side: spectator with local selection/cursor never leaks them into chat/comment packets.
  const { session: s } = mockSession(room);
  s.spectator = true; s.key = "k"; s.selection = [0]; s.cursor = { x: 0.7, y: 0.7 }; s.lastPoint = { x: 0.8, y: 0.8 };
  const sent = [];
  s.request = async data => { sent.push(data); return { clock: 1, entries: [] }; };
  await s.say("chat", "本地选区不泄露");
  assert.equal(sent[0].index, undefined);
  assert.equal(sent[0].at, undefined);
  await assert.rejects(s.say("comment", "无点评论"), /点位/);
  assert.equal(sent.length, 1, "pointless spectator comment rejected locally without sending");
  await s.say("comment", "显式点评论", undefined, { x: 0.2, y: 0.3 });
  assert.deepEqual({ index: sent[1].index, at: sent[1].at, anchor: sent[1].anchor }, { index: null, at: { x: 0.2, y: 0.3 }, anchor: "point" });
});

test("R1 P1-2 Node relay enforces 512 assets per room (idempotent overwrite exempt) and incremental assetBytes", async t => {
  const relay = await serveRelay({ publicURL: "https://relay.example" });
  t.after(() => relay.close());
  const base = "http://127.0.0.1:" + relay.server.address().port;
  const created = (await postJSON(base, "/together/v1", { op: "create", board: boardWith() })).data;
  const token = JSON.parse(Buffer.from(created.token.slice(4), "base64url"));
  const room = relay.rooms.get(token.room);
  const putN = (n, bodyOverride) => {
    const body = bodyOverride || Buffer.from("item-" + n);
    return fetch(`${base}/rooms/${token.room}/assets/${sha256(body)}`, {
      method: "PUT", headers: { Authorization: "Bearer " + created.ownerKey, "Content-Length": String(body.length) }, body,
    });
  };
  const statuses = [];
  for (let i = 0; i < 512; i++) statuses.push((await putN(i)).status);
  assert.ok(statuses.every(s => s === 201));
  assert.equal(room.assets.size, 512);
  const expectedBytes = [...room.assets.values()].reduce((a, b) => a + b.byteLength, 0);
  assert.equal(room.assetBytes, expectedBytes, "incremental assetBytes matches exact sum");

  const over = await putN(513);
  assert.equal(over.status, 413, "513th distinct asset rejected with 413");
  assert.equal(room.assets.size, 512);
  assert.equal(room.assetBytes, expectedBytes, "rejected 513th did not change assetBytes");

  // Idempotent overwrite of existing hash still allowed at 512 cap.
  assert.equal((await putN(10)).status, 201);

  // Rejected 513th never leaked global budget: destroy clears assetBytes and frees slots.
  assert.equal((await postJSON(base, `/rooms/${token.room}/together/v1`, { op: "destroy" }, created.ownerKey)).status, 200);
  assert.equal(room.assetBytes, 0);
  assert.equal(room.assets.size, 0);
});

test("R1 P1-2 Node relay global 4*maxDocumentBytes budget blocks cross-room overflow and releases on failure/destroy", async t => {
  const relay = await serveRelay({ publicURL: "https://relay.example" });
  t.after(() => relay.close());
  const base = "http://127.0.0.1:" + relay.server.address().port;
  // 5 rooms each declaring 0.6*max document: sum docs = 3*max, local remaining each = 0.4*max,
  // global remaining = 1*max (< sum of local remaining 2*max), isolating GLOBAL budget from per-room cap.
  const docSize = Math.floor(maxDocumentBytes * 0.6);
  const rooms = [];
  for (let i = 0; i < 5; i++) {
    const r = (await postJSON(base, "/together/v1", {
      op: "create", board: boardWith(),
      document: { name: `D${i}.afpackage`, size: docSize, sha256: i.toString(16).repeat(64).slice(0, 64) },
    })).data;
    const tk = JSON.parse(Buffer.from(r.token.slice(4), "base64url"));
    rooms.push({ ownerKey: r.ownerKey, room: tk.room });
  }
  // Two rooms upload ~0.4*max (just under per-room remaining) each in 64KiB chunks? Instead upload few large
  // chunks within 8MiB asset cap: use 7 assets of 8MiB = 56MiB > 0.4*max? 0.4*64MiB = 26.2MiB -> use 3 assets of 8MiB (=24MiB) + 2MiB = 26MiB.
  const chunk = (tag, size = 8 * 1024 * 1024) => Buffer.alloc(size, tag);
  const putBig = async (roomInfo, tag, size) => {
    const body = chunk(tag, size);
    return fetch(`${base}/rooms/${roomInfo.room}/assets/${sha256(body)}`, {
      method: "PUT", headers: { Authorization: "Bearer " + roomInfo.ownerKey, "Content-Length": String(body.length) }, body,
    });
  };
  // Room 0 uploads 3x8MiB (=24MiB) and room 1 uploads 3x8MiB (=24MiB) -> total assets 48MiB (global docs 192MiB + 48 = 240MiB, global remaining 16MiB).
  for (const ri of [0, 1]) {
    for (let k = 0; k < 3; k++) assert.equal((await putBig(rooms[ri], ri * 10 + k)).status, 201);
  }
  // Room 2 still has ~26MiB LOCAL room, but only 16MiB GLOBAL remains: an 8MiB + 8MiB + 8MiB (third exceeds global) sequence tests boundary.
  assert.equal((await putBig(rooms[2], 91)).status, 201); // global left 8MiB
  assert.equal((await putBig(rooms[2], 92)).status, 201); // global now 0 left (256MiB exact)
  const blocked = await putBig(rooms[3], 93); // room 3 local empty, global full -> 413 global
  assert.equal(blocked.status, 413, "global budget rejects even when target room has local space");

  // Destroy room 1 releases 24MiB of assets (+ its doc quota); room 3 asset now succeeds -> failure didn't leak and destroy freed budget.
  assert.equal((await postJSON(base, `/rooms/${rooms[1].room}/together/v1`, { op: "destroy" }, rooms[1].ownerKey)).status, 200);
  assert.equal((await putBig(rooms[3], 94)).status, 201, "destroy releases global budget for other rooms");
});

test("R1 P2-1 relaxedJoin ghost member is removed via leave before throwing", async () => {
  const b = boardWith();
  const room = createRoom(b); // strict server -> baseline must match and relaxed ignored by legacy server
  const origin = "https://legacy-relay.local";
  const token = "AT2." + Buffer.from(JSON.stringify({ origin, room: "r".repeat(24), key: room.roomKey })).toString("base64url");
  const realFetch = globalThis.fetch;
  const leaveKeys = [];
  globalThis.fetch = async (input, init = {}) => {
    const body = JSON.parse(init.body);
    const auth = (init.headers?.Authorization || "").replace(/^Bearer /, "");
    try {
      if (body.op === "leave") leaveKeys.push(auth);
      // Emulate legacy server that ignores `relaxed` and accepts baseline match -> normal join without spectator.
      const forwarded = { ...body, relaxed: undefined };
      const out = room.handle(forwarded, auth);
      return new Response(JSON.stringify(out), { status: 200 });
    } catch (e) { return new Response(JSON.stringify({ error: e.message, code: e.code }), { status: 400 }); }
  };
  try {
    const localLayers = b.layers.map((l, i) => ({ ...l, id: "id" + i }));
    const host = { snapshot: async () => ({ documentId: "d", title: "t", spreadIndex: 0, bounds: b.bounds, selected: [], layers: localLayers }), close() {} };
    const s = new Session(host, () => {});
    await assert.rejects(s.start({ mode: "join", name: "幽灵候选", token, transport: "direct", relaxedJoin: true }), /未启用仅聊天/);
    assert.equal(leaveKeys.length, 1, "leave called once with newly issued member key");
    assert.equal(room.snapshot().members.length, 0, "member removed from room members immediately");
    // Old member key session is invalidated too.
    assert.throws(() => room.handle({ op: "sync" }, leaveKeys[0]), /会话已结束/);
    const savedActivity = room.snapshot().activity;
    assert.ok(savedActivity.some(e => e.name === "幽灵候选" && e.body === "离开房间"));
  } finally { globalThis.fetch = realFetch; }
});

test("R1 P2-2 direct serve returns code and enables Session allowSpectatorFallback; fallback second failure preserves real error", async t => {
  const b = boardWith();
  // 1) Strict direct server returns BASELINE_MISMATCH code on relaxed join.
  const strictSrv = await serve(b, { address: "http://127.0.0.1", bind: "127.0.0.1", allowAnyBaseline: false });
  t.after(() => strictSrv.close());
  const rawJoin = await fetch(strictSrv.local.origin + "/together/v1", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ op: "join", invite: strictSrv.local.key, name: "x", baseline: "diff", relaxed: true }),
  });
  assert.equal(rawJoin.status, 400);
  assert.equal((await rawJoin.json()).code, "BASELINE_MISMATCH");

  // 2) allowAnyBaseline direct server + Session auto fallback works end-to-end via code.
  const relaxSrv = await serve(b, { address: "http://127.0.0.1", bind: "127.0.0.1", allowAnyBaseline: true });
  t.after(() => relaxSrv.close());
  const localB = boardWith("对象自己的工程", 88);
  let hostApplies = 0;
  const host = {
    snapshot: async () => ({ documentId: "own", title: "本地", spreadIndex: 0, bounds: localB.bounds, selected: [], layers: localB.layers.map((l, i) => ({ ...l, id: "id" + i })) }),
    apply: async () => { hostApplies++; return this.snapshot(); }, close() {},
  };
  const events = [];
  const s = new Session(host, e => events.push(e));
  s.scheduleHost = () => {}; s.schedulePresence = () => {};
  await s.start({ mode: "join", name: "对象", token: "AT1." + Buffer.from(JSON.stringify({ origin: relaxSrv.local.origin, key: relaxSrv.local.key })).toString("base64url"), transport: "direct", allowSpectatorFallback: true });
  assert.equal(s.spectator, true, "direct server code enables allowSpectatorFallback");
  assert.equal(hostApplies, 0);
  await s.close({ silent: true });

  // 3) Second fallback doJoin(true) failing with non-BASELINE_MISMATCH throws the SECOND real error.
  for (const secondCode of ["ROOM_CLOSED", "BASELINE_MISMATCH"]) {
    const localLayers = b.layers.map((l, i) => ({ ...l, id: "id" + i }));
    const snapHost = { snapshot: async () => ({ documentId: "own", title: "t", spreadIndex: 0, bounds: b.bounds, selected: [], layers: localLayers }), close() {} };
    const realFetch = globalThis.fetch;
    let joinCalls = 0;
    globalThis.fetch = async (input, init = {}) => {
      const body = JSON.parse(init.body);
      if (body.op === "join") {
        joinCalls++;
        if (joinCalls === 1) return new Response(JSON.stringify({ error: "第一基线错误", code: "BASELINE_MISMATCH" }), { status: 400 });
        return new Response(JSON.stringify({ error: "第二真实错误-房间已关闭", code: secondCode }), { status: secondCode === "ROOM_CLOSED" ? 410 : 400 });
      }
      return new Response(JSON.stringify({ ok: true }), { status: 200 });
    };
    try {
      const ss = new Session(snapHost, () => {});
      ss.scheduleHost = () => {}; ss.schedulePresence = () => {};
      const token2 = "AT2." + Buffer.from(JSON.stringify({ origin: "https://r2.local", room: "r".repeat(24), key: "k".repeat(32) })).toString("base64url");
      if (secondCode === "ROOM_CLOSED") await assert.rejects(ss.start({ mode: "join", name: "n", token: token2, transport: "direct", allowSpectatorFallback: true }), /第二真实错误-房间已关闭/);
      else await assert.rejects(ss.start({ mode: "join", name: "n", token: token2, transport: "direct", allowSpectatorFallback: true }), /第一基线错误/);
    } finally { globalThis.fetch = realFetch; }
  }
});

test("R1 P2-3 emitViewChanges only runs on accepted clock and clears withdrawn view dedupe record", () => {
  const { session: s, events } = mockSession(createRoom(boardWith()));
  s.id = "me";
  s.lastSeen = 10;
  s.setViewReporting(true);
  const v1 = { spread: 0, zoom: 100, cx: 10, cy: 20, ts: 1000 };

  // Stale clock peers response must NOT trigger view events or update peers.
  s.accept({ clock: 5, peers: [{ id: "p1", selection: [], view: v1 }] });
  assert.equal(events.filter(e => e.type === "view").length, 0, "stale clock peers must not emit view");

  // Fresh view emits once.
  s.accept({ clock: 11, peers: [{ id: "p1", selection: [], view: v1 }] });
  assert.equal(events.filter(e => e.type === "view").length, 1);

  // Peer withdraws view (no view field): dedupe record cleared, no view event emitted.
  s.accept({ clock: 12, peers: [{ id: "p1", selection: [] }] });
  assert.equal(events.filter(e => e.type === "view").length, 1);
  assert.equal(s.reportedViews.has("p1"), false, "reportedViews entry deleted on missing view");

  // Re-sending exact same view after withdrawal fires again.
  s.accept({ clock: 13, peers: [{ id: "p1", selection: [], view: v1 }] });
  assert.equal(events.filter(e => e.type === "view").length, 2);
});

test("P2-9 documentFonts reports once asynchronously after start without blocking or failing session", async () => {
  const b = boardWith();
  const room = createRoom(b);
  const origin = "https://fonts-relay.local";
  const token = "AT2." + Buffer.from(JSON.stringify({ origin, room: "f".repeat(24), key: room.roomKey })).toString("base64url");
  const realFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init = {}) => {
    const body = JSON.parse(init.body);
    requests.push(body);
    const auth = (init.headers?.Authorization || "").replace(/^Bearer /, "");
    try { return new Response(JSON.stringify(room.handle(body, auth)), { status: 200 }); }
    catch (e) { return new Response(JSON.stringify({ error: e.message, code: e.code }), { status: 400 }); }
  };
  try {
    const localLayers = b.layers.map((l, i) => ({ ...l, id: "id" + i }));
    let releaseFonts;
    const slowFonts = new Promise(r => { releaseFonts = r; });
    let fontCalls = 0;
    const host = {
      snapshot: async () => ({ documentId: "own", title: "t", spreadIndex: 0, bounds: b.bounds, selected: [], layers: localLayers }),
      documentFonts: () => { fontCalls++; return slowFonts; },
      close() {},
    };
    const s = new Session(host, () => {});
    s.scheduleHost = () => {}; s.schedulePresence = () => {};
    await s.start({ mode: "join", name: "字测", token, transport: "direct" });
    assert.equal(fontCalls, 1, "documentFonts scheduled once");
    assert.equal(requests.filter(r => r.fonts).length, 0, "start resolved before slow documentFonts finished");

    const rawList = Array.from({ length: 170 }, (_, i) => i === 5 ? "  Inter  " : i === 6 ? "Inter" : "Font-" + i)
      .concat(["", "   ", "长字体名".repeat(30)]);
    releaseFonts(rawList);
    await s.fontsTask;
    const fontSyncs = requests.filter(r => r.fonts);
    assert.equal(fontSyncs.length, 1, "exactly one fonts sync reported");
    const fonts = fontSyncs[0].fonts;
    assert.ok(fonts.length <= 150);
    assert.ok(fonts.every(f => typeof f === "string" && f === f.trim() && f.length > 0 && f.length <= 80));
    assert.equal(new Set(fonts).size, fonts.length, "deduped");
    assert.ok(fonts.includes("Inter"));
    const guestPeer = fontSyncs[0] && room.read({ rev: -1, feedSeq: -1 }, s.key).peers.find(p => p.id === s.id);
    assert.deepEqual(guestPeer.fonts, fonts, "fonts visible on server peers");
    await s.close({ silent: true });

    // Throwing documentFonts never breaks session or status.
    const host2 = {
      snapshot: async () => ({ documentId: "own2", title: "t", spreadIndex: 0, bounds: b.bounds, selected: [], layers: localLayers }),
      documentFonts: async () => { throw Error("fonts enumeration crashed"); }, close() {},
    };
    const s2 = new Session(host2, () => {});
    s2.scheduleHost = () => {}; s2.schedulePresence = () => {};
    await s2.start({ mode: "join", name: "稳", token, transport: "direct" });
    await s2.fontsTask;
    assert.equal(s2.status, "");
    assert.equal(s2.ended, false);
    await s2.close({ silent: true });
  } finally { globalThis.fetch = realFetch; }
});

test("state publish carries live spread field for follow layer spread switching", () => {
  const { session: s, events } = mockSession(createRoom(boardWith()));
  s.spectator = false;
  s.spread = 2;
  s.publish();
  assert.equal(events.findLast(e => e.type === "state").spread, 2);
  s.spread = 0;
  s.publish();
  assert.equal(events.findLast(e => e.type === "state").spread, 0);
});
