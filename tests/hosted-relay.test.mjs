import test from "node:test";
import assert from "node:assert/strict";
import { DatabaseSync } from "node:sqlite";
import { readFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { maxDocumentBytes } from "../core/document-protocol.mjs";
import worker from "../relay/hosted/worker.mjs";

const board = {spread:0,bounds:{x:0,y:0,width:320,height:240},layers:[{name:"Cover",kind:"shape",group:false,locked:false,movable:true,x:24,y:31,width:100,height:80,visible:true,parent:-1}]};
const delay = () => new Promise(resolve => setTimeout(resolve, 1));
function fixture(t) {
  const sql = new DatabaseSync(":memory:");
  sql.exec(readFileSync(new URL("../relay/hosted/drizzle/0000_rooms.sql", import.meta.url),"utf8"));
  sql.exec(readFileSync(new URL("../relay/hosted/drizzle/0001_room_documents.sql", import.meta.url),"utf8"));
  t.after(() => sql.close());
  const queries = [], db = {afterSelect:null};
  db.prepare = text => {
    let values = [];
    const statement = {
      bind(...next) { values = next; return statement; },
      async all() { return {results:sql.prepare(text).all(...values)}; },
      async first() {
        await delay();
        queries.push(text);
        const row = sql.prepare(text).get(...values) ?? null;
        if (text.startsWith("SELECT * FROM rooms") && db.afterSelect) {
          const callback = db.afterSelect; db.afterSelect = null;
          await callback();
        }
        return row;
      },
      async run() { await delay(); queries.push(text); const result = sql.prepare(text).run(...values); return {meta:{changes:result.changes}}; },
      runInBatch() { queries.push(text); const result = sql.prepare(text).run(...values); return {meta:{changes:result.changes}}; }
    };
    return statement;
  };
  db.batch = async statements => {
    await delay(); sql.exec("BEGIN");
    try { const results = statements.map(statement => statement.runInBatch()); sql.exec("COMMIT"); return results; }
    catch(error) { sql.exec("ROLLBACK"); throw error; }
  };
  let id;
  async function request(body, auth, create = false) {
    const response = await worker.fetch(new Request("https://relay.test" + (create ? "/together/v1" : "/rooms/" + id + "/together/v1"), {
      method:"POST", headers:{"Content-Type":"application/json",...(auth ? {Authorization:"Bearer " + auth} : {})}, body:JSON.stringify(body)
    }), {DB:db});
    const data = await response.json();
    if (!response.ok) throw Object.assign(Error(data.error),{code:data.code,status:response.status});
    return data;
  }
  async function setup(count = 2) {
    const created = await request({op:"create",board},null,true);
    const token = JSON.parse(Buffer.from(created.token.slice(4),"base64url")); id = token.room;
    const row = sql.prepare("SELECT state FROM rooms WHERE id=?").get(id);
    const baseline = JSON.parse(row.state).base;
    const members = [];
    for (let i=0;i<count;i++) members.push(await request({op:"join",name:"Member " + i,invite:token.key,baseline,...(i===0 ? {ownerKey:created.ownerKey} : {})}));
    for (const member of members) await request({op:"sync",interaction:false,selection:[]},member.key);
    return {members,created,id};
  }
  const read = () => sql.prepare("SELECT * FROM rooms WHERE id=?").get(id);
  return {sql,db,queries,request,setup,read};
}

test("eight cursor heartbeats each use one atomic SQL statement and preserve every member's cursor", async t => {
  const f=fixture(t),{members}=await f.setup(8);
  const initial=f.read(); f.queries.length=0;
  const results=await Promise.all(members.map((member,index)=>f.request({op:"sync",selection:[],interaction:false,cursor:{x:index/8,y:0.5}},member.key)));
  assert.equal(f.queries.length,8);
  assert.ok(f.queries.every(query=>query.startsWith("UPDATE rooms SET state=json_set(state,")));
  assert.equal(new Set(results.map(result=>result.clock)).size,8);
  assert.equal(f.read().version,initial.version,"Cursor traffic must not invalidate structural CAS");
  const current=await f.request({op:"sync",rev:-1,feedSeq:-1},members[0].key);
  for(let index=0;index<members.length;index++) assert.deepEqual(current.peers.find(member=>member.id===members[index].id).cursor,{x:index/8,y:0.5});
  const saved=JSON.parse(f.read().state);
  assert.equal(saved.clock,current.clock,"Read-only response construction must not advance the persisted clock");
});

test("a cursor heartbeat between a structural read and write survives the edit and the returned state", async t => {
  const f=fixture(t),{members:[owner,guest]}=await f.setup();
  let heartbeat;
  f.db.afterSelect=async()=>{heartbeat=await f.request({op:"sync",selection:[],interaction:false,cursor:{x:0.8,y:0.2}},guest.key);};
  const edited=await f.request({op:"edit",ops:[{index:0,before:{x:24},after:{x:42}}]},owner.key);
  assert.equal(edited.board.layers[0].x,42);
  assert.deepEqual(edited.peers.find(member=>member.id===guest.id).cursor,{x:0.8,y:0.2});
  assert.ok(edited.clock>heartbeat.clock);
  const repeated=await f.request({op:"sync"},guest.key);
  assert.equal(repeated.board.layers[0].x,42);
  assert.deepEqual(repeated.peers.find(member=>member.id===guest.id).cursor,{x:0.8,y:0.2});
});

test("cursor traffic coexists with concurrent messages, idempotent retries and gesture transitions", async t => {
  const f=fixture(t),{members}=await f.setup(8);
  const [owner,guest]=members;
  const packets=members.map((member,index)=>f.request({op:"sync",selection:[],interaction:false,cursor:{x:index/8,y:0.1}},member.key));
  packets.push(f.request({op:"say",kind:"chat",text:"A",requestId:"message-a"},owner.key));
  packets.push(f.request({op:"say",kind:"chat",text:"B",requestId:"message-b"},guest.key));
  packets.push(f.request({op:"sync",selection:[0],interaction:true,cursor:{x:0.4,y:0.4}},owner.key));
  await Promise.all(packets);
  const during=await f.request({op:"edit",ops:[{index:0,before:{y:31},after:{y:53}}]},owner.key);
  assert.equal(during.peers.find(member=>member.id===owner.id).actionActive,true);
  const activeVersion=f.read().version;
  await f.request({op:"sync",selection:[0],interaction:true,cursor:{x:0.5,y:0.5}},owner.key);
  assert.equal(f.read().version,activeVersion,"An unchanged live gesture with a new cursor stays on the hot path");
  await f.request({op:"sync",selection:[0],interaction:false,cursor:{x:0.6,y:0.6}},owner.key);
  const final=await f.request({op:"say",kind:"chat",text:"A",requestId:"message-a"},owner.key);
  assert.deepEqual(final.entries.filter(entry=>entry.kind==="chat").map(entry=>entry.body).sort(),["A","B"]);
  assert.equal(final.board.layers[0].y,53);
  assert.equal(final.peers.find(member=>member.id===owner.id).actionActive,false);
  assert.deepEqual(final.peers.find(member=>member.id===owner.id).selection,[0]);
});

test("the fast path respects auth, room expiry and owner-only lifetime refresh", async t => {
  const f=fixture(t),{members:[owner,guest]}=await f.setup();
  const shortened=Date.now()+30000;
  f.sql.prepare("UPDATE rooms SET expires=?").run(shortened);
  await f.request({op:"sync",selection:[],interaction:false},guest.key);
  assert.equal(f.read().expires,shortened);
  await f.request({op:"sync",selection:[],interaction:false},owner.key);
  assert.ok(f.read().expires>shortened);
  await assert.rejects(f.request({op:"sync",selection:[],interaction:false},"x".repeat(32)),/会话已结束/);
  const saved=JSON.parse(f.read().state);
  saved.members.find(([key])=>key===guest.key)[1].seen=Date.now()-120001;
  saved.presence[guest.key].seen=Date.now()-120001;
  f.sql.prepare("UPDATE rooms SET state=?").run(JSON.stringify(saved));
  await assert.rejects(f.request({op:"sync",selection:[],interaction:false},guest.key),/会话已结束/);
  f.sql.prepare("UPDATE rooms SET expires=?").run(Date.now()-1);
  await assert.rejects(f.request({op:"sync",selection:[],interaction:false},owner.key),error=>error.code==="ROOM_CLOSED");
});


test("a pruning snapshot retries when a near-expiry member sent a newer heartbeat", async t => {
  const f=fixture(t),{members:[owner,guest]}=await f.setup();
  const saved=JSON.parse(f.read().state);
  saved.members.find(([key])=>key===guest.key)[1].seen=Date.now()-119900;
  saved.presence[guest.key].seen=Date.now()-119900;
  f.sql.prepare("UPDATE rooms SET state=?").run(JSON.stringify(saved));
  f.db.afterSelect=async()=>{
    await f.request({op:"sync",interaction:false,selection:[],cursor:{x:0.9,y:0.9}},guest.key);
    await new Promise(resolve=>setTimeout(resolve,110));
  };
  const edited=await f.request({op:"edit",ops:[{index:0,before:{x:24},after:{x:64}}]},owner.key);
  assert.equal(edited.board.layers[0].x,64);
  assert.deepEqual(edited.peers.find(member=>member.id===guest.id).cursor,{x:0.9,y:0.9});
});


test("a file invite resolves only after the owner uploads, expires on close, and keeps bytes private", async t => {
  const f=fixture(t), objects=new Map();
  const env={DB:f.db, BUCKET:{
    async put(key,stream,opts) {
      const bytes=await new Response(stream).bytes();
      const actual=Buffer.from(await crypto.subtle.digest("SHA-256",bytes)).toString("hex");
      assert.equal(actual,opts.sha256); objects.set(key,bytes);
    },
    async get(key) { const body=objects.get(key); return body && {body}; },
    async delete(keys) { for(const key of [keys].flat()) objects.delete(key); }
  }};
  const hit=(url,opts)=>worker.fetch(new Request("https://relay.test"+url,opts),env);
  const post=(url,body,auth)=>hit(url,{method:"POST",headers:{"Content-Type":"application/json",...(auth?{Authorization:"Bearer "+auth}:{})},body:JSON.stringify(body)});
  const bytes=Buffer.from("native document fixture");
  const info={name:"Design.afpackage",size:bytes.length,sha256:Buffer.from(await crypto.subtle.digest("SHA-256",bytes)).toString("hex")};
  const created=await (await post("/together/v1",{op:"create",board,document:info})).json();
  assert.match(created.code,/^(?=.*[a-z])(?=.*[A-Z])(?=.*[0-9])[A-Za-z0-9]{10}$/);
  const {room,key}=JSON.parse(Buffer.from(created.token.slice(4),"base64url"));
  const file="/rooms/"+room+"/document", resolve=()=>post("/together/v1",{op:"resolve",code:created.code});
  assert.equal((await resolve()).status,410);
  const put=auth=>hit(file,{method:"PUT",headers:{Authorization:"Bearer "+auth,"Content-Length":String(bytes.length)},body:bytes});
  assert.equal((await put(key)).status,400);
  assert.equal((await put(created.ownerKey)).status,200);
  assert.deepEqual((await (await resolve()).json()).document,info);
  assert.equal((await hit(file,{})).status,400);
  assert.deepEqual(Buffer.from(await (await hit(file,{headers:{Authorization:"Bearer "+key}})).arrayBuffer()),bytes);
  await post("/rooms/"+room+"/together/v1",{op:"destroy"},created.ownerKey);
  assert.equal(objects.size,0); assert.equal((await resolve()).status,410);
});

function bucketMock() {
  const objects = new Map(), calls = { puts: 0, deletes: 0 };
  let failPut = false;
  return {
    objects, calls,
    failNextPut() { failPut = true; },
    async put(key, body, opts) {
      calls.puts++;
      if (failPut) { failPut = false; throw Error("simulated R2 outage"); }
      const bytes = body instanceof Uint8Array ? body : new Uint8Array(await new Response(body).arrayBuffer());
      if (opts?.sha256) {
        const actual = Buffer.from(await crypto.subtle.digest("SHA-256", bytes)).toString("hex");
        if (actual !== opts.sha256) throw Error("sha mismatch in bucket");
      }
      objects.set(key, bytes);
    },
    async get(key) {
      const bytes = objects.get(key);
      return bytes ? new Response(bytes) : null;
    },
    async delete(keys) {
      calls.deletes++;
      for (const key of [keys].flat()) objects.delete(key);
    },
    async list({ prefix } = {}) {
      return { objects: [...objects.keys()].filter(k => !prefix || k.startsWith(prefix)).map(key => ({ key })) };
    },
  };
}

async function hostedRoom(t, { allowAnyBaseline = false, document } = {}) {
  const f = fixture(t);
  const bucket = bucketMock();
  const env = { DB: f.db, BUCKET: bucket };
  async function raw(url, { method = "GET", body, auth, origin } = {}) {
    return worker.fetch(new Request("https://relay.test" + url, {
      method,
      headers: {
        ...(method === "POST" ? { "Content-Type": "application/json" } : {}),
        ...(method === "PUT" && body !== undefined ? { "Content-Length": String(body.byteLength ?? body.length) } : {}),
        ...(auth ? { Authorization: "Bearer " + auth } : {}),
        ...(origin ? { Origin: origin } : {}),
      },
      ...(body !== undefined ? { body: method === "POST" ? JSON.stringify(body) : body } : {}),
    }), env);
  }
  const createdRes = await raw("/together/v1", { method: "POST", body: { op: "create", board, allowAnyBaseline, ...(document ? { document } : {}) } });
  const created = await createdRes.json();
  const token = JSON.parse(Buffer.from(created.token.slice(4), "base64url"));
  const id = token.room, roomKey = token.key, ownerKey = created.ownerKey;
  const call = async (body, auth) => {
    const res = await raw(`/rooms/${id}/together/v1`, { method: "POST", body, auth });
    return { status: res.status, data: await res.json() };
  };
  const asset = (hash, opts = {}) => raw(`/rooms/${id}/assets/${hash}`, opts);
  const sqlRow = () => f.sql.prepare("SELECT * FROM rooms WHERE id=?").get(id);
  const savedState = () => JSON.parse(sqlRow().state);
  const manifest = () => savedState().assets || {};
  return { f, bucket, env, raw, id, roomKey, ownerKey, call, asset, sqlRow, savedState, manifest };
}

test("hosted worker enforces spectator rules on main and heartbeat paths and relays view/fonts/version", async t => {
  const h = await hostedRoom(t, { allowAnyBaseline: true });
  const base = h.savedState().base;
  const owner = await h.call({ op: "join", name: "房主", invite: h.roomKey, baseline: base, ownerKey: h.ownerKey });
  const guest = await h.call({ op: "join", name: "对象", invite: h.roomKey, baseline: "different", relaxed: true });
  assert.equal(guest.data.spectator, true);

  await h.call({ op: "sync", cursor: { x: 0.5, y: 0.5 }, selection: [0], interaction: true, view: { spread: 0, zoom: 100, cx: 1, cy: 2, ts: 9 } }, guest.data.key);
  // Pure cursor sync attempts the heartbeat fast path and must fall through for spectator.
  await h.call({ op: "sync", cursor: { x: 0.7, y: 0.7 } }, guest.data.key);

  const seen = (await h.call({ op: "sync", rev: -1, feedSeq: -1 }, owner.data.key)).data;
  const gp = seen.peers.find(p => p.id === guest.data.id);
  assert.equal(gp.spectator, true);
  assert.equal(gp.relaxed, true);
  assert.equal(gp.cursor, null);
  assert.deepEqual(gp.selection, []);
  assert.equal(gp.view, undefined);

  const edit = await h.call({ op: "edit", ops: [{ index: 0, before: { x: 24 }, after: { x: 99 } }] }, guest.data.key);
  assert.equal(edit.status, 400);
  assert.equal(edit.data.code, "SPECTATOR_READONLY");
  assert.equal(h.savedState().board.layers[0].x, 24);

  assert.equal((await h.call({ op: "say", kind: "chat", text: "仅聊天也能说话" }, guest.data.key)).status, 200);
  assert.equal((await h.call({ op: "say", kind: "comment", text: "点位", anchor: "point", at: { x: 0.4, y: 0.4 } }, guest.data.key)).status, 200);

  // Member view/fonts/affinityVersion syncs bypass heartbeat fast path and persist on peers.
  await h.call({ op: "sync", view: { spread: 1, zoom: 125, cx: 10, cy: 20, ts: 777 }, fonts: ["Inter", "思源黑体"], affinityVersion: { version: "3.3.4", build: "5118", platform: "macOS" } }, owner.data.key);
  const vBefore = h.sqlRow().version;
  // Cursor-only heartbeat stays on fast path (version unchanged) and preserves member view.
  await h.call({ op: "sync", cursor: { x: 0.3, y: 0.4 } }, owner.data.key);
  assert.equal(h.sqlRow().version, vBefore, "cursor-only sync uses fast path");
  const after = (await h.call({ op: "sync", rev: -1, feedSeq: -1 }, guest.data.key)).data;
  const op = after.peers.find(p => p.id === owner.data.id);
  assert.deepEqual(op.view, { spread: 1, zoom: 125, cx: 10, cy: 20, ts: 777 });
  assert.deepEqual(op.fonts, ["Inter", "思源黑体"]);
  assert.deepEqual(op.affinityVersion, { version: "3.3.4", build: "5118", platform: "macOS" });
});

test("hosted asset endpoint auth, Origin and limits with manifest surviving protocol writes and R2 failure rollback", async t => {
  const h = await hostedRoom(t);
  const member = (await h.call({ op: "join", name: "成员", invite: h.roomKey, baseline: h.savedState().base })).data;
  const bytes = Buffer.from("worker-asset-bytes");
  const hash = Buffer.from(await crypto.subtle.digest("SHA-256", bytes)).toString("hex");
  const url = `/rooms/${h.id}/assets/${hash}`;

  assert.equal((await h.asset(hash, { method: "PUT", body: bytes, auth: h.roomKey })).status, 403, "roomKey cannot PUT");
  assert.equal((await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey, origin: "https://web.example" })).status, 403);
  assert.equal((await h.asset(hash, { method: "POST", body: bytes, auth: h.ownerKey })).status, 405);

  assert.equal((await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey })).status, 201);
  const get = await h.asset(hash, { auth: h.roomKey });
  assert.equal(get.status, 200);
  assert.deepEqual(Buffer.from(await get.arrayBuffer()), bytes);
  assert.equal((await h.asset(hash, { auth: member.key })).status, 403, "member session key cannot GET asset without roomKey");
  assert.equal((await h.asset(hash, { auth: h.roomKey, origin: "https://web.example" })).status, 403);

  // Protocol writes rebuild state from snapshot(): asset manifest must survive.
  await h.call({ op: "say", kind: "chat", text: "hello" }, member.key);
  await h.call({ op: "edit", ops: [{ index: 0, before: { x: 24 }, after: { x: 40 } }] }, member.key);
  assert.deepEqual(h.manifest(), { [hash]: bytes.byteLength });

  // Failed R2 put rolls back manifest entry so quota is not leaked and no phantom asset appears.
  const b2 = Buffer.from("another-asset");
  const h2 = Buffer.from(await crypto.subtle.digest("SHA-256", b2)).toString("hex");
  h.bucket.failNextPut();
  const failed = await h.asset(h2, { method: "PUT", body: b2, auth: h.ownerKey });
  assert.equal(failed.status, 500);
  assert.equal(Object.hasOwn(h.manifest(), h2), false);
  assert.equal(h.bucket.objects.has(`${h.id}/assets/${h2}`), false);
  assert.equal((await h.asset(h2, { method: "PUT", body: b2, auth: h.ownerKey })).status, 201, "retry after failed put succeeds cleanly");
  assert.ok(Object.hasOwn(h.manifest(), h2));
});

