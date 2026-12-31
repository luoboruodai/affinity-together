import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, writeFileSync, mkdtempSync, cpSync, rmSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL, fileURLToPath } from "node:url";
import { roomState } from "../core/room-state.mjs";
import { Session } from "../core/client.mjs";

const BASE5 = ["👍", "❤️", "🎉", "👀", "✅"];
const COMMON32 = [
  "😀", "😃", "😂", "😊", "😍", "🤔", "😭", "😅",
  "🙌", "👏", "🙏", "💪", "🔥", "✨", "💯", "🚀",
  "🎊", "💡", "🎨", "👌", "🤝", "💕", "😎", "🥳",
  "😢", "😱", "🤯", "🍀", "⭐", "🌈", "☕", "🍻",
];
const catalog = JSON.parse(readFileSync(new URL("../core/emoji-catalog.json", import.meta.url), "utf8"));
const allCatalogEmojis = [...new Set(catalog.flatMap(cat => cat.items.map(([emoji]) => emoji)))];

function makeRoom() {
  const board = { layers: [], bounds: { x: 0, y: 0, width: 100, height: 100 } };
  const room = roomState(board, {
    roomKey: "test-room-secret",
    base: "base-sig",
    currentSignature: () => "base-sig",
  });
  const join = (name) => {
    const r = room.handle({ op: "join", invite: "test-room-secret", name, baseline: "base-sig" });
    return { id: r.id, key: r.key };
  };
  return { room, join };
}

function makeSession(room, key, { wrapRequest } = {}) {
  const s = new Session({ close() {} }, () => {});
  s.key = key;
  s.publish = () => {};
  const seen = [];
  s.request = async (data) => {
    seen.push(structuredClone(data));
    if (wrapRequest) return wrapRequest(data, () => room.handle(data, key));
    return room.handle(data, key);
  };
  s.entriesSnapshot = () => room.read({ rev: -1, feedSeq: -1 }, key).entries;
  s.seenPackets = seen;
  return s;
}

test("emoji catalog exposes 355 unique emojis and room-state aggregates/toggles all of them", () => {
  assert.equal(allCatalogEmojis.length, 355);
  const { room, join } = makeRoom();
  const a = join("A"), b = join("B");
  const root = room.handle({ op: "say", kind: "chat", text: "Root", requestId: "root" }, a.key)
    .entries.find(e => e.kind === "chat");
  const all = [...new Set([...BASE5, ...allCatalogEmojis])];
  assert.equal(all.length, 355);

  for (let i = 0; i < all.length; i++) {
    room.handle({ op: "say", kind: "reaction", text: all[i], target: root.id, requestId: `react-${i}` }, a.key);
  }
  let entryA = room.read({ rev: -1, feedSeq: -1 }, a.key).entries.find(e => e.id === root.id);
  assert.equal(entryA.reactions.length, 355);
  for (const emoji of all) {
    assert.deepEqual(entryA.reactions.find(r => r.emoji === emoji), { emoji, count: 1, mine: true });
  }
  assert.equal(entryA.reactions.some(r => BASE5.includes(r.emoji) === false && r.emoji.length > 32), false);

  // Second author on selected catalog emojis, then first author toggles own off.
  const sample = ["🚀", "🔥", "👩‍💻", "🥳", "🍀", "✅"];
  for (const emoji of sample)
    room.handle({ op: "say", kind: "reaction", text: emoji, target: root.id }, b.key);
  for (const emoji of all)
    room.handle({ op: "say", kind: "reaction", text: emoji, target: root.id }, a.key);

  const entryB = room.read({ rev: -1, feedSeq: -1 }, b.key).entries.find(e => e.id === root.id);
  assert.equal(entryB.reactions.length, sample.length);
  assert.ok(entryB.reactions.every(r => r.mine === true && r.count === 1));
  const refreshedA = room.read({ rev: -1, feedSeq: -1 }, a.key).entries.find(e => e.id === root.id);
  assert.equal(refreshedA.reactions.length, sample.length);
  assert.ok(refreshedA.reactions.every(r => r.mine === false && r.count === 1));
});

