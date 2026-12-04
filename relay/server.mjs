// A single-process, in-memory HTTPS relay. No client listens for inbound traffic.
import http from "node:http";
import https from "node:https";
import { readFile } from "node:fs/promises";
import { randomBytes } from "node:crypto";
import { pathToFileURL } from "node:url";
import { createRoom, relayURL } from "../core/room.mjs";

import { validateBoard } from "./board.mjs";

const secret = size => randomBytes(size).toString("base64url");
const failure = (message, code, field) => Object.assign(Error(message), { code, field });

export async function serveRelay({ publicURL, bind = "127.0.0.1", port = 0, tls,
  ownerTimeout = 120000, maxRooms = 100, now = Date.now } = {}) {
  const origin = relayURL(publicURL), prefix = new URL(origin).pathname.replace(/\/$/, "");
  const rooms = new Map();
  const ended = () => failure("房主已结束房间，或房间已过期。请索取新令牌", "ROOM_CLOSED", "invite");
  function sweep() {
    for (const [id, room] of rooms) if (now() - room.seen > ownerTimeout) rooms.delete(id);
  }
  const handle = async (req, res) => {
    res.setHeader("Content-Type", "application/json;charset=utf-8");
    res.setHeader("Cache-Control", "no-store");
    try {
      sweep();
      if (req.method === "GET" && req.url === prefix + "/health") {
        res.end(JSON.stringify({ service: "together-relay", protocolVersion: 1 })); return;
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
      const auth = req.headers.authorization?.replace(/^Bearer /, "");
      let result;
      if (req.url === prefix + "/together/v1" && body.op === "create") {
        if (rooms.size >= maxRooms) throw Error("中继房间已满，请稍后再试");
        const room = createRoom(validateBoard(body.board));
        const id = secret(18), ownerKey = secret(24);
        rooms.set(id, { ...room, ownerKey, seen: now(), ownerSession: null });
        result = { token: "AT2." + Buffer.from(JSON.stringify({ origin, room: id, key: room.roomKey })).toString("base64url"), ownerKey };
      } else {
        const path = req.url?.slice(prefix.length).match(/^\/rooms\/([\w-]{24})\/together\/v1$/);
        if (!req.url?.startsWith(prefix + "/") || !path) throw Error("请求路径无效");
        const room = rooms.get(path[1]);
        if (!room) throw ended();
        if (body.op === "destroy") {
          if (auth !== room.ownerKey) throw Error("仅房主可以结束房间");
          rooms.delete(path[1]); result = { ok: true };
        } else {
          if (body.ownerKey !== undefined && (body.op !== "join" || body.ownerKey !== room.ownerKey || room.ownerSession))
            throw Error("房主凭据无效");
          result = room.handle(body, auth);
          if (body.op === "join" && body.ownerKey === room.ownerKey) room.ownerSession = result.key;
          if (auth === room.ownerSession || (body.op === "join" && body.ownerKey === room.ownerKey)) room.seen = now();
          if (body.op === "leave" && auth === room.ownerSession) rooms.delete(path[1]);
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
