import { test } from "node:test";
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import http from "node:http";
import { once } from "node:events";
import assert from "node:assert/strict";
import { Session } from "../core/client.mjs";
import { decodeInvite, call } from "../core/room.mjs";
import { boardOf, diff } from "../core/model.mjs";
const rect = { x: 0, y: 0, width: 500, height: 400 };
function fixture(id) {
  const doc = {
    documentId: id,
    title: "Test spread",
    spreadIndex: 0,
    bounds: rect,
    selected: [],
    preview: "test art",
    layers: [
      {
        id: id + "-1",
        name: "Title",
        type: "text",
        x: 30,
        y: 40,
        width: 100,
        height: 28,
        visible: true,
      },
      {
        id: id + "-2",
        name: "Circle",
        type: "shape",
        x: 50,
        y: 80,
        width: 44,
        height: 44,
        visible: true,
      },
    ],
  };
  return {
    doc,
    async snapshot() {
      return structuredClone(doc);
    },
    async apply({ documentId, layerId, expected, changes }) {
      assert.equal(documentId, doc.documentId);
      const layer = doc.layers.find((l) => l.id === layerId);
      for (const [k, v] of Object.entries(expected)) assert.equal(layer[k], v);
      Object.assign(layer, changes);
      return this.snapshot();
    },
    close() {},
  };
}
async function pair(t, configure = () => {}) {
  const a = new Session(fixture("first"), () => {}),
    b = new Session(fixture("second"), () => {});
  configure(a.host.doc, b.host.doc);
  for (const c of [a, b]) {
    c.scheduleHost = () => {};
    c.schedulePresence = () => {};
  }
  await a.start({ name: "A", mode: "create" });
  t.after(() => a.close());
  // Exercise the real local TCP transport without depending on Wi-Fi or a VPN.
  const token =
    "AT1." + Buffer.from(JSON.stringify(a.relay.local)).toString("base64url");
  await b.start({ name: "B", mode: "join", token });
  t.after(() => b.close());
  return { a, b, token };
}
async function pull(c) {
  c.accept(
    await c.request({ op: "sync", cursor: c.cursor, selection: c.selection }),
  );
}
test("only the client running the room reports ownership to its native panel", async (t) => {
  const joined = [];
  const observe = (event) => { if (event.type === "joined") joined.push(event.ownsRoom); };
  const host = new Session(fixture("host"), observe);
  const guest = new Session(fixture("guest"), observe);
  t.after(async () => { await guest.close(); await host.close(); });
  await host.start({ mode: "create", name: "Lin" });
  const token = "AT1." + Buffer.from(JSON.stringify(host.relay.local)).toString("base64url");
  await guest.start({ mode: "join", name: "Lan", token });
  assert.deepEqual(joined, [true, false]);
});
test("two independent Affinity adapters exchange movement, rename and visibility in both directions", async (t) => {
  const { a, b } = await pair(t);
  Object.assign(a.host.doc.layers[0], { x: 97.124, name: "Edited" });
  await a.step();
  await pull(b);
  await b.step();
  assert.equal(b.host.doc.layers[0].x, 97.124);
  assert.equal(b.host.doc.layers[0].name, "Edited");
  b.host.doc.layers[1].visible = false;
  await b.step();
  await pull(a);
  await a.step();
  assert.equal(a.host.doc.layers[1].visible, false);
  assert.equal(
    a.feed.filter((e) => e.kind === "event" && e.body.includes("移动")).length,
    1,
  );
});
test("distinct colors, cursor, selection, layer comment, chat and targeted reaction", async (t) => {
  const { a, b } = await pair(t);
  a.host.doc.selected = ["first-2"];
  a.cursor = { x: 0.2, y: 0.3 };
  await a.step();
  await pull(a);
  await pull(b);
  assert.equal(new Set(b.peers.map((p) => p.color)).size, 2);
  assert.deepEqual(b.peers.find((p) => p.name === "A").cursor, a.cursor);
  await a.say("comment", "Move this?");
  let comment = a.feed.at(-1);
  assert.equal(comment.index, 1);
  await b.say("reaction", "👍", comment.id);
  await b.say("chat", "Done");
  await pull(a);
  assert.equal(a.feed.at(-2).target, comment.id);
  assert.equal(a.feed.at(-1).body, "Done");
  await b.close();
  await pull(a);
  assert.equal(a.peers.length, 1);
});
test("same-property race preserves the local edit on the conflicting computer; different fields converge", async (t) => {
  const { a, b } = await pair(t);
  a.host.doc.layers[0].name = "One";
  b.host.doc.layers[0].name = "Two";
  await a.step();
  await assert.rejects(b.step(), /其他成员/);
  assert.equal(b.host.doc.layers[0].name, "Two");
  b.host.doc.layers[0].name = "One";
  b.host.doc.layers[0].x = 105;
  await pull(b);
  await b.step();
  await pull(a);
  await a.step();
  assert.equal(a.host.doc.layers[0].x, 105);
});
test("rejected artwork, switched doc, invalid credential and structural changes", async (t) => {
  const { a, token } = await pair(t);
  const c = new Session(fixture("three"), () => {});
  c.host.doc.preview = "different art";
  await assert.rejects(c.start({ name: "C", mode: "join", token }), /基线不同/);
  await c.close();
  const { origin } = decodeInvite(token);
  await assert.rejects(call(origin, { op: "sync" }, "invalid"), /会话/);
  assert.throws(() => decodeInvite("wrong"));
  a.host.doc.documentId = "new";
  await assert.rejects(a.step(), /切换/);
  a.host.doc.documentId = "first";
  a.host.doc.layers.pop();
  await assert.rejects(a.step(), /结构/);
});
test("nested envelope geometry changes do not create a second parent movement", () => {
  const doc = fixture("x").doc;
  doc.layers[1].parentId = doc.layers[0].id;
  const before = boardOf(doc);
  doc.layers[0].x += 9;
  doc.layers[1].x += 9;
  const after = boardOf(doc);
  assert.deepEqual(
    diff(before, after).map((op) => op.index),
    [1],
  );
});
test("one running room delivers cursors, independent selection boxes, edits and replies automatically", async (t) => {
  let state;
  const a = new Session(fixture("first"), () => {});
  const b = new Session(fixture("second"), (message) => {
    if (message.type === "state") state = message;
  });
  t.after(async () => { await b.close(); await a.close(); });
  await a.start({ mode: "create", name: "A" });
  const token = "AT1." + Buffer.from(JSON.stringify(a.relay.local)).toString("base64url");
  await b.start({ mode: "join", name: "B", token });
  async function until(check, label) {
    const deadline = Date.now() + 6000;
    while (!check()) {
      if (Date.now() >= deadline) assert.fail(label);
      await new Promise((resolve) => setTimeout(resolve, 25));
    }
  }
  const peer = () => state?.peers.find((member) => member.id === a.id);
  a.cursor = { x: 0.2, y: 0.3 };
  a.host.doc.selected = ["first-1"];
  b.host.doc.selected = ["second-2"];
  await until(() => peer()?.cursor?.x === 0.2 && peer()?.boxes.length === 1 && state.selection[0] === "Circle", "cursor and both independent selections");
  assert.deepEqual(peer().boxes[0], {x:30/500, y:40/400, w:100/500, h:28/400});
  a.host.doc.layers[0].x = 135;
  await until(() => b.host.doc.layers[0].x === 135 && peer().boxes[0]?.x === 135/500, "edit and highlighted geometry");
  await a.say("comment", "留在这里");
  await until(() => state.feed.some((e) => e.kind==="comment" && e.index === 0), "layer comment");
  const comment=state.feed.find((e)=>e.kind==="comment");
  await b.say("reaction", "👍", comment.id);
  await until(() => a.feed.some((e) => e.target === comment.id && e.body === "👍"), "targeted response");
  a.host.doc.selected=[];
  await until(() => peer()?.boxes.length === 0, "remote deselection");
  assert.deepEqual(b.host.doc.selected, ["second-2"]);
});
test("legacy invitations with full document support work, cursor-only invitations explain how to rejoin", () => {
  const endpoint={origin:"http://127.0.0.1:7000", key:"X".repeat(32)};
  const legacy=(flag)=>"AT1."+Buffer.from(JSON.stringify({...endpoint,presenceOnly:flag})).toString("base64url");
  assert.deepEqual(decodeInvite(legacy(false)),endpoint);
  assert.throws(()=>decodeInvite(legacy(true)),/旧版.*新令牌/);
});
test("a detectable reorder and unsupported nesting are paused before submission", () => {
  const d = fixture("x").doc;
  d.layers[1] = { ...d.layers[0], id: "other", name: "Second" };
  const a = boardOf(d);
  d.layers.reverse();
  assert.throws(() => diff(a, boardOf(d)), /换序/);
  d.layers[0].supportedChanges = ["name", "visible"];
  const before = boardOf(d);
  d.layers[0].x += 7;
  assert.throws(() => diff(before, boardOf(d)), /嵌套/);
});