test("non-targeted extended reactions still emit canvas reaction marks", () => {
  const { room, join } = makeRoom();
  const a = join("A");
  const st = room.handle({ op: "say", kind: "reaction", text: "🚀", index: 0 }, a.key);
  const mark = st.feed.find(e => e.kind === "reaction");
  assert.equal(mark.body, "🚀");
  assert.equal(mark.target, null);
});

test("server rejects plain Chinese/English text, overlong text, HTML/script and non-catalog strings without side effects", () => {
  const { room, join } = makeRoom();
  const a = join("A");
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, a.key).entries.find(e => e.kind === "chat");
  const bad = [
    "好", "好看", "这是一个普通中文句子，绝对不是表情", "nice", "ok", "not allowed", "LGTM",
    "👍🔥", "🔥🔥🔥", "❤", "<script>alert(1)</script>", "<img src=x onerror=alert(1)>",
    "<b>👍</b>", "\"><svg onload=alert(1)>", "javascript:alert(1)", "😀".repeat(20),
    "a".repeat(600), "x".repeat(601), "1", "#", "*", "", "   ", null, 123, ["👍"], { emoji: "👍" },
  ];
  for (const text of bad) {
    assert.throws(
      () => room.handle({ op: "say", kind: "reaction", text, target: root.id }, a.key),
      /消息无效/,
      `should reject reaction text: ${JSON.stringify(text)}`,
    );
  }
  const after = room.read({ rev: -1, feedSeq: -1 }, a.key);
  const rootAfter = after.entries.find(e => e.id === root.id);
  assert.equal(after.entries.length, 1);
  assert.deepEqual(rootAfter.reactions, []);
  assert.equal(after.feed.filter(e => e.kind === "reaction").length, 0);

  // Normal long chat text (up to 600) is still allowed for kind:chat, unaffected by reaction cap.
  room.handle({ op: "say", kind: "chat", text: "正".repeat(600) }, a.key);
});

test("client does NOT downgrade non-emoji invalid reaction text into chat messages", async () => {
  const { room, join } = makeRoom();
  const a = join("A");
  const s = makeSession(room, a.key);
  await s.say("chat", "Root");
  const root = s.entries.at(-1);
  for (const text of ["not allowed", "你好世界", "<script>alert(1)</script>", "nice", "x".repeat(601), "🚀🔥"]) {
    await assert.rejects(s.say("reaction", text, root.id, undefined, "bad-req"), /消息无效/);
  }
  assert.equal(s.entries.length, 1);
  assert.equal(s.entries.filter(e => e.kind === "chat" || e.kind === "reply").length, 1);
  assert.deepEqual(s.entriesSnapshot().find(e => e.id === root.id).reactions, []);
});

