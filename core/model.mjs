import { createHash } from "node:crypto";

import { fields } from "./operations.mjs";
export { fields, validateOps, describe } from "./operations.mjs";
const round = (value) => Math.round(value * 1000) / 1000;
export const signature = (value) =>
  createHash("sha256").update(JSON.stringify(value)).digest("hex");
export function boardOf(snap) {
  if (!snap?.documentId || !snap.bounds || !snap.layers.length)
    throw Error("请在 Affinity 打开一份含图层的文档");
  if (snap.layers.length > 1500)
    throw Error("当前版本支持每个跨页最多 1500 个图层");
  const parents = new Set(
    snap.layers.map((layer) => layer.parentId).filter((id) => id != null),
  );
  const ids = new Map(snap.layers.map((layer, index) => [layer.id, index]));
  const rect = (obj) =>
    Object.fromEntries(
      ["x", "y", "width", "height"].map((k) => {
        if (!Number.isFinite(obj[k])) throw Error("文档含未识别的图层边界");
        return [k, round(obj[k])];
      }),
    );
  return {
    spread: snap.spreadIndex ?? 0,
    bounds: rect(snap.bounds),
    layers: snap.layers.map((layer) => ({
      parent: ids.get(layer.parentId) ?? -1,
      kind: String(layer.type ?? layer.kind ?? ""),
      group: parents.has(layer.id),
      movable: layer.supportedChanges
        ? layer.supportedChanges.includes("x") &&
          layer.supportedChanges.includes("y")
        : !parents.has(layer.id),
      locked: !!layer.locked,
      ...rect(layer),
      name: String(layer.name ?? ""),
      visible: !!layer.visible,
    })),
  };
}
export function compatible(a, b) {
  return (
    a.spread === b.spread &&
    JSON.stringify(a.bounds) === JSON.stringify(b.bounds) &&
    a.layers.length === b.layers.length &&
    a.layers.every((row, i) => {
      const other = b.layers[i];
      // width/height are NOT synced fields and legitimately differ across machines
      // with different installed fonts (text metrics). Do not halt sync on them.
      return ["parent", "kind", "group", "locked", "movable"].every(
        (k) => row[k] === other[k],
      );
    })
  );
}
export function diff(old, next) {
  if (!compatible(old, next))
    throw Object.assign(
      Error(
        "图层结构或锁定状态已改变，图层同步已暂停（聊天发言不受影响）。可点击「检查并恢复」重新对齐",
      ),
      { code: "STRUCTURE_MISMATCH" },
    );
  // SDK layer IDs are session-local. A recognizable row changing sibling slots is a reorder.
  const fingerprints = old.layers.map((row) => JSON.stringify(row));
  const positions = new Map();
  fingerprints.forEach((key, i) => {
    if (!positions.has(key)) positions.set(key, i);
  });
  const ops = [];
  old.layers.forEach((a, i) => {
    const b = next.layers[i],
      before = {},
      after = {};
    const mark = JSON.stringify(b);
    if (
      fingerprints[i] !== mark &&
      positions.has(mark) &&
      positions.get(mark) !== i
    )
      throw Error("检测到图层换序或相同图层身份不明确，请核对后重新建房");
    for (const k of fields) {
      if (a[k] === b[k] || (a.group && ["x", "y"].includes(k))) continue;
      if ((k === "x" || k === "y") && !a.movable)
        throw Error("此类型或嵌套图层的移动未受支持，请对齐文档后重新建房");
      before[k] = a[k];
      after[k] = b[k];
    }
    if (Object.keys(after).length) {
      if (b.locked) throw Error("锁定图层已改变，请检查文档后重新建房");
      ops.push({ index: i, before, after });
    }
  });
  return ops;
}
