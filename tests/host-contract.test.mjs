import test from "node:test";
import assert from "node:assert/strict";
import vm from "node:vm";
import http from "node:http";
import { once } from "node:events";
import { createRequire } from "node:module";
import { createHost } from "../host/index.mjs";
import { scriptFor } from "../host/script.mjs";
const require = createRequire(import.meta.url);
const { AffinityMCP } = require("../host/affinity-mcp.cjs");

test("remote address is rejected before any connection", () => {
  for (const url of [
    "https://127.0.0.1:6767/sse",
    "http://192.0.2.1/sse",
    "http://example.com/sse",
  ])
    assert.throws(() => createHost({ url }), /本机/);
});
test("network-facing fields reject scripts and invalid expected values without contacting host", async () => {
  const host = createHost();
  const base = {
    documentId: "doc",
    layerId: "layer",
    changes: { name: "New" },
    expected: { name: "Old" },
  };
  await assert.rejects(host.apply({ ...base, script: "process.exit()" }), {
    code: "INVALID_REQUEST",
  });
  await assert.rejects(
    host.apply({ ...base, changes: { script: "process.exit()" } }),
    { code: "INVALID_CHANGE" },
  );
  await assert.rejects(
    host.apply({ ...base, changes: { x: Infinity }, expected: { x: 0 } }),
    { code: "INVALID_CHANGE" },
  );
  await assert.rejects(host.apply({ ...base, expected: {} }), {
    code: "EXPECTED_REQUIRED",
  });
  await assert.rejects(
    host.apply({ ...base, expected: { name: "Old", unknown: 0 } }),
    { code: "INVALID_EXPECTED" },
  );
  await assert.rejects(host.snapshot({ preview: "false" }), {
    code: "INVALID_REQUEST",
  });
  host.close();
  await assert.rejects(host.snapshot(), { code: "HOST_CLOSED" });
});
test("JSON interpolation never turns a supplied string into executable source", () => {
  let output;
  const context = {
    require(name) {
      if (name === "/document.js") return { Document: { current: null } };
      if (name === "/geometry.js") return { Transform: {} };
      throw Error("Unexpected require");
    },
    console: {
      log(value) {
        output = value;
      },
    },
  };
  vm.runInNewContext(
    scriptFor({
      action: "snapshot",
      name: '"); globalThis.compromised=true; //\n${process.exit()}',
    }),
    context,
  );
  assert.equal(context.compromised, undefined);
  assert.equal(
    JSON.parse(output.slice("AFFINITY_TOGETHER_RESULT ".length)).value
      .documentId,
    null,
  );
});
test("loopback SSE redirects cannot redirect the MCP connection", async (t) => {
  let redirected = 0;
  const target = http.createServer((req, res) => {
    redirected++;
    res.end();
  });
  target.listen(0, "127.0.0.1");
  await once(target, "listening");
  const source = http.createServer((req, res) => {
    res.writeHead(302, {
      location: `http://127.0.0.1:${target.address().port}/sse`,
    });
    res.end();
  });
  source.listen(0, "127.0.0.1");
  await once(source, "listening");
  t.after(() => {
    source.closeAllConnections();
    target.closeAllConnections();
    source.close();
    target.close();
  });
  const client = new AffinityMCP({
    url: `http://127.0.0.1:${source.address().port}/sse`,
    requestTimeout: 200,
  });
  await assert.rejects(client.connect());
  client.close();
  assert.equal(redirected, 0);
});
test("a stalled HTTP handshake times out and closes cleanly", async (t) => {
  const server = http.createServer(() => {});
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  t.after(() => {
    server.closeAllConnections();
    server.close();
  });
  const client = new AffinityMCP({
    url: `http://127.0.0.1:${server.address().port}/sse`,
    requestTimeout: 100,
  });
  await assert.rejects(client.connect());
  client.close();
  assert.equal(client.ready, false);
});
