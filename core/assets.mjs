// Content-addressed asset transport shared by Node and Cloudflare Workers.
// Web-standard globals only (no node: imports) so S1 can mount this handler in
// relay/server.mjs and relay/hosted/worker.mjs without shims. File names never
// appear in URLs or storage keys: a resource is addressed solely by sha256 hex.

export const maxAssetBytes = 8 * 1024 * 1024;
export const assetRoute = /^\/rooms\/([\w-]{24})\/assets\/([0-9a-f]{64})$/;

const hashPattern = /^[0-9a-f]{64}$/;
const jsonHeaders = { "Content-Type": "application/json;charset=utf-8", "Cache-Control": "no-store" };

function jsonResponse(data, status = 200, extraHeaders) {
  return new Response(JSON.stringify(data), {
    status,
    headers: extraHeaders ? { ...jsonHeaders, ...extraHeaders } : jsonHeaders,
  });
}
function failResponse(status, message, extraHeaders) {
  return jsonResponse({ error: message }, status, extraHeaders);
}
function failError(message, code, status) {
  return Object.assign(Error(message), { code, ...(status ? { status } : {}) });
}
function toUint8(value) {
  if (value instanceof Uint8Array) return value;
  if (value instanceof ArrayBuffer) return new Uint8Array(value);
  if (ArrayBuffer.isView(value)) return new Uint8Array(value.buffer, value.byteOffset, value.byteLength);
  throw failError("资源数据必须是字节数组", "INVALID_ASSET", 400);
}

export async function sha256Hex(value) {
  const bytes = toUint8(value);
  const view = bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength ? bytes : bytes.slice();
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", view));
  let hex = "";
  for (let i = 0; i < digest.length; i++) hex += digest[i].toString(16).padStart(2, "0");
  return hex;
}

async function readCapped(stream, cap, onChunk) {
  const reader = stream.getReader();
  const chunks = [];
  let received = 0, tooLarge = false;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (!value || value.byteLength === 0) continue;
      received += value.byteLength;
      if (received > cap) {
        tooLarge = true;
        try { await reader.cancel("asset too large"); } catch {}
        break;
      }
      chunks.push(value);
      onChunk?.(received);
    }
  } finally {
    try { reader.releaseLock(); } catch {}
  }
  if (tooLarge) return { tooLarge: true, received, bytes: null };
  const bytes = new Uint8Array(received);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
  return { tooLarge: false, received, bytes };
}

/**
 * Pure asset endpoint handler. Mount on PUT/GET <prefix>/rooms/:id/assets/:sha256
 * after relay-side Bearer authorization and Origin rejection (S1).
 * - authorized must be strictly === true (S1 checks ownerKey for PUT, roomKey for GET).
 * - read(hash) -> Promise<Uint8Array|null>; write(hash, bytes) -> Promise<void>
 *   (write throws {status:413} when the room's cumulative storage quota is full).
 */
export async function handleAssetRequest({ request, hash, authorized, read, write } = {}) {
  if (authorized !== true) return failResponse(403, "资源访问凭据无效");
  const method = request?.method;
  if (method !== "PUT" && method !== "GET") {
    return failResponse(405, "资源接口仅支持 GET/PUT", { Allow: "GET, PUT" });
  }
  let assetHash = hash;
  if (assetHash === undefined && request?.url) {
    try { assetHash = assetRoute.exec(new URL(request.url).pathname)?.[2]; } catch {}
  }
  if (typeof assetHash !== "string" || !hashPattern.test(assetHash)) {
    return failResponse(400, "资源摘要格式无效");
  }

  if (method === "GET") {
    let stored;
    try { stored = await read(assetHash); }
    catch { return failResponse(500, "读取资源失败"); }
    if (stored === null || stored === undefined) return failResponse(404, "资源不存在或已过期");
    let bytes;
    try { bytes = toUint8(stored); } catch { return failResponse(500, "资源存储格式无效"); }
    if (bytes.byteLength === 0 || bytes.byteLength > maxAssetBytes) return failResponse(400, "存储的资源大小无效");
    if (await sha256Hex(bytes) !== assetHash) return failResponse(400, "资源摘要校验失败");
    return new Response(bytes, {
      status: 200,
      headers: {
        "Content-Type": "application/octet-stream",
        "Content-Length": String(bytes.byteLength),
        "Cache-Control": "no-store",
      },
    });
  }

  // PUT: require a trustworthy, non-empty Content-Length within the 8 MiB cap,
  // then independently enforce the cap while consuming the body stream.
  const rawLength = request.headers.get("content-length");
  if (rawLength === null || !/^\d+$/.test(rawLength.trim())) {
    return failResponse(400, "上传资源必须提供有效的 Content-Length");
  }
  const declared = Number(rawLength.trim());
  if (!Number.isSafeInteger(declared)) return failResponse(400, "Content-Length 无效");
  if (declared > maxAssetBytes) return failResponse(413, "单个资源不能超过 8 MiB");
  if (declared === 0) return failResponse(400, "空资源不允许上传");
  if (!request.body) return failResponse(400, "请求缺少资源内容");

  let result;
  try { result = await readCapped(request.body, maxAssetBytes); }
  catch { return failResponse(400, "读取上传内容失败"); }
  if (result.tooLarge) return failResponse(413, "单个资源不能超过 8 MiB");
  if (result.received === 0 || result.received !== declared) {
    return failResponse(400, "实际上传大小与 Content-Length 不符");
  }
  if (await sha256Hex(result.bytes) !== assetHash) {
    return failResponse(400, "资源摘要与内容不符");
  }
  try {
    await write(assetHash, result.bytes);
  } catch (error) {
    const status = Number.isInteger(error?.status) && error.status >= 400 && error.status < 600 ? error.status : 500;
    return failResponse(status === 413 ? 413 : status, status === 413 ? "房间资源存储空间不足" : "保存资源失败");
  }
  return jsonResponse({ ok: true, hash: assetHash, size: result.received }, 201);
}

