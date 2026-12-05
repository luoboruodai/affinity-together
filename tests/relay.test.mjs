import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { once } from "node:events";
import { fileURLToPath } from "node:url";
import http from "node:http";
import https from "node:https";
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
  let backend, delay = 0, offline = false, dropReply = false;
  const requests = [], timers = new Set();
  const proxy = https.createServer({ cert: await readFile(certPath), key: await readFile(keyPath) }, (req, res) => {
    requests.push({ method: req.method, url: req.url, encrypted: req.socket.encrypted });
    const forward = () => {
      if (offline) { res.destroy(); return; }
      const out = http.request({ hostname: "127.0.0.1", port: backend.server.address().port,
        method: req.method, path: req.url, headers: req.headers }, response => {
        if (dropReply) { dropReply = false; response.resume(); res.destroy(); return; }
        res.writeHead(response.statusCode, response.headers); response.pipe(res);
      });
      out.on("error", () => res.destroy()); req.pipe(out);
    };
    if (delay) {
      const timer = setTimeout(() => { timers.delete(timer); forward(); }, delay); timers.add(timer);
      res.once("close", () => { clearTimeout(timer); timers.delete(timer); });
    } else forward();
  });
  proxy.listen(0, "127.0.0.1"); await once(proxy, "listening");
  const url = `https://localhost:${proxy.address().port}/collaboration`;
  backend = await serveRelay({ publicURL: url, ...options });
  t.after(() => { for (const timer of timers) clearTimeout(timer); backend.close(); proxy.closeAllConnections(); proxy.close(); });
  const source = `
    import { createServer, Server } from 'node:net';
    import { Session } from ${JSON.stringify(new URL("../core/client.mjs", import.meta.url).href)};
    Server.prototype.listen = function() { throw Error('Client attempted inbound listener'); };
    const fixture = ${fixture.toString()};
    const events = [], host = fixture(), session = new Session(host, event => events.push(event));
    const {readFile,writeFile}=await import('node:fs/promises');
    session.scheduleHost = () => {}; session.schedulePresence = () => {};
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
          roomClosed:session.roomClosed, status:session.status, paused:session.paused, entries:session.entries }; }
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
  return { client, url, backend, requests, setDelay(value) { delay = value; }, setOffline(value) { offline = value; }, dropNextReply() { dropReply = true; } };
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
  const { a, b, setDelay, setOffline, dropNextReply, client, url, token } = await pair(t);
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
  setDelay(1300); const cancelled = client();
  const pending = cancelled.send("start", { mode: "create", name: "Cancelled", transport: "relay", relayURL: url });
  await new Promise(resolve => setTimeout(resolve, 120)); const cancelAt = Date.now(); await cancelled.send("cancel");
  await assert.rejects(pending, error => error.code === "CANCELLED");
  assert.ok(Date.now() - cancelAt < 400); assert.equal((await cancelled.send("state")).events.some(event => event.type === "joined"), false);
  setDelay(0); await a.send("close");
  t.diagnostic(`950 ms injected TLS proxy delay; cancellation completed in ${Date.now() - cancelAt} ms (including state check/host close)`);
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
  let output = ""; child.stdout.on("data", chunk => output += chunk);
  const started = Date.now(); child.stdin.write(JSON.stringify({ op: "start", mode: "create", name: "Cancelled" }) + "\n" + JSON.stringify({ op: "cancel" }) + "\n");
  const end = Date.now() + 1500;
  while (!output.includes('"cancelled"')) { if (Date.now() > end) assert.fail(output); await new Promise(resolve => setTimeout(resolve, 10)); }
  assert.ok(Date.now() - started < 1500); assert.equal(output.includes('"joined"'), false);
  child.stdin.end();
});

 test("cancelling an unfinished document read returns immediately and cannot join later", async () => {
  const host = fixture(), events = []; let finish;
  host.snapshot = () => new Promise(resolve => { finish = resolve; });
  const session = new Session(host, event => events.push(event));
  const start = session.start({ mode: "create", name: "Waiting" });
  const at = Date.now(); session.cancel();
  await assert.rejects(start, error => error.code === "CANCELLED");
  assert.ok(Date.now() - at < 100);
  finish(structuredClone(host.doc)); await new Promise(resolve => setImmediate(resolve));
  assert.equal(session.relay, undefined); assert.equal(events.some(event => event.type === "joined"), false);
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
