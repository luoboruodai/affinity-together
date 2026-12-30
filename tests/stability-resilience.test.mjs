import test from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { Session } from "../core/client.mjs";
import { call } from "../core/room.mjs";

function makeSession() {
  const emitted = [];
  const s = new Session({ snapshot: async () => { throw Error("offline"); } }, e => emitted.push(e));
  s.publish = () => {};
  s.paused = "";
  s.status = "";
  s.ended = false;
  s.emit = e => { if (e.type === "state") emitted.push(e); };
  return { s, emitted };
}

test("network unreachable errors are tagged transient while keeping original Chinese message", async () => {
  await assert.rejects(call("http://127.0.0.1:1", { op: "ping" }, undefined, { timeout: 200 }), err => {
    assert.equal(err.code, "NETWORK_UNREACHABLE");
    assert.equal(err.transient, true);
    assert.match(err.message, /连接不到房主|HTTPS/);
    return true;
  });
});

test("brief presence network hiccups do not flash warning status; sustained outage does", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { s, emitted } = makeSession();
  let mode = "fail";
  s.request = async () => {
    if (mode === "fail") throw Object.assign(Error("连接不到 HTTPS 房间服务。请检查网络，并确认房间仍开启"), { code: "NETWORK_UNREACHABLE", transient: true });
    if (mode === "closed") throw Object.assign(Error("房间已关闭"), { code: "ROOM_CLOSED" });
    return { rev: 1, clock: 1, peers: [] };
  };
  s.schedulePresence();
  // First two transient failures: no warning status shown.
  for (let i = 0; i < 2; i++) {
    t.mock.timers.tick(100);
    await new Promise(r => setImmediate(r));
  }
  assert.equal(s.status, "", "1-2 brief failures must not surface warning status");
  // Third consecutive failure: real outage, show status.
  t.mock.timers.tick(100);
  await new Promise(r => setImmediate(r));
  assert.match(s.status, /连接不到 HTTPS 房间服务/);
  assert.equal(s.roomClosed, undefined);
  // Recovery clears immediately.
  mode = "ok";
  t.mock.timers.tick(100);
  await new Promise(r => setImmediate(r));
  assert.equal(s.status, "");
  // ROOM_CLOSED shows immediately on first occurrence.
  mode = "closed";
  t.mock.timers.tick(100);
  await new Promise(r => setImmediate(r));
  assert.equal(s.roomClosed, true);
  s.ended = true;
});

test("brief host step network timeouts do not permanently pause layer sync", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { s } = makeSession();
  let failMode = true;
  s.step = async () => {
    if (failMode) throw Object.assign(Error("连接不到房主"), { code: "NETWORK_UNREACHABLE", transient: true });
  };
  s.scheduleHost();
  for (let i = 0; i < 4; i++) {
    t.mock.timers.tick(600);
    await new Promise(r => setImmediate(r));
  }
  assert.equal(s.paused, "", "4 brief network timeouts must not pause sync");
  // Recovery resets counter
  failMode = false;
  t.mock.timers.tick(600);
  await new Promise(r => setImmediate(r));
  assert.equal(s.hostFailures, 0);
  // Real structural error still pauses immediately
  s.step = async () => { throw Error("图层结构已改变"); };
  t.mock.timers.tick(600);
  await new Promise(r => setImmediate(r));
  assert.equal(s.paused, "图层结构已改变");
  s.ended = true;
});

test("main.mjs stays alive on idle input and exits 0 on stdin close", async (t) => {
  const { createInterface } = await import("node:readline");
  const nodeBin = "/Users/user/Applications/Affinity Together Hotbox.app/Contents/Helpers/node";
  const proc = spawn(nodeBin, ["core/main.mjs"], {
    cwd: fileURLToPath(new URL("..", import.meta.url)),
    stdio: ["pipe", "pipe", "pipe"],
  });
  t.after(() => { if (proc.exitCode === null) proc.kill("SIGKILL"); });
  const rl = createInterface({ input: proc.stdout });
  const queue = [];
  const waiters = [];
  rl.on("line", line => {
    try {
      const msg = JSON.parse(line);
      const w = waiters.shift();
      if (w) w(msg); else queue.push(msg);
    } catch {}
  });
  const nextMessage = (predicate) => {
    const idx = queue.findIndex(predicate);
    if (idx >= 0) return Promise.resolve(queue.splice(idx, 1)[0]);
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(Error("timed out waiting for helper message")), 8000);
      waiters.push(msg => {
        clearTimeout(timer);
        if (predicate(msg)) resolve(msg); else { queue.push(msg); resolve(nextMessage(predicate)); }
      });
    });
  };
  const ready = await nextMessage(m => m.type === "ready");
  assert.ok(ready, "helper must report ready");
  proc.stdin.write(JSON.stringify({ op: "say", kind: "chat", text: "hi" }) + "\n");
  const err = await nextMessage(m => m.type === "error");
  assert.match(err.message, /请先加入房间/);
  assert.equal(proc.exitCode, null, "helper must still be running");
  proc.stdin.end();
  const [code] = await Promise.race([
    once(proc, "close"),
    new Promise((_, reject) => setTimeout(() => { proc.kill("SIGKILL"); reject(Error("close timeout")); }, 8000)),
  ]);
  assert.equal(code, 0);
});
