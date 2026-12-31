import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { once } from "node:events";
import { fileURLToPath } from "node:url";
import { createInterface } from "node:readline";
import http from "node:http";
import https from "node:https";

// Hang watchdog only, NOT a latency budget: under heavy machine load (load averages in
// the hundreds) process IPC and timer callbacks can stall for many seconds while the
// cancellation semantics below still hold. These tests assert causal ordering and
// protocol state, never wall-clock completion thresholds.
function withWatchdog(promise, label, ms = 30_000) {
  let timer;
  return Promise.race([
    promise,
    new Promise((_, reject) => {
      timer = setTimeout(() => reject(Error(`Watchdog timeout waiting for ${label}`)), ms);
    }),
  ]).finally(() => clearTimeout(timer));
}

async function until(predicate, label, ms = 30_000) {
  const end = Date.now() + ms;
  while (!predicate()) {
    if (Date.now() > end) throw Error(`Watchdog timeout waiting for ${label}`);
    await new Promise(resolve => setTimeout(resolve, 25));
  }
}
import { serveRelay } from "../relay/server.mjs";
import { Session } from "../core/client.mjs";
import { decodeInvite, relayURL } from "../core/room.mjs";

function fixture() {
  const doc = { documentId: "test-document", title: "Relay test", spreadIndex: 0,
    bounds: { x: 0, y: 0, width: 500, height: 400 }, selected: [], preview: "test art",
    layers: [{ id: "layer", type: "shape", name: "Rectangle", x: 30, y: 40, width: 100, height: 80, visible: true }] };
  return { doc, async snapshot() { return structuredClone(doc); },
    async apply({ changes }) { Object.assign(doc.layers[0], changes); return this.snapshot(); }, close() {} };
}