test("missing file, broken JSON syntax and empty catalog all fall back to 5 base + 32 common without crashing module load", async t => {
  const roomStateSrc = readFileSync(new URL("../core/room-state.mjs", import.meta.url), "utf8");
  assert.equal(roomStateSrc.includes("node:fs"), false);
  assert.equal(roomStateSrc.includes('await import("./emoji-catalog.json", { with: { type: "json" } })'), true);

  const cases = [
    { label: "missing file", content: null },
    { label: "invalid JSON syntax", content: '[{"id":"smileys", broken::: ' },
    { label: "truncated JSON", content: '[{"id":"smileys","items":[["😀","grin' },
    { label: "empty catalog array", content: "[]" },
    { label: "non-array catalog object", content: '{"invalid":true}' },
  ];
  await Promise.all(cases.map(async ({ label, content }) => {
    const dir = mkdtempSync(join(tmpdir(), "together-emoji-fallback-"));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    const srcDir = fileURLToPath(new URL("../core/", import.meta.url));
    cpSync(join(srcDir, "room-state.mjs"), join(dir, "room-state.mjs"));
    cpSync(join(srcDir, "operations.mjs"), join(dir, "operations.mjs"));
    writeFileSync(join(dir, "package.json"), '{"type":"module"}');
    if (content !== null) writeFileSync(join(dir, "emoji-catalog.json"), content);
    const mod = await import(pathToFileURL(join(dir, "room-state.mjs")).href);
    assert.equal(mod.isValidReactionEmoji("🦄"), false, `${label}: non-fallback emoji rejected`);
    const room = mod.roomState({ layers: [] }, { roomKey: "k", base: "b", currentSignature: () => "b" });
    const m = room.handle({ op: "join", invite: "k", name: "A", baseline: "b" });
    const root = room.handle({ op: "say", kind: "chat", text: "hi" }, m.key).entries.find(e => e.kind === "chat");

    const expected = [...BASE5, ...COMMON32];
    assert.equal(new Set(expected).size, 37);
    for (const emoji of expected) {
      room.handle({ op: "say", kind: "reaction", text: emoji, target: root.id }, m.key);
    }
    const entry = room.read({ rev: -1, feedSeq: -1 }, m.key).entries.find(e => e.id === root.id);
    assert.equal(entry.reactions.length, 37, label);
    assert.throws(() => room.handle({ op: "say", kind: "reaction", text: "🦄", target: root.id }, m.key), /消息无效/, label);
  }));
});

function legacyWhitelistWrap(rejected) {
  return (data, next) => {
    if (data.op === "say" && data.kind === "reaction" && !BASE5.includes(String(data.text ?? "").trim())) {
      rejected.push(structuredClone(data));
      throw Error("消息无效：请使用1至600字及支持的表情");
    }
    return next();
  };
}

test("legacy server 消息无效 rejection falls back to contextual reply with fresh requestId", async () => {
  const { room, join } = makeRoom();
  const a = join("A"), b = join("B");
  const rejected = [];
  const s = makeSession(room, a.key, { wrapRequest: legacyWhitelistWrap(rejected) });
  const root = room.handle({ op: "say", kind: "chat", text: "讨论主题" }, b.key).entries.find(e => e.kind === "chat");
  const child = room.handle({ op: "say", kind: "reply", text: "已有回复", target: root.id }, b.key).entries.filter(e => e.kind === "reply").at(-1);
  s.accept(await s.request({ op: "sync" }));

  await s.say("reaction", "🚀", root.id, undefined, "req-rocket-original");
  assert.equal(rejected.length, 1);
  assert.equal(rejected[0].kind, "reaction");
  assert.equal(rejected[0].requestId, "req-rocket-original");
  const fallbackPacket = s.seenPackets.at(-1);
  assert.equal(fallbackPacket.kind, "chat");
  assert.equal(fallbackPacket.text, "🚀");
  assert.equal(fallbackPacket.target, root.id);
  assert.equal(typeof fallbackPacket.requestId, "string");
  assert.ok(fallbackPacket.requestId.length > 0 && fallbackPacket.requestId.length <= 80);
  assert.notEqual(fallbackPacket.requestId, "req-rocket-original");
  assert.equal(s.unsent?.has("req-rocket-original") ?? false, false);

  // Reply-targeted reaction points back into the root thread with reply context.
  await s.say("reaction", "🎨", child.id, undefined, "req-palette");
  // Untargeted extended reaction falls back to a normal chat message.
  await s.say("reaction", "🔥");

  const serverEntries = s.entriesSnapshot();
  const rocket = serverEntries.find(e => e.kind === "reply" && e.body === "🚀");
  const palette = serverEntries.find(e => e.kind === "reply" && e.body === "🎨");
  const fire = serverEntries.find(e => e.kind === "chat" && e.body === "🔥");
  assert.ok(rocket && rocket.rootId === root.id);
  assert.ok(palette && palette.rootId === root.id && palette.replyTo === child.id);
  assert.ok(fire);
  // None of the non-5 reactions produced native aggregates on the legacy server.
  assert.deepEqual(serverEntries.find(e => e.id === root.id).reactions, []);
});