function emitted(client) {
  let state;
  client.emit = value => { if (value.type === "state") state = value; };
  client.lastPublished = undefined;
  client.publish();
  return state;
}
function entry(client, id) { return client.entries.find(e => e.id === id); }

test("real replies normalize to a persistent root while preserving exact replyTo, author and milliseconds", async t => {
  const {a,b} = await pair(t);
  a.host.doc.selected=["first-1"]; await a.step(); await pull(a);
  await a.say("comment","First independent root"); const root=a.entries.at(-1);
  await b.say("reply","First reply",root.id); const reply=b.entries.at(-1);
  await a.say("reply","Reply to reply",reply.id); const nested=a.entries.at(-1);
  assert.equal(reply.kind,"reply"); assert.equal(reply.target,root.id); assert.equal(reply.rootId,root.id);
  assert.equal(nested.target,root.id); assert.equal(nested.rootId,root.id); assert.equal(nested.replyTo,reply.id);
  assert.equal(reply.authorId,b.id); assert.equal(nested.authorId,a.id);
  assert.ok(Number.isInteger(reply.time) && Math.abs(Date.now()-reply.time)<2000);
  assert.equal(entry(a,root.id).replyCount,2);
  await b.say("chat","Legacy targeted text",reply.id);
  assert.equal(b.entries.at(-1).kind,"reply"); assert.equal(b.entries.at(-1).target,root.id);
  await a.say("comment","Second root on same layer");
  const state=emitted(a), pins=state.marks.filter(m=>m.kind==="comment");
  assert.equal(pins.length,2); assert.equal(new Set(pins.map(p=>p.id)).size,2);
  assert.equal(pins.find(p=>p.id===root.id).replyCount,3);
  assert.deepEqual(pins.find(p=>p.id===root.id).participants.map(p=>p.id),[a.id,b.id]);
  assert.ok(pins.every(p=>p.body && p.name && p.color && Number.isInteger(p.time)));
  await pull(a); assert.equal(entry(a,root.id).replyCount,3);
});

