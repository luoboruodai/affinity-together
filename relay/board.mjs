export function validateBoard(board) {
  const number = n => Number.isFinite(n) && Math.abs(n) <= 1e7;
  const rect = row => row && ["x", "y", "width", "height"].every(k => number(row[k])) && row.width >= 0 && row.height >= 0;
  if (!board || !Number.isInteger(board.spread) || board.spread < 0 || !rect(board.bounds) ||
      board.bounds.width <= 0 || board.bounds.height <= 0 || !Array.isArray(board.layers) ||
      !board.layers.length || board.layers.length > 1500 ||
      (board.art !== undefined && !/^[a-f0-9]{64}$/.test(board.art))) throw Error("文档基线无效");
  if (board.layers.some((row, i) => !rect(row) || !Number.isInteger(row.parent) ||
      row.parent < -1 || row.parent >= i || typeof row.kind !== "string" || row.kind.length > 100 ||
      typeof row.name !== "string" || row.name.length > 512 ||
      ["group", "locked", "movable", "visible"].some(k => typeof row[k] !== "boolean")))
    throw Error("文档图层基线无效");
  // Keep only the network model; do not retain arbitrary uploaded keys or file data.
  return { spread: board.spread, bounds: Object.fromEntries(["x", "y", "width", "height"].map(k => [k, board.bounds[k]])),
    layers: board.layers.map(row => Object.fromEntries(
      ["parent", "kind", "group", "movable", "locked", "x", "y", "width", "height", "name", "visible"].map(k => [k, row[k]]))), ...(board.art ? { art: board.art } : {}) };
}
