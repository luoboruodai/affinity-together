import { roomState, roomSecret, base64url, roomPoint } from "../../core/room-state.mjs";
import { documentInfo, documentRoute, isRoomCode, makeRoomCode } from "../../core/document-protocol.mjs";
import { validateBoard } from "../board.mjs";

const lifetime = 120000;
const encoder = new TextEncoder();
const closed = () => Object.assign(Error("房主已结束房间，或房间已过期。请索取新令牌"), {code:"ROOM_CLOSED", field:"invite"});
async function digest(board) {
  const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256", encoder.encode(JSON.stringify(board))));
  return Array.from(bytes, n => n.toString(16).padStart(2, "0")).join("");
}
function internalToken(origin, room, key) {
  return "AT2." + base64url(encoder.encode(JSON.stringify({origin, room, key})));
}
async function sweep(env) {
  // Each object lives under the same random ID as its room. Retire the row
  // only after the object is gone, so a failed storage deletion can be retried.
  const expired = await env.DB.prepare("SELECT id FROM rooms WHERE document IS NOT NULL AND expires<=? LIMIT 100").bind(Date.now()).all();
  if (expired.results.length) {
    const ids = expired.results.map(row => row.id);
    await env.BUCKET.delete(ids);
    await env.DB.batch(ids.map(id => env.DB.prepare("DELETE FROM rooms WHERE id=? AND expires<=?").bind(id,Date.now())));
  }
}
async function create(env, origin, body) {
  const db = env.DB, board = validateBoard(body.board), base = await digest(board);
  const doc = body.document === undefined ? null : documentInfo(body.document);
  const id = roomSecret(18), roomKey = roomSecret(), ownerKey = roomSecret();
  const state = JSON.stringify(roomState(board, {roomKey, base, allowAnyBaseline: body.allowAnyBaseline === true}).snapshot());
  const now = Date.now();
  if (env.BUCKET) await sweep(env);
  for (let attempt=0; attempt<4; attempt++) {
    const code = doc ? makeRoomCode() : null;
    const [, insert] = await db.batch([
      db.prepare("DELETE FROM rooms WHERE document IS NULL AND expires<=?").bind(now),
      db.prepare("INSERT INTO rooms (id,invite,owner,expires,state,code,document) SELECT ?,?,?,?,?,?,? WHERE (SELECT COUNT(*) FROM rooms)<100 ON CONFLICT(code) DO NOTHING")
        .bind(id, roomKey, ownerKey, now + lifetime, state, code, doc && JSON.stringify(doc))
    ]);
    if (insert.meta.changes) return {ownerKey, token:internalToken(origin,id,roomKey), ...(code ? {code} : {})};
    if (!doc || !(await db.prepare("SELECT id FROM rooms WHERE code=?").bind(code).first())) break;
  }
  throw Error("房间服务已满，请稍后再试");
}
async function resolve(env, origin, code) {
  if (!isRoomCode(code)) throw closed();
  const row = await env.DB.prepare("SELECT id,invite,document FROM rooms WHERE code=? AND ready=1 AND expires>?").bind(code,Date.now()).first();
  if (!row) throw closed();
  return {token:internalToken(origin,row.id,row.invite),document:JSON.parse(row.document)};
}
async function documentRequest(env, id, request, auth) {
  const row = await env.DB.prepare("SELECT owner,invite,ready,document FROM rooms WHERE id=? AND expires>?").bind(id,Date.now()).first();
  if (!row?.document) throw closed();
  const info = JSON.parse(row.document);
  if (request.method === "GET" && auth === row.invite && row.ready) {
    const object = await env.BUCKET.get(id);
    if (!object) throw closed();
    return new Response(object.body,{headers:{"Content-Type":"application/octet-stream","Content-Length":String(info.size),"Cache-Control":"no-store"}});
  }
  if (request.method !== "PUT" || auth !== row.owner || !request.body || Number(request.headers.get("Content-Length")) !== info.size)
    throw Error("文档传输凭据或大小无效");
  if (row.ready) return Response.json({ok:true});
  await env.BUCKET.put(id,request.body,{sha256:info.sha256});
  const saved = await env.DB.prepare("UPDATE rooms SET ready=1,expires=? WHERE id=? AND expires>?").bind(Date.now()+lifetime,id,Date.now()).run();
  if (!saved.meta.changes) { await env.BUCKET.delete(id); throw closed(); }
  return Response.json({ok:true});
}
function restore(raw) {
  const saved = JSON.parse(raw);
  for (const [key, member] of saved.members) {
    const presence = saved.presence?.[key];
    if (!presence) continue;
    member.seen = Math.max(member.seen, presence.seen ?? 0);
    if (Object.hasOwn(presence, "cursor")) member.cursor = presence.cursor;
  }
  return saved;
}
function responseFrom(row, body, auth) {
  const saved = restore(row.state);
  return roomState(saved.board, {roomKey:row.invite, base:saved.base, saved}).read(body, auth);
}
async function heartbeat(db, id, body, auth) {
  if (body.op !== "sync" || !/^[\w-]{32}$/.test(auth ?? "") || body.ownerKey !== undefined) return null;
  if (body.selection !== undefined && (!Array.isArray(body.selection) ||
      body.selection.length > 32 || body.selection.some((n, i, list) => !Number.isInteger(n) || n < 0 || list.indexOf(n) !== i))) return null;
  const now = Date.now(), path = "$.presence." + auth;
  const changes = ["?", "?", "?", "COALESCE(json_extract(state,'$.clock'),0)+1"];
  const values = [path + ".seen", now, "$.clock"];
  if (Object.hasOwn(body, "cursor")) {
    changes.push("?", "json(?)");
    values.push(path + ".cursor", JSON.stringify(roomPoint(body.cursor)));
  }
  const tests = ["json_extract(member.value,'$[0]')=?",
    "COALESCE(json_extract(state,?),json_extract(member.value,'$[1].seen'))>=?"];
  const criteria = [auth, path + ".seen", now - lifetime];
  if (Array.isArray(body.selection)) {
    tests.push("json_extract(member.value,'$[1].selection')=json(?)");
    criteria.push(JSON.stringify(body.selection));
  }
  if (typeof body.interaction === "boolean") {
    tests.push("json_extract(member.value,'$[1].interaction')=?");
    criteria.push(body.interaction ? 1 : 0);
    if (!body.interaction) tests.push("COALESCE(json_extract(member.value,'$[1].editing'),0)=0");
  }
  // Only volatile presence changes here. Structural writes retain this subtree,
  // so cursor traffic cannot invalidate or overwrite concurrent edits and replies.
  return db.prepare(`UPDATE rooms SET state=json_set(state,${changes.join(",")}),
    expires=CASE WHEN owner_session=? THEN MAX(expires,?) ELSE expires END
    WHERE id=? AND expires>? AND EXISTS (
      SELECT 1 FROM json_each(state,'$.members') member WHERE ${tests.join(" AND ")}
    ) RETURNING state,invite`)
    .bind(...values, auth, now + lifetime, id, now, ...criteria).first();
}
async function operate(env, id, body, auth) {
  const db = env.DB;
  const live = await heartbeat(db, id, body, auth);
  if (live) return responseFrom(live, body, auth);
  // Reapply structural changes only against a fresh structural version. Heartbeats
  // update independent JSON paths and never force an edit or message to retry.
  for (let attempt = 0; attempt < 8; attempt++) {
    const row = await db.prepare("SELECT * FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
    if (!row) throw closed();
    if (body.op === "destroy" || (body.op === "leave" && auth && auth === row.owner_session)) {
      if (body.op === "destroy" && auth !== row.owner) throw Error("仅房主可以结束房间");
      if (row.document) await env.BUCKET.delete(id);
      await db.prepare("DELETE FROM rooms WHERE id=?").bind(id).run();
      return {ok:true};
    }
    const ownerJoin = body.op === "join" && body.ownerKey === row.owner;
    if (body.ownerKey !== undefined && (!ownerJoin || row.owner_session)) throw Error("房主凭据无效");
    const saved = restore(row.state);
    const current = body.op === "join" && body.baseline !== saved.base ? await digest(saved.board) : saved.base;
    const room = roomState(saved.board, {roomKey:row.invite, base:saved.base, currentSignature:() => current, saved});
    const response = room.handle(body, auth), snapshot = room.snapshot();
    const now = Date.now();
    const expires = (auth && auth === row.owner_session) || ownerJoin ? now + lifetime : row.expires;
    const updates = ["?", "'$.presence'", "COALESCE(json_extract(state,'$.presence'),json('{}'))",
      "'$.clock'", "COALESCE(json_extract(state,'$.clock'),0)+1"];
    const values = [JSON.stringify(snapshot)];
    const memberKey = body.op === "join" ? response.key : auth;
    if (body.op !== "leave") {
      updates.push("?", "?");
      values.push("$.presence." + memberKey + ".seen", now);
      if (body.op === "sync" && Object.hasOwn(body, "cursor")) {
        updates.push("?", "json(?)");
        values.push("$.presence." + memberKey + ".cursor", JSON.stringify(roomPoint(body.cursor)));
      }
    }
    // A member near expiry may have sent a heartbeat since SELECT. Retry a
    // pruning snapshot if it would remove that now-live member.
    const kept = new Set(snapshot.members.map(([key]) => key));
    const pruned = saved.members.filter(([key]) => !kept.has(key) && !(body.op === "leave" && key === auth));
    const guards = pruned.map(() => " AND COALESCE(json_extract(state,?),0)<=?").join("");
    const guardValues = pruned.flatMap(([key]) => ["$.presence." + key + ".seen", saved.presence?.[key]?.seen ?? 0]);
    const committed = await db.prepare(`UPDATE rooms SET state=json_set(${updates.join(",")}),
      owner_session=?,expires=MAX(expires,?),version=version+1 WHERE id=? AND version=? AND expires>?${guards}
      RETURNING state,invite`)
      .bind(...values, ownerJoin ? response.key : row.owner_session, expires, id, row.version, now, ...guardValues).first();
    if (committed) {
      if (body.op === "leave") return response;
      const state = responseFrom(committed, body, memberKey);
      return body.op === "join" ? {...state, id:response.id, key:response.key} : state;
    }
  }
  throw Error("房间正在同步，请重试");
}
async function readBody(request) {
  const reader = request.body?.getReader();
  if (!reader) throw Error("请求缺少内容");
  const decoder = new TextDecoder();
  let size = 0, text = "";
  for (;;) {
    const {done, value} = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > 2 * 1024 * 1024) { await reader.cancel(); throw Error("请求过大"); }
    text += decoder.decode(value, {stream:true});
  }
  try { return JSON.parse(text + decoder.decode()); } catch { throw Error("请求内容无效"); }
}
export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const json = (data, status = 200) => Response.json(data, {status, headers:{"Cache-Control":"no-store"}});
    try {
      if (request.method === "GET" && ["/health", "/"].includes(url.pathname))
        return json({service:"together-relay", protocolVersion:1});
      const auth = request.headers.get("Authorization")?.replace(/^Bearer /,"");
      const filePath = documentRoute.exec(url.pathname);
      if (filePath && !request.headers.has("Origin")) return await documentRequest(env,filePath[1],request,auth);
      if (request.method !== "POST" || request.headers.has("Origin") || request.headers.get("Content-Type") !== "application/json")
        return json({error:"请求无效"}, 400);
      const body = await readBody(request);
      if (!body || typeof body !== "object" || Array.isArray(body)) throw Error("请求无效");
      if (url.pathname === "/together/v1" && body.op === "create") return json(await create(env, url.origin, body));
      if (url.pathname === "/together/v1" && body.op === "resolve") return json(await resolve(env,url.origin,body.code));
      const match = /^\/rooms\/([\w-]{24})\/together\/v1$/.exec(url.pathname);
      if (!match) return json({error:"路径无效"}, 404);
      return json(await operate(env, match[1], body, auth));
    } catch (error) {
      if (/D1_|SQLITE|binding|undefined is not an object|Cannot read properties/.test(error.message))
        return json({error:"房间存储暂不可用，请稍后重试"},503);
      return json({error:error.message, code:error.code, field:error.field}, error.code === "ROOM_CLOSED" ? 410 : 400);
    }
  }
};
