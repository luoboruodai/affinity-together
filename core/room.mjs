import http from "node:http";
import { networkInterfaces } from "node:os";
import { signature } from "./model.mjs";

import { roomState, roomSecret, inviteError } from "./room-state.mjs";

export function decodeInvite(value) {
  if (
    typeof value !== "string" ||
    !/^AT[12]\./.test(value) ||
    value.length > 2048
  )
    throw inviteError("房间令牌无效");
  let origin, key, presenceOnly, room;
  try {
    ({ origin, key, presenceOnly, room } = JSON.parse(
      Buffer.from(value.slice(4), "base64url"),
    ));
    const u = new URL(origin);
    if (
      !["https:", "http:"].includes(u.protocol) ||
      (value.startsWith("AT1.") ? u.origin !== origin :
        u.protocol !== "https:" || u.search || u.hash || !/^[\w-]{24}$/.test(room) || origin !== u.origin + u.pathname.replace(/\/$/, "")) ||
      u.username ||
      u.password ||
      !/^[\w-]{32}$/.test(key)
    )
      throw Error();
  } catch {
    throw inviteError("房间令牌无效");
  }
  if (presenceOnly === true)
    throw inviteError("这是旧版仅光标房间的令牌，请房主在新版 Together 中创建协作房间并分享新令牌");
  return value.startsWith("AT2.")
    ? { origin: origin + "/rooms/" + room, key, transport: "relay", relayURL: origin }
    : { origin, key };
}
export function createRoom(board, { roomKey = roomSecret(), allowAnyBaseline = false } = {}) {
  return roomState(board, { roomKey, base: signature(board), currentSignature: signature, allowAnyBaseline });
}

export async function serve(board, { address, port = 0, bind = "0.0.0.0", allowAnyBaseline = false } = {}) {
  const { handle, roomKey } = createRoom(board, { allowAnyBaseline });
  const server = http.createServer(async (req, res) => {
    res.setHeader("Content-Type", "application/json;charset=utf-8");
    res.setHeader("Cache-Control", "no-store");
    try {
      if (
        req.method !== "POST" ||
        req.url !== "/together/v1" ||
        req.headers.origin ||
        req.headers["content-type"] !== "application/json"
      )
        throw Error("请求无效");
      const chunks = [];
      let size = 0;
      for await (const chunk of req) {
        size += chunk.length;
        if (size > 256000) throw Error("请求过大");
        chunks.push(chunk);
      }
      const result = handle(
        JSON.parse(Buffer.concat(chunks).toString()),
        req.headers.authorization?.replace(/^Bearer /, ""),
      );
      res.end(JSON.stringify(result));
    } catch (e) {
      res.writeHead(400);
      res.end(JSON.stringify({ error: e.message, ...(e.field !== undefined ? { field: e.field } : {}), ...(e.code !== undefined ? { code: e.code } : {}) }));
    }
  });
  server.requestTimeout = 8000;
  await new Promise((ok, fail) => {
    server.once("error", fail);
    server.listen(port, bind, ok);
  });
  try {
    const interfaces = networkInterfaces();
    const addresses = Object.entries(interfaces).flatMap(([name, entries]) =>
      entries
        .filter(
          (a) => a.family === "IPv4" && !a.internal && a.address !== "0.0.0.0",
        )
        .map((a) => ({ name, ip: a.address })),
    );
    const ip =
      addresses.find((a) => a.name === "en0")?.ip ??
      addresses[0]?.ip ??
      "127.0.0.1";
    const p = server.address().port;
    const endpoint = new URL(address || "http://" + ip + ":" + p);
    if (!endpoint.port && address && !address.includes("://"))
      throw Error("服务地址无效");
    const tokenFor = (origin) =>
      "AT1." +
      Buffer.from(JSON.stringify({ origin, key: roomKey })).toString("base64url");
    const token = tokenFor(endpoint.origin);
    decodeInvite(token);
    const alternatives = address
      ? []
      : addresses
          .filter((a) => a.ip !== ip)
          .map((a) => ({
            name: a.name,
            token: tokenFor("http://" + a.ip + ":" + p),
          }));
    return {
      token,
      alternatives,
      local: { origin: "http://127.0.0.1:" + p, key: roomKey },
      close() {
        server.closeAllConnections();
        server.close();
      },
    };
  } catch (e) {
    server.close();
    throw e;
  }
}
export function relayURL(value) {
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.username || url.password || url.search || url.hash)
      throw Error();
    return url.origin + url.pathname.replace(/\/$/, "");
  } catch {
    throw Object.assign(Error("此版本的 HTTPS 房间服务配置无效，请更新 Together 后重试"), { field: "relayURL" });
  }
}

export async function call(origin, data, key, { signal, timeout = 4500 } = {}) {
  let res;
  try {
    res = await fetch(origin + "/together/v1", {
      method: "POST", redirect: "error",
      signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(timeout)]) : AbortSignal.timeout(timeout),
      headers: {
        "Content-Type": "application/json",
        ...(key ? { Authorization: "Bearer " + key } : {}),
      },
      body: JSON.stringify(data),
    });
    const text = await res.text();
    let body = null;
    try { body = JSON.parse(text); } catch {}
    if (!res.ok || !body || body.error) {
      const status = res.status;
      const blockedPage = !body && (status === 403 || status === 503 || status === 502 || status === 429);
      const message = blockedPage
        ? `房间服务返回 HTTP ${status} 拦截页：当前网络直连被拒（若开了代理，请确认已开启代理后重启 Together）`
        : (body && typeof body.error === "string" && body.error) || `房间请求失败（HTTP ${status}）`;
      throw Object.assign(new Error(message), {
        field: body && body.field,
        code: (body && body.code) || (blockedPage ? `RELAY_HTTP_${status}` : undefined),
        roomError: true,
      });
    }
    return body;
  } catch (error) {
    if (signal?.aborted) throw signal.reason;
    if (error.roomError) throw error;
    throw Object.assign(Error(origin.startsWith("https:")
      ? "连接不到 HTTPS 房间服务。请检查网络，并确认房间仍开启"
      : "连接不到房主。请确认房间仍开启，且两端在同一网络或 VPN"),
      { code: "NETWORK_UNREACHABLE", transient: true });
  }
}