/**
 * Build the full asset URL from an endpoint ({origin, key} where origin ends with
 * /rooms/<roomId>, optionally after a relay prefix) or a base URL string.
 */
export function assetUrl(endpoint, hash) {
  if (typeof hash !== "string" || !hashPattern.test(hash)) {
    throw failError("资源摘要格式无效", "INVALID_ASSET_HASH", 400);
  }
  const rawOrigin = typeof endpoint === "string" ? endpoint : endpoint?.origin;
  if (typeof rawOrigin !== "string" || !rawOrigin) throw failError("资源房间地址无效", "INVALID_ASSET_URL", 400);
  let url;
  try { url = new URL(rawOrigin.replace(/\/+$/, "") + "/assets/" + hash); }
  catch { throw failError("资源房间地址无效", "INVALID_ASSET_URL", 400); }
  const loopbackHttp = url.protocol === "http:" &&
    ["127.0.0.1", "[::1]", "localhost"].includes(url.hostname);
  if ((url.protocol !== "https:" && !loopbackHttp) || url.username || url.password || url.search || url.hash ||
      !/\/rooms\/[\w-]{24}\/assets\/[0-9a-f]{64}$/.test(url.pathname)) {
    throw failError("资源端点必须为 HTTPS（HTTP 仅限本机回环测试）且指向房间资产路由", "INVALID_ASSET_URL", 400);
  }
  return url.href;
}

/**
 * Throttled progress reporter emitting { loaded, total, eta } (eta in seconds,
 * null when unknown/complete). Always emits the first chunk and completion;
 * `now` is injectable for deterministic tests.
 */
export function createProgressMeter(total, onProgress, { intervalMs = 120, now = () => Date.now() } = {}) {
  const startedAt = now();
  let lastAt = null, finished = false, lastValue = -1;
  return function report(loaded, totalOverride) {
    if (typeof onProgress !== "function" || finished) return;
    const rawTotal = totalOverride ?? total;
    const t = Number.isFinite(rawTotal) && rawTotal > 0 ? rawTotal : 0;
    const current = Number.isFinite(loaded) && loaded > 0 ? loaded : 0;
    const complete = t > 0 && current >= t;
    const time = now();
    if (!complete && lastAt !== null && time - lastAt < intervalMs) return;
    const value = t > 0 ? Math.min(current, t) : current;
    if (!complete && value === lastValue) return;
    lastAt = time;
    lastValue = value;
    if (complete) finished = true;
    const elapsed = Math.max(0, (time - startedAt) / 1000);
    const eta = !complete && t > 0 && elapsed >= 1 && value > 0
      ? Math.max(1, Math.round(((t - value) * elapsed) / value))
      : null;
    onProgress({ loaded: value, total: t || value, eta });
  };
}

function timeoutSignal(signal, ms) {
  const timer = AbortSignal.timeout(ms);
  return signal ? AbortSignal.any([signal, timer]) : timer;
}
async function readErrorSnippet(response, limit = 2048) {
  if (!response.body) return "";
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let size = 0, text = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (!value || value.byteLength === 0) continue;
      const take = Math.min(limit - size, value.byteLength);
      text += decoder.decode(take === value.byteLength ? value : value.subarray(0, take), { stream: true });
      size += take;
      if (size >= limit) { try { await reader.cancel(); } catch {} break; }
    }
  } catch {
  } finally {
    try { reader.releaseLock(); } catch {}
  }
  return text.slice(0, 200);
}
async function assertOk(response, action) {
  if (response.ok) return;
  const status = response.status;
  const code = status === 403 ? "ASSET_FORBIDDEN" : status === 404 ? "ASSET_NOT_FOUND" :
    status === 413 ? "ASSET_TOO_LARGE" : status === 405 ? "INVALID_REQUEST" :
      action === "upload" ? "ASSET_UPLOAD_FAILED" : "ASSET_DOWNLOAD_FAILED";
  const detail = await readErrorSnippet(response, 2048);
  throw failError(`资源${action === "upload" ? "上传" : "下载"}失败（HTTP ${status}）${detail ? "：" + detail : ""}`, code, status);
}
function assetEndpointOrigin(endpoint, key) {
  const token = key || (endpoint && typeof endpoint === "object" ? endpoint.key : "");
  if (typeof token !== "string" || !token) throw failError("缺少资源访问凭据", "ASSET_AUTH_REQUIRED", 403);
  return token;
}