test("base 5 reactions keep native toggle aggregation and never fall back to chat", async () => {
  const { room, join } = makeRoom();
  const a = join("A");
  const s = makeSession(room, a.key);
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, a.key).entries.find(e => e.kind === "chat");

  for (const emoji of BASE5) {
    await s.say("reaction", emoji, root.id, undefined, `base-add-${emoji}`);
    await s.say("reaction", emoji, root.id, undefined, `base-remove-${emoji}`);
  }
  assert.deepEqual(s.entriesSnapshot().find(e => e.id === root.id).reactions, []);
  assert.equal(s.entriesSnapshot().filter(e => e.kind === "chat" || e.kind === "reply").length, 1);
  assert.equal(s.seenPackets.filter(p => p.kind === "reaction").length, 10);
  assert.equal(s.seenPackets.some(p => p.kind === "chat" && p.text !== "Root"), false);

  // Even if a broken server rejected a base emoji with 消息无效, do not convert base toggle into chat.
  const strictSession = makeSession(room, a.key, {
    wrapRequest: (data) => {
      if (data.kind === "reaction") throw Error("消息无效：请使用1至600字及支持的表情");
      return room.handle(data, a.key);
    },
  });
  await assert.rejects(strictSession.say("reaction", "👍", root.id), /消息无效/);
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "👍").length, 0);
});

test("fallback retry after transient failure or lost response never double-delivers", async () => {
  const { room, join } = makeRoom();
  const a = join("A"), b = join("B");
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, b.key).entries.find(e => e.kind === "chat");
  const rejected = [];

  // Case 1: transient network failure BEFORE server stored fallback chat.
  let failBeforeStore = 1;
  const s1 = makeSession(room, a.key, {
    wrapRequest: (data, next) => legacyWhitelistWrap(rejected)(data, () => {
      if (data.kind === "chat" && data.text === "🚀" && failBeforeStore-- > 0)
        throw Error("连接不到房主。请确认房间仍开启，且两端在同一网络或 VPN");
      return next();
    }),
  });
  await assert.rejects(s1.say("reaction", "🚀", root.id, undefined, "req-transient-1"), /连接不到房主/);
  const pendingFallback = s1.unsent?.get("req-transient-1");
  assert.ok(pendingFallback);
  assert.equal(pendingFallback.kind, "chat");
  assert.notEqual(pendingFallback.requestId, "req-transient-1");
  const stableFallbackId = pendingFallback.requestId;
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "🚀").length, 0);

  await s1.say("reaction", "🚀", root.id, undefined, "req-transient-1");
  assert.equal(s1.seenPackets.at(-1).requestId, stableFallbackId);
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "🚀").length, 1);
  assert.equal(s1.unsent?.has("req-transient-1") ?? false, false);

  // Case 2: response lost AFTER server stored fallback chat; manual retry reuses fallback requestId.
  let failAfterStore = 1;
  const s2 = makeSession(room, a.key, {
    wrapRequest: (data, next) => legacyWhitelistWrap(rejected)(data, () => {
      if (data.kind === "chat" && data.text === "🔥" && failAfterStore-- > 0) {
        next();
        throw Error("连接不到房主。请确认房间仍开启，且两端在同一网络或 VPN");
      }
      return next();
    }),
  });
  await assert.rejects(s2.say("reaction", "🔥", root.id, undefined, "req-lost-1"), /连接不到房主/);
  const lostFallbackId = s2.unsent.get("req-lost-1").requestId;
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "🔥").length, 1);

  await s2.say("reaction", "🔥", root.id, undefined, "req-lost-1");
  assert.equal(s2.seenPackets.at(-1).requestId, lostFallbackId);
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "🔥").length, 1);
  assert.equal(s2.entriesSnapshot().filter(e => e.body === "🔥").length, 1);
});