const sha256Of = b => createHash("sha256").update(b).digest("hex");

test("hosted asset quota serialized under CAS contention with zero BUCKET residue on 413 and safe concurrent same-digest", async t => {
  const docSize = maxDocumentBytes - 500;
  const h = await hostedRoom(t, { document: { name: "Doc.afpackage", size: docSize, sha256: "a".repeat(64) } });
  const payloads = Array.from({ length: 20 }, (_, i) => Buffer.alloc(50, i + 1));
  const responses = await Promise.all(payloads.map(b => h.asset(sha256Of(b), { method: "PUT", body: b, auth: h.ownerKey })));
  assert.equal(responses.filter(r => r.status === 201).length, 10);
  assert.equal(responses.filter(r => r.status === 413).length, 10);

  const storedKeys = [...h.bucket.objects.keys()].filter(k => k.startsWith(`${h.id}/assets/`));
  assert.equal(storedKeys.length, 10, "every 413-rejected asset leaves ZERO objects in BUCKET");
  assert.equal(Object.keys(h.manifest()).length, 10);
  const totalManifestBytes = Object.values(h.manifest()).reduce((a, b) => a + b, 0);
  assert.equal(totalManifestBytes, 500);

  // Concurrent same-digest PUTs at full quota all succeed and never delete the shared object.
  const sameBytes = payloads[0];
  const sameHash = sha256Of(sameBytes);
  const dup = await Promise.all(Array.from({ length: 10 }, () => h.asset(sameHash, { method: "PUT", body: sameBytes, auth: h.ownerKey })));
  assert.ok(dup.every(r => r.status === 201));
  assert.ok(h.bucket.objects.has(`${h.id}/assets/${sameHash}`));
  assert.equal(Object.keys(h.manifest()).length, 10);

  // Simultaneous protocol version bumps (chat/edit) contend with asset CAS commits.
  // Use fresh room without document pressure for CAS contention test.
  const h2 = await hostedRoom(t);
  const member2 = (await h2.call({ op: "join", name: "成员", invite: h2.roomKey, baseline: h2.savedState().base })).data;
  const bufs = Array.from({ length: 8 }, (_, i) => Buffer.from("cas-contention-asset-" + i));
  await Promise.all([
    ...bufs.map(b => h2.asset(sha256Of(b), { method: "PUT", body: b, auth: h2.ownerKey })),
    ...bufs.map((_, i) => h2.call({ op: "say", kind: "chat", text: "并发消息 " + i }, member2.key)),
  ]);
  assert.equal(Object.keys(h2.manifest()).length, 8, "concurrent protocol writes never wipe persisted asset manifest");
  assert.ok(h2.savedState().entries.length >= 8, "entries=" + h2.savedState().entries.length + " assetManifest=" + Object.keys(h2.manifest()).length);
});


