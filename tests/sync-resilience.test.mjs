import test from "node:test";
import assert from "node:assert/strict";
import vm from "node:vm";
import { boardOf, compatible, diff } from "../core/model.mjs";
import { Session } from "../core/client.mjs";
import { scriptFor } from "../host/script.mjs";

function snapWith(layers) {
  return {
    documentId: "doc-1", title: "测试test", spreadIndex: 0, dpi: 72, revision: 1,
    bounds: { x: 0, y: 0, width: 600, height: 400 }, selected: [],
    layers: layers.map((row, i) => ({
      id: "l" + i, type: "ShapeNode", name: "L" + i, x: 10 * (i + 1), y: 20, width: 100, height: 50,
      visible: true, locked: false, supportedChanges: ["name", "visible", "x", "y"], ...row,
    })),
  };
}

function bareSession() {
  const events = [];
  const s = new Session({ snapshot: async () => snapWith([{}]), close() {} }, e => events.push(e));
  s.ended = false;
  s.local = boardOf(snapWith([{}]));
  s.remote = structuredClone(s.local);
  s.doc = "doc-1";
  s.spread = 0;
  s.title = "测试test";
  s.scheduleHost = () => {};
  s.schedulePresence = () => {};
  return { s, events };
}

test("font-substitution width/height changes do NOT pause layer sync", () => {
  const before = boardOf(snapWith([{ width: 100, height: 50 }, { width: 80, height: 30 }]));
  const after = boardOf(snapWith([{ width: 168, height: 62 }, { width: 120, height: 44 }]));
  assert.equal(compatible(before, after), true, "size drift must remain structurally compatible");
  assert.deepEqual(diff(before, after), [], "pure width/height changes must produce zero sync ops");
  const moved = structuredClone(after);
  moved.layers[0].x = 42;
  assert.deepEqual(diff(before, moved), [{ index: 0, before: { x: before.layers[0].x }, after: { x: 42 } }]);
});

test("true structure changes carry STRUCTURE_MISMATCH code and resume re-anchors without writing to host", async () => {
  // Structure changed: one layer added locally, server already has the same structure.
  const initial = boardOf(snapWith([{}, {}]));
  const expandedSnap = snapWith([{}, {}, { x: 99 }]);
  const expandedBoard = boardOf(expandedSnap);
  assert.throws(() => diff(initial, expandedBoard), err => err.code === "STRUCTURE_MISMATCH");

  const { s, events } = bareSession();
  s.local = initial;
  s.remote = structuredClone(initial);
  s.paused = "图层结构已改变";
  const applyCalls = [];
  s.host = {
    snapshot: async () => structuredClone(expandedSnap),
    apply: async (...args) => { applyCalls.push(args); throw Error("must not write stale ops during re-baseline"); },
  };
  const requested = [];
  s.request = async data => {
    requested.push(data);
    if (data.rev === -1) return { rev: 7, feedSeq: s.feedSeq, board: structuredClone(expandedBoard), peers: [], entries: [] };
    return { rev: 7, feedSeq: s.feedSeq, peers: [] };
  };
  await s.resume();
  assert.equal(s.paused, "");
  assert.equal(applyCalls.length, 0, "re-baseline must not write stale ops into Affinity");
  assert.ok(events.some(e => e.type === "resumed"), "must emit resumed event");
  assert.ok(requested.some(d => d.rev === -1), "must fetch full server board with rev:-1");
});

test("chat and comment messages keep working while layer sync is paused", async () => {
  const { s, events } = bareSession();
  s.paused = "图层同步已暂停";
  s.selection = [0];
  s.cursor = { x: 0.5, y: 0.5 };
  const sent = [];
  s.request = async data => {
    sent.push(data);
    if (data.op === "say") {
      return {
        rev: s.rev, feedSeq: s.feedSeq + 1, peers: [],
        feed: [{ id: s.feedSeq + 1, kind: data.kind, body: data.text, index: data.index, at: data.at, name: "我", time: Date.now() }],
        entries: data.kind === "chat" ? undefined : [{ id: s.feedSeq + 1, rootId: s.feedSeq + 1, kind: "comment", body: data.text, index: data.index, at: data.at, name: "我", time: Date.now(), replyCount: 0, reactions: [] }],
      };
    }
    return { rev: s.rev, feedSeq: s.feedSeq, peers: [] };
  };
  await s.say("chat", "工程不动先聊聊天");
  await s.say("comment", "这里的注释", undefined, { x: 0.4, y: 0.4 }, "req-1");
  assert.equal(sent.length, 2);
  assert.equal(sent[0].kind, "chat");
  assert.equal(sent[1].kind, "comment");
  assert.equal(s.paused, "图层同步已暂停", "chat must not clear or alter pause state");
  assert.ok(events.some(e => e.type === "state" && e.feed.some(f => f.body === "工程不动先聊聊天")));
});

test("listFonts script returns sorted unique family names in pure ASCII source", () => {
  const source = scriptFor({ action: "listFonts" });
  assert.ok(!/[^\x09\x0a\x0d\x20-\x7e]/.test(source), "script source must be ASCII");
  let output = "";
  vm.runInNewContext(source, {
    require(name) {
      if (name === "/fonts.js") return { FontFamily: { all: [{ name: "Times New Roman" }, { name: "思源黑体" }, { name: "Times New Roman" }] } };
      if (name === "/document.js") return { Document: { current: null } };
      if (name === "/geometry.js") return { Transform: {} };
      throw Error("Unexpected require: " + name);
    },
    console: { log(v) { output = String(v); } },
  });
  const line = output.trim().split("\n").pop();
  assert.deepEqual(JSON.parse(line.slice("AFFINITY_TOGETHER_RESULT ".length)), { ok: true, value: ["Times New Roman", "思源黑体"] });
});