test("invalid targets and explicit point payloads are rejected without adding entries", async t => {
  const {a}=await pair(t);
  const eventId=a.feed.find(e=>e.kind==="event").id;
  for (const target of [99999,eventId,"1",1.5,-1]) {
    await assert.rejects(a.say("reply","bad",target),/目标/);
    await assert.rejects(a.say("reaction","👍",target),/目标/);
  }
  await assert.rejects(a.say("reply","no target"),/目标/);
  await a.say("chat","Root chat"); const root=a.entries.at(-1);
  await assert.rejects(a.say("comment","wrong root",root.id),/新评论/);
  await assert.rejects(a.say("reaction","not allowed",root.id),/消息无效/);
  await assert.rejects(a.say("comment","bad point",undefined,{x:2,y:0.2}),/点位/);
  await assert.rejects(a.say("reply","bad anchor",root.id,{x:0.2,y:0.2}),/点位/);
  await assert.rejects(a.say("reply","x".repeat(601),root.id),/消息无效/);
  assert.equal(a.entries.length,1);
});

test("targeted reactions bind to exact root/reply, toggle per author/emoji, and expose viewer-specific mine", async t => {
  const {a,b}=await pair(t);
  await a.say("chat","Root"); const root=a.entries.at(-1);
  await b.say("reply","Child",root.id); const child=b.entries.at(-1);
  await Promise.all([a.say("reaction","👍",root.id),b.say("reaction","👍",root.id)]);
  await pull(a); await pull(b);
  assert.deepEqual(entry(a,root.id).reactions,[{emoji:"👍",count:2,mine:true}]);
  assert.deepEqual(entry(b,root.id).reactions,[{emoji:"👍",count:2,mine:true}]);
  await b.say("reaction","👍",root.id); await pull(a);
  assert.deepEqual(entry(a,root.id).reactions,[{emoji:"👍",count:1,mine:true}]);
  assert.deepEqual(entry(b,root.id).reactions,[{emoji:"👍",count:1,mine:false}]);
  await b.say("reaction","✅",child.id); await pull(a);
  assert.deepEqual(entry(a,child.id).reactions,[{emoji:"✅",count:1,mine:false}]);
  assert.equal(entry(a,root.id).reactions[0].emoji,"👍");
  await Promise.all([a.say("reaction","👍",root.id),a.say("reaction","👍",root.id)]);
  await pull(a); assert.deepEqual(entry(a,root.id).reactions,[{emoji:"👍",count:1,mine:true}]);
  assert.equal(emitted(a).marks.some(m=>m.kind==="reaction"),false);
  a.cursor={x:0.3,y:0.4}; await a.say("reaction","🎉");
  assert.equal(a.feed.at(-1).target,null);
  assert.equal(emitted(a).marks.find(m=>m.kind==="reaction").text,"🎉");
});