test("hosted asset manifest count cap blocks unbounded tiny files without touching BUCKET", async t => {
  const h = await hostedRoom(t);
  const seeded = {};
  for (let i = 0; i < 512; i++) seeded[i.toString(16).padStart(64, "0")] = 1;
  const saved = h.savedState();
  saved.assets = seeded;
  h.f.sql.prepare("UPDATE rooms SET state=? WHERE id=?").run(JSON.stringify(saved), h.id);

  const fresh = Buffer.from("one-too-many");
  const res = await h.asset(sha256Of(fresh), { method: "PUT", body: fresh, auth: h.ownerKey });
  assert.equal(res.status, 413);
  assert.equal(h.bucket.objects.size, 0, "count-capped 413 leaves zero BUCKET objects");
  assert.equal(Object.keys(h.manifest()).length, 512, "manifest unchanged on cap rejection");
});

test("hosted expired rooms (with or without document) and destroyed rooms reclaim R2 asset objects via create sweep and destroy", async t => {
  const hA = await hostedRoom(t);
  const hB = await hostedRoom(t);
  // Put both rooms into a single shared sqlite DB/BUCKET view? They use separate fixture DBs by design;
  // test sweep within hA's DB by inserting an extra expired document-less room row with assets.
  const a1 = Buffer.from("expire-doc-asset");
  assert.equal((await hA.asset(sha256Of(a1), { method: "PUT", body: a1, auth: hA.ownerKey })).status, 201);

  const extraId = "e".repeat(24);
  const extraKey = extraId + "/assets/" + sha256Of(Buffer.from("orphan-expired"));
  hA.bucket.objects.set(extraKey, Buffer.from("orphan-expired"));
  const stateNoDoc = hA.savedState();
  stateNoDoc.assets = { [sha256Of(Buffer.from("orphan-expired"))]: 14 };
  hA.f.sql.prepare("INSERT INTO rooms (id,invite,owner,expires,version,state,code,document,ready) VALUES (?,?,?,?,0,? ,NULL,NULL,0)")
    .run(extraId, "x".repeat(32), "y".repeat(32), Date.now() - 1000, JSON.stringify(stateNoDoc));

  // Expire hA itself; trigger sweep through create() on the same DB and BUCKET.
  hA.f.sql.prepare("UPDATE rooms SET expires=? WHERE id=?").run(Date.now() - 1000, hA.id);
  const createRes = await worker.fetch(new Request("https://relay.test/together/v1", {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ op: "create", board }),
  }), hA.env);
  assert.equal(createRes.status, 200);
  assert.equal(hA.sqlRow(), undefined, "expired room row removed");
  assert.equal(hA.f.sql.prepare("SELECT COUNT(*) AS n FROM rooms WHERE id=?").get(extraId).n, 0, "expired document-less room row removed");
  assert.equal(hA.bucket.objects.has(`${hA.id}/assets/${sha256Of(a1)}`), false, "expired room asset removed from BUCKET");
  assert.equal(hA.bucket.objects.has(extraKey), false, "expired document-less room asset removed from BUCKET");

  // Destroy on hB reclaims asset bytes immediately, including batched/multi-key deletion.
  const b1 = Buffer.from("destroy-asset-1"), b2 = Buffer.from("destroy-asset-2");
  await hB.asset(sha256Of(b1), { method: "PUT", body: b1, auth: hB.ownerKey });
  await hB.asset(sha256Of(b2), { method: "PUT", body: b2, auth: hB.ownerKey });
  assert.ok(hB.bucket.objects.size >= 2);
  const beforeDestroy = hB.bucket.objects.size;
  const destroyed = await hB.call({ op: "destroy" }, hB.ownerKey);
  assert.equal(destroyed.status, 200);
  assert.equal(hB.bucket.objects.size, beforeDestroy - 2, "all asset objects deleted on destroy");
});

