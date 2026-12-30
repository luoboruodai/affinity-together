import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import { once } from "node:events";
import { readFile } from "node:fs/promises";
import vm from "node:vm";
import {
  maxAssetBytes, assetRoute, handleAssetRequest, assetUrl,
  uploadAsset, downloadAsset, sha256Hex, createProgressMeter,
} from "../core/assets.mjs";
import { asciiFilename } from "../core/documents.mjs";
import { createHost } from "../host/index.mjs";
import { scriptFor } from "../host/script.mjs";

const ROOM_ID = "AbCdEfGhIjKlMnOpQrStUvWx"; // 24 chars
const MARKER = "AFFINITY_TOGETHER_RESULT ";

function isPureAscii(text) {
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code < 0x09 || (code > 0x0d && code < 0x20) || code > 0x7e) return false;
  }
  return true;
}
async function bytesOf(response) {
  return new Uint8Array(await response.arrayBuffer());
}
function randomBytes(size) {
  const out = new Uint8Array(size);
  for (let offset = 0; offset < size; offset += 65536) {
    out.set(crypto.getRandomValues(new Uint8Array(Math.min(65536, size - offset))), offset);
  }
  return out;
}
function memoryStorage() {
  const map = new Map();
  return {
    map,
    read: async hash => map.get(hash) ? new Uint8Array(map.get(hash)) : null,
    write: async (hash, bytes) => { map.set(hash, new Uint8Array(bytes)); },
  };
}
function putRequest(hash, body, length = body.byteLength, headers = {}) {
  const h = { "Content-Type": "application/octet-stream", ...headers };
  if (length !== undefined && length !== null) h["Content-Length"] = String(length);
  const init = { method: "PUT", headers: h };
  if (body !== undefined) init.body = body;
  if (body instanceof Uint8Array || body instanceof ReadableStream) init.duplex = "half";
  return new Request(`https://relay.test/rooms/${ROOM_ID}/assets/${hash}`, init);
}

// Local loopback HTTP bridge wrapping handleAssetRequest, mirroring S1's
// Node req -> Web Request conversion with duplex:'half'. Offline only.
async function startAssetServer({ authorize } = {}) {
  const store = memoryStorage();
  const requests = [];
  const server = http.createServer(async (req, res) => {
    try {
      const chunks = [];
      for await (const chunk of req) chunks.push(chunk);
      const bodyBytes = chunks.length ? Buffer.concat(chunks) : undefined;
      const url = new URL(req.url, "http://127.0.0.1");
      requests.push({ method: req.method, path: url.pathname, auth: req.headers.authorization });
      const match = assetRoute.exec(url.pathname);
      if (!match) { res.writeHead(404, { "Content-Type": "application/json" }).end('{"error":"route"}'); return; }
      if (req.headers.origin) { res.writeHead(403).end(); return; }
      const headers = new Headers();
      for (const [k, v] of Object.entries(req.headers)) {
        if (typeof v === "string" && k.toLowerCase() !== "origin") headers.set(k, v);
      }
      const request = new Request("http://127.0.0.1" + req.url, {
        method: req.method, headers,
        ...(req.method === "PUT" ? { body: bodyBytes ?? new Uint8Array(0), duplex: "half" } : {}),
      });
      const authorized = authorize ? authorize(req, match) : req.headers.authorization === "Bearer owner-key";
      const response = await handleAssetRequest({
        request, hash: match[2], authorized, read: store.read, write: store.write,
      });
      res.writeHead(response.status, Object.fromEntries(response.headers.entries()));
      res.end(Buffer.from(await response.arrayBuffer()));
    } catch (error) {
      if (!res.headersSent) res.writeHead(500, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: String(error.message || error) }));
    }
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  return {
    base: `http://127.0.0.1:${server.address().port}`,
    requests, store,
    close() { server.closeAllConnections(); server.close(); },
  };
}

