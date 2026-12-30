// Fixed, application-owned scripts. Only validated JSON data is interpolated.
function run(request) {
  const { Document } = require('/document.js');
  const { Transform } = require('/geometry.js');
  const marker = 'AFFINITY_TOGETHER_RESULT ';
  const fail = (code, message) => { const e = Error(message); e.code = code; throw e; };
  const box = b => {
    const result = { x: b.x, y: b.y, width: b.width, height: b.height };
    if (!Object.values(result).every(Number.isFinite)) fail('UNSUPPORTED_GEOMETRY', 'Non-finite layer bounds');
    return result;
  };
  function capture() {
    const doc = Document.current;
    if (!doc) return { documentId: null, title: '', layers: [], selected: [], revision: null, spreadIndex: null };
    const spread = doc.currentSpread;
    const spreads = doc.spreads.toArray();
    const spreadIndex = spreads.findIndex(s => s.isSameNode(spread));
    if (spreadIndex < 0) fail('UNSUPPORTED_DOCUMENT', 'Current spread is unavailable');
    const selectedNodes = doc.selection.items.toArray().map(item => item.node);
    const nodes = [], layers = [], selected = [];
    function visit(parent, path) {
      parent.children.toArray().forEach((node, index) => {
        if (layers.length >= 2000) fail('DOCUMENT_TOO_LARGE', 'Current spread exceeds 2000 layers');
        const childPath = [...path, index], key = childPath.join('.');
        const type = node[Symbol.toStringTag] || 'Node';
        const geometry = box(node.getSpreadBaseBox(false));
        const locked = node.isEditable === false || node.isLocalEditable === false;
        // Artboards, groups, containers, filters and masks are not translated.
        // Only ordinary top-level leaf objects receive geometry writes.
        const childNodes = node.children.toArray();
        const canMove = !locked && childPath.length === 1 && childNodes.length === 0 &&
          ['ShapeNode', 'PolyCurveNode', 'ArtTextNode', 'FrameTextNode', 'ImageNode', 'RasterNode'].includes(type);
        const layer = { key, path: childPath, parentKey: path.length ? path.join('.') : null,
          name: String(node.userDescription || node.description || node.defaultDescriptionForDisplay || type),
          ...geometry, visible: Boolean(node.isVisible), locked, type,
          depth: path.length, childCount: childNodes.length,
          supportedChanges: locked ? [] : ['name', 'visible', ...(canMove ? ['x', 'y'] : [])] };
        layers.push(layer); nodes.push(node);
        if (selectedNodes.some(selected => selected.isSameNode(node))) selected.push(key);
        visit(node, childPath);
      });
    }
    visit(spread, []);
    let appVersion = '', appBuild = '', platform = '';
    try {
      const { Application } = require('/application.js');
      appVersion = String(Application.version || '');
      appBuild = String(Application.buildVersion || '');
      platform = String(Application.platformName || '');
    } catch {}
    const value = { appVersion, appBuild, platform, documentId: String(doc.sessionUuid), title: String(doc.title || doc.name || ''),
      layers, selected, revision: doc.history.position, spreadIndex,
      bounds: box(spread.getSpreadExtents({ includeSpread: true, includeChildren: false, includeBleed: false })),
      coordinateSpace: 'spread-points', dpi: doc.dpi };
    // Selection/title do not affect the bound targets. Every layer, the history
    // position and spread are checked again inside the mutation script.
    const guard = JSON.stringify({ documentId: value.documentId, spreadIndex,
      revision: value.revision, bounds: value.bounds, layers });
    return { ...value, guard, nodes, doc };
  }
  function clean(c) { const { nodes, doc, ...value } = c; return value; }
  try {
    if (request.action === 'listFonts') {
      const { FontFamily } = require('/fonts.js');
      const names = FontFamily.all.map(f => String(f.name || '')).filter(Boolean);
      console.log(marker + JSON.stringify({ok:true, value:[...new Set(names)].sort()}));
      return;
    }
    if (request.action === 'documentFonts') {
      // Read-only scan of font families used by text nodes in the current document.
      // Never writes commands, never touches font files, degrades safely to [].
      try {
        const doc = Document.current;
        if (!doc) { console.log(marker + JSON.stringify({ok:true, value:[]})); return; }
        const names = new Set();
        const stack = [];
        try { for (const spread of doc.spreads.toArray()) stack.push({ node: spread, depth: 0 }); }
        catch { if (doc.currentSpread) stack.push({ node: doc.currentSpread, depth: 0 }); }
        let visited = 0, totalRuns = 0;
        while (stack.length && visited < 20000 && totalRuns < 60000) {
          const item = stack.pop(), node = item.node;
          if (!node) continue;
          visited++;
          let children = [];
          try { children = node.children.toArray(); } catch {}
          for (let i = children.length - 1; i >= 0; i--) {
            if (item.depth < 64) stack.push({ node: children[i], depth: item.depth + 1 });
          }
          try {
            const type = String(node[Symbol.toStringTag] || '');
            if (node.isTextNode || type.endsWith('TextNode')) {
              const story = node.story || (node.storyInterface ? node.storyInterface.story : null);
              const length = story ? Number(story.length) : 0;
              if (story && Number.isFinite(length) && length > 0) {
                let pos = 0, runs = 0;
                while (pos < length && runs++ < 20000 && totalRuns++ < 60000) {
                  const runEnd = Number(story.getGlyphAttsRunEnd(pos, length));
                  const atts = story.getGlyphAtts(pos);
                  const font = atts ? atts.font : null;
                  const name = font ? String(font.familyName || '') : '';
                  if (name.trim() && name.length <= 200 && names.size < 2000) names.add(name);
                  pos = Number.isFinite(runEnd) && runEnd > pos ? runEnd : length;
                }
              }
            }
          } catch {}
        }
        console.log(marker + JSON.stringify({ok:true, value:[...names].sort()}));
      } catch {
        console.log(marker + JSON.stringify({ok:true, value:[]}));
      }
      return;
    }
    if (request.action === 'directory') {
      const { Application } = require('/application.js');
      console.log(marker + JSON.stringify({ok:true, value:Application.userDesktopPath}));
      return;
    }
    if (request.action === 'openDocument') {
      const doc = Document.load(request.path);
      if (!doc || !Document.current || String(doc.sessionUuid) !== String(Document.current.sessionUuid))
        fail('OPEN_DOCUMENT_FAILED', '请在 Affinity 中切换到刚收到的房间文档');
      const target = doc.spreads.toArray()[request.spread];
      if (!target) fail('OPEN_DOCUMENT_FAILED', '房间文档缺少房主正在编辑的跨页');
      if (!target.isSameNode(doc.currentSpread)) {
        const { DocumentCommand } = require('/commands.js');
        doc.executeCommand(DocumentCommand.createSetCurrentSpread(target), false);
        if (!target.isSameNode(doc.currentSpread)) fail('OPEN_DOCUMENT_FAILED', '请切换到房主的跨页后重试');
      }
      console.log(marker + JSON.stringify({ok:true,value:String(doc.sessionUuid)}));
      return;
    }
    let c = capture();
    if (request.action === 'exportDocument') {
      if (!c.doc || c.documentId !== request.documentId || c.guard !== request.guard)
        fail('DOCUMENT_CHANGED', '建房期间文档已更改，请重新创建房间');
      const { PackageResourcesPolicy } = require('/document.js');
      c.doc.saveAsPackage(request.path, PackageResourcesPolicy.None);
      console.log(marker + JSON.stringify({ok:true,value:true}));
      return;
    }
    if (request.action === 'apply') {
      if (!c.doc || c.documentId !== request.documentId) fail('DOCUMENT_CHANGED', 'The bound document is no longer current');
      if (c.guard !== request.guard) fail('STALE_SNAPSHOT', 'The document changed; refresh before applying');
      const index = c.layers.findIndex(layer => layer.key === request.key);
      if (index < 0) fail('LAYER_CHANGED', 'The bound layer is unavailable');
      const before = c.layers[index], node = c.nodes[index];
      if (before.locked) fail('LAYER_LOCKED', 'The layer is locked or not editable');
      for (const [key, expected] of Object.entries(request.expected)) {
        if (before[key] !== expected) fail('EXPECTED_MISMATCH', 'Expected layer property changed: ' + key);
      }
      for (const key of Object.keys(request.changes)) {
        if (!before.supportedChanges.includes(key)) fail('UNSUPPORTED_CHANGE', 'Unsupported change for this layer: ' + key);
      }
      const start = c.doc.history.position;
      try {
        if ('name' in request.changes) c.doc.setLayerDescription(request.changes.name, node.selfSelection, false);
        if ('visible' in request.changes) c.doc.setVisible(request.changes.visible, node.selfSelection, false);
        if ('x' in request.changes || 'y' in request.changes) {
          const dx = (request.changes.x ?? before.x) - before.x;
          const dy = (request.changes.y ?? before.y) - before.y;
          c.doc.applyTransform(Transform.createTranslate(dx, dy), node.selfSelection, { forcePixelAlignment: false }, false);
        }
        const fresh = capture();
        if (fresh.documentId !== c.documentId || fresh.spreadIndex !== c.spreadIndex) fail('DOCUMENT_CHANGED', 'Document switched during apply');
        const after = fresh.layers.find(layer => layer.key === request.key);
        for (const [key, wanted] of Object.entries(request.changes)) {
          const actual = after?.[key];
          if (typeof wanted === 'number' ? Math.abs(actual - wanted) > 0.0001 || !Number.isFinite(actual) : actual !== wanted) {
            fail('VERIFY_FAILED', 'Affinity did not apply property: ' + key);
          }
        }
        c = fresh;
      } catch (error) {
        // Only commands issued by this synchronous script are undone.
        while (c.doc.history.position > start) {
          const at = c.doc.history.position;
          c.doc.undo();
          if (c.doc.history.position >= at) fail('ROLLBACK_FAILED', 'Could not roll back this apply');
        }
        throw error;
      }
    }
    console.log(marker + JSON.stringify({ ok: true, value: clean(c) }));
  } catch (error) {
    console.log(marker + JSON.stringify({ ok: false, code: error.code || 'HOST_ERROR', error: String(error.message || error) }));
  }
}
// Keep the generated script 100% ASCII so narrow-character bridges on Windows
// (for example ANSI codepage 936) cannot mangle Chinese paths or error strings.
// JS string escapes (\uXXXX) decode back to the exact original string inside Affinity.
export function scriptFor(request) {
  return `(${run.toString()})(${JSON.stringify(request)});`
    .replace(/[^\x20-\x7e\r\n\t]/g, ch => '\\u' + ch.charCodeAt(0).toString(16).padStart(4, '0'));
}