test("retry PUT of an already-stored digest with failing R2.put never removes previous manifest or breaks GET", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("stable-layer-png-bytes");
  const hash = sha256Of(bytes);
  assert.equal((await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey })).status, 201);

  h.bucket.failNextPut();
  const retry = await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  assert.equal(retry.status, 500);
  assert.deepEqual(h.manifest(), { [hash]: bytes.byteLength }, "failed duplicate PUT must not delete existing manifest entry");
  const get = await h.asset(hash, { auth: h.roomKey });
  assert.equal(get.status, 200, "original asset remains downloadable");
  assert.deepEqual(Buffer.from(await get.arrayBuffer()), bytes);
});

test("concurrent same-digest one-fails-early and winner-put-completes-late still leaves asset stored and readable", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("concurrent-shared-asset");
  const hash = sha256Of(bytes);
  const origPut = h.bucket.put.bind(h.bucket);
  let calls = 0, releaseLatePut, firstPutEntered;
  const firstEnteredPromise = new Promise(r => { firstPutEntered = r; });
  const latePutGate = new Promise(r => { releaseLatePut = r; });
  h.bucket.put = async (key, body, opts) => {
    if (key.endsWith("/" + hash)) {
      const n = ++calls;
      if (n === 1) { firstPutEntered(); await latePutGate; return origPut(key, body, opts); }
      if (n === 2) throw Error("concurrent loser R2 failure");
    }
    return origPut(key, body, opts);
  };
  const slowWinner = h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  await firstEnteredPromise;
  const fastLoser = await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  assert.equal(fastLoser.status, 500);
  releaseLatePut();
  const winner = await slowWinner;
  assert.equal(winner.status, 201);
  assert.ok(Object.hasOwn(h.manifest(), hash), "manifest committed for uploaded asset");
  const get = await h.asset(hash, { auth: h.roomKey });
  assert.equal(get.status, 200);
  assert.deepEqual(Buffer.from(await get.arrayBuffer()), bytes);
});

