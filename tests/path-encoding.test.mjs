import test from "node:test";
import assert from "node:assert/strict";
import vm from "node:vm";
import http from "node:http";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { createHost } from "../host/index.mjs";
import { scriptFor } from "../host/script.mjs";
import { asciiFilename, receiveCopy } from "../core/documents.mjs";

const MARKER = "AFFINITY_TOGETHER_RESULT ";

function isPureAscii(text) {
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code < 0x09 || (code > 0x0d && code < 0x20) || code > 0x7e) return false;
  }
  return true;
}

// Simulates an Affinity instance on a Chinese Windows host where the script bridge
// mangles any non-ASCII characters in transit (e.g. narrow-char ANSI conversion).
function makeMcpFixture({ transientMissing = 0 } = {}) {
  const loaded = [];
  const scripts = [];
  let missingLeft = transientMissing;

  function runInsideAffinity(rawScript) {
    scripts.push(rawScript);
    // Transport-level corruption of non-ASCII characters:
    const mangled = Buffer.from(rawScript, "utf8").toString("latin1");
    let logged = "";
    let requestedPath = null;
    const spread = {
      isSameNode: other => other === spread,
      getSpreadExtents: () => ({ x: 0, y: 0, width: 100, height: 100 }),
      children: { toArray: () => [] },
    };
    const doc = {
      sessionUuid: "uuid-zh-doc",
      title: "测试test",
      currentSpread: spread,
      spreads: { toArray: () => [spread] },
      selection: { items: { toArray: () => [] } },
      history: { position: 0 },
      dpi: 72,
    };
    const context = {
      require(name) {
        if (name === "/document.js") {
          return {
            Document: {
              get current() { return doc; },
              load(p) {
                requestedPath = p;
                // If the path was corrupted in transit it will not match; record anyway.
                loaded.push(p);
                return doc;
              },
            },
            PackageResourcesPolicy: { None: 0 },
          };
        }
        if (name === "/geometry.js") return { Transform: { createTranslate: (x, y) => ({ x, y }) } };
        if (name === "/commands.js") return { DocumentCommand: { createSetCurrentSpread: () => ({}) } };
        throw Error("Unexpected require: " + name);
      },
      console: { log(value) { logged = String(value); } },
    };
    vm.runInNewContext(mangled, context);
    return JSON.parse(logged.slice(logged.lastIndexOf(MARKER) + MARKER.length));
  }

  async function start() {
    let sseSocket = null;
    const server = http.createServer((req, res) => {
      if (req.method === "GET" && req.url === "/sse") {
        sseSocket = res;
        res.writeHead(200, {
          "Content-Type": "text/event-stream",
          "Cache-Control": "no-cache",
          Connection: "keep-alive",
        });
        res.write("event: endpoint\ndata: /message\n\n");
        return;
      }
      if (req.method === "POST" && req.url === "/message") {
        let body = "";
        req.setEncoding("utf8");
        req.on("data", chunk => { body += chunk; });
        req.on("end", () => {
          const msg = JSON.parse(body);
          if (msg.method === "notifications/initialized") { res.writeHead(204).end(); return; }
          let result;
          if (msg.method === "initialize") {
            result = { protocolVersion: "2025-11-25", capabilities: {}, serverInfo: { name: "mock", version: "1" } };
          } else if (msg.method === "tools/list") {
            result = { tools: [{ name: "execute_script" }] };
          } else if (msg.method === "tools/call" && msg.params.name === "read_sdk_documentation_topic") {
            result = { content: [{ type: "text", text: "preamble" }] };
          } else if (msg.method === "tools/call" && msg.params.name === "execute_script") {
            const script = msg.params.arguments.script;
            let payload;
            // Simulate transient OS/OneDrive unavailability at Affinity's layer.
            if (missingLeft > 0 && script.includes('"openDocument"') || (missingLeft > 0 && script.includes('\\u0022openDocument\\u0022'))) {
              missingLeft--;
              payload = { ok: false, code: "HOST_ERROR", error: "NO_SUCH_FILE_OR_DIRECTORY" };
            } else {
              payload = runInsideAffinity(script);
            }
            result = { content: [{ type: "text", text: MARKER + JSON.stringify(payload) }] };
          } else {
            result = {};
          }
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ jsonrpc: "2.0", id: msg.id, result }));
        });
        return;
      }
      res.writeHead(404).end();
    });
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    return {
      url: `http://127.0.0.1:${server.address().port}/sse`,
      loaded,
      scripts,
      close() {
        if (sseSocket) sseSocket.destroy();
        server.closeAllConnections();
        server.close();
      },
    };
  }
  return { start };
}

