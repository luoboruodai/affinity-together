// Shared by the two clients and both relays. Only the invite is shown in the UI.
export const maxDocumentBytes = 64 * 1024 * 1024;
export function isRoomCode(code) {
  return typeof code === "string" && /^[A-Za-z0-9]{10}$/.test(code) &&
    /[A-Z]/.test(code) && /[a-z]/.test(code) && /[0-9]/.test(code);
}
export function makeRoomCode() {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
  for (;;) {
    let code = "";
    for (const value of crypto.getRandomValues(new Uint8Array(24))) {
      if (value < 248) code += alphabet[value % 62];
      if (code.length === 10) break;
    }
    if (isRoomCode(code)) return code;
  }
}
export function documentInfo(value) {
  if (!value || !Number.isSafeInteger(value.size) || value.size < 1 || value.size > maxDocumentBytes ||
      typeof value.sha256 !== "string" || !/^[0-9a-f]{64}$/.test(value.sha256) ||
      typeof value.name !== "string" || !value.name.trim() || value.name.length > 160)
    throw Error("房间文档信息无效，单个文件最多支持 64 MiB");
  if (value.spread !== undefined && (!Number.isSafeInteger(value.spread) || value.spread < 0))
    throw Error("房间文档跨页无效");
  return {name:value.name, size:value.size, sha256:value.sha256, ...(value.spread ? {spread:value.spread} : {})};
}
export const documentRoute = /^\/rooms\/([\w-]{24})\/document$/;
