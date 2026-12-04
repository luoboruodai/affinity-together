// Explicit smoke test for a deployed service. Only synthetic layer data leaves this process.
import assert from "node:assert/strict";
import { call, decodeInvite, relayURL } from "../core/room.mjs";
import { signature } from "../core/model.mjs";

const service = relayURL(process.argv[2]);
const box = {x:0,y:0,width:120,height:80};
const layer = {parent:-1,kind:"Rectangle",group:false,movable:true,locked:false,...box,name:"测试色块",visible:true};
const board = {spread:0,bounds:box,layers:[layer]};
const begin = Date.now();
const created = await call(service, {op:"create",board});
const {origin,key} = decodeInvite(created.token);
const join = (name, extra={}) => call(origin, {op:"join", name, invite:key, baseline:signature(board), ...extra});
try {
  const a = await join("房主", {ownerKey:created.ownerKey});
  const [b,c] = await Promise.all([join("协作者乙"),join("协作者丙")]);
  const lookup = who => call(origin, {op:"sync",rev:-1,feedSeq:-1}, who.key);
  assert.equal(new Set((await lookup(a)).peers.map(p=>p.color)).size,3);
  console.log("PASS 公网令牌三人加入、独立身份与颜色");
  await Promise.all([[b,"乙的发言"],[c,"丙的发言"]].map(([who,text]) =>
    call(origin,{op:"say",kind:"chat",text,requestId:crypto.randomUUID()},who.key)));
  const before = await lookup(a);
  assert.equal(before.entries.length,2);
  const target=before.entries[0].id;
  const action={op:"say",kind:"reply",text:"核对完成",target,requestId:crypto.randomUUID()};
  await call(origin,action,a.key); await call(origin,action,a.key);
  await call(origin,{op:"say",kind:"reaction",text:"👍",target},b.key);
  const state=await lookup(c);
  assert.equal(state.entries.find(e=>e.id===target).replyCount,1);
  assert.equal(state.entries.find(e=>e.id===target).reactions[0].count,1);
  console.log("PASS 并发发言、回复重试去重、表情回应");
  await call(origin,{op:"sync",interaction:true,selection:[0],cursor:{x:0.2,y:0.4}},b.key);
  await call(origin,{op:"edit",ops:[{index:0,before:{x:0},after:{x:12}}]},b.key);
  const edited=await lookup(a);
  assert.equal(edited.board.layers[0].x,12);
  assert.equal(edited.peers.find(m=>m.id===b.id).actionActive,true);
  await call(origin,{op:"sync",selection:[],interaction:false},b.key);
  assert.equal((await lookup(c)).peers.find(m=>m.id===b.id).actionActive,false);
  await call(origin,{op:"edit",ops:[{index:0,before:{name:"测试色块"},after:{name:"核对完成"}}]},a.key);
  assert.equal((await lookup(b)).board.layers[0].name,"核对完成");
  console.log("PASS 远端选层、拖动状态起止、双向修改图层属性");
  await assert.rejects(join("错误令牌",{invite:"invalid"}));
  await assert.rejects(join("错误基线",{baseline:"invalid"}));
  await assert.rejects(call(origin,{op:"destroy"},b.key));
  console.log("PASS 错令牌、错基线、非房主关房被拒绝");
  const members=[a,b,c];
  for (let i=4;i<=8;i++) members.push(await join("协作者"+i));
  assert.equal(new Set(members.map(member=>member.id)).size,8);
  await assert.rejects(join("第九名"), /房间已满/);
  const views=await Promise.all(members.map(lookup));
  assert.ok(views.some(view=>view.peers.length === 8));
  assert.equal(new Set((await lookup(a)).peers.map(member=>member.color)).size,8);
  const recent=await Promise.all(members.map((m,i)=>call(origin,{op:"sync",cursor:{x:i/8,y:0.5},rev:-1,feedSeq:-1},m.key)));
  assert.equal(new Set(recent.map(r=>r.clock)).size,8);
  const settled=await lookup(a);
  for (const [i,m] of members.entries()) assert.deepEqual(settled.peers.find(p=>p.id===m.id)?.cursor,{x:i/8,y:0.5});
  const bursts=members.map((m,i)=>call(origin,{op:"sync",cursor:{x:i/8,y:0.25}},m.key));
  await Promise.all([...bursts,call(origin,{op:"say",kind:"chat",text:"八人光标核对"},b.key),
    call(origin,{op:"edit",ops:[{index:0,before:{x:12},after:{x:18}}]},c.key)]);
  const mixed=await lookup(a);
  assert.equal(mixed.board.layers[0].x,18);
  assert.equal(mixed.entries.filter(e=>e.body==="八人光标核对").length,1);
  console.log("PASS 八人并发读取、八种在线颜色、同时移动光标、编辑与发言、人数上限");
} finally {
  await call(origin,{op:"destroy"},created.ownerKey);
}
await assert.rejects(join("关闭验证"),e=>e.code==="ROOM_CLOSED");
console.log("PASS 关房后旧邀请失效；全程 " + (Date.now()-begin) + " ms");