test("conversation roots, replies and reaction aggregates survive 180 activity events and are read by late joiners", async t => {
  const {a,b,token}=await pair(t);
  await a.say("comment","Persistent root",undefined,{x:0.2,y:0.3}); const root=a.entries.at(-1);
  await b.say("reply","Persistent child",root.id); const reply=b.entries.at(-1);
  await b.say("reaction","👍",reply.id);
  for(let i=0;i<190;i++) await a.request({op:"sync",selection:[i%2]});
  await pull(a);
  assert.equal(entry(a,root.id).replyCount,1); assert.equal(entry(a,reply.id).reactions[0].count,1);
  assert.ok(a.feed.some(e=>e.id===root.id)); assert.ok(a.feed.some(e=>e.id===reply.id));
  const c=new Session(fixture("late"),()=>{});c.scheduleHost=()=>{};c.schedulePresence=()=>{};t.after(()=>c.close());
  await c.start({mode:"join",name:"Late",token});
  assert.equal(entry(c,root.id).body,"Persistent root");
  assert.deepEqual(entry(c,reply.id).reactions,[{emoji:"👍",count:1,mine:false}]);
  await c.say("reply","After rollover",reply.id);assert.equal(c.entries.at(-1).target,root.id);
});

test("explicit point comments ignore selected layer and stale pointer while legacy anchoring remains", async t => {
  const {a}=await pair(t);a.host.doc.selected=["first-2"];await a.step();a.cursor={x:0.8,y:0.9};
  await a.say("comment","Explicit",undefined,{x:0.15,y:0.25});
  const pointRoot=a.entries.at(-1);assert.equal(pointRoot.index,null);assert.deepEqual(pointRoot.at,{x:0.15,y:0.25});
  await a.say("comment","Legacy layer");assert.equal(a.entries.at(-1).index,1);
  const pin=emitted(a).marks.find(m=>m.id===pointRoot.id);assert.equal(pin.x,0.15);assert.equal(pin.y,0.25);
});