test("catalog emojis work through Session.say on upgraded server without triggering chat fallback", async () => {
  const { room, join } = makeRoom();
  const a = join("A"), b = join("B");
  const s = makeSession(room, a.key);
  await s.say("chat", "Root");
  const root = s.entries.at(-1);
  const subset = [...new Set(allCatalogEmojis.slice(0, 25).concat(["👩‍💻", "🚀", "🎨", "🔥"]))];
  for (const emoji of subset) {
    await s.say("reaction", emoji, root.id, undefined, `new-server-${emoji}`);
  }
  const serverEntry = room.read({ rev: -1, feedSeq: -1 }, b.key).entries.find(e => e.id === root.id);
  assert.equal(serverEntry.reactions.length, subset.length);
  assert.ok(serverEntry.reactions.every(r => r.count === 1 && r.mine === false));
  assert.equal(s.entriesSnapshot().filter(e => e.kind === "reply").length, 0);
  assert.ok(s.seenPackets.filter(p => p.kind === "reaction").every(p => typeof p.text === "string"));
});

test("concurrent and post-success retries with same requestId produce idempotent deterministic fallback", async () => {
  const { room, join } = makeRoom();
  const a = join("A"), b = join("B");
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, b.key).entries.find(e => e.kind === "chat");
  const rejected = [];
  let inFlightChat = 0, maxConcurrentChat = 0, chatAttempts = 0;
  const s = makeSession(room, a.key, {
    wrapRequest: (data, next) => legacyWhitelistWrap(rejected)(data, async () => {
      if (data.kind === "chat") {
        chatAttempts++;
        inFlightChat++;
        maxConcurrentChat = Math.max(maxConcurrentChat, inFlightChat);
        await new Promise(r => setTimeout(r, 25));
        inFlightChat--;
      }
      return next();
    }),
  });

  // 5 concurrent calls with same original requestId share one fallback network send.
  await Promise.all([
    s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1"),
    s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1"),
    s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1"),
    s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1"),
    s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1"),
  ]);
  assert.equal(chatAttempts, 1, "concurrent calls must share one fallback send");
  assert.equal(maxConcurrentChat, 1);
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "🚀").length, 1);

  // Post-success manual retries with the same original requestId still do not duplicate.
  const fallbackIds = s.seenPackets.filter(p => p.kind === "chat").map(p => p.requestId);
  await s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1");
  await s.say("reaction", "🚀", root.id, undefined, "req-concurrent-1");
  const afterRetries = s.seenPackets.filter(p => p.kind === "chat");
  assert.equal(afterRetries.length, 3);
  assert.ok(afterRetries.every(p => p.requestId === fallbackIds[0]), "fallback requestId must be deterministic");
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.filter(e => e.body === "🚀").length, 1);
});

test("fallback chat rejection (including 消息无效) never spawns another fallback or new id", async () => {
  const { room, join } = makeRoom();
  const a = join("A");
  let calls = 0;
  const sent = [];
  const s = makeSession(room, a.key, {
    wrapRequest: (data) => {
      calls++;
      sent.push(data);
      throw Error("消息无效：请使用1至600字及支持的表情");
    },
  });
  await assert.rejects(s.say("reaction", "🚀", undefined, undefined, "req-loop-guard"), /消息无效/);
  assert.equal(calls, 2, "only original reaction + one fallback chat attempt allowed");
  assert.equal(sent[0].kind, "reaction");
  assert.equal(sent[1].kind, "chat");
  assert.notEqual(sent[1].requestId, "req-loop-guard");
  assert.equal(room.read({ rev: -1, feedSeq: -1 }, a.key).entries.length, 0);
});

