import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import { once } from "node:events";
import { call } from "../core/room.mjs";

async function startServer(handler) {
  const server = http.createServer(handler);
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  return { origin: `http://127.0.0.1:${server.address().port}`, close() { server.closeAllConnections(); server.close(); } };
}

test("Cloudflare-style 403 HTML page is surfaced as HTTP 403 block, not swallowed", async (t) => {
  const srv = await startServer((req, res) => {
    res.writeHead(403, { "Content-Type": "text/html" });
    res.end("<!DOCTYPE html><html><body>Cloudflare Attention Required</body></html>");
  });
  t.after(() => srv.close());
  await assert.rejects(call(srv.origin, { op: "resolve", code: "abc" }, undefined), err => {
    assert.equal(err.code, "RELAY_HTTP_403");
    assert.equal(err.roomError, true);
    assert.match(err.message, /HTTP 403/);
    assert.match(err.message, /拦截页|代理/);
    assert.doesNotMatch(err.message, /^连接不到 HTTPS 房间服务/);
    return true;
  });
});

test("Room JSON error responses keep their original message", async (t) => {
  const srv = await startServer((req, res) => {
    res.writeHead(400, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ error: "令牌错误或房间已关闭", field: "invite" }));
  });
  t.after(() => srv.close());
  await assert.rejects(call(srv.origin, { op: "join" }, undefined), err => {
    assert.equal(err.message, "令牌错误或房间已关闭");
    assert.equal(err.field, "invite");
    return true;
  });
});