/**
 * Upload bytes (Uint8Array/ArrayBuffer/Buffer) to <endpoint.origin>/assets/<sha256>.
 * Never follows redirects (so Authorization cannot leak to another origin).
 * Resolves { hash, size }.
 */
export async function uploadAsset(endpoint, data, key, { signal, onProgress, hash, intervalMs = 120 } = {}) {
  const token = assetEndpointOrigin(endpoint, key);
  let raw = data;
  if (typeof Blob !== "undefined" && raw instanceof Blob) raw = new Uint8Array(await raw.arrayBuffer());
  const bytes = toUint8(raw);
  if (bytes.byteLength === 0) throw failError("空资源不允许上传", "INVALID_ASSET", 400);
  if (bytes.byteLength > maxAssetBytes) throw failError("单个资源不能超过 8 MiB", "ASSET_TOO_LARGE", 413);
  const computed = await sha256Hex(bytes);
  if (hash !== undefined && hash !== computed) throw failError("资源摘要与内容不符", "ASSET_HASH_MISMATCH", 400);
  const url = assetUrl(endpoint, computed);

  const options = {
    method: "PUT",
    headers: {
      Authorization: "Bearer " + token,
      "Content-Type": "application/octet-stream",
      "Content-Length": String(bytes.byteLength),
    },
    redirect: "error",
    signal: timeoutSignal(signal, 180000),
  };
  if (typeof onProgress === "function") {
    const report = createProgressMeter(bytes.byteLength, onProgress, { intervalMs });
    let offset = 0;
    const chunkSize = 64 * 1024;
    options.body = new ReadableStream({
      pull(controller) {
        if (offset >= bytes.byteLength) { controller.close(); return; }
        const end = Math.min(offset + chunkSize, bytes.byteLength);
        controller.enqueue(bytes.subarray(offset, end));
        offset = end;
        report(offset);
      },
    });
    options.duplex = "half";
  } else {
    options.body = bytes;
  }
  const response = await fetch(url, options);
  await assertOk(response, "upload");
  return { hash: computed, size: bytes.byteLength };
}

/**
 * Download and verify an asset from <endpoint.origin>/assets/<hash>.
 * Resolves { bytes: Uint8Array, hash, size }. Never follows redirects and never
 * returns bytes whose sha256 does not match `hash`.
 */
export async function downloadAsset(endpoint, hash, key, { signal, onProgress, maxBytes = maxAssetBytes, intervalMs = 120 } = {}) {
  const token = assetEndpointOrigin(endpoint, key);
  if (typeof hash !== "string" || !hashPattern.test(hash)) {
    throw failError("资源摘要格式无效", "INVALID_ASSET_HASH", 400);
  }
  const cap = Number.isSafeInteger(maxBytes) && maxBytes > 0 ? Math.min(maxBytes, maxAssetBytes) : maxAssetBytes;
  const url = assetUrl(endpoint, hash);
  const response = await fetch(url, {
    method: "GET",
    headers: { Authorization: "Bearer " + token, Accept: "application/octet-stream" },
    redirect: "error",
    signal: timeoutSignal(signal, 180000),
  });
  await assertOk(response, "download");
  const cl = response.headers.get("content-length");
  const expected = cl !== null && /^\d+$/.test(cl.trim()) ? Number(cl.trim()) : undefined;
  if (expected !== undefined && expected > cap) {
    try { await response.body?.cancel(); } catch {}
    throw failError("单个资源不能超过大小上限", "ASSET_TOO_LARGE", 413);
  }
  if (!response.body) throw failError("资源响应为空", "ASSET_INVALID", 400);
  const report = createProgressMeter(expected ?? 0, onProgress, { intervalMs });
  const result = await readCapped(response.body, cap, loaded => report(loaded, expected));
  if (result.tooLarge) throw failError("单个资源不能超过大小上限", "ASSET_TOO_LARGE", 413);
  if (result.received === 0 || (expected !== undefined && result.received !== expected)) {
    throw failError("资源大小不符或内容为空", "ASSET_SIZE_MISMATCH", 400);
  }
  report(result.received, result.received);
  if (await sha256Hex(result.bytes) !== hash) {
    throw failError("下载资源摘要校验失败", "ASSET_HASH_MISMATCH", 400);
  }
  return { bytes: result.bytes, hash, size: result.bytes.byteLength };
}