test("non-explicit rejections (network, timeout, cancelled, other errors) never trigger fallback", async () => {
  const { room, join } = makeRoom();
  const a = join("A");
  const s = makeSession(room, a.key);
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, a.key).entries.find(e => e.kind === "chat");

  const networkErr = Object.assign(Error("连接不到房主。请确认房间仍开启"), { code: "NETWORK_UNREACHABLE", transient: true });
  const timeoutLikeErr = Object.assign(Error("消息无效请求超时或响应丢失"), { transient: true });
  const cancelErr = Object.assign(Error("连接已取消"), { code: "CANCELLED" });
  for (const err of [networkErr, timeoutLikeErr, cancelErr, Error("目标消息不存在或不能回复"), Error("消息类型无效")]) {
    let count = 0;
    s.request = async () => { count++; throw err; };
    await assert.rejects(s.say("reaction", "🚀", root.id, undefined, `nonexp-${count}`), e => e === err);
    assert.equal(count, 1, `must not fallback for ${err.message}`);
  }
});

test("reaction cancelled mid-flight never falls back to chat even on late legacy 消息无效 rejection", async () => {
  const { room, join } = makeRoom();
  const a = join("A");
  for (const [label, lateError] of [
    ["abort-reason", null],
    ["late-legacy-reject", Error("消息无效：请使用1至600字及支持的表情")],
  ]) {
    const s = makeSession(room, a.key);
    let rejectInFlight;
    const sent = [];
    s.request = data => { sent.push(data); return new Promise((_, reject) => { rejectInFlight = reject; }); };
    const saying = s.say("reaction", "🚀", undefined, undefined, `cancel-midflight-${label}`);
    assert.equal(sent.length, 1);
    s.cancel();
    const err = lateError || s.abort.signal.reason;
    rejectInFlight(err);
    await assert.rejects(saying, e => e === err);
    assert.equal(sent.length, 1, `${label}: cancelled reaction must not send a fallback chat packet`);
    assert.equal(sent[0].kind, "reaction");
  }
});