test("hidden layers and hidden parents suppress multi-selection boxes and layer pins, but not independent points", async t => {
  const {a,b}=await pair(t,(first,second)=>{first.layers[1].parentId=first.layers[0].id;second.layers[1].parentId=second.layers[0].id;});
  a.host.doc.selected=["first-1","first-2"];await a.step();await pull(a);await pull(b);
  await a.say("comment","Parent pin");
  a.host.doc.selected=["first-2"];await a.step();await a.say("comment","Child pin");
  await a.say("comment","Independent",undefined,{x:0.7,y:0.8});
  a.host.doc.selected=["first-1","first-2"];await a.step();await pull(a);await pull(b);
  assert.equal(emitted(b).peers.find(p=>p.id===a.id).boxes.length,2);
  a.host.doc.layers[0].visible=false;await a.step();await pull(b);await b.step();
  const state=emitted(b);assert.deepEqual(state.peers.find(p=>p.id===a.id).boxes,[]);
  assert.equal(state.marks.filter(m=>m.kind==="comment").length,1);
  assert.equal(state.marks[0].body,"Independent");
});

test("recent operations on unselected visible layers have timed editBoxes and selected/hidden operations do not duplicate frames", async t => {
  const {a,b}=await pair(t);a.host.doc.selected=["first-2"];await a.step();await pull(a);
  a.host.doc.layers[0].x+=11;await a.step();await pull(b);await b.step();
  let peer=emitted(b).peers.find(p=>p.id===a.id);
  assert.equal(peer.boxes.length,1);assert.equal(peer.editBoxes.length,1);
  assert.equal(peer.editBoxes[0].index,0);assert.equal(peer.editBoxes[0].x,41/500);
  assert.ok(Number.isInteger(peer.editBoxes[0].time));assert.match(peer.editBoxes[0].text,/移动/);
  a.host.doc.selected=["first-1"];await a.step();await pull(a);await pull(b);
  assert.deepEqual(emitted(b).peers.find(p=>p.id===a.id).editBoxes,[]);
  a.host.doc.selected=[];await a.step();await pull(a);a.host.doc.layers[0].visible=false;await a.step();await pull(b);await b.step();
  assert.deepEqual(emitted(b).peers.find(p=>p.id===a.id).editBoxes,[]);
});

test("concurrent replies preserve both authors and root counts", async t => {
  const {a,b}=await pair(t);await a.say("chat","Concurrent thread");const root=a.entries.at(-1);
  await Promise.all([a.say("reply","A reply",root.id),b.say("reply","B reply",root.id)]);await pull(a);await pull(b);
  const replies=a.entries.filter(e=>e.kind==="reply");assert.equal(replies.length,2);
  assert.equal(new Set(replies.map(e=>e.id)).size,2);assert.deepEqual(new Set(replies.map(e=>e.authorId)),new Set([a.id,b.id]));
  assert.equal(entry(a,root.id).replyCount,2);assert.equal(entry(b,root.id).replyCount,2);
});

test("unselected editBoxes expire after the server's three-second operation window", async t => {
  const {a,b}=await pair(t);a.host.doc.layers[0].name="Recent rename";await a.step();await pull(b);await b.step();
  assert.equal(emitted(b).peers.find(p=>p.id===a.id).editBoxes.length,1);
  await new Promise(resolve=>setTimeout(resolve,3050));await pull(b);
  assert.deepEqual(emitted(b).peers.find(p=>p.id===a.id).editBoxes,[]);
});

