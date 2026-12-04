import test from "node:test";
import assert from "node:assert/strict";
import { DatabaseSync } from "node:sqlite";
import { readFileSync } from "node:fs";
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