test("late R2.put completing AFTER room destroy or expiry is deleted and never left as orphan", async t => {
  for (const mode of ["destroy", "expire"]) {
    const h = await hostedRoom(t);
    const bytes = Buffer.from("late-orphan-candidate");
    const hash = sha256Of(bytes);
    const origPut = h.bucket.put.bind(h.bucket);
    let releasePut, putEntered;
    const enteredPromise = new Promise(r => { putEntered = r; });
    const gate = new Promise(r => { releasePut = r; });
    h.bucket.put = async (key, body, opts) => {
      if (key.endsWith("/" + hash)) { putEntered(); await gate; }
      return origPut(key, body, opts);
    };
    const inflight = h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
    await enteredPromise;
    assert.ok(Object.keys(h.manifest()).length === 1, "quota reservation already committed before R2 put");

    if (mode === "destroy") {
      assert.equal((await h.call({ op: "destroy" }, h.ownerKey)).status, 200);
    } else {
      h.f.sql.prepare("UPDATE rooms SET expires=? WHERE id=?").run(Date.now() - 1, h.id);
      h.bucket.objects.clear(); // simulate sweep already reclaiming before late put lands
    }
    releasePut();
    const lateResult = await inflight;
    assert.notEqual(lateResult.status, 201, "late upload on closed/expired room must not report success");
    assert.equal(h.bucket.objects.has(`${h.id}/assets/${hash}`), false, `${mode}: late R2 object cleaned up (zero orphan)`);
  }
});