test("bridge failures echo requestId without attempting a host connection", async t => {
  const child=spawn(process.execPath,[fileURLToPath(new URL("../core/main.mjs",import.meta.url))],{stdio:["pipe","pipe","pipe"]});
  t.after(()=>child.kill());
  const lines=createInterface({input:child.stdout}),messages=[];
  lines.on("line",line=>messages.push(JSON.parse(line)));
  const until=async predicate=>{const end=Date.now()+3000;while(!predicate()){if(Date.now()>end)assert.fail("bridge did not answer");await new Promise(resolve=>setTimeout(resolve,10));}};
  await until(()=>messages.some(m=>m.type==="ready"));
  child.stdin.write(JSON.stringify({op:"say",kind:"reply",text:"Draft retained",target:99,requestId:"draft-17"})+"\n");
  await until(()=>messages.some(m=>m.type==="error"));
  const error=messages.find(m=>m.type==="error");assert.equal(error.requestId,"draft-17");assert.match(error.message,/加入房间/);
  child.stdin.end();
});

test("anchored root/reply reactions keep five-second marks alongside aggregates and withdrawals remove only their author's mark", async t => {
  const {a,b}=await pair(t);await a.say("comment","Pinned root",undefined,{x:0.2,y:0.4});const root=a.entries.at(-1);
  await b.say("reply","Pinned child",root.id);const reply=b.entries.at(-1);
  await a.say("reaction","👍",reply.id);await b.say("reaction","👍",reply.id);await pull(a);
  let state=emitted(a),marks=state.marks.filter(m=>m.kind==="reaction");assert.equal(marks.length,2);
  assert.ok(marks.every(m=>m.target===reply.id&&m.rootId===root.id&&m.x===0.2&&m.y===0.4));
  assert.deepEqual(entry(a,reply.id).reactions,[{emoji:"👍",count:2,mine:true}]);
  await b.say("reaction","👍",reply.id);await pull(a);
  marks=emitted(a).marks.filter(m=>m.kind==="reaction");assert.equal(marks.length,1);assert.equal(marks[0].name,"A");
  a.feed=a.feed.map(e=>e.kind==="reaction"?{...e,time:Date.now()-5100}:e);
  assert.equal(emitted(a).marks.filter(m=>m.kind==="reaction").length,0);
  assert.equal(entry(a,reply.id).reactions[0].count,1);
});

test("new clients preserve read legacy messages and explicitly reject unsupported replies instead of sending ordinary chat", async t => {
  const doc=fixture("legacy"),received=[];let sequence=1;
  let feed=[{id:1,kind:"chat",body:"Legacy root",name:"Old",color:"#7862F4",time:Date.now(),index:null,at:null,target:null}];
  const server=http.createServer(async(req,res)=>{
    const chunks=[];for await(const chunk of req)chunks.push(chunk);const data=JSON.parse(Buffer.concat(chunks));received.push(data);
    if(data.op==="say")feed.push({id:++sequence,kind:data.kind,body:data.text,name:"New",color:"#087C88",time:Date.now(),index:null,at:null,target:null});
    res.setHeader("content-type","application/json");res.end(JSON.stringify(data.op==="join"?{id:"legacy-client",key:"auth",rev:0,clock:sequence,board:boardOf(doc.doc),peers:[],feed}:{rev:0,clock:++sequence,peers:[],feed}));
  });server.listen(0,"127.0.0.1");await once(server,"listening");
  t.after(()=>{server.closeAllConnections();server.close();});
  const client=new Session(doc,()=>{});client.scheduleHost=()=>{};client.schedulePresence=()=>{};t.after(()=>client.close());
  const token="AT1."+Buffer.from(JSON.stringify({origin:`http://127.0.0.1:${server.address().port}`,key:"X".repeat(32)})).toString("base64url");
  await client.start({mode:"join",name:"New",token});
  assert.equal(client.capabilities.replies,false);assert.equal(client.capabilities.persistentEntries,false);
  await assert.rejects(client.say("reply","Do not lose draft",1),/版本不支持文字回复/);
  assert.equal(received.some(r=>r.op==="say"),false);
  await client.say("chat","Actual ordinary message");assert.equal(received.at(-1).kind,"chat");
  feed=[{id:++sequence,kind:"event",body:"Rolling activity",time:Date.now()}];await pull(client);
  assert.ok(client.entries.some(e=>e.body==="Legacy root"));assert.ok(client.entries.some(e=>e.body==="Actual ordinary message"));
  assert.ok(emitted(client).entries.every(e=>Array.isArray(e.reactions)));
});

