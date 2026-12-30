import { roomState, roomSecret, base64url, roomPoint } from "../../core/room-state.mjs";
import { documentInfo, documentRoute, isRoomCode, makeRoomCode, maxDocumentBytes } from "../../core/document-protocol.mjs";
import { assetRoute, handleAssetRequest } from "../../core/assets.mjs";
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
const assetObjectKey = (id, hash) => id + "/assets/" + hash;
async function deleteRoomStorage(env, id, rawState, hasDocument = true) {
  if (!env.BUCKET) return;
  const keys = new Set();
  if (hasDocument) keys.add(id);
  try {
    const saved = JSON.parse(typeof rawState === "string" ? rawState : "{}");
    for (const h of Object.keys(saved.assets || {})) if (/^[0-9a-f]{64}$/.test(h)) keys.add(assetObjectKey(id, h));
  } catch {}
  if (env.BUCKET.list) {
    try {
      const listed = await env.BUCKET.list({ prefix: id + "/assets/" });
      for (const object of listed?.objects || []) if (object?.key) keys.add(object.key);
    } catch {}
  }
  const all = [...keys];
  for (let i = 0; i < all.length; i += 100) {
    const chunk = all.slice(i, i + 100);
    await env.BUCKET.delete(chunk.length === 1 ? chunk[0] : chunk);
  }
}
function assetManifest(saved) {
  const raw = saved && saved.assets && typeof saved.assets === "object" && !Array.isArray(saved.assets) ? saved.assets : {};
  const out = {};
  for (const [k, v] of Object.entries(raw))
    if (/^[0-9a-f]{64}$/.test(k) && Number.isSafeInteger(v) && v > 0) out[k] = v;
  return out;
}
async function assetRequest(env, id, hash, request, auth) {
  const row = await env.DB.prepare("SELECT owner,invite FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
  const originHeader = request.headers.has("Origin");
  const authorized = !!row && !originHeader &&
    (request.method === "PUT" ? auth === row.owner : request.method === "GET" ? auth === row.invite : auth === row.owner || auth === row.invite);
  const read = async h => {
    if (!env.BUCKET) return null;
    const live = await env.DB.prepare("SELECT state FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
    if (!live || !Object.hasOwn(assetManifest(JSON.parse(live.state)), h)) return null;
    const object = await env.BUCKET.get(assetObjectKey(id, h));
    if (!object) return null;
    if (typeof object.arrayBuffer === "function") return new Uint8Array(await object.arrayBuffer());
    return new Uint8Array(await new Response(object.body).arrayBuffer());
  };
  const write = async (h, bytes) => {
    if (!env.BUCKET) throw Object.assign(Error("资源存储未启用"), { status: 503 });
    const key = assetObjectKey(id, h), size = bytes.byteLength;
    const revOf = saved => Number.isSafeInteger(saved.assetsRev) && saved.assetsRev >= 0 ? saved.assetsRev : 0;
    const writeManifest = (id, rev, manifest, expiresGuard = true) => env.DB.prepare(
      `UPDATE rooms SET state=json_set(state,'$.assets',json(?),'$.assetsRev',?) WHERE id=? ${expiresGuard ? "AND expires>?" : ""} AND COALESCE(json_extract(state,'$.assetsRev'),0)=?`
    ).bind(JSON.stringify(manifest), rev + 1, id, ...(expiresGuard ? [Date.now()] : []), rev).run();

    // Reserve quota in D1 FIRST via $.assetsRev CAS: serialized by SQLite's writer lock,
    // never touching room `version`, so chat/edit commits never starve on asset uploads.
    // 413/expired/count-cap rejections happen BEFORE any R2 write (zero R2 residue).
    let reserved = false, hadEntry = false;
    for (let attempt = 0; attempt < 64 && !reserved; attempt++) {
      const fresh = await env.DB.prepare("SELECT state,document FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
      if (!fresh) throw Object.assign(Error("房间已结束或过期"), { status: 403 });
      let saved;
      try { saved = JSON.parse(fresh.state); } catch { throw Object.assign(Error("房间状态无效"), { status: 503 }); }
      const manifest = assetManifest(saved);
      const assetsRev = revOf(saved);
      hadEntry = Object.hasOwn(manifest, h);
      const docSize = fresh.document ? (JSON.parse(fresh.document).size || 0) : 0;
      let others = 0;
      for (const [k, v] of Object.entries(manifest)) if (k !== h) others += v;
      if (!hadEntry && Object.keys(manifest).length >= maxAssetsPerRoom)
        throw Object.assign(Error("房间资源数量已达上限"), { status: 413 });
      if (docSize + others + size > maxDocumentBytes)
        throw Object.assign(Error("房间文档与资源累计大小超过上限"), { status: 413 });
      // Idempotent reuse: an existing entry with the exact size already holds quota.
      // Do NOT bump assetsRev and manufacture CAS contention with peer uploads.
      if (hadEntry && manifest[h] === size) { reserved = true; break; }
      const next = { ...manifest, [h]: size };
      if (JSON.stringify(next).length > 131072) throw Object.assign(Error("房间资源清单过大"), { status: 413 });
      const committed = await writeManifest(id, assetsRev, next, true);
      if (committed.meta.changes) reserved = true;
      else await new Promise(resolve => setTimeout(resolve, 0));
    }
    if (!reserved) throw Object.assign(Error("房间资源并发写入冲突，请重试"), { status: 503 });

    // R2 PUT is atomic and content-addressed; run after quota reservation.
    try {
      await env.BUCKET.put(key, bytes, { sha256: h });
    } catch (error) {
      // Roll back only an entry WE created from scratch. If the entry predated our PUT,
      // or a peer/previous object already exists at this content-addressed R2 key, never
      // delete the manifest entry. Any late winner whose PUT finishes after our delete
      // re-asserts the entry in its post-PUT confirm below.
      if (!hadEntry) {
        for (let attempt = 0; attempt < 12; attempt++) {
          const cur = await env.DB.prepare("SELECT state FROM rooms WHERE id=?").bind(id).first();
          if (!cur) break;
          const saved = JSON.parse(cur.state);
          const assetsRev = revOf(saved);
          const manifest = assetManifest(saved);
          if (manifest[h] !== size) break;
          const existing = await env.BUCKET.get(key).catch(() => null);
          if (existing) break;
          delete manifest[h];
          const back = await writeManifest(id, assetsRev, manifest, false);
          if (back.meta.changes) break;
        }
      }
      throw error;
    }

    // Post-PUT confirm: reuse an already-committed manifest entry of the same size
    // without CAS; only write via CAS when manifest[h] is missing or size differs.
    // Post-PUT confirm: every 201 corresponds to one committed assetsRev CAS bump.
    // Each request bumps at most once then exits (N concurrent confirmers lose at most
    // N-1 rounds). Reservation reuse stays non-CAS so peer uploads rarely collide.
    let confirmed = false, quotaExceededInConfirm = false;
    for (let attempt = 0; attempt < 16 && !confirmed; attempt++) {
      const cur = await env.DB.prepare("SELECT state,document FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
      if (!cur) break;
      const saved = JSON.parse(cur.state);
      const manifest = assetManifest(saved);
      const docSize = cur.document ? (JSON.parse(cur.document).size || 0) : 0;
      let others = 0;
      for (const [k, v] of Object.entries(manifest)) if (k !== h) others += v;
      const next = { ...manifest, [h]: size };
      if ((!Object.hasOwn(manifest, h) && Object.keys(manifest).length >= maxAssetsPerRoom) ||
          docSize + others + size > maxDocumentBytes || JSON.stringify(next).length > 131072) {
        quotaExceededInConfirm = true;
        break;
      }
      const ok = await writeManifest(id, revOf(saved), next, true);
      if (ok.meta.changes) confirmed = true;
      else await new Promise(resolve => setTimeout(resolve, 0));
    }
    if (quotaExceededInConfirm && !confirmed) {
      // Never delete an R2 object referenced by a live manifest entry. Clean only if
      // the room closed/expired or h is unreferenced right now; still return 413.
      const live = await env.DB.prepare("SELECT state FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
      const referenced = live ? Object.hasOwn(assetManifest(JSON.parse(live.state)), h) : false;
      if (!live || !referenced) await env.BUCKET.delete(key).catch(() => {});
      throw Object.assign(Error("房间文档与资源累计大小或数量超过上限"), { status: 413 });
    }
    if (!confirmed) {
      // Without a committed assetsRev CAS bump, never return 201 and never delete a
      // live room's shared R2 object. Only clean up late objects when room closed/expired.
      const live = await env.DB.prepare("SELECT state FROM rooms WHERE id=? AND expires>?").bind(id, Date.now()).first();
      if (!live) {
        await env.BUCKET.delete(key).catch(() => {});
        throw Object.assign(Error("房间已结束或过期"), { status: 403 });
      }
      throw Object.assign(Error("房间资源并发写入繁忙，请稍后重试"), { status: 503, code: "ASSET_BUSY" });
    }
  };
  return handleAssetRequest({ request, hash, authorized, read, write });
}
const maxAssetsPerRoom = 512;
async function sweep(env) {
  // Retire rows only after their objects are gone, so failed storage deletion can retry.
  for (let round = 0; round < 20; round++) {
    const expired = await env.DB.prepare("SELECT id,state,document FROM rooms WHERE expires<=? LIMIT 100").bind(Date.now()).all();
    if (!expired.results.length) break;
    for (const row of expired.results) await deleteRoomStorage(env, row.id, row.state, row.document != null);
    const ids = expired.results.map(row => row.id);
    await env.DB.batch(ids.map(id => env.DB.prepare("DELETE FROM rooms WHERE id=? AND expires<=?").bind(id,Date.now())));
    if (expired.results.length < 100) break;
  }
}
async function create(env, origin, body) {
  const db = env.DB, board = validateBoard(body.board), base = await digest(board);
  const doc = body.document === undefined ? null : documentInfo(body.document);
  const id = roomSecret(18), roomKey = roomSecret(), ownerKey = roomSecret();
  const state = JSON.stringify(roomState(board, {roomKey, base, allowAnyBaseline: body.allowAnyBaseline === true}).snapshot());
  const now = Date.now();
  await sweep(env);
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
    if (!member.spectator && Object.hasOwn(presence, "cursor")) member.cursor = presence.cursor;
    if (member.spectator) member.cursor = null;
  }
  return saved;
}
function responseFrom(row, body, auth) {
  const saved = restore(row.state);
  return roomState(saved.board, {roomKey:row.invite, base:saved.base, saved}).read(body, auth);
}
async function heartbeat(db, id, body, auth) {
  if (body.op !== "sync" || !/^[\w-]{32}$/.test(auth ?? "") || body.ownerKey !== undefined) return null;
  // Member-level fields and spectator viewports must go through room.handle so
  // they are validated, sanitized and persisted into members[] rather than dropped.
  if (Object.hasOwn(body, "view") || Object.hasOwn(body, "affinityVersion") || Object.hasOwn(body, "fonts")) return null;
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
  if (body.cursor != null || (Array.isArray(body.selection) && body.selection.length > 0))
    tests.push("COALESCE(json_extract(member.value,'$[1].spectator'),0)=0");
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
      await deleteRoomStorage(env, id, row.state, row.document != null);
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
      "'$.clock'", "COALESCE(json_extract(state,'$.clock'),0)+1",
      "'$.assets'", "COALESCE(json_extract(state,'$.assets'),json('{}'))",
      "'$.assetsRev'", "COALESCE(json_extract(state,'$.assetsRev'),0)"];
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
      return body.op === "join" ? {...state, id:response.id, key:response.key, spread:response.spread ?? 0, ...(response.spectator ? { spectator: true } : {})} : state;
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
      const assetMatch = assetRoute.exec(url.pathname);
      if (assetMatch) return await assetRequest(env, assetMatch[1], assetMatch[2], request, auth);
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