test("confirm phase succeeds after transient CAS loss (changes:0 then real CAS bump) and never deletes shared R2", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("confirm-cas-mock-bytes");
  const hash = sha256Of(bytes);
  const key = `${h.id}/assets/${hash}`;

  let inConfirm = false, manifestWrites = 0, deletedKeys = [];
  const origPut = h.bucket.put.bind(h.bucket);
  const origDelete = h.bucket.delete.bind(h.bucket);
  h.bucket.put = async (k, body, opts) => {
    const r = await origPut(k, body, opts);
    if (k === key) inConfirm = true;
    return r;
  };
  h.bucket.delete = async keys => { for (const k of [keys].flat()) deletedKeys.push(k); return origDelete(keys); };

  const origPrepare = h.f.db.prepare.bind(h.f.db);
  h.f.db.prepare = text => {
    const stmt = origPrepare(text);
    if (inConfirm && text.includes("json_set(state,'$.assets',json(?),'$.assetsRev',?)")) {
      let bound = [];
      const proxy = {
        bind(...v) { bound = v; stmt.bind(...v); return proxy; },
        async run() {
          manifestWrites++;
          if (manifestWrites <= 2) {
            // Simulate a peer winning this CAS (bumping assetsRev to bound[1] with bound[0] manifest).
            h.f.sql.prepare("UPDATE rooms SET state=json_set(state,'$.assets',json(?),'$.assetsRev',?) WHERE id=?")
              .run(bound[0], bound[1], h.id);
            return { meta: { changes: 0 } };
          }
          // Third attempt: our real CAS bump must execute and succeed (or loop to succeed).
          const result = await stmt.run();
          return result;
        },
      };
      return proxy;
    }
    return stmt;
  };

  const res = await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  assert.equal(res.status, 201);
  assert.ok(manifestWrites >= 3, "confirm only returns 201 after a real successful CAS bump");
  assert.equal(deletedKeys.includes(key), false, "never deletes shared R2 key during CAS retries");
  assert.ok(h.bucket.objects.has(key));
  const get = await h.asset(hash, { auth: h.roomKey });
  assert.equal(get.status, 200);
});