test("manual retry after a lost HTTP reply keeps the original layer and delivers each intent once", async t => {
  const { a, b } = await pair(t);
  const request = a.request.bind(a);
  const drop = new Set(["comment-1", "reaction-1"]);
  a.request = async packet => {
    const response = await request(packet);
    if (packet.op === "say" && drop.delete(packet.requestId)) throw Error("lost acknowledgement");
    return response;
  };
  a.host.doc.selected = ["first-1"];
  await a.step();
  await assert.rejects(a.say("comment", "Check margins", undefined, undefined, "comment-1"), /lost/);
  a.host.doc.selected = ["first-2"];
  await a.step();
  await a.say("comment", "Check margins", undefined, undefined, "comment-1");
  await pull(b);
  const comments = b.entries.filter(e => e.kind === "comment");
  assert.equal(comments.length, 1);
  assert.equal(comments[0].index, 0);
  const target = comments[0].id;
  await assert.rejects(a.say("reaction", "👍", target, undefined, "reaction-1"), /lost/);
  await a.say("reaction", "👍", target, undefined, "reaction-1");
  await pull(b);
  assert.deepEqual(entry(b, target).reactions, [{ emoji: "👍", count: 1, mine: false }]);
  await a.say("reaction", "👍", target, undefined, "reaction-2");
  await pull(b);
  assert.deepEqual(entry(b, target).reactions, []);
});

test("malformed tokens and a rejected room token identify the invite field", async t => {
  assert.throws(() => decodeInvite("not-a-token"), e => e.field === "invite");
  const { token } = await pair(t);
  const { origin } = decodeInvite(token);
  await assert.rejects(call(origin, {op: "join", invite: "X".repeat(32)}), e => e.field === "invite");
});


test("pointer lifecycle keeps a long operation active until actual release, while selection persists", async t => {
  const {a,b}=await pair(t);
  const sync = async interaction => a.accept(await a.request({op:"sync",selection:[0],interaction}));
  await sync(true);
  a.host.doc.layers[0].x += 8;
  await a.step();
  await pull(b);
  assert.equal(b.peers.find(p=>p.id===a.id).actionActive,true);
  await sync(true);
  assert.equal(a.peers.find(p=>p.id===a.id).actionActive,true);
  await sync(false);
  assert.equal(a.peers.find(p=>p.id===a.id).actionActive,false);
  await sync(true);
  assert.match(a.peers.find(p=>p.id===a.id).action,/^选中/);
  assert.doesNotMatch(a.peers.find(p=>p.id===a.id).action,/移动/);
  await sync(false);
  a.accept(await a.request({op:"sync",selection:[],interaction:false}));
  a.accept(await a.request({op:"sync",selection:[1],interaction:false}));
  assert.equal(a.peers.find(p=>p.id===a.id).actionActive,true);
  a.accept(await a.request({op:"sync",selection:[],interaction:false}));
  assert.equal(a.peers.find(p=>p.id===a.id).actionActive,false);
  a.host.doc.layers[0].x += 8;
  await a.step();
  a.accept(await a.request({op:"sync",selection:[],interaction:false}));
  a.accept(await a.request({op:"sync",selection:[],interaction:true}));
  assert.equal(a.peers.find(p=>p.id===a.id).action,"");
});