test("scriptFor emits pure ASCII even for Chinese paths, emoji and hostile strings", () => {
  const source = scriptFor({
    action: "openDocument",
    path: 'C:\\Users\\张明\\Desktop\\测试"test\\n\\u2028😀.afpackage',
  });
  assert.equal(isPureAscii(source), true, "generated script must contain only ASCII characters");
});

test("ASCII-safe filename generation handles Chinese, emoji and reserved names", () => {
  for (const title of ["测试test", "测试", "🏳️‍🌈 海报最终版.af", "CON", "", "a/b:c*d?e"]) {
    const name = asciiFilename(title);
    assert.equal(isPureAscii(name), true, `non-ASCII filename for ${title}: ${name}`);
    assert.match(name, /\.afpackage$/);
  }
  assert.notEqual(asciiFilename("测试一"), asciiFilename("测试二"));
});

test("openDocument passes exact Chinese path inside Affinity despite mangled transport bytes", async (t) => {
  const fx = await makeMcpFixture().start();
  t.after(() => fx.close());
  const host = createHost({ url: fx.url });
  t.after(() => host.close());

  const tmp = await mkdtemp(path.join(os.tmpdir(), "亲和-"));
  t.after(() => rm(tmp, { recursive: true, force: true }));
  // Write a tiny fake native file with valid magic 00ff4b41.
  const fs = await import("node:fs/promises");
  const file = path.join(tmp, "测试test.afpackage");
  await fs.writeFile(file, Buffer.concat([Buffer.from("00ff4b41", "hex"), Buffer.from("payload")]));

  const id = await host.openDocument(file, 0);
  assert.equal(id, "uuid-zh-doc");
  assert.ok(fx.loaded.includes(file), `Document.load saw wrong path: ${JSON.stringify(fx.loaded)}`);
});

test("openDocument retries transient NO_SUCH_FILE_OR_DIRECTORY and recovers", async (t) => {
  const fx = await makeMcpFixture({ transientMissing: 2 }).start();
  t.after(() => fx.close());
  const host = createHost({ url: fx.url });
  t.after(() => host.close());

  const tmp = await mkdtemp(path.join(os.tmpdir(), "Transient-"));
  t.after(() => rm(tmp, { recursive: true, force: true }));
  const fs = await import("node:fs/promises");
  const file = path.join(tmp, "测试test.afpackage");
  await fs.writeFile(file, Buffer.concat([Buffer.from("00ff4b41", "hex"), Buffer.from("payload")]));

  const id = await host.openDocument(file, 0);
  assert.equal(id, "uuid-zh-doc");
  assert.equal(fx.loaded.length, 1, "Document.load runs only after transient retries succeed");
});

test("receiveCopy downloads Chinese-titled document to an ASCII file and opens it in Affinity", async (t) => {
  const fx = await makeMcpFixture().start();
  t.after(() => fx.close());
  const inner = createHost({ url: fx.url });
  t.after(() => inner.close());

  const zhDesktop = await mkdtemp(path.join(os.tmpdir(), "中文桌面-"));
  t.after(() => rm(zhDesktop, { recursive: true, force: true }));
  const body = Buffer.concat([Buffer.from("00ff4b41", "hex"), Buffer.from("hello-chinese-doc")]);
  const crypto = await import("node:crypto");
  const sha = crypto.createHash("sha256").update(body).digest("hex");

  const relay = http.createServer((req, res) => {
    res.writeHead(200, { "Content-Type": "application/octet-stream" });
    res.end(body);
  });
  relay.listen(0, "127.0.0.1");
  await once(relay, "listening");
  t.after(() => { relay.closeAllConnections(); relay.close(); });

  const host = {
    documentDirectory: async () => zhDesktop,
    openDocument: (file, spread) => inner.openDocument(file, spread),
  };
  const endpoint = { origin: `http://127.0.0.1:${relay.address().port}`, key: "token" };
  const raw = { name: "测试test.afpackage", size: body.length, sha256: sha, spread: 0 };

  const opened = await receiveCopy(host, endpoint, raw, new AbortController().signal, () => {});
  assert.equal(opened, "uuid-zh-doc");
  const file = fx.loaded.at(-1);
  assert.ok(file.startsWith(zhDesktop + path.sep), `unexpected location: ${file}`);
  assert.equal(isPureAscii(path.basename(file)), true, `basename must be ASCII: ${path.basename(file)}`);
});