test("confirm phase CAS exhaustion on an expired room still cleans late R2 object and returns non-2xx", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("confirm-expired-bytes");
  const hash = sha256Of(bytes);
  const key = `${h.id}/assets/${hash}`;

  let inConfirm = false, deletedKeys = [];
  const origPut = h.bucket.put.bind(h.bucket);
  const origDelete = h.bucket.delete.bind(h.bucket);
  h.bucket.put = async (k, body, opts) => {
    const r = await origPut(k, body, opts);
    if (k === key) {
      // Room expires right after R2 PUT finishes, before confirm.
      h.f.sql.prepare("UPDATE rooms SET expires=? WHERE id=?").run(Date.now() - 1000, h.id);
      inConfirm = true;
    }
    return r;
  };
  h.bucket.delete = async keys => { for (const k of [keys].flat()) deletedKeys.push(k); return origDelete(keys); };

  const origPrepare = h.f.db.prepare.bind(h.f.db);
  h.f.db.prepare = text => {
    const stmt = origPrepare(text);
    if (inConfirm && text.includes("json_set(state,'$.assets',json(?),'$.assetsRev',?)")) {
      return {
        bind() { return this; },
        async run() { return { meta: { changes: 0 } }; },
      };
    }
    return stmt;
  };

  const res = await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  assert.equal(res.status, 403, "closed/expired room late upload must fail (not 2xx)");
  assert.ok(deletedKeys.includes(key), "expired room confirm failure deletes late R2 object");
  assert.equal(h.bucket.objects.has(key), false, "zero R2 orphan after expired confirm failure");
});