test("Worker bundles with bun for browser target and embeds full 355 emoji whitelist", () => {
  const rootDir = fileURLToPath(new URL("..", import.meta.url));
  const bunPath = process.env.BUN_EXECUTABLE || "/opt/homebrew/bin/bun";
  try { execFileSync(bunPath, ["--version"], { stdio: "pipe" }); } catch { return; }
  const dir = mkdtempSync(join(tmpdir(), "together-worker-bundle-"));
  try {
    const out = join(dir, "worker.js");
    execFileSync(bunPath, ["build", "./relay/hosted/worker.mjs", "--target", "browser", "--format", "esm", "--outfile", out], { cwd: rootDir, stdio: "pipe" });
    const code = readFileSync(out, "utf8");
    for (const emoji of allCatalogEmojis) assert.ok(code.includes(JSON.stringify(emoji)), `bundled worker missing ${emoji}`);
    assert.equal(code.includes("node:fs"), false);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("retrying a failed fallback packet with same requestId judges by actual sent kind=chat and never re-fallbacks", async () => {
  const { room, join } = makeRoom();
  const a = join("A"), b = join("B");
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, b.key).entries.find(e => e.kind === "chat");
  const rejected = [];
  let failFirstChat = true;
  const sent = [];
  const s = makeSession(room, a.key, {
    wrapRequest: (data, next) => {
      sent.push(structuredClone(data));
      return legacyWhitelistWrap(rejected)(data, () => {
        if (data.kind === "chat" && data.text === "🚀" && failFirstChat) {
          failFirstChat = false;
          throw Error("连接不到房主。请确认房间仍开启，且两端在同一网络或 VPN");
        }
        // On manual retry of the fallback chat, server now also rejects chat with 消息无效.
        if (data.kind === "chat" && data.text === "🚀" && !failFirstChat)
          throw Error("消息无效：请使用1至600字及支持的表情");
        return next();
      });
    },
  });

  // Attempt 1: reaction rejected -> fallback chat fails transiently before storing.
  await assert.rejects(s.say("reaction", "🚀", root.id, undefined, "req-retry-kind"), /连接不到房主/);
  assert.equal(sent.length, 2);
  assert.equal(sent[1].kind, "chat");

  // Attempt 2 (manual retry with same original requestId): sends stored fallbackPacket (kind=chat),
  // gets 消息无效 back, and must NOT spawn a third fallback packet/id.
  await assert.rejects(s.say("reaction", "🚀", root.id, undefined, "req-retry-kind"), /消息无效/);
  assert.equal(sent.length, 3, "must send exactly one retried chat packet and stop");
  assert.equal(sent[2].kind, "chat");
  assert.equal(sent[2].requestId, sent[1].requestId);
  assert.equal(sent.filter(p => p.kind === "reaction").length, 1);
});

test("accept or publish throwing after request success never triggers reaction fallback", async () => {
  const { room, join } = makeRoom();
  const a = join("A");
  const s = makeSession(room, a.key);
  const root = room.handle({ op: "say", kind: "chat", text: "Root" }, a.key).entries.find(e => e.kind === "chat");

  // accept throws on a successful reaction response
  s.accept = () => { throw new Error("boom-accept"); };
  await assert.rejects(s.say("reaction", "🚀", root.id, undefined, "req-accept-throw"), /boom-accept/);
  assert.equal(s.seenPackets.length, 1);
  assert.equal(s.seenPackets[0].kind, "reaction");

  // publish throws after a legacy fallback chat already succeeded on server
  const rejected = [];
  const s2 = makeSession(room, a.key, { wrapRequest: legacyWhitelistWrap(rejected) });
  s2.publish = () => { throw new Error("boom-publish"); };
  await assert.rejects(s2.say("reaction", "🚀", root.id, undefined, "req-publish-throw"), /boom-publish/);
  assert.equal(s2.seenPackets.length, 2); // 1 rejected reaction + 1 successful fallback chat, nothing more
  assert.equal(s2.seenPackets.filter(p => p.kind === "chat").length, 1);
  assert.equal(s2.unsent?.has("req-publish-throw") ?? false, false);
});

test("bun browser bundle of room-state executes standalone with full 355 emoji whitelist", async () => {
  const rootDir = fileURLToPath(new URL("..", import.meta.url));
  const bunPath = process.env.BUN_EXECUTABLE || "/opt/homebrew/bin/bun";
  try { execFileSync(bunPath, ["--version"], { stdio: "pipe" }); } catch { return; }
  const dir = mkdtempSync(join(tmpdir(), "together-rs-bundle-"));
  try {
    const out = join(dir, "room-state.bundle.mjs");
    execFileSync(bunPath, ["build", "./core/room-state.mjs", "--target", "browser", "--format", "esm", "--outfile", out], { cwd: rootDir, stdio: "pipe" });
    const code = readFileSync(out, "utf8");
    assert.equal(code.includes("node:fs"), false);
    assert.equal(/from\s*["'][^"']*emoji-catalog\.json["']/.test(code), false, "catalog must be inlined, not external");
    // Load the bundled ESM artifact directly (no external JSON beside it) and exercise it.
    const bundled = await import(pathToFileURL(out).href);
    const room = bundled.roomState({ layers: [] }, { roomKey: "k", base: "b", currentSignature: () => "b" });
    const m = room.handle({ op: "join", invite: "k", name: "A", baseline: "b" });
    const root = room.handle({ op: "say", kind: "chat", text: "root" }, m.key).entries.find(e => e.kind === "chat");
    for (const emoji of allCatalogEmojis)
      room.handle({ op: "say", kind: "reaction", text: emoji, target: root.id }, m.key);
    const entry = room.read({ rev: -1, feedSeq: -1 }, m.key).entries.find(e => e.id === root.id);
    assert.equal(entry.reactions.length, 355);
    assert.throws(() => room.handle({ op: "say", kind: "reaction", text: "<script>", target: root.id }, m.key), /消息无效/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