test("assetRoute matches exact room/hash route and maxAssetBytes is 8 MiB", () => {
  assert.equal(maxAssetBytes, 8 * 1024 * 1024);
  const hash = "a".repeat(64);
  const match = assetRoute.exec(`/rooms/${ROOM_ID}/assets/${hash}`);
  assert.ok(match);
  assert.equal(match[1], ROOM_ID);
  assert.equal(match[2], hash);
  for (const bad of [
    `/rooms/${ROOM_ID}/assets/${"A".repeat(64)}`,
    `/rooms/${ROOM_ID}/assets/${"a".repeat(63)}`,
    `/rooms/${ROOM_ID}/assets/${hash}/../x`,
    `/rooms/${"a".repeat(23)}/assets/${hash}`,
    `/rooms/${ROOM_ID}/assets/${hash}/extra`,
  ]) assert.equal(assetRoute.test(bad), false, bad);
});

test("assetUrl enforces HTTPS on public hosts and allows HTTP only on loopback", () => {
  const hash = "b".repeat(64);
  assert.equal(assetUrl({ origin: `https://relay.example/prefix/rooms/${ROOM_ID}/` }, hash),
    `https://relay.example/prefix/rooms/${ROOM_ID}/assets/${hash}`);
  assert.equal(assetUrl({ origin: `http://127.0.0.1:8787/rooms/${ROOM_ID}` }, hash),
    `http://127.0.0.1:8787/rooms/${ROOM_ID}/assets/${hash}`);
  assert.equal(assetUrl({ origin: `http://[::1]:8787/rooms/${ROOM_ID}` }, hash),
    `http://[::1]:8787/rooms/${ROOM_ID}/assets/${hash}`);
  assert.equal(assetUrl({ origin: `http://localhost:8787/rooms/${ROOM_ID}` }, hash),
    `http://localhost:8787/rooms/${ROOM_ID}/assets/${hash}`);
  for (const bad of [
    `http://relay.example/rooms/${ROOM_ID}`,
    `http://192.168.1.20/rooms/${ROOM_ID}`,
    `http://10.0.0.2/rooms/${ROOM_ID}`,
    `https://user:pass@relay.example/rooms/${ROOM_ID}`,
    `https://relay.example/rooms/not-a-room`,
  ]) assert.throws(() => assetUrl(bad, hash), { code: "INVALID_ASSET_URL" }, bad);
  assert.throws(() => assetUrl("https://relay.example/rooms/" + ROOM_ID, "ZZ"), { code: "INVALID_ASSET_HASH" });
});

