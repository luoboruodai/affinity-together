import { randomUUID } from 'node:crypto';
import nodePath from 'node:path';
import { open } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { scriptFor } from './script.mjs';
import { maxAssetBytes } from '../core/assets.mjs';
const require = createRequire(import.meta.url);
const { AffinityMCP, toolText } = require('./affinity-mcp.cjs');

export const supportedKeys = Object.freeze(['name', 'visible', 'x', 'y']);
const expectedKeys = new Set([...supportedKeys, 'width', 'height', 'locked', 'type']);
const has = (object, key) => Object.hasOwn(object, key);
function error(code, message) { return Object.assign(Error(message), { code }); }
function normalizeLocalPath(value) {
  const raw = String(value || '');
  return process.platform === 'win32'
    ? nodePath.win32.normalize(raw.replace(/\//g, '\\'))
    : nodePath.normalize(raw);
}
function record(value) {
  return value && typeof value === 'object' && !Array.isArray(value) &&
    [Object.prototype, null].includes(Object.getPrototypeOf(value));
}
function typedValue(key, value) {
  if (key === 'name') return typeof value === 'string' && value.length > 0 && value.length <= 512;
  if (key === 'type') return typeof value === 'string' && value.length <= 100;
  if (key === 'visible' || key === 'locked') return typeof value === 'boolean';
  return typeof value === 'number' && Number.isFinite(value) && Math.abs(value) <= 10000000;
}
function validate(request) {
  if (!record(request) || Object.keys(request).some(key => !['documentId', 'layerId', 'changes', 'expected'].includes(key))) {
    throw error('INVALID_REQUEST', 'Apply requires only documentId, layerId, changes and expected');
  }
  const { documentId, layerId, changes, expected } = request;
  if (typeof documentId !== 'string' || !documentId || documentId.length > 200 ||
      typeof layerId !== 'string' || !layerId || layerId.length > 200 || !record(changes) || !record(expected)) {
    throw error('INVALID_REQUEST', 'Invalid document/layer binding or property objects');
  }
  if (!Object.keys(changes).length) throw error('INVALID_REQUEST', 'No changes supplied');
  for (const [key, value] of Object.entries(changes)) {
    if (!supportedKeys.includes(key) || !typedValue(key, value)) throw error('INVALID_CHANGE', 'Unsupported change or invalid value: ' + key);
    if (!has(expected, key)) throw error('EXPECTED_REQUIRED', 'Expected must include each changed property: ' + key);
  }
  for (const [key, value] of Object.entries(expected)) {
    if (!expectedKeys.has(key) || !typedValue(key, value)) throw error('INVALID_EXPECTED', 'Unsupported expected property or value: ' + key);
  }
  // Copy only the typed fields. In particular, no supplied script is accepted.
  return { documentId, layerId, changes: { ...changes }, expected: { ...expected } };
}

/** Node >=22. Connects lazily to Affinity's trusted loopback MCP; starts no server. */
export function createHost({ url, requestTimeout = 15000 } = {}) {
  const client = new AffinityMCP({ url, requestTimeout });
  let stopped = false, queue = Promise.resolve(), binding = null, preambleRead = false, fontCache = null;
  function enqueue(task) {
    const next = queue.then(() => {
      if (stopped) throw error('HOST_CLOSED', 'Host adapter is closed');
      return task();
    });
    queue = next.catch(() => {});
    return next;
  }
  async function connect() {
    if (client.ready) return;
    try {
      await client.connect();
      const readPreamble = () => client.callTool('read_sdk_documentation_topic', { filename: 'preamble' });
      try { await readPreamble(); }
      catch (cause) {
        // Affinity can briefly return this while bringing its SDK library online.
        if (cause.message !== 'File not found') throw cause;
        await client.callTool('list_sdk_documentation', {});
        await readPreamble();
      }
      preambleRead = true;
    } catch (cause) {
      client.close();
      throw error('HOST_UNAVAILABLE', 'Affinity local scripting connection unavailable: ' + cause.message);
    }
  }
  async function execute(request) {
    if (!preambleRead) throw error('HOST_UNAVAILABLE', 'Affinity SDK preamble was not read');
    const response = await client.callTool('execute_script', { script: scriptFor(request) });
    const line = toolText(response).split(/\r?\n/).find(line => line.startsWith('AFFINITY_TOGETHER_RESULT '));
    if (!line) throw error('HOST_PROTOCOL_ERROR', 'Affinity returned no structured snapshot');
    const result = JSON.parse(line.slice('AFFINITY_TOGETHER_RESULT '.length));
    if (!result.ok) throw error(result.code || 'HOST_ERROR', result.error || 'Affinity operation failed');
    return result.value;
  }
  function present(raw, retainIds = false) {
    const same = binding && binding.raw.documentId === raw.documentId && binding.raw.spreadIndex === raw.spreadIndex;
    const reuse = same && (retainIds || binding.raw.guard === raw.guard);
    const old = reuse ? binding.ids : new Map();
    const ids = new Map(raw.layers.map(layer => [layer.key, old.get(layer.key) || randomUUID()]));
    const layers = raw.layers.map(({ key, parentKey, ...layer }) => ({
      id: ids.get(key), parentId: parentKey === null ? null : ids.get(parentKey), ...layer
    }));
    binding = { raw, ids };
    const { guard, selected, ...metadata } = raw;
    return { ...metadata, layers, selected: selected.map(key => ids.get(key)).filter(Boolean),
      capabilities: { changes: [...supportedKeys], preview: client.tools.includes('render_spread'),
        maxLayers: 2000, layerIdentity: 'snapshot-bound-path', geometry: 'top-level-leaf-translation' } };
  }
  async function withPreview(raw, enabled, retainIds = false) {
    let image;
    let previewStatus = enabled ? 'unavailable' : 'disabled';
    if (enabled && raw.documentId && client.tools.includes('render_spread')) {
      try {
        const rendered = await client.callTool('render_spread', {
          document_session_uuid: raw.documentId, spread_index: raw.spreadIndex
        });
        const candidate = rendered.content?.find(item => item.type === 'image' &&
          ['image/jpeg', 'image/png'].includes(item.mimeType) && typeof item.data === 'string' &&
          item.data.length <= 8 * 1024 * 1024 && /^[A-Za-z0-9+/]*={0,2}$/.test(item.data));
        // Render and metadata are separate SDK calls. Never attach an image from
        // a document/spread that switched, or a state that changed while rendering.
        const after = await execute({ action: 'snapshot' });
        if (after.guard !== raw.guard) { raw = after; retainIds = false; previewStatus = 'changed-during-render'; }
        else if (candidate) { image = candidate; previewStatus = 'ready'; }
      } catch { previewStatus = 'render-unavailable'; }
    }
    const value = present(raw, retainIds);
    value.previewStatus = previewStatus;
    if (image) {
      value.preview = `data:${image.mimeType};base64,${image.data}`;
      value.previewMime = image.mimeType;
      value.previewMaxDimension = 1024;
    }
    return value;
  }
  return {
    documentDirectory() {
      return enqueue(async () => { await connect(); return execute({action:'directory'}); });
    },
    listFonts({ refresh = false } = {}) {
      return enqueue(async () => {
        if (fontCache && !refresh) return [...fontCache];
        await connect();
        const list = await execute({ action: 'listFonts' });
        fontCache = Array.isArray(list) ? list.filter(n => typeof n === 'string') : [];
        return [...fontCache];
      });
    },
    documentFonts() {
      // Read-only: family names used by current-document text layers. Safe [] on
      // any transport/SDK shortfall; never returns font files or mutates document.
      return enqueue(async () => {
        try {
          await connect();
          const list = await execute({ action: 'documentFonts' });
          if (!Array.isArray(list)) return [];
          return [...new Set(list.filter(name => typeof name === 'string' && name.trim() && name.length <= 80))].sort();
        } catch {
          return [];
        }
      });
    },
    captureAssetLayer(layerId) {
      // Read-only capture using render_spread. Verifies bound snapshot/layer
      // identity before and after rendering. Returns scope:'spread' honestly and
      // leaves sending/uploading to explicit caller action.
      if (typeof layerId !== 'string' || !layerId || layerId.length > 200)
        return Promise.reject(error('INVALID_REQUEST', 'captureAssetLayer requires a bound layerId'));
      return enqueue(async () => {
        if (!binding || !binding.raw.documentId) throw error('DOCUMENT_CHANGED', 'Snapshot the bound document first');
        if (![...binding.ids.values()].includes(layerId)) throw error('LAYER_CHANGED', 'Layer binding expired; refresh before capturing');
        await connect();
        if (!client.tools.includes('render_spread'))
          throw error('CAPABILITY_UNAVAILABLE', '当前连接不支持 render_spread，无法只读捕获图层资源');
        const before = await execute({ action: 'snapshot' });
        if (before.documentId !== binding.raw.documentId || before.spreadIndex !== binding.raw.spreadIndex)
          throw error('DOCUMENT_CHANGED', '当前文档或跨页已切换，请刷新后重试捕获');
        if (before.guard !== binding.raw.guard)
          throw error('STALE_SNAPSHOT', '文档在快照后已更改，请刷新后再捕获资源');
        let rendered;
        try {
          rendered = await client.callTool('render_spread', {
            document_session_uuid: before.documentId, spread_index: before.spreadIndex
          });
        } catch (cause) {
          throw error('CAPABILITY_UNAVAILABLE', '只读渲染跨页预览失败：' + cause.message);
        }
        const after = await execute({ action: 'snapshot' });
        if (after.documentId !== before.documentId || after.spreadIndex !== before.spreadIndex)
          throw error('DOCUMENT_CHANGED', '渲染期间文档或跨页已切换，已丢弃捕获结果');
        if (after.guard !== before.guard)
          throw error('STALE_SNAPSHOT', '渲染期间文档发生变化，已丢弃不匹配的捕获结果');
        const candidate = rendered?.content?.find(item => item?.type === 'image' &&
          ['image/png', 'image/jpeg'].includes(item?.mimeType) && typeof item.data === 'string' &&
          item.data.length <= Math.ceil(maxAssetBytes / 3) * 4 + 8);
        if (!candidate) throw error('CAPABILITY_UNAVAILABLE', 'render_spread 未返回可用的 PNG/JPEG 图像');
        if (!/^[A-Za-z0-9+/]*={0,2}$/.test(candidate.data)) throw error('HOST_PROTOCOL_ERROR', '渲染返回了无效的 base64 数据');
        const bytes = new Uint8Array(Buffer.from(candidate.data, 'base64'));
        if (!bytes.byteLength || bytes.byteLength > maxAssetBytes)
          throw error('ASSET_TOO_LARGE', '捕获资源为空或超过 8 MiB 上限');
        return { bytes, mime: candidate.mimeType, scope: 'spread' };
      });
    },
    exportDocument(path, documentId) {
      return enqueue(async () => {
        if (!binding || binding.raw.documentId !== documentId) throw error('DOCUMENT_CHANGED', '请重新选择建房文档');
        return execute({action:'exportDocument', path: normalizeLocalPath(path), documentId, guard:binding.raw.guard});
      });
    },
    openDocument(path, spread = 0) {
      return enqueue(async () => {
        const target = normalizeLocalPath(path);
        const file = await open(target,'r');
        let size = 0;
        try {
          const header = Buffer.alloc(4);
          const {bytesRead} = await file.read(header,0,4,0);
          size = (await file.stat()).size;
          if (bytesRead !== 4 || header.toString('hex') !== '00ff4b41')
            throw error('INVALID_DOCUMENT', '收到的文件不是 Affinity 原生文档');
        } finally { await file.close(); }
        await connect();
        // Windows Defender / OneDrive / narrow-path bridges can briefly report
        // NO_SUCH_FILE_OR_DIRECTORY for a file Node already verified on disk.
        const maxAttempts = 6, delayMs = 200;
        for (let attempt = 1; ; attempt++) {
          try {
            return await execute({action:'openDocument', path: target, spread});
          } catch (err) {
            const missing = err.code === 'NO_SUCH_FILE_OR_DIRECTORY' ||
              /NO_SUCH_FILE_OR_DIRECTORY/.test(String(err.message || ''));
            if (!missing || attempt >= maxAttempts) {
              if (missing) {
                throw error('OPEN_DOCUMENT_NOT_FOUND',
                  `文档已下载并通过校验，但 Affinity 无法打开它（NO_SUCH_FILE_OR_DIRECTORY，已重试 ${maxAttempts} 次）。大小 ${size} B，路径：${target}。请检查 Affinity 设置中的「桌面文件访问」权限，或确认该路径未被 OneDrive/安全软件占用。`);
              }
              throw err;
            }
            await new Promise(resolve => setTimeout(resolve, delayMs));
          }
        }
      });
    },
    snapshot(options = {}) {
      if (!record(options) || Object.keys(options).some(key => key !== 'preview') ||
          has(options, 'preview') && typeof options.preview !== 'boolean') {
        return Promise.reject(error('INVALID_REQUEST', 'Snapshot accepts only a boolean preview option'));
      }
      return enqueue(async () => {
        await connect();
        return withPreview(await execute({ action: 'snapshot' }), options.preview !== false);
      });
    },
    apply(input) {
      let request;
      try { request = validate(input); } catch (cause) { return Promise.reject(cause); }
      return enqueue(async () => {
        await connect();
        if (!binding || binding.raw.documentId !== request.documentId) throw error('DOCUMENT_CHANGED', 'Snapshot the bound document first');
        const entry = [...binding.ids].find(([, id]) => id === request.layerId);
        if (!entry) throw error('LAYER_CHANGED', 'Layer binding expired; refresh before applying');
        const key = entry[0], before = binding.raw.layers.find(layer => layer.key === key);
        for (const [property, expected] of Object.entries(request.expected)) {
          if (before[property] !== expected) throw error('EXPECTED_MISMATCH', 'Expected property differs from bound snapshot: ' + property);
        }
        const fresh = await execute({ action: 'apply', documentId: request.documentId,
          key, changes: request.changes, expected: request.expected, guard: binding.raw.guard });
        return withPreview(fresh, false, true);
      });
    },
    close() { stopped = true; binding = null; client.close(); }
  };
}