// Independent processes, trusted test TLS, and an HTTP reverse proxy reproduce the
// deployed outgoing-only topology without opening a public port or uploading data.
async function setup(t, options = {}) {
  const directory = await mkdtemp(join(tmpdir(), "together-relay-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const certPath = join(directory, "cert.pem"), keyPath = join(directory, "key.pem");
  execFileSync("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=localhost",
    "-addext", "subjectAltName=DNS:localhost,IP:127.0.0.1", "-keyout", keyPath, "-out", certPath], { stdio: "ignore" });
  let backend, delay = 0, offline = false, dropReply = false, forwardCount = 0, nextGate = null;
  const allGates = [];
  const requests = [], timers = new Set(), activeResponses = new Set(), proxyListeners = new Set();
  const notifyProxy = () => { for (const listener of [...proxyListeners]) listener(); };
  const proxySnapshot = () => ({
    requests, forwards: forwardCount, pendingTimers: timers.size, activeResponses: activeResponses.size,
    heldCount: allGates.reduce((sum, gate) => sum + gate.held.length, 0),
  });
  async function waitForProxy(predicate) {
    while (!predicate(proxySnapshot())) {
      await new Promise(resolve => {
        const done = () => { proxyListeners.delete(done); resolve(); };
        proxyListeners.add(done);
      });
    }
  }
  const whenProxyIdle = () => waitForProxy(s => s.pendingTimers === 0 && s.activeResponses === 0 && s.heldCount === 0);
  // Arm a manual response gate for the next single proxy request. Its upstream response
  // is forwarded to the real backend and held here (never auto-released by a timer).
  function armGate() {
    const gate = { released: false, held: [], forwarded: 0, upstreamReady: 0, closedWhileHeld: 0 };
    allGates.push(gate);
    nextGate = gate;
    return gate;
  }
  // Manual release: tolerates already-closed downstream sockets and never throws.
  function releaseGate(gate) {
    if (!gate || gate.released) return;
    gate.released = true;
    if (nextGate === gate) nextGate = null;
    for (const item of gate.held.splice(0)) {
      try {
        if (!item.res.destroyed && item.res.writable) {
          item.released = true;
          item.res.writeHead(item.response.statusCode, item.response.headers);
          item.response.pipe(item.res);
          continue;
        }
      } catch {}
      try { item.response.destroy(); } catch {}
    }
    notifyProxy();
  }
  const proxy = https.createServer({ cert: await readFile(certPath), key: await readFile(keyPath) }, (req, res) => {
    requests.push({ method: req.method, url: req.url, encrypted: req.socket.encrypted });
    const requestGate = nextGate;
    nextGate = null;
    activeResponses.add(res);
    res.once("close", () => {
      activeResponses.delete(res);
      clearTimeout(timer);
      timers.delete(timer);
      notifyProxy();
    });
    const forward = () => {
      if (offline) { res.destroy(); return; }
      forwardCount++;
      const out = http.request({ hostname: "127.0.0.1", port: backend.server.address().port,
        method: req.method, path: req.url, headers: req.headers }, response => {
        if (dropReply) { dropReply = false; response.resume(); res.destroy(); return; }
        if (requestGate && !requestGate.released) {
          requestGate.forwarded++;
          requestGate.upstreamReady++;
          const item = { res, response, released: false };
          requestGate.held.push(item);
          res.once("close", () => {
            const idx = requestGate.held.indexOf(item);
            if (idx >= 0) requestGate.held.splice(idx, 1);
            if (!item.released && !requestGate.released) {
              // Downstream socket closed by the client while the gate was still shut.
              requestGate.closedWhileHeld++;
              try { response.destroy(); } catch {}
            }
            notifyProxy();
          });
          notifyProxy();
          return;
        }
        try { res.writeHead(response.statusCode, response.headers); response.pipe(res); }
        catch { try { response.destroy(); } catch {} }
      });
      out.on("error", () => { try { if (!res.destroyed) res.destroy(); } catch {} });
      req.pipe(out);
    };
    let timer = null;
    if (delay) {
      timer = setTimeout(() => { timers.delete(timer); notifyProxy(); forward(); }, delay); timers.add(timer);
    } else forward();
    notifyProxy();
  });
  proxy.listen(0, "127.0.0.1"); await once(proxy, "listening");
  const url = `https://localhost:${proxy.address().port}/collaboration`;
  backend = await serveRelay({ publicURL: url, ...options });
  t.after(() => {
    for (const gate of allGates) releaseGate(gate);
    for (const timer of timers) clearTimeout(timer);
    backend.close(); proxy.closeAllConnections(); proxy.close();
  });
  const source = `
    import { createServer, Server } from 'node:net';
    import { Session } from ${JSON.stringify(new URL("../core/client.mjs", import.meta.url).href)};
    Server.prototype.listen = function() { throw Error('Client attempted inbound listener'); };
    const fixture = ${fixture.toString()};
    const events = [], host = fixture(), session = new Session(host, event => events.push(event));
    const {readFile,writeFile}=await import('node:fs/promises');
    const scheduled = { host: 0, presence: 0 };
    session.scheduleHost = () => { scheduled.host++; }; session.schedulePresence = () => { scheduled.presence++; };
    process.on('message', async ({ id, op, data }) => {
      try {
        let result;
        if (op === 'fileHost') {
          host.documentDirectory=async()=>${JSON.stringify(directory)};
          host.exportDocument=async file=>writeFile(file,JSON.stringify(host.doc));
          host.openDocument=async file=>{
            if (host.doc.documentId) throw Error("Test guest must start empty");
            Object.assign(host.doc,JSON.parse(await readFile(file,"utf8")),{documentId:"received"});
            return host.doc.documentId;
          };
          if (data.empty) { for (const property of Object.keys(host.doc)) delete host.doc[property]; }
        } else if (op === 'start') await session.start(data);
        else if (op === 'say') await session.say(data.kind, data.text, data.target, data.at, data.requestId);
        else if (op === 'step') await session.step();
        else if (op === 'pull') { session.accept(await session.request({op:'sync'})); session.publish(); }
        else if (op === 'mutate') Object.assign(host.doc.layers[0], data);
        else if (op === 'raw') result = await session.request(data);
        else if (op === 'close') await session.close();
        else if (op === 'cancel') session.cancel();
        else if (op === 'resume') { session.paused = data || 'test pause'; await session.resume(); }
        else if (op === 'presence') Session.prototype.schedulePresence.call(session);
        else if (op === 'state') { session.publish(); result = { events, doc:host.doc, token:session.invite,
          roomClosed:session.roomClosed, status:session.status, paused:session.paused, entries:session.entries,
          scheduled: { ...scheduled }, hasKey: Boolean(session.key) }; }
        process.send({id,ok:true,result});
      } catch(error) { process.send({id,ok:false,error:error.message,code:error.code,field:error.field}); }
    });
  `;
  function client() {
    const child = spawn(process.execPath, ["--input-type=module", "-e", source], {
      env: { ...process.env, NODE_EXTRA_CA_CERTS: certPath }, stdio: ["ignore", "ignore", "pipe", "ipc"] });
    let sequence = 0, stderr = "";
    child.stderr.on("data", chunk => stderr += chunk);
    const pending = new Map();
    child.on("message", message => {
      const promise = pending.get(message.id); if (!promise) return;
      pending.delete(message.id);
      if (message.ok) promise.resolve(message.result);
      else promise.reject(Object.assign(Error(message.error), { code: message.code, field: message.field }));
    });
    child.on("exit", () => { for (const request of pending.values()) request.reject(Error("client exited: " + stderr)); });
    t.after(() => child.kill());
    return { child, send(op, data) { return new Promise((resolve, reject) => {
      const id = ++sequence; pending.set(id, { resolve, reject }); child.send({ id, op, data });
    }); } };
  }
  return { client, url, backend, requests, waitForProxy, whenProxyIdle, armGate, releaseGate,
    setDelay(value) { delay = value; }, setOffline(value) { offline = value; }, dropNextReply() { dropReply = true; } };
}

async function pair(t, options) {
  const network = await setup(t, options), a = network.client(), b = network.client();
  await a.send("start", { mode: "create", name: "Host", transport: "relay", relayURL: network.url });
  const token = (await a.send("state")).token;
  await b.send("start", { mode: "join", name: "Guest", token });
  return { ...network, a, b, token };
}

test("two outgoing-only processes use HTTPS relay for baseline, edits, concurrent replies and owner shutdown", async t => {
  const { a, b, token, requests, backend, client } = await pair(t);
  assert.equal(decodeInvite(token).transport, "relay");
  const c = client(); await c.send("mutate", { name: "Different baseline" });
  await assert.rejects(c.send("start", { mode: "join", name: "Mismatch", token }), /基线不同/);
  const bad = JSON.parse(Buffer.from(token.slice(4), "base64url")); bad.key = "X".repeat(32);
  await assert.rejects(client().send("start", { mode: "join", name: "Invalid", token: "AT2." + Buffer.from(JSON.stringify(bad)).toString("base64url") }), error => error.field === "invite");
  await a.send("mutate", { x: 91 }); await a.send("step"); await b.send("pull"); await b.send("step");
  assert.equal((await b.send("state")).doc.layers[0].x, 91);
  await b.send("mutate", { visible: false }); await b.send("step"); await a.send("pull"); await a.send("step");
  assert.equal((await a.send("state")).doc.layers[0].visible, false);
  await a.send("say", { kind: "chat", text: "Thread" }); const root = (await a.send("state")).entries.at(-1).id;
  await Promise.all([a.send("say", { kind: "reply", text: "A", target: root }), b.send("say", { kind: "reply", text: "B", target: root })]);
  await b.send("pull"); const state = await b.send("state");
  assert.equal(state.entries.find(entry => entry.id === root).replyCount, 2);
  assert.equal(state.entries.filter(entry => entry.kind === "reply").length, 2);
  assert.equal(requests.every(request => request.method === "POST" && request.encrypted), true);
  assert.equal(backend.rooms.size, 1);
  await assert.rejects(b.send("raw", { op: "destroy" }), /仅房主/);
  await a.send("close"); assert.equal(backend.rooms.size, 0);
  await assert.rejects(b.send("pull"), error => error.code === "ROOM_CLOSED");
  await b.send("presence"); await new Promise(resolve => setTimeout(resolve, 250));
  assert.equal((await b.send("state")).roomClosed, true);
  t.diagnostic(`${requests.length} real HTTPS requests, 2 independent client processes, no inbound listener allowed`);
});

test("relay handles slow/disconnected clients, idempotent retry, conflict, recovery and cancellation", async t => {
  const { a, b, setDelay, setOffline, dropNextReply, client, url, token, waitForProxy, whenProxyIdle, armGate, releaseGate, requests } = await pair(t);
  setDelay(950);
  const slow = client(); const started = Date.now();
  await slow.send("start", { mode: "join", name: "Slow", token });
  const progress = (await slow.send("state")).events.filter(event => event.type === "progress");
  assert.ok(Date.now() - started >= 900); assert.ok(progress.some(event => event.stage === "joiningRoom" && event.active));
  setDelay(0); setOffline(true);
  await assert.rejects(b.send("pull"), /HTTPS/);
  await assert.rejects(b.send("resume"), /HTTPS/); assert.match((await b.send("state")).paused, /HTTPS/);
  setOffline(false); await b.send("resume"); assert.equal((await b.send("state")).paused, "");
  dropNextReply();
  await assert.rejects(a.send("say", { kind: "chat", text: "Once", requestId: "same-intent" }), /HTTPS/);
  await a.send("say", { kind: "chat", text: "Once", requestId: "same-intent" });
  assert.equal((await a.send("state")).entries.filter(entry => entry.body === "Once").length, 1);
  await Promise.all([a.send("mutate", { x: 100 }), b.send("mutate", { x: 200 })]);
  await a.send("step"); await assert.rejects(b.send("step"), /同一属性/);
  await assert.rejects(b.send("resume"), /同一属性/); assert.ok((await b.send("state")).paused);
  setDelay(0);
  const cancelled = client();
  const gate = armGate();
  t.after(() => releaseGate(gate)); // cleanup fallback if an assertion fails before manual release
  const pending = cancelled.send("start", { mode: "create", name: "Cancelled", transport: "relay", relayURL: url });
  const cancelledRejection = assert.rejects(pending, error => error.code === "CANCELLED");
  // Deterministic sync point: the create request WAS forwarded to the backend and the
  // backend's response has already arrived at the proxy, held back by the closed manual gate.
  await withWatchdog(waitForProxy(() => gate.forwarded === 1 && gate.upstreamReady === 1 && gate.held.length === 1), "gated create response held at proxy");
  const requestsBeforeCancel = requests.length;
  // Both the IPC cancel ack and the start promise's CANCELLED rejection must happen.
  await withWatchdog(cancelled.send("cancel"), "IPC cancel ack");
  await withWatchdog(cancelledRejection, "start promise CANCELLED rejection");
  // While the gate is STILL closed (response never released), the client must abort the
  // in-flight response/socket itself: proxy downstream responses close and in-flight count drops to 0.
  // If the client merely ignored a late response instead of aborting, held.length stays 1 and this watchdog fires.
  await withWatchdog(waitForProxy(s => gate.held.length === 0 && s.heldCount === 0 && s.activeResponses === 0), "in-flight response closed while gate still closed");
  assert.equal(gate.released, false, "gate was never released before client aborted the response");
  assert.equal(gate.closedWhileHeld, 1, "proxy observed downstream close event while response gate was still closed");
  assert.equal(requests.length, requestsBeforeCancel, "no new proxy requests during cancellation of gated response");
  // Now release the gate manually (tolerating broken sockets), wait for proxy idle,
  // and verify session state and no follow-up scheduling/network chatter.
  releaseGate(gate);
  await withWatchdog(whenProxyIdle(), "proxy idle after gate release");
  const stateAfterCancel = await cancelled.send("state");
  assert.equal(stateAfterCancel.events.some(event => event.type === "joined"), false);
  assert.equal(stateAfterCancel.hasKey, false);
  assert.deepEqual(stateAfterCancel.scheduled, { host: 0, presence: 0 });
  const requestCountAtIdle = requests.length;
  await new Promise(resolve => setTimeout(resolve, 100)); await whenProxyIdle();
  assert.equal(requests.length, requestCountAtIdle, "no follow-up join/presence HTTPS requests after cancellation settled");
  assert.deepEqual((await cancelled.send("state")).scheduled, { host: 0, presence: 0 });
  await a.send("close");
  t.diagnostic(`950 ms slow join; manual response gate proved client abort before release (closedWhileHeld=${gate.closedWhileHeld}, forwards=${gate.forwarded}); ${requests.length} total proxy requests`);
});

test("relay owner heartbeat expires even while guests stay active; no endpoint is invented", async t => {
  let time = 1000;
  const { a, b, backend } = await pair(t, { now: () => time, ownerTimeout: 1000 });
  time += 700; await b.send("pull"); time += 400; backend.sweep();
  assert.equal(backend.rooms.size, 0);
  await assert.rejects(b.send("pull"), error => error.code === "ROOM_CLOSED");
  await a.send("close");
  assert.throws(() => relayURL(""), error => error.field === "relayURL");
  assert.throws(() => relayURL("http://relay.example"), /HTTPS/);
  assert.throws(() => relayURL("https://name:secret@relay.example"), /HTTPS/);
  const host = fixture(); host.snapshot = () => assert.fail("Missing relay config must fail before contacting Affinity");
  const session = new Session(host, () => {});
  await assert.rejects(session.start({ mode: "create", transport: "relay", name: "Host" }), error => error.field === "relayURL");
});

test("resume completes only after a real host check and slow host operations emit paired progress", async () => {
  const host = fixture(), events = [], session = new Session(host, event => events.push(event));
  session.scheduleHost = () => {}; session.schedulePresence = () => {};
  await session.start({ mode: "create", name: "Host" });
  try {
    session.paused = "Paused";
    const snapshot = host.snapshot.bind(host);
    host.snapshot = async () => { await new Promise(resolve => setTimeout(resolve, 950)); return snapshot(); };
    const recovery = session.resume();
    await new Promise(resolve => setTimeout(resolve, 50));
    assert.equal(session.paused, "Paused"); assert.equal(events.some(event => event.type === "resumed"), false);
    await recovery; assert.equal(session.paused, ""); assert.ok(events.some(event => event.type === "resumed"));
    const slow = events.filter(event => event.type === "progress" && event.operation === "sync");
    assert.deepEqual(slow.map(event => [event.stage, event.active]), [["readingDocument", true], ["readingDocument", false]]);
    host.doc.documentId = "other-document"; session.paused = "Original document missing";
    await assert.rejects(session.resume(), /活动文档/); assert.match(session.paused, /活动文档/);
  } finally { await session.close(); }
});

test("stdio cancellation bypasses a queued start without contacting Affinity", async t => {
  const child = spawn(process.execPath, [fileURLToPath(new URL("../core/main.mjs", import.meta.url))], { stdio: ["pipe", "pipe", "pipe"] });
  t.after(() => child.kill());
  const exited = once(child, "exit");
  const messages = [];
  const rl = createInterface({ input: child.stdout, crlfDelay: Infinity });
  const drained = (async () => {
    for await (const line of rl) {
      if (!line.trim()) continue;
      try { messages.push(JSON.parse(line)); } catch { messages.push({ type: "unparsed", raw: line }); }
    }
  })();
  // Synchronization points: helper reports ready, cancel ack is emitted, then closing
  // stdin drains main.mjs's command queue and exits cleanly. No wall-clock budget.
  await withWatchdog(until(() => messages.some(m => m.type === "ready"), "stdio ready ack"), "stdio ready NDJSON");
  child.stdin.write(JSON.stringify({ op: "start", mode: "create", name: "Cancelled" }) + "\n" + JSON.stringify({ op: "cancel" }) + "\n");
  await withWatchdog(until(() => messages.some(m => m.type === "cancelled" && m.operation === "start"), "stdio cancelled ack"), "stdio cancelled NDJSON");
  child.stdin.end();
  const [code, signal] = await withWatchdog(exited, "stdio process exit after queue drained");
  await withWatchdog(drained, "stdout NDJSON stream drained");
  assert.equal(signal, null);
  assert.equal(code, 0);
  assert.deepEqual(messages.map(m => m.type), ["ready", "cancelled"]);
  assert.equal(messages.some(m => m.type === "joined"), false);
});

 test("cancelling an unfinished document read returns immediately and cannot join later", async () => {
  const host = fixture(), events = []; let finish;
  host.snapshot = () => new Promise(resolve => { finish = resolve; });
  const session = new Session(host, event => events.push(event));
  const start = session.start({ mode: "create", name: "Waiting" });
  session.cancel();
  await withWatchdog(assert.rejects(start, error => error.code === "CANCELLED"), "start rejects CANCELLED while snapshot pending");
  // Resolving the original snapshot after cancellation must not resume joining.
  finish(structuredClone(host.doc));
  await new Promise(resolve => setImmediate(resolve));
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(session.relay, undefined); assert.equal(session.key, undefined);
  assert.equal(events.some(event => event.type === "joined"), false);
});

 test("slow Affinity writes emit one paired phase without flashing every normal sync", async () => {
  const host = fixture(), events = [], session = new Session(host, event => events.push(event));
  session.scheduleHost = () => {}; session.schedulePresence = () => {};
  await session.start({ mode: "create", name: "Writer" });
  try {
    events.length = 0; await session.step(); await session.step();
    assert.equal(events.some(event => event.type === "progress"), false);
    const apply = host.apply.bind(host);
    host.apply = async request => { await new Promise(resolve => setTimeout(resolve, 950)); return apply(request); };
    session.remote.layers[0].x = 120;
    await session.step(); assert.equal(host.doc.layers[0].x, 120);
    assert.deepEqual(events.filter(event => event.type === "progress").map(event => [event.stage, event.active]),
      [["applyingChanges", true], ["applyingChanges", false]]);
  } finally { await session.close(); }
});

test("ten-character rooms deliver a fresh file to an empty guest before applying later edits", async t => {
  const {client,url,requests,backend}=await setup(t);
  const owner=client(), guest=client();
  await owner.send("fileHost",{empty:false}); await guest.send("fileHost",{empty:true});
  await owner.send("start",{mode:"create",transport:"relay",relayURL:url,name:"Host"});
  const {token}=await owner.send("state");
  assert.match(token,/^(?=.*[A-Z])(?=.*[a-z])(?=.*[0-9])[A-Za-z0-9]{10}$/);
  await owner.send("mutate",{name:"Edited during handoff"}); await owner.send("step");
  await guest.send("start",{mode:"join",token,relayURL:url,name:"Guest"});
  assert.equal((await guest.send("state")).doc.documentId,"received");
  await guest.send("step");
  assert.equal((await guest.send("state")).doc.layers[0].name,"Edited during handoff");
  assert.ok(requests.some(r=>r.method==="PUT" && r.encrypted));
  assert.ok(requests.some(r=>r.method==="GET" && r.url.endsWith("/document") && r.encrypted));
  const ownerProgress=(await owner.send("state")).events.filter(e=>e.type==="progress" && e.stage==="sharingDocument" && e.total>0);
  const guestProgress=(await guest.send("state")).events.filter(e=>e.type==="progress" && e.stage==="downloadingDocument" && e.total>0);
  assert.ok(ownerProgress.some(e=>e.loaded===e.total && e.total>0), "upload emits byte progress");
  assert.ok(guestProgress.some(e=>e.loaded===e.total && e.total>0), "download emits byte progress");
  await owner.send("close"); assert.equal(backend.rooms.size,0);
  await assert.rejects(client().send("start",{mode:"join",relayURL:url,token,name:"Too late"}),e=>e.code==="ROOM_CLOSED");
});