test("core/assets.mjs stays pure Web-standard (no node: imports for Worker)", async () => {
  const source = await readFile(new URL("../core/assets.mjs", import.meta.url), "utf8");
  assert.equal(/from\s+["']node:/.test(source), false);
});

test("handleAssetRequest enforces strict authorized===true, 405, 400, 404 codes", async () => {
  const store = memoryStorage();
  const hash = await sha256Hex(new Uint8Array([1, 2, 3]));
  let called = 0;
  const spies = {
    read: async h => { called++; return store.read(h); },
    write: async (h, b) => { called++; return store.write(h, b); },
  };
  for (const authorized of [false, undefined, null, 1, "true", {}]) {
    const res = await handleAssetRequest({
      request: putRequest(hash, new Uint8Array([1, 2, 3])), hash, authorized, ...spies,
    });
    assert.equal(res.status, 403);
  }
  assert.equal(called, 0);

  for (const method of ["POST", "DELETE", "PATCH", "OPTIONS"]) {
    const res = await handleAssetRequest({
      request: new Request("https://relay.test", { method }), hash, authorized: true, ...spies,
    });
    assert.equal(res.status, 405, method);
    assert.match(res.headers.get("allow") || "", /GET/);
  }
  for (const badHash of ["", "zz", "A".repeat(64), "../secret", "a".repeat(65)]) {
    const res = await handleAssetRequest({
      request: new Request("https://relay.test", { method: "GET" }), hash: badHash, authorized: true, ...spies,
    });
    assert.equal(res.status, 400, badHash);
  }
  const missing = await handleAssetRequest({
    request: new Request(`https://relay.test/rooms/${ROOM_ID}/assets/${hash}`), hash, authorized: true, ...spies,
  });
  assert.equal(missing.status, 404);
});

test("handleAssetRequest PUT rejects missing/empty/mismatched Content-Length, oversize streams and bad digest", async () => {
  const store = memoryStorage();
  const payload = new TextEncoder().encode("hello-asset");
  const hash = await sha256Hex(payload);
  const put = async (request, customHash = hash) => {
    let wrote = 0;
    const res = await handleAssetRequest({
      request, hash: customHash, authorized: true, read: store.read,
      write: async (h, b) => { wrote++; return store.write(h, b); },
    });
    return { res, wrote };
  };

  let r = await put(putRequest(hash, payload, null));
  assert.equal(r.res.status, 400, "missing Content-Length");
  assert.equal(r.wrote, 0);

  for (const cl of [0, -1, "abc", "1.5", "1e2", ""]) {
    r = await put(putRequest(hash, payload, cl));
    assert.equal(r.res.status, 400, `Content-Length ${cl}`);
    assert.equal(r.wrote, 0);
  }

  r = await put(putRequest(hash, payload, maxAssetBytes + 1));
  assert.equal(r.res.status, 413, "declared > maxAssetBytes");
  assert.equal(r.wrote, 0);

  // Stream body exceeding 8 MiB cap while Content-Length declares <= cap.
  const bigChunk = new Uint8Array(1024 * 1024).fill(65);
  let sent = 0;
  const sneakyStream = new ReadableStream({
    pull(controller) {
      if (sent >= 9) { controller.close(); return; }
      sent++;
      controller.enqueue(bigChunk);
    },
  });
  const sneakyReq = new Request(`https://relay.test/rooms/${ROOM_ID}/assets/${hash}`, {
    method: "PUT", body: sneakyStream, duplex: "half",
    headers: { "Content-Length": String(maxAssetBytes - 10) },
  });
  r = await put(sneakyReq);
  assert.equal(r.res.status, 413, "actual stream exceeding 8 MiB triggers 413");
  assert.equal(r.wrote, 0);

  // Declared Content-Length smaller than stream (within 8 MiB) -> 400, never stored.
  const tinyStream = new ReadableStream({
    start(c) { c.enqueue(new Uint8Array(50)); c.close(); },
  });
  const mismatchReq = new Request(`https://relay.test/rooms/${ROOM_ID}/assets/${hash}`, {
    method: "PUT", body: tinyStream, duplex: "half", headers: { "Content-Length": "10" },
  });
  r = await put(mismatchReq);
  assert.equal(r.res.status, 400, "stream longer than Content-Length rejected");
  assert.equal(r.wrote, 0);

  for (const wrongLen of [payload.byteLength - 1, payload.byteLength + 2]) {
    r = await put(putRequest(hash, payload, wrongLen));
    assert.equal(r.res.status, 400, `length mismatch ${wrongLen}`);
    assert.equal(r.wrote, 0);
  }

  // Explicit non-hex hash and digest-mismatch checks:
  const badFormatRes = await handleAssetRequest({
    request: putRequest("not-hex", payload, payload.byteLength), hash: "not-hex", authorized: true, read: store.read, write: store.write,
  });
  assert.equal(badFormatRes.status, 400);
  const wrongHash = "b".repeat(64);
  r = await put(putRequest(wrongHash, payload, payload.byteLength), wrongHash);
  assert.equal(r.res.status, 400, "sha256 mismatch rejected");
  assert.equal(r.wrote, 0);

  const quotaRes = await handleAssetRequest({
    request: putRequest(hash, payload), hash, authorized: true,
    read: store.read, write: async () => { throw Object.assign(Error("quota"), { status: 413 }); },
  });
  assert.equal(quotaRes.status, 413);
});

test("handleAssetRequest PUT->GET roundtrip verifies digest on BOTH directions and is idempotent", async () => {
  const store = memoryStorage();
  const payload = randomBytes(256 * 1024);
  const hash = await sha256Hex(payload);
  for (let i = 0; i < 2; i++) {
    const putRes = await handleAssetRequest({ request: putRequest(hash, payload), hash, authorized: true, read: store.read, write: store.write });
    assert.ok([200, 201].includes(putRes.status));
  }
  assert.equal(store.map.size, 1, "same content hash stored once");

  const getRes = await handleAssetRequest({
    request: new Request(`https://relay.test/rooms/${ROOM_ID}/assets/${hash}`), hash, authorized: true, read: store.read, write: store.write,
  });
  assert.equal(getRes.status, 200);
  assert.equal(getRes.headers.get("content-type"), "application/octet-stream");
  assert.deepEqual(await bytesOf(getRes), payload);

  store.map.set(hash, new Uint8Array([9, 9, 9]));
  const corrupt = await handleAssetRequest({
    request: new Request(`https://relay.test/rooms/${ROOM_ID}/assets/${hash}`), hash, authorized: true, read: store.read, write: store.write,
  });
  assert.equal(corrupt.status, 400, "GET verifies stored digest instead of serving corrupted bytes");
});

test("client upload/download roundtrip with throttled progress; Chinese names stay out of URLs", async (t) => {
  const auth = "owner-key";
  const server = await startAssetServer({ authorize: req => req.headers.authorization === "Bearer " + auth });
  t.after(() => server.close());
  const endpoint = { origin: server.base + "/rooms/" + ROOM_ID, key: auth };
  const chineseTitle = "海报素材-最终版 🎨.png";
  assert.ok(isPureAscii(asciiFilename(chineseTitle)));
  const data = randomBytes(300 * 1024);

  const uploadProgress = [];
  const up = await uploadAsset(endpoint, data, auth, { onProgress: p => uploadProgress.push(p), intervalMs: 0 });
  assert.equal(up.size, data.byteLength);
  assert.equal(up.hash, await sha256Hex(data));
  assert.ok(uploadProgress.length >= 1);
  assert.deepEqual(uploadProgress.at(-1), { loaded: data.byteLength, total: data.byteLength, eta: null });
  for (const p of uploadProgress) {
    assert.ok(Number.isFinite(p.loaded) && Number.isFinite(p.total) && (p.eta === null || Number.isFinite(p.eta)));
  }

  const downloadProgress = [];
  const down = await downloadAsset(endpoint, up.hash, auth, { onProgress: p => downloadProgress.push(p) });
  assert.deepEqual(down.bytes, data);
  assert.equal(down.hash, up.hash);
  assert.deepEqual(downloadProgress.at(-1), { loaded: data.byteLength, total: data.byteLength, eta: null });

  for (const r of server.requests) {
    assert.equal(assetRoute.test(r.path), true, r.path);
    assert.ok(isPureAscii(r.path));
    assert.ok(!decodeURIComponent(r.path).includes("海报"));
  }

  await assert.rejects(uploadAsset(endpoint, data, "wrong-key"), err => err.status === 403 && err.code === "ASSET_FORBIDDEN");
  await assert.rejects(downloadAsset(endpoint, "c".repeat(64), auth), err => err.status === 404 && err.code === "ASSET_NOT_FOUND");

  const countBefore = server.requests.length;
  await assert.rejects(uploadAsset(endpoint, new Uint8Array(maxAssetBytes + 1), auth), { code: "ASSET_TOO_LARGE", status: 413 });
  assert.equal(server.requests.length, countBefore);
});

test("downloadAsset verifies sha256 itself when server serves tampered bytes with 200", async (t) => {
  const payload = new TextEncoder().encode("expected-payload");
  const hash = await sha256Hex(payload);
  const server = http.createServer((req, res) => {
    res.writeHead(200, { "Content-Type": "application/octet-stream" });
    res.end(Buffer.from("TAMPERED"));
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  t.after(() => { server.closeAllConnections(); server.close(); });
  const origin = `http://127.0.0.1:${server.address().port}/rooms/${ROOM_ID}`;
  await assert.rejects(downloadAsset({ origin, key: "k" }, hash, "k"), { code: "ASSET_HASH_MISMATCH" });
});

test("download error bodies are size-capped and stream cancelled instead of buffered unboundedly", async (t) => {
  let closedByClient = false;
  const chunk = new Uint8Array(64 * 1024).fill(65);
  const server = http.createServer((req, res) => {
    res.writeHead(500, { "Content-Type": "text/plain" });
    res.write(chunk);
    const timer = setInterval(() => { if (!res.destroyed) res.write(chunk); }, 2);
    res.on("close", () => { closedByClient = true; clearInterval(timer); });
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  t.after(() => { server.closeAllConnections(); server.close(); });
  const origin = `http://127.0.0.1:${server.address().port}/rooms/${ROOM_ID}`;
  await assert.rejects(downloadAsset({ origin, key: "k" }, "a".repeat(64), "k"),
    err => err.status === 500 && err.message.length < 300);
  await new Promise(r => setTimeout(r, 30));
  assert.equal(closedByClient, true, "client cancelled oversized error stream");
});

test("client upload/download refuse redirects so Bearer auth never leaks to redirect target", async (t) => {
  let leakedRequests = 0, leakedAuth = null;
  const target = http.createServer((req, res) => {
    leakedRequests++;
    leakedAuth = req.headers.authorization || null;
    res.writeHead(200, { "Content-Type": "application/octet-stream" }).end("ok");
  });
  target.listen(0, "127.0.0.1");
  await once(target, "listening");
  const source = http.createServer((req, res) => {
    res.writeHead(302, { Location: `http://127.0.0.1:${target.address().port}/rooms/${ROOM_ID}/assets/${"a".repeat(64)}` });
    res.end();
  });
  source.listen(0, "127.0.0.1");
  await once(source, "listening");
  t.after(() => { source.closeAllConnections(); target.closeAllConnections(); source.close(); target.close(); });
  const endpoint = { origin: `http://127.0.0.1:${source.address().port}/rooms/${ROOM_ID}`, key: "super-secret" };
  await assert.rejects(uploadAsset(endpoint, new TextEncoder().encode("secret-bytes"), "super-secret"));
  await assert.rejects(downloadAsset(endpoint, "a".repeat(64), "super-secret"));
  assert.equal(leakedRequests, 0);
  assert.equal(leakedAuth, null);
});

test("createProgressMeter throttles intermediate events by interval and always emits final", () => {
  let clock = 1000;
  const events = [];
  const report = createProgressMeter(1000, p => events.push(p), { intervalMs: 120, now: () => clock });
  report(100);
  clock += 30; report(200);
  clock += 60; report(300);
  clock += 30; report(400);
  clock += 10; report(1000);
  clock += 500; report(1000);
  assert.deepEqual(events.map(e => e.loaded), [100, 400, 1000]);
  assert.deepEqual(events.map(e => e.total), [1000, 1000, 1000]);
  assert.equal(events[0].eta, null);
  assert.equal(events.at(-1).eta, null);
});

function makeTextNode(families, lengths, tag = "ArtTextNode") {
  const storyLength = lengths.reduce((a, b) => a + b, 0);
  const runs = [];
  let pos = 0;
  for (let i = 0; i < families.length; i++) { runs.push({ start: pos, end: pos + lengths[i], family: families[i] }); pos += lengths[i]; }
  return {
    [Symbol.toStringTag]: tag, isTextNode: true, isVisible: true, isEditable: true, isLocalEditable: true,
    userDescription: "文字图层",
    getSpreadBaseBox: () => ({ x: 0, y: 0, width: 120, height: 30 }),
    children: { toArray: () => [] },
    story: {
      length: storyLength,
      getGlyphAttsRunEnd(start) {
        const run = runs.find(r => r.start <= start && start < r.end);
        return run ? run.end : storyLength;
      },
      getGlyphAtts(at) {
        const run = runs.find(r => r.start <= at && at < r.end) || runs[runs.length - 1];
        return { font: { familyName: run.family } };
      },
    },
  };
}

function makeAffinityDoc() {
  const text1 = makeTextNode(["思源黑体", "Arial"], [4, 6]);
  const text2 = makeTextNode(["霞鹜文楷"], [5], "FrameTextNode");
  const brokenText = {
    [Symbol.toStringTag]: "ArtTextNode", isTextNode: true, isVisible: true,
    getSpreadBaseBox: () => ({ x: 0, y: 0, width: 10, height: 10 }),
    children: { toArray: () => [] },
    get story() { throw Error("unreadable story"); },
  };
  const imageNode = {
    [Symbol.toStringTag]: "ImageNode", userDescription: "图片层", isVisible: true, isEditable: true, isLocalEditable: true,
    getSpreadBaseBox: () => ({ x: 10, y: 20, width: 200, height: 100 }),
    children: { toArray: () => [] },
  };
  const group = {
    [Symbol.toStringTag]: "GroupNode", userDescription: "分组", isVisible: true, isEditable: true, isLocalEditable: true,
    getSpreadBaseBox: () => ({ x: 0, y: 0, width: 300, height: 200 }),
    children: { toArray: () => [brokenText, text1] },
  };
  const spreadChildren = [group, imageNode, text2];
  const spread1 = {
    isSameNode: other => other === spread1,
    getSpreadExtents: () => ({ x: 0, y: 0, width: 800, height: 600 }),
    children: { toArray: () => spreadChildren },
  };
  const spread2Text = makeTextNode(["思源黑体"], [3]);
  const spread2 = {
    isSameNode: other => other === spread2,
    getSpreadExtents: () => ({ x: 0, y: 0, width: 800, height: 600 }),
    children: { toArray: () => [spread2Text] },
  };
  const mutations = [];
  const doc = {
    sessionUuid: "uuid-asset-doc", title: "海报工程.af", currentSpread: spread1, spreads: { toArray: () => [spread1, spread2] },
    selection: { items: { toArray: () => [] } }, history: { position: 0 }, dpi: 72,
    setLayerDescription() { mutations.push("setLayerDescription"); },
    setVisible() { mutations.push("setVisible"); },
    applyTransform() { mutations.push("applyTransform"); },
    executeCommand() { mutations.push("executeCommand"); },
    saveAsPackage() { mutations.push("saveAsPackage"); },
  };
  return { doc, mutations, spreadChildren };
}

function runAffinityScript(scriptSource, doc) {
  let logged = "";
  const context = {
    require(name) {
      if (name === "/document.js") return { Document: { get current() { return doc; } } };
      if (name === "/geometry.js") return { Transform: { createTranslate: (x, y) => ({ x, y }) } };
      if (name === "/application.js") return { Application: { version: "3.3.4", buildVersion: "5118", platformName: "mac" } };
      throw Error("Unexpected require: " + name);
    },
    console: { log(value) { logged = String(value); } },
  };
  vm.runInNewContext(scriptSource, context);
  return JSON.parse(logged.slice(logged.lastIndexOf(MARKER) + MARKER.length));
}

test("scriptFor documentFonts is pure ASCII, scans text runs read-only, dedupes and degrades to []", () => {
  const { doc, mutations } = makeAffinityDoc();
  const script = scriptFor({ action: "documentFonts", path: "C:\\用户\\桌面\\中文😀.afpackage" });
  assert.equal(isPureAscii(script), true);
  const mangled = Buffer.from(script, "utf8").toString("latin1");
  const out = runAffinityScript(mangled, doc);
  assert.equal(out.ok, true);
  assert.deepEqual(out.value, ["Arial", "思源黑体", "霞鹜文楷"]);
  assert.equal(mutations.length, 0, "documentFonts must never call mutation APIs");
  assert.equal(doc.history.position, 0);

  assert.deepEqual(runAffinityScript(scriptFor({ action: "documentFonts" }), { ...doc, spreads: null, currentSpread: null }).value, []);
  assert.deepEqual(runAffinityScript(scriptFor({ action: "documentFonts" }), null).value, []);
  const brokenSpreads = { get spreads() { throw Error("sdk down"); }, currentSpread: null };
  assert.deepEqual(runAffinityScript(scriptFor({ action: "documentFonts" }), brokenSpreads).value, []);
});

test("documentFonts script stops at global 60000-run budget and returns collected names in pure ASCII", () => {
  let glyphCalls = 0;
  // 12 text nodes x 6000 runs = 72000 potential runs (> 60000 global budget).
  const makeBudgetText = n => ({
    [Symbol.toStringTag]: "ArtTextNode", isTextNode: true, isVisible: true,
    getSpreadBaseBox: () => ({ x: 0, y: 0, width: 10, height: 10 }),
    children: { toArray: () => [] },
    story: {
      length: 6000,
      getGlyphAttsRunEnd: pos => pos + 1,
      getGlyphAtts(pos) {
        glyphCalls++;
        if (n === 9 && pos === 5999) return { font: { familyName: "BudgetLastFont" } }; // 60000th run overall
        if (n === 10 && pos === 0) return { font: { familyName: "TooLateFont" } };       // 60001st+ beyond budget
        return { font: { familyName: "BaseFont" } };
      },
    },
  });
  const nodes = Array.from({ length: 12 }, (_, n) => makeBudgetText(n));
  const spread = {
    isSameNode: other => other === spread,
    getSpreadExtents: () => ({ x: 0, y: 0, width: 800, height: 600 }),
    children: { toArray: () => nodes },
  };
  const doc = {
    sessionUuid: "uuid-budget-doc", title: "预算测试", currentSpread: spread, spreads: { toArray: () => [spread] },
    selection: { items: { toArray: () => [] } }, history: { position: 0 }, dpi: 72,
  };
  const script = scriptFor({ action: "documentFonts" });
  assert.equal(isPureAscii(script), true);
  const out = runAffinityScript(script, doc);
  assert.equal(out.ok, true);
  assert.equal(glyphCalls, 60000, "global run budget halts scanning at exactly 60000 runs");
  assert.ok(out.value.includes("BaseFont"));
  assert.ok(out.value.includes("BudgetLastFont"), "last run inside budget is collected");
  assert.equal(out.value.includes("TooLateFont"), false, "runs beyond global budget are never read");
  assert.equal(doc.history.position, 0);
});

async function makeMcpHostFixture({ renderLayer = true, tamperDuringRender = false, failFontScript = false } = {}) {
  const { doc, mutations, spreadChildren } = makeAffinityDoc();
  const pngBytes = Buffer.from("89504e470d0a1a0a0000000d49484452", "hex");
  const renderCalls = [];
  let sseSocket = null;
  function runInside(rawScript) {
    const mangled = Buffer.from(rawScript, "utf8").toString("latin1");
    if (failFontScript && rawScript.includes("documentFonts")) return { ok: false, code: "HOST_ERROR", error: "sdk fonts unavailable" };
    return runAffinityScript(mangled, doc);
  }
  const server = http.createServer((req, res) => {
    if (req.method === "GET" && req.url === "/sse") {
      sseSocket = res;
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-cache", Connection: "keep-alive" });
      res.write("event: endpoint\ndata: /message\n\n");
      return;
    }
    if (req.method === "POST" && req.url === "/message") {
      let body = "";
      req.setEncoding("utf8");
      req.on("data", c => { body += c; });
      req.on("end", () => {
        const msg = JSON.parse(body);
        if (msg.method === "notifications/initialized") { res.writeHead(204).end(); return; }
        let result;
        if (msg.method === "initialize") {
          result = { protocolVersion: "2025-11-25", capabilities: {}, serverInfo: { name: "mock", version: "1" } };
        } else if (msg.method === "tools/list") {
          result = { tools: [{ name: "execute_script" }, ...(renderLayer ? [{ name: "render_spread" }] : [])] };
        } else if (msg.method === "tools/call" && msg.params.name === "read_sdk_documentation_topic") {
          result = { content: [{ type: "text", text: "preamble" }] };
        } else if (msg.method === "tools/call" && msg.params.name === "execute_script") {
          const payload = runInside(msg.params.arguments.script);
          result = { content: [{ type: "text", text: MARKER + JSON.stringify(payload) }] };
        } else if (msg.method === "tools/call" && msg.params.name === "render_spread") {
          renderCalls.push({ args: msg.params.arguments, scriptBoundary: "mcp-render" });
          if (tamperDuringRender) doc.history.position += 1;
          result = { content: [{ type: "image", mimeType: "image/png", data: pngBytes.toString("base64") }] };
        } else result = {};
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ jsonrpc: "2.0", id: msg.id, result }));
      });
      return;
    }
    res.writeHead(404).end();
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const host = createHost({ url: `http://127.0.0.1:${server.address().port}/sse` });
  return {
    host, doc, mutations, spreadChildren, renderCalls,
    close() {
      host.close();
      if (sseSocket) sseSocket.destroy();
      server.closeAllConnections();
      server.close();
    },
  };
}

test("host documentFonts() returns deduped strings and safely falls back to []", async (t) => {
  const fx = await makeMcpHostFixture();
  t.after(() => fx.close());
  assert.deepEqual(await fx.host.documentFonts(), ["Arial", "思源黑体", "霞鹜文楷"]);
  assert.equal(fx.mutations.length, 0);

  // Protocol fonts whitelist caps each family name at 80 chars; boundary 79 stays, 120 dropped.
  fx.spreadChildren.push(makeTextNode(["Z".repeat(79)], [2]), makeTextNode(["F".repeat(120)], [2]));
  const capped = await fx.host.documentFonts();
  assert.deepEqual(capped, ["Arial", "Z".repeat(79), "思源黑体", "霞鹜文楷"]);
  assert.ok(capped.every(name => name.length <= 80));

  const broken = await makeMcpHostFixture({ failFontScript: true });
  t.after(() => broken.close());
  assert.deepEqual(await broken.host.documentFonts(), [], "host catches script error and degrades to []");
});

test("host captureAssetLayer() calls render_spread with exact host params and verifies identity/scope", async (t) => {
  const fx = await makeMcpHostFixture();
  t.after(() => fx.close());
  await assert.rejects(fx.host.captureAssetLayer("x"), { code: "DOCUMENT_CHANGED" });
  await assert.rejects(fx.host.captureAssetLayer(""), { code: "INVALID_REQUEST" });
  await assert.rejects(fx.host.captureAssetLayer({ id: 1 }), { code: "INVALID_REQUEST" });

  const snap = await fx.host.snapshot({ preview: false });
  assert.equal(snap.layers.length, 5);
  const layerId = snap.layers[0].id;

  await assert.rejects(fx.host.captureAssetLayer("expired-id"), { code: "LAYER_CHANGED" });
  const captured = await fx.host.captureAssetLayer(layerId);
  assert.equal(captured.scope, "spread");
  assert.equal(captured.mime, "image/png");
  assert.ok(captured.bytes instanceof Uint8Array);
  assert.equal(Buffer.from(captured.bytes).subarray(0, 8).toString("hex"), "89504e470d0a1a0a");
  assert.equal(fx.renderCalls.length, 1);
  assert.deepEqual(fx.renderCalls[0].args, {
    document_session_uuid: snap.documentId, spread_index: snap.spreadIndex,
  });
  assert.equal(fx.renderCalls[0].args.document_session_uuid, "uuid-asset-doc");
  assert.equal(fx.renderCalls[0].args.spread_index, 0);
  assert.equal(fx.mutations.length, 0);
});

test("host captureAssetLayer() fails clearly when render capability missing or state changed mid-render", async (t) => {
  const noTool = await makeMcpHostFixture({ renderLayer: false });
  t.after(() => noTool.close());
  const snap1 = await noTool.host.snapshot({ preview: false });
  await assert.rejects(noTool.host.captureAssetLayer(snap1.layers[0].id), { code: "CAPABILITY_UNAVAILABLE" });
  assert.equal(noTool.renderCalls.length, 0);

  const tamper = await makeMcpHostFixture({ tamperDuringRender: true });
  t.after(() => tamper.close());
  const snap2 = await tamper.host.snapshot({ preview: false });
  await assert.rejects(tamper.host.captureAssetLayer(snap2.layers[0].id), { code: "STALE_SNAPSHOT" });
  assert.equal(tamper.mutations.length, 0);
});