test("R4 regression 1: A rollback paused after reading old assetsRev & null R2 cannot delete after B confirm bumped assetsRev", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("r4-race-gate-1-bytes");
  const hash = sha256Of(bytes);
  const key = `${h.id}/assets/${hash}`;

  let putCalls = 0, getPauseArmed = false, releaseARollback, aProbedNull;
  const aProbedPromise = new Promise(r => { aProbedNull = r; });
  const aGate = new Promise(r => { releaseARollback = r; });

  const origPut = h.bucket.put.bind(h.bucket);
  const origGet = h.bucket.get.bind(h.bucket);
  h.bucket.put = async (k, body, opts) => {
    if (k === key) {
      const n = ++putCalls;
      if (n === 1) throw Error("A simulated R2 put failure"); // A fails immediately and enters rollback
    }
    return origPut(k, body, opts); // B (2nd put) writes normally
  };
  h.bucket.get = async k => {
    const obj = await origGet(k);
    if (k === key && getPauseArmed && obj === null) {
      getPauseArmed = false;
      aProbedNull(); // signal: A read old assetsRev AND observed null R2
      await aGate;   // hold A right before rollback UPDATE CAS
    }
    return obj;
  };

  getPauseArmed = true;
  const pA = h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  await aProbedPromise; // A reserved (hadEntry=false), failed put, read assetsRev, saw R2 null, now paused

  // B idempotent-reuses reservation (no bump), uploads R2, and confirm CAS bumps assetsRev -> 201.
  const rB = await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  assert.equal(rB.status, 201);
  assert.ok(Object.hasOwn(h.manifest(), hash));

  releaseARollback(); // release A's stale-assetsRev rollback CAS now
  const rA = await pA;
  assert.equal(rA.status, 500, "A failed its own R2 put");

  assert.ok(Object.hasOwn(h.manifest(), hash), "A stale rollback CAS must NOT delete B's confirmed manifest entry");
  const get = await h.asset(hash, { auth: h.roomKey });
  assert.equal(get.status, 200, "B's 201 asset remains downloadable (no 404)");
  assert.deepEqual(Buffer.from(await get.arrayBuffer()), bytes);
});

test("R4 regression 2: A rollback deletes manifest first, then B confirm CAS re-writes manifest[h] and returns 201", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("r4-race-gate-2-bytes");
  const hash = sha256Of(bytes);
  const key = `${h.id}/assets/${hash}`;

  let putCalls = 0, releaseAFail, releaseBDone, aPutStarted, bPutStarted;
  const aStartedP = new Promise(r => { aPutStarted = r; });
  const bStartedP = new Promise(r => { bPutStarted = r; });
  const aFailGate = new Promise(r => { releaseAFail = r; });
  const bDoneGate = new Promise(r => { releaseBDone = r; });

  const origPut = h.bucket.put.bind(h.bucket);
  h.bucket.put = async (k, body, opts) => {
    if (k === key) {
      const n = ++putCalls;
      if (n === 1) { aPutStarted(); await aFailGate; throw Error("A R2 put failed after B reserved"); }
      if (n === 2) { bPutStarted(); await bDoneGate; }
    }
    return origPut(k, body, opts);
  };

  // A is first reserver (hadEntry=false), holds in R2.put.
  const pA = h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  await aStartedP;
  // B idempotent-reuses A's reservation (hadEntry=true), enters R2.put and holds on gate.
  const pB = h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  await bStartedP;

  // Let A fail and complete rollback: A deletes manifest[h] via CAS and bumps assetsRev.
  releaseAFail();
  assert.equal((await pA).status, 500);
  assert.equal(Object.hasOwn(h.manifest(), hash), false, "A rollback deleted manifest[h] before B confirm");

  // Now finish B's R2.put and confirm: B sees manifest[h] missing and CAS re-writes it with new assetsRev.
  releaseBDone();
  assert.equal((await pB).status, 201, "B confirm CAS re-asserts manifest and returns 201");
  assert.ok(Object.hasOwn(h.manifest(), hash));
  const get = await h.asset(hash, { auth: h.roomKey });
  assert.equal(get.status, 200);
  assert.deepEqual(Buffer.from(await get.arrayBuffer()), bytes);
});

test("confirm CAS exhausts all 16 attempts on a LIVE room: returns 503 ASSET_BUSY and never deletes R2", async t => {
  const h = await hostedRoom(t);
  const bytes = Buffer.from("confirm-live-exhaust-bytes");
  const hash = sha256Of(bytes);
  const key = `${h.id}/assets/${hash}`;

  let inConfirm = false, deletedKeys = [];
  const origPut = h.bucket.put.bind(h.bucket);
  const origDelete = h.bucket.delete.bind(h.bucket);
  h.bucket.put = async (k, body, opts) => {
    const r = await origPut(k, body, opts);
    if (k === key) inConfirm = true;
    return r;
  };
  h.bucket.delete = async keys => { for (const k of [keys].flat()) deletedKeys.push(k); return origDelete(keys); };

  const origPrepare = h.f.db.prepare.bind(h.f.db);
  h.f.db.prepare = text => {
    const stmt = origPrepare(text);
    if (inConfirm && text.includes("json_set(state,'$.assets',json(?),'$.assetsRev',?)")) {
      return { bind() { return this; }, async run() { return { meta: { changes: 0 } }; } };
    }
    return stmt;
  };

  const res = await h.asset(hash, { method: "PUT", body: bytes, auth: h.ownerKey });
  assert.equal(res.status, 503, "live room CAS exhaustion returns retryable 503 (not 403/201)");
  assert.equal(deletedKeys.includes(key), false, "live room CAS exhaustion never deletes R2");
});
