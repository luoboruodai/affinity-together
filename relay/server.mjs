// A single-process, in-memory HTTPS relay. No client listens for inbound traffic.
import http from "node:http";
import https from "node:https";
import { readFile } from "node:fs/promises";
import { Readable } from "node:stream";
import { createHash, randomBytes } from "node:crypto";
import { pathToFileURL } from "node:url";
import { createRoom, relayURL } from "../core/room.mjs";

import { documentInfo, documentRoute, isRoomCode, makeRoomCode, maxDocumentBytes } from "../core/document-protocol.mjs";
import { assetRoute, handleAssetRequest } from "../core/assets.mjs";
import { validateBoard } from "./board.mjs";

const secret = size => randomBytes(size).toString("base64url");
const failure = (message, code, field) => Object.assign(Error(message), { code, field });

export async function serveRelay({ publicURL, bind = "127.0.0.1", port = 0, tls,
  ownerTimeout = 120000, maxRooms = 100, now = Date.now } = {}) {
  const origin = relayURL(publicURL), prefix = new URL(origin).pathname.replace(/\/$/, "");
  const rooms = new Map();
  const maxAssetsPerRoom = 512, maxTotalStorageBytes = 4 * maxDocumentBytes;
  const ended = () => failure("房主已结束房间，或房间已过期。请索取新令牌", "ROOM_CLOSED", "invite");
  function sweep() {
    for (const [id, room] of rooms) if (now() - room.seen > ownerTimeout) {
      releaseRoomStorage(room);
      rooms.delete(id);
    }
  }
  function releaseRoomStorage(room) {
    room.assets?.clear();
    room.assetBytes = 0;
  }
  function globalStorageUsed(extra = 0) {
    let total = extra;
    for (const r of rooms.values()) total += (r.document?.size ?? 0) + (r.assetBytes ?? 0);
    return total;
  }
  async function serveAsset(req, res, id, hash, auth) {
    let room = rooms.get(id);
    if (room && now() - room.seen > ownerTimeout) {
      releaseRoomStorage(room);
      rooms.delete(id);
      room = null;
    }
    const headers = {};
    for (const key of ["authorization", "content-type", "content-length"]) if (req.headers[key]) headers[key] = req.headers[key];
    const request = new Request(origin + req.url, {
      method: req.method,
      headers,
      body: req.method === "GET" || req.method === "HEAD" ? undefined : Readable.toWeb(req),
      duplex: "half",
    });
    const authorized = !!room && !req.headers.origin &&
      (req.method === "PUT" ? auth === room.ownerKey : req.method === "GET" ? auth === room.roomKey : auth === room.ownerKey || auth === room.roomKey);
    const read = async h => (rooms.get(id) === room ? room.assets.get(h) ?? null : null);
    const write = (h, bytes) => {
      // Serialize per room; the synchronous commit section also makes cross-room
      // global budget checks atomic on the single-threaded event loop.
      const task = (room.assetQueue || Promise.resolve()).then(() => {
        if (rooms.get(id) !== room || now() - room.seen > ownerTimeout)
          throw Object.assign(Error("房间已结束或过期"), { status: 403 });
        const prev = room.assets.get(h);
        const delta = bytes.byteLength - (prev?.byteLength ?? 0);
        if (!prev && room.assets.size >= maxAssetsPerRoom)
          throw Object.assign(Error("房间资源条目数量超过上限"), { status: 413 });
        const nextAssetBytes = (room.assetBytes || 0) + delta;
        const roomUsed = (room.document?.size ?? 0) + nextAssetBytes;
        if (roomUsed > maxDocumentBytes)
          throw Object.assign(Error("房间文档与资源累计大小超过上限"), { status: 413 });
        const deltaGlobal = nextAssetBytes - (room.assetBytes || 0);
        if (globalStorageUsed(deltaGlobal) > maxTotalStorageBytes)
          throw Object.assign(Error("中继资源与文档总存储预算已满"), { status: 413 });
        // Commit manifest and incremental byte counters together (nothing fails after this).
        room.assets.set(h, bytes);
        room.assetBytes = nextAssetBytes;
      });
      room.assetQueue = task.catch(() => {});
      return task;
    };
    const out = await handleAssetRequest({ request, hash, authorized, read, write });
    const body = Buffer.from(await out.arrayBuffer());
    const outHeaders = {};
    out.headers.forEach((value, key) => { outHeaders[key] = value; });
    res.writeHead(out.status, outHeaders);
    res.end(body);
  }
  const handle = async (req, res) => {
    res.setHeader("Content-Type", "application/json;charset=utf-8");
    res.setHeader("Cache-Control", "no-store");
    try {
      sweep();
      if (req.method === "GET" && req.url === prefix + "/health") {
        res.end(JSON.stringify({ service: "together-relay", protocolVersion: 1 })); return;
      }
      const auth = req.headers.authorization?.replace(/^Bearer /, "");
      const asset = req.url.startsWith(prefix + "/") && assetRoute.exec(req.url.slice(prefix.length));
      if (asset) { await serveAsset(req, res, asset[1], asset[2], auth); return; }
      const file = req.url.startsWith(prefix + "/") && documentRoute.exec(req.url.slice(prefix.length));
      if (file && !req.headers.origin) {
        const room = rooms.get(file[1]);
        if (!room?.document) throw ended();
        if (req.method === "GET" && auth === room.roomKey && room.bytes) {
          res.setHeader("Content-Type","application/octet-stream");
          res.setHeader("Content-Length",String(room.bytes.length)); res.end(room.bytes); return;
        }
        if (req.method !== "PUT" || auth !== room.ownerKey || Number(req.headers["content-length"]) !== room.document.size)
          throw Error("文档传输凭据或大小无效");
        if (!room.bytes) {
          const parts=[]; let size=0;
          for await (const block of req) {
            size+=block.length; if (size>room.document.size) throw Error("房间文档大小不符"); parts.push(block);
          }
          const bytes=Buffer.concat(parts);
          if (size!==room.document.size || createHash("sha256").update(bytes).digest("hex")!==room.document.sha256)
            throw Error("房间文档校验失败");
          if (!rooms.has(file[1]) || now()-room.seen>ownerTimeout) throw ended();
          room.bytes=bytes; room.seen=now();
        }
        res.end(JSON.stringify({ok:true})); return;
      }
      if (req.method !== "POST" || req.headers.origin || req.headers["content-type"] !== "application/json")
        throw Error("请求无效");
      const chunks = []; let size = 0;
      for await (const chunk of req) {
        size += chunk.length;
        if (size > 2 * 1024 * 1024) throw Error("请求过大");
        chunks.push(chunk);
      }
      const body = JSON.parse(Buffer.concat(chunks).toString());
      if (!body || typeof body !== "object" || Array.isArray(body)) throw Error("请求无效");
      let result;
      if (req.url === prefix + "/together/v1" && body.op === "create") {
        if (rooms.size >= maxRooms) throw Error("中继房间已满，请稍后再试");
        const room = createRoom(validateBoard(body.board), { allowAnyBaseline: body.allowAnyBaseline === true });
        const id = secret(18), ownerKey = secret(24);
        const document=body.document===undefined ? null : documentInfo(body.document);
        let code;
        if (document) {
          const allocated=[...rooms.values()].reduce((n,r)=>n+(r.document?.size??0),0);
          if (allocated+document.size>4*maxDocumentBytes) throw Error("中继文档存储已满");
          do { code=makeRoomCode(); } while ([...rooms.values()].some(r=>r.code===code));
        }
        const token= "AT2." + Buffer.from(JSON.stringify({ origin, room: id, key: room.roomKey })).toString("base64url");
        rooms.set(id,{...room,ownerKey,seen:now(),ownerSession:null,code,document,token,assets:new Map(),assetBytes:0});
        result={token,ownerKey,...(code?{code}:{})};
      } else if (req.url===prefix+"/together/v1" && body.op==="resolve") {
        const found=isRoomCode(body.code) && [...rooms.values()].find(r=>r.code===body.code && r.bytes);
        if (!found) throw ended();
        result={token:found.token,document:found.document};
      } else {
        const path = req.url?.slice(prefix.length).match(/^\/rooms\/([\w-]{24})\/together\/v1$/);
        if (!req.url?.startsWith(prefix + "/") || !path) throw Error("请求路径无效");
        const room = rooms.get(path[1]);
        if (!room) throw ended();
        if (body.op === "destroy") {
          if (auth !== room.ownerKey) throw Error("仅房主可以结束房间");
          releaseRoomStorage(room);
          rooms.delete(path[1]); result = { ok: true };
        } else {
          if (body.ownerKey !== undefined && (body.op !== "join" || body.ownerKey !== room.ownerKey || room.ownerSession))
            throw Error("房主凭据无效");
          result = room.handle(body, auth);
          if (body.op === "join" && body.ownerKey === room.ownerKey) room.ownerSession = result.key;
          if (auth === room.ownerSession || (body.op === "join" && body.ownerKey === room.ownerKey)) room.seen = now();
          if (body.op === "leave" && auth === room.ownerSession) { releaseRoomStorage(room); rooms.delete(path[1]); }
        }
      }
      res.end(JSON.stringify(result));
    } catch (error) {
      res.writeHead(error.code === "ROOM_CLOSED" ? 410 : 400);
      res.end(JSON.stringify({ error: error.message, code: error.code, field: error.field }));
    }
  };
  const server = tls ? https.createServer(tls, handle) : http.createServer(handle);
  server.requestTimeout = 10000;
  await new Promise((resolve, reject) => { server.once("error", reject); server.listen(port, bind, resolve); });
  const timer = setInterval(sweep, Math.min(ownerTimeout, 30000)); timer.unref();
  return { server, rooms, sweep, origin, close() { clearInterval(timer); rooms.clear(); server.closeAllConnections(); server.close(); } };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const cert = process.env.TOGETHER_TLS_CERT, key = process.env.TOGETHER_TLS_KEY;
  if (Boolean(cert) !== Boolean(key)) throw Error("同时设置 TOGETHER_TLS_CERT 与 TOGETHER_TLS_KEY");
  const relay = await serveRelay({ publicURL: process.env.TOGETHER_PUBLIC_URL,
    bind: process.env.TOGETHER_BIND || "127.0.0.1", port: Number(process.env.TOGETHER_PORT) || 8787,
    tls: cert ? { cert: await readFile(cert), key: await readFile(key) } : undefined });
  console.log(JSON.stringify({ service: "together-relay", publicURL: relay.origin, listening: relay.server.address() }));
  for (const signal of ["SIGTERM", "SIGINT"]) process.once(signal, () => { relay.close(); process.exit(0); });
}
