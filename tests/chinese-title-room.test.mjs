import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, writeFile, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { randomBytes } from "node:crypto";
import { Session } from "../core/client.mjs";
import { createRoom } from "../core/room.mjs";
import { documentInfo, makeRoomCode } from "../core/document-protocol.mjs";

function makeSnap(documentId, title) {
  return {
    documentId, title, spreadIndex: 0, dpi: 72, revision: 1,
    bounds: { x: 0, y: 0, width: 600, height: 400 },
    selected: ["l1"],
    layers: [{ id: "l1", type: "ShapeNode", name: "背景层", x: 10, y: 20, width: 200, height: 100, visible: true, locked: false, supportedChanges: ["name", "visible", "x", "y"] }],
  };
}

function isPureAscii(text) {
  return !/[^\x20-\x7e]/.test(text);
}

test("Chinese title survives end-to-end room join while on-disk package filename stays ASCII", async (t) => {
  const hostDesktop = await mkdtemp(path.join(os.tmpdir(), "中文桌面-房主-"));
  const guestDesktop = await mkdtemp(path.join(os.tmpdir(), "OneDrive-桌面-来宾-"));
  t.after(() => { rm(hostDesktop, { recursive: true, force: true }); rm(guestDesktop, { recursive: true, force: true }); });

  // In-memory simulation of the ALREADY-DEPLOYED relay (uses documentInfo whitelist).
  const rooms = new Map();
  const origin = "https://relay.local";
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (input, init = {}) => {
    const url = new URL(typeof input === "string" ? input : input.url);
    const auth = (init.headers?.Authorization || "").replace(/^Bearer /, "");
    if (url.pathname === "/together/v1" || /^\/rooms\/[\w-]{24}\/together\/v1$/.test(url.pathname)) {
      const body = JSON.parse(init.body);
      if (body.op === "create" && url.pathname === "/together/v1") {
        const room = createRoom(body.board);
        const id = randomBytes(18).toString("base64url");
        const doc = body.document === undefined ? null : documentInfo(body.document);
        const code = doc ? makeRoomCode() : null;
        const token = "AT2." + Buffer.from(JSON.stringify({ origin, room: id, key: room.roomKey })).toString("base64url");
        rooms.set(id, { ...room, ownerKey: body.ownerKey || null, code, document: doc, token, bytes: null, ownerSessionKey: room.roomKey });
        return new Response(JSON.stringify({ token, ownerKey: room.roomKey, ...(code ? { code } : {}) }), { status: 200 });
      }
      if (body.op === "resolve" && url.pathname === "/together/v1") {
        const found = [...rooms.values()].find(r => r.code === body.code);
        if (!found) return new Response(JSON.stringify({ error: "房间已关闭" }), { status: 400 });
        return new Response(JSON.stringify({ token: found.token, document: found.document }), { status: 200 });
      }
      const id = url.pathname.split("/")[2];
      const entry = rooms.get(id);
      if (!entry) return new Response(JSON.stringify({ error: "房间不存在" }), { status: 400 });
      try {
        // Owner join uses ownerKey path in real worker; emulate by allowing owner join with invite key.
        const result = entry.handle(body, auth || body.invite);
        return new Response(JSON.stringify(result), { status: 200 });
      } catch (e) {
        return new Response(JSON.stringify({ error: e.message, field: e.field }), { status: 400 });
      }
    }
    if (url.pathname.endsWith("/document")) {
      const id = url.pathname.split("/")[2];
      const entry = rooms.get(id);
      if (!entry) return new Response("not found", { status: 404 });
      if (init.method === "PUT") {
        entry.bytes = Buffer.from(await new Response(init.body).arrayBuffer());
        return new Response(JSON.stringify({ ok: true }), { status: 200 });
      }
      return new Response(entry.bytes, { status: 200 });
    }
    return new Response("not found", { status: 404 });
  };
  t.after(() => { globalThis.fetch = realFetch; });

  // Host with a Chinese document title and Chinese desktop path.
  let hostSnap = makeSnap("host-session-uuid", "测试test");
  const hostMock = {
    documentDirectory: async () => hostDesktop,
    exportDocument: async (file, id) => {
      assert.equal(id, "host-session-uuid");
      assert.equal(isPureAscii(path.basename(file)), true, "host export file must have ASCII name");
      await writeFile(file, Buffer.concat([Buffer.from("00ff4b41", "hex"), Buffer.from(JSON.stringify(hostSnap))]));
    },
    snapshot: async () => structuredClone(hostSnap),
  };

  const guestEvents = [];
  let guestOpenedFile = null;
  let guestSnap = null;
  const guestMock = {
    documentDirectory: async () => guestDesktop,
    openDocument: async (file, spread) => {
      guestOpenedFile = file;
      const buf = await readFile(file);
      // Simulate Affinity Document.load behavior: fails if filename is non-ASCII on Windows.
      if (!isPureAscii(path.basename(file))) {
        throw Object.assign(Error("NO_SUCH_FILE_OR_DIRECTORY"), { code: "NO_SUCH_FILE_OR_DIRECTORY" });
      }
      const saved = JSON.parse(buf.subarray(4).toString("utf8"));
      guestSnap = { ...saved, documentId: "guest-session-uuid", title: path.basename(file, ".afpackage"), spreadIndex: spread };
      return guestSnap.documentId;
    },
    snapshot: async () => structuredClone(guestSnap),
  };

  const hostSession = new Session(hostMock, () => {});
  const guestSession = new Session(guestMock, e => guestEvents.push(e));
  hostSession.scheduleHost = () => {}; hostSession.schedulePresence = () => {};
  guestSession.scheduleHost = () => {}; guestSession.schedulePresence = () => {};
  t.after(() => { hostSession.close({ silent: true }).catch(() => {}); guestSession.close({ silent: true }).catch(() => {}); });

  await hostSession.start({ mode: "create", name: "房主", transport: "relay", relayURL: origin });
  assert.match(hostSession.invite, /^[A-Za-z0-9]{10}$/);

  await guestSession.start({ mode: "join", name: "对象", token: hostSession.invite, relayURL: origin });

  assert.ok(guestOpenedFile, "guest must download and open a package");
  assert.equal(isPureAscii(path.basename(guestOpenedFile)), true, `on-disk file must be ASCII: ${path.basename(guestOpenedFile)}`);
  assert.equal(guestSession.title, "测试test", "panel title must keep original Chinese title");
  const joined = guestEvents.find(e => e.type === "joined");
  assert.equal(joined?.title, "测试test");
  // Host original working state untouched
  assert.equal(hostSnap.title, "测试test");
  assert.equal(hostSnap.documentId, "host-session-uuid");
});
