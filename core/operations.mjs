export const fields = ["name", "visible", "x", "y"];

export function validateOps(board, ops) {
  if (!Array.isArray(ops) || ops.length > board.layers.length)
    throw Error("操作无效");
  const seen = new Set();
  for (const { index, before, after } of ops) {
    const row = board.layers[index];
    if (
      !Number.isInteger(index) ||
      !row ||
      row.locked ||
      seen.has(index) ||
      !before ||
      !after
    )
      throw Error("图层不可写");
    seen.add(index);
    const keys = Object.keys(after);
    if (!keys.length || Object.keys(before).length !== keys.length)
      throw Error("缺少修改基线");
    for (const k of keys) {
      if (
        !fields.includes(k) ||
        !Object.hasOwn(before, k) ||
        (!row.movable && (k === "x" || k === "y"))
      )
        throw Error("不支持的图层属性");
      if (row[k] !== before[k])
        throw Error("同一属性已被其他成员修改，已保留双方现场");
      const v = after[k];
      if (
        k === "name"
          ? typeof v !== "string" || v.length > 256
          : k === "visible"
            ? typeof v !== "boolean"
            : !Number.isFinite(v) || Math.abs(v) > 1e7
      )
        throw Error("属性值无效");
    }
  }
}
export function describe(row, op) {
  const k = Object.keys(op.after),
    label = row.name || "未命名图层";
  return [
    k.includes("name")
      ? "重命名「" + (op.before.name || "未命名图层") + "」为「" + label + "」"
      : "",
    k.includes("x") || k.includes("y")
      ? "移动「" + label + "」至 (" + row.x + ", " + row.y + ")"
      : "",
    k.includes("visible")
      ? (row.visible ? "显示" : "隐藏") + "「" + label + "」"
      : "",
  ]
    .filter(Boolean)
    .join("，");
}
