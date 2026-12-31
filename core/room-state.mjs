import { validateOps, describe } from "./operations.mjs";

const colors = [
  "#7862F4",
  "#087C88",
  "#C15823",
  "#BF4283",
  "#4172CD",
  "#599448",
  "#AD573B",
  "#7D55A2",
];
export const base64url = bytes => btoa(String.fromCharCode(...bytes)).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
export const roomSecret = (size = 24) => base64url(crypto.getRandomValues(new Uint8Array(size)));
const clean = (v, max) => (typeof v === "string" ? v.trim().slice(0, max) : "");
const BASE_REACTION_EMOJIS = ["👍", "❤️", "🎉", "👀", "✅"];
const FALLBACK_COMMON_EMOJIS = [
  "😀", "😃", "😂", "😊", "😍", "🤔", "😭", "😅",
  "🙌", "👏", "🙏", "💪", "🔥", "✨", "💯", "🚀",
  "🎊", "💡", "🎨", "👌", "🤝", "💕", "😎", "🥳",
  "😢", "😱", "🤯", "🍀", "⭐", "🌈", "☕", "🍻",
];
const reactionEmojiShape = /^(?:\p{Extended_Pictographic}|\p{Emoji_Presentation}|[0-9#*])(?:\uFE0F|\u20E3)?(?:\u200D(?:\p{Extended_Pictographic}|\p{Emoji_Presentation})(?:\uFE0F|\u20E3)?)*$/u;
const emojis = await (async () => {
  try {
    const mod = await import("./emoji-catalog.json", { with: { type: "json" } });
    const catalog = mod?.default ?? mod;
    if (!Array.isArray(catalog)) throw Error("emoji catalog unavailable");
    const items = catalog
      .flatMap(cat => (Array.isArray(cat?.items) ? cat.items : []))
      .map(item => (Array.isArray(item) ? item[0] : null))
      .filter(e => typeof e === "string" && e.length >= 1 && e.length <= 32 && reactionEmojiShape.test(e));
    if (!items.length) throw Error("emoji catalog empty");
    return new Set([...BASE_REACTION_EMOJIS, ...items]);
  } catch {
    return new Set([...BASE_REACTION_EMOJIS, ...FALLBACK_COMMON_EMOJIS]);
  }
})();
export function isValidReactionEmoji(value) {
  return typeof value === "string" && value.length >= 1 && value.length <= 32 &&
    emojis.has(value) && reactionEmojiShape.test(value);
}
const cleanAffinityVersion = (v) => {
  if (!v || typeof v !== "object" || Array.isArray(v)) return null;
  const version = clean(v.version, 24), build = clean(v.build, 24), platform = clean(v.platform, 16);
  return version || build || platform ? { version, build, platform } : null;
};
const cleanView = (v) => {
  if (!v || typeof v !== "object" || Array.isArray(v)) return null;
  const nums = [v.spread, v.zoom, v.cx, v.cy];
  if (!nums.every(n => Number.isFinite(n))) return null;
  if (!Number.isInteger(v.spread) || v.spread < 0 || v.spread > 100000) return null;
  if (v.zoom < 10 || v.zoom > 2000 || Math.abs(v.cx) > 1e7 || Math.abs(v.cy) > 1e7) return null;
  if (v.ts !== undefined && (!Number.isSafeInteger(v.ts) || v.ts < 0)) return null;
  return { spread: v.spread, zoom: Math.round(v.zoom * 100) / 100, cx: Math.round(v.cx * 1000) / 1000, cy: Math.round(v.cy * 1000) / 1000,
    ...(v.ts !== undefined ? { ts: v.ts } : {}) };
};
const cleanFonts = (v) => {
  if (!Array.isArray(v)) return null;
  const out = [], seen = new Set();
  for (const item of v) {
    if (typeof item !== "string") continue;
    const name = item.trim().slice(0, 80);
    if (!name || seen.has(name)) continue;
    seen.add(name); out.push(name);
    if (out.length >= 150) break;
  }
  return out.length ? out : null;
};
export const roomPoint = (p) =>
  p && [p.x, p.y].every((n) => Number.isFinite(n) && n >= 0 && n <= 1)
    ? { x: p.x, y: p.y }
    : null;

export const inviteError = message => Object.assign(new Error(message), { field: "invite" });

// Stateful room protocol shared by the desktop relay and the hosted Worker.
export function roomState(board, { roomKey, base, currentSignature, saved, allowAnyBaseline = false }) {
  const allowRelaxed = allowAnyBaseline || saved?.allowAnyBaseline === true;
  const members = new Map(saved?.members);
  const delivered = new WeakMap();
  for (const [key, member] of members) delivered.set(member, new Set(saved.receipts?.[key]));
  const entries = new Map(saved?.entries);
  const reactions = new Map((saved?.reactions ?? []).map(([id, pairs]) =>
    [id, new Map(pairs.map(([emoji, authors]) => [emoji, new Set(authors)]))]));
  const activity = saved?.activity ?? [];
  let rev = saved?.rev ?? 0, sequence = saved?.sequence ?? 0, clock = saved?.clock ?? 0;
  const event = (m, kind, body, index = null, at = null, target = null, extra = {}) => {
    const item = { id: ++sequence, authorId: m.id, time: Date.now(), name: m.name,
      color: m.color, kind, body, index, at, target, ...extra };
    if (["comment", "chat", "reply"].includes(kind)) {
      item.rootId = kind === "reply" ? target : item.id;
      item.replyCount = 0;
      entries.set(item.id, item);
    } else {
      activity.push(item);
      if (activity.length > 180) activity.shift();
    }
    return item;
  };
  const view = (item, viewer) => ({ ...item,
    reactions: [...(reactions.get(item.id) || [])].map(([emoji, authors]) => ({
      emoji, count: authors.size, mine: authors.has(viewer?.id)
    })).filter(r => r.count > 0) });
  const state = (since, feedSeq, viewer, advance = true) => {
    const changed = feedSeq !== sequence;
    return {
      rev, clock: advance ? ++clock : clock, feedSeq: sequence, protocolVersion: 2,
      capabilities: { replies: true, reactionToggles: true, persistentEntries: true, pointComments: true },
      board: since === rev ? undefined : board,
      peers: [...members.values()].filter(m => Date.now() - m.seen < 5500)
        .map(({ seen, edits = [], actionKind, interaction, editing, ...p }) => ({ ...p,
          relaxed: p.spectator === true,
          ...(typeof interaction === "boolean" ? {
            actionActive: interaction || editing || (actionKind === "selection" && p.selection.length > 0)
          } : {}),
          edits: edits.filter(edit => Date.now() - edit.time < 3000) })),
      // Conversation roots/replies/aggregates survive activity-window rollover.
      entries: changed ? [...entries.values()].map(e => view(e, viewer)) : undefined,
      // Old clients retain their chronological feed, including targeted reactions.
      feed: changed ? [...entries.values(), ...activity].sort((a, b) => a.id - b.id)
        .map(e => view(e, viewer)) : undefined,
    };
  };
  function handle(body, auth) {
    for (const [key, m] of members)
      if (Date.now() - m.seen > 120000) members.delete(key);
    if (body.op === "join") {
      if (body.invite !== roomKey) throw inviteError("令牌错误或房间已关闭");
      const relaxed = allowRelaxed && body.relaxed === true;
      if (!relaxed && body.baseline !== base && body.baseline !== currentSignature(board))
        throw Object.assign(Error("两端文档基线不同。请打开同一原始文件的副本和相同跨页"), { code: "BASELINE_MISMATCH" });
      if (members.size >= colors.length) throw Error("房间已满（8 人）");
      const name = clean(body.name, 32);
      if (!name) throw Error("请输入昵称");
      const used = new Set([...members.values()].map(m => m.color));
      const m = { id: crypto.randomUUID(), name, color: colors.find(c => !used.has(c)),
        selection: [], cursor: null, action: relaxed ? "已加入（仅聊天）" : "已加入", seen: Date.now(), edits: [],
        ...(relaxed ? { spectator: true, relaxed: true } : {}) };
      const ver = cleanAffinityVersion(body.affinityVersion);
      if (ver) m.affinityVersion = ver;
      const fonts = cleanFonts(body.fonts);
      if (fonts) m.fonts = fonts;
      if (!relaxed) { const vw = cleanView(body.view); if (vw) m.view = vw; }
      const key = roomSecret(); members.set(key, m);
      delivered.set(m, new Set());
      event(m, "event", relaxed ? "加入房间（仅聊天）" : "加入房间");
      return { id: m.id, key, spread: Number.isSafeInteger(board.spread) ? board.spread : 0, ...(relaxed ? { spectator: true } : {}), ...state(-1, -1, m) };
    }
    const m = members.get(auth);
    if (!m) throw Error("会话已结束，请重新加入");
    m.seen = Date.now();
    const layer = i => Number.isInteger(i) && i >= 0 && i < board.layers.length;
    if (body.op === "sync") {
      if (Object.hasOwn(body, "affinityVersion")) {
        const ver = cleanAffinityVersion(body.affinityVersion);
        if (ver) m.affinityVersion = ver; else delete m.affinityVersion;
      }
      if (m.spectator) {
        // Chat-only spectators never broadcast cursor, selection, gesture or viewport.
        m.cursor = null; m.selection = []; m.interaction = false; m.editing = false;
        delete m.view;
      } else {
        if (Object.hasOwn(body, "view")) {
          const vw = cleanView(body.view);
          if (vw) m.view = vw; else delete m.view;
        }
        if (Object.hasOwn(body, "cursor")) m.cursor = roomPoint(body.cursor);
        if (typeof body.interaction === "boolean") {
          if (body.interaction && m.interaction !== true && m.actionKind === "edit") {
            m.actionKind = "selection";
            m.action = m.selection.length ? "选中「" + (board.layers[m.selection[0]].name || "未命名图层") + "」" : "";
          }
          m.interaction = body.interaction;
          if (!body.interaction) m.editing = false;
        }
        if (Array.isArray(body.selection)) {
          const sel = [...new Set(body.selection.filter(layer))].slice(0, 32);
          if (JSON.stringify(sel) !== JSON.stringify(m.selection)) {
            m.selection = sel;
            m.actionKind = "selection";
            m.action = sel.length ? "选中「" + (board.layers[sel[0]].name || "未命名图层") + "」" : "已取消选择";
            if (sel.length) event(m, "event", m.action, sel[0]);
          }
        }
      }
      if (Object.hasOwn(body, "fonts")) {
        const fs = cleanFonts(body.fonts);
        if (fs) m.fonts = fs; else delete m.fonts;
      }
    } else if (body.op === "edit") {
      if (m.spectator) throw Object.assign(Error("仅聊天模式不能修改图层"), { code: "SPECTATOR_READONLY" });
      validateOps(board, body.ops);
      m.edits = [];
      m.actionKind = "edit";
      m.editing = body.ops.length > 0;
      for (const op of body.ops) {
        const row = board.layers[op.index]; Object.assign(row, op.after);
        m.action = describe(row, op);
        const item = event(m, "event", m.action, op.index);
        m.edits.push({ index: op.index, time: item.time, text: item.body });
      }
      if (body.ops.length) rev++;
    } else if (body.op === "say") {
      const requestId = typeof body.requestId === "string" && body.requestId.length <= 80 ? body.requestId : null;
      if (requestId && delivered.get(m).has(requestId)) return state(body.rev, body.feedSeq, m);
      if (!["chat", "comment", "reply", "reaction"].includes(body.kind)) throw Error("消息类型无效");
      const value = typeof body.text === "string" ? body.text.trim() : "";
      const validReaction = isValidReactionEmoji(value);
      if (!value || value.length > 600 || (body.kind === "reaction" && !validReaction)) throw Error("消息无效：请使用1至600字及支持的表情");
      const hasTarget = body.target !== undefined && body.target !== null;
      const original = hasTarget && Number.isSafeInteger(body.target) ? entries.get(body.target) : null;
      if (hasTarget && !original) throw Error("目标消息不存在或不能回复");
      // Legacy text replies sent as targeted chat are normalized as real replies.
      const kind = body.kind === "chat" && original ? "reply" : body.kind;
      if (kind === "reply" && !original) throw Error("回复需要有效的目标消息");
      if (kind === "comment" && original) throw Error("新评论不能指定回复目标");
      if (body.anchor !== undefined && body.anchor !== "point") throw Error("评论锚点无效");
      if (body.anchor === "point" && (kind !== "comment" || !roomPoint(body.at))) throw Error("显式点位仅适用于有效的新评论");
      if (m.spectator && kind === "comment" && (body.anchor !== "point" || !roomPoint(body.at)))
        throw Error("仅聊天模式发表评论需要指定有效点位");
      let index = m.spectator ? null : body.anchor === "point" ? null : layer(body.index) ? body.index : null;
      let at = roomPoint(body.at);
      if (kind === "comment" && index === null && !at) throw Error("请先对齐画布，并将指针移到希望评论的位置");
      if (kind === "reply") {
        const root = entries.get(original.rootId);
        if (!root || !["comment", "chat"].includes(root.kind)) throw Error("回复根消息无效");
        root.replyCount++;
        event(m, "reply", value, root.index, root.at, root.id, { replyTo: original.id });
      } else if (kind === "reaction" && original) {
        let byEmoji = reactions.get(original.id);
        if (!byEmoji) reactions.set(original.id, byEmoji = new Map());
        let authors = byEmoji.get(value);
        if (!authors) byEmoji.set(value, authors = new Set());
        const active = !authors.has(m.id);
        if (active) authors.add(m.id); else authors.delete(m.id);
        if (!authors.size) byEmoji.delete(value);
        event(m, "reaction", value, original.index, original.at, original.id,
          { rootId: original.rootId, reactionActive: active });
      } else {
        event(m, kind, value, index, at);
      }
      if (requestId) delivered.get(m).add(requestId);
    } else if (body.op === "leave") {
      members.delete(auth); event(m, "event", "离开房间"); return { ok: true };
    } else throw Error("操作无效");
    return state(body.rev, body.feedSeq, m);
  }
  function snapshot() {
    return { board, base, allowAnyBaseline: allowRelaxed, members: [...members], entries: [...entries], activity, rev, sequence, clock,
      receipts: Object.fromEntries([...members].map(([key, m]) => [key, [...delivered.get(m)]])),
      reactions: [...reactions].map(([id, pairs]) => [id, [...pairs].map(([e, authors]) => [e, [...authors]])]) };
  }
  function read(body, auth) {
    const viewer = members.get(auth);
    if (!viewer) throw Error("会话已结束，请重新加入");
    return state(body.rev, body.feedSeq, viewer, false);
  }
  return { handle, read, roomKey, snapshot };
}
