import { boardOf, compatible, diff, signature } from "./model.mjs";
import { call, decodeInvite, serve, relayURL } from "./room.mjs";

import { isRoomCode } from "./document-protocol.mjs";
import { exportCopy, uploadCopy, receiveCopy } from "./documents.mjs";
import { isValidReactionEmoji } from "./room-state.mjs";

export class Session {
  constructor(host, emit) {
    this.host = host;
    this.emit = emit;
    this.cursor = null;
    this.interaction = false;
    this.selection = [];
    this.ended = false;
    this.abort = new AbortController();
    this.paused = "";
    this.status = "";
    this.spectator = false;
    this.affinityVersion = null;
    this.localView = null;
    this.sentViewJson = "null";
    this.sentAffinityVersionJson = undefined;
    this.viewReporting = false;
    this.reportedViews = new Map();
    this.viewPush = Promise.resolve();
    this.peers = [];
    this.feed = [];
    this.entries = [];
    this.capabilities = { replies: false, reactionToggles: false, persistentEntries: false, pointComments: false };
    this.rev = -1;
    this.feedSeq = -1;
    this.lastSeen = 0;
  }
  checkActive() {
    if (this.ended || this.abort.signal.aborted) throw Object.assign(Error("连接已取消"), { code: "CANCELLED" });
  }
  progress(operation, stage, message, active = true, extra = null) {
    if (!this.ended || operation === "leave")
      this.emit({ type: "progress", operation, stage, message, active, ...(extra || {}) });
  }
  async waiting(task) {
    this.checkActive();
    const signal = this.abort.signal;
    let stop;
    try {
      return await Promise.race([task, new Promise((_, reject) => {
        stop = () => reject(signal.reason);
        signal.addEventListener("abort", stop, { once: true });
      })]);
    } finally { signal.removeEventListener("abort", stop); }
  }
  async slow(stage, message, task) {
    let shown = false;
    const timer = setTimeout(() => { shown = true; this.progress("sync", stage, message); }, 900);
    try { return await task(); }
    finally { clearTimeout(timer); if (shown) this.progress("sync", stage, "", false); }
  }
  async start({ mode, name, token, address, port, transport = "direct", relayURL: configuredRelay,
    relaxedJoin = false, allowSpectatorFallback = false, allowAnyBaseline = false }) {
    if (!["create", "join"].includes(mode)) throw Error("房间操作无效");
    const signal = this.abort.signal, fileRoom = mode === "create" && transport === "relay" && typeof this.host.exportDocument === "function";
    let opened, received, remoteDocName = "";
    const skipCopy = mode === "join" && relaxedJoin === true;
    if (mode === "create" && transport === "relay" || mode === "join" && isRoomCode(token))
      this.relayURL = relayURL(configuredRelay);
    if (mode === "join" && isRoomCode(token)) {
      this.progress("start","resolvingInvite","正在查找房间…");
      const room = await call(this.relayURL,{op:"resolve",code:token},undefined,{signal,timeout:15000});
      this.endpoint = decodeInvite(room.token);
      if (room.document && typeof room.document.name === "string") remoteDocName = room.document.name;
      if (this.endpoint.relayURL !== this.relayURL) throw Error("房间服务返回了不同的文档地址");
      if (!skipCopy) {
        this.progress("start","downloadingDocument","正在接收房主的文档…");
        received = true;
        opened = await receiveCopy(this.host,this.endpoint,room.document,signal,() =>
          this.progress("start","openingDocument","正在 Affinity 中打开房间文档…"),
          stats => this.progress("start","downloadingDocument","正在接收房主的文档…",true,stats));
      }
    } else if (mode === "join") this.endpoint = decodeInvite(token);
    this.checkActive();
    this.progress("start","readingDocument","正在读取 Affinity 文档…");
    let snap = null;
    try {
      snap = await this.waiting(fileRoom || received ? this.host.snapshot({preview:false}) : this.host.snapshot());
    } catch (e) {
      if (!skipCopy) throw e;
    }
    this.checkActive();
    const hasUsableSnap = !!(snap && snap.documentId && Array.isArray(snap.layers) && snap.layers.length && snap.bounds);
    if (opened && (!snap || snap.documentId !== opened)) throw Error("活动文档已切换，请重新加入房间");
    if (hasUsableSnap) {
      this.local = boardOf(snap);
      if (!fileRoom && !received && snap.preview) this.local.art = signature(snap.preview);
      this.doc = snap.documentId;
      this.title = snap.title;
      this.spread = snap.spreadIndex ?? 0;
      if (snap.appVersion || snap.appBuild) this.affinityVersion = { version: String(snap.appVersion || ""), build: String(snap.appBuild || ""), platform: String(snap.platform || "") };
    } else {
      // Spectator-only fallback when local Affinity has no usable document open.
      snap = { documentId: "spectator-local", selected: [], layers: [] };
      this.local = { spread: 0, bounds: { x: 0, y: 0, width: 1000, height: 1000 },
        layers: [{ parent: -1, kind: "ShapeNode", group: false, movable: false, locked: false, x: 0, y: 0, width: 100, height: 100, name: "未绑定工程", visible: true }] };
      this.doc = snap.documentId;
      this.title = "未绑定工程（仅聊天）";
      this.spread = 0;
    }
    const remoteTitle = remoteDocName.replace(/\.afpackage$/i, "").trim();
    if (remoteTitle && !this.spectator && received) this.title = remoteTitle;
    if (mode === "create") {
      this.progress("start", "creatingRoom", transport === "relay" ? "正在建立 HTTPS 公网房间…" : "正在建立局域网房间…");
      if (transport === "relay") {
        let copy;
        try {
          if (fileRoom) {
            this.progress("start","sharingDocument","正在准备房主的文档副本…");
            copy = await exportCopy(this.host,snap,signal);
          }
          const created = await call(this.relayURL,{op:"create",board:this.local,...(allowAnyBaseline ? {allowAnyBaseline:true} : {}),...(copy ? {document:copy.document} : {})},undefined,{signal,timeout:15000});
          this.endpoint = decodeInvite(created.token);
          this.ownerKey = created.ownerKey;
          this.relay = { close: () => call(this.endpoint.origin, { op: "destroy" }, this.ownerKey) };
          if (copy) {
            if (this.endpoint.relayURL !== this.relayURL || !isRoomCode(created.code)) throw Error("房间服务尚未启用文档共享");
            this.progress("start","sharingDocument","正在上传房间文档…");
            await uploadCopy(copy,this.endpoint,this.ownerKey,signal,
              stats => this.progress("start","sharingDocument","正在上传房间文档…",true,stats));
          }
          this.invite = copy ? created.code : created.token;
        } finally { if (copy) await copy.remove(); }
      } else {
        this.relay = await serve(structuredClone(this.local), { address, port, allowAnyBaseline });
        this.invite = this.relay.token;
        this.alternatives = this.relay.alternatives;
        this.endpoint = this.relay.local;
      }
    } else this.invite = token;
    this.checkActive();
    this.progress("start", "joiningRoom", "正在验证文档并加入房间…");
    const doJoin = (relaxed) => call(this.endpoint.origin, {
      op: "join", name, invite: this.endpoint.key, baseline: signature(this.local),
      ...(relaxed ? { relaxed: true } : {}),
      ...(this.affinityVersion ? { affinityVersion: this.affinityVersion } : {}),
      ...(this.ownerKey ? { ownerKey: this.ownerKey } : {}),
    }, undefined, { signal: this.abort.signal });
    let result;
    if (relaxedJoin) {
      try { result = await doJoin(true); }
      catch (e) {
        if (e.code === "BASELINE_MISMATCH") throw Error("该房间暂未开启「允许不同工程仅聊天加入」，请改用普通加入，或让房主开启允许后再试");
        throw e;
      }
      if (result.spectator !== true) this.spectator = false;
    } else {
      try { result = await doJoin(false); }
      catch (e) {
        if (e.code !== "BASELINE_MISMATCH" || !allowSpectatorFallback) throw e;
        // Automatic chat-only fallback: re-anchor to current local document without touching it.
        try {
          const fresh = await this.host.snapshot({ preview: false });
          if (fresh && fresh.documentId && fresh.layers?.length && fresh.bounds) {
            this.local = boardOf(fresh); this.doc = fresh.documentId; this.title = fresh.title; this.spread = fresh.spreadIndex ?? 0;
            if (fresh.appVersion || fresh.appBuild) this.affinityVersion = { version: String(fresh.appVersion || ""), build: String(fresh.appBuild || ""), platform: String(fresh.platform || "") };
          }
        } catch {}
        try { result = await doJoin(true); }
        catch (retryError) { if (retryError.code === "BASELINE_MISMATCH") throw e; throw retryError; }
      }
    }
    this.spectator = result.spectator === true;
    if (skipCopy && !this.spectator) {
      await call(this.endpoint.origin, { op: "leave" }, result.key, { signal: this.abort.signal }).catch(() => {});
      throw Error("房间服务未启用仅聊天，已取消加入且未改动本地文档");
    }
    this.key = result.key;
    this.sentAffinityVersionJson = JSON.stringify(this.affinityVersion || null);
    this.sentViewJson = "null";
    this.checkActive();
    this.id = result.id;
    this.accept(result);
    this.record(snap);
    this.emit({ type: "joined", id: this.id, ownsRoom: Boolean(this.relay), token: this.invite,
      alternatives: this.alternatives || [], title: this.title, bounds: this.local.bounds, spread: this.spread ?? 0, spectator: this.spectator,
      transport: this.endpoint.transport || "direct", relayURL: this.endpoint.relayURL || "" });
    this.progress("start", "complete", "", false);
    this.publish();
    this.scheduleFontReport();
    this.schedulePresence();
    if (!this.spectator) this.scheduleHost();
  }
  scheduleFontReport() {
    if (this.spectator || this.ended || typeof this.host.documentFonts !== "function") return;
    let timer;
    this.fontsTask = Promise.race([
      Promise.resolve().then(() => this.host.documentFonts()),
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(Error("字体读取超时")), 4000);
        timer.unref?.();
      }),
    ]).then(async fonts => {
      if (this.spectator || this.ended || !Array.isArray(fonts)) return;
      const out = [], seen = new Set();
      for (const item of fonts) {
        if (typeof item !== "string") continue;
        const name = item.trim().slice(0, 80);
        if (!name || seen.has(name)) continue;
        seen.add(name); out.push(name);
        if (out.length >= 150) break;
      }
      if (!out.length || this.spectator || this.ended) return;
      await this.request({ op: "sync", fonts: out });
    }).catch(() => {}).finally(() => clearTimeout(timer));
  }
  record(snap) {
    this.snap = snap;
    const ids = new Set(snap.selected);
    this.selection = snap.layers.flatMap((l, i) => (ids.has(l.id) ? [i] : []));
  }
  accept(result) {
    if (result.board && result.rev >= this.rev) {
      this.remote = result.board;
      this.rev = result.rev;
    }
    if (result.peers && (result.clock ?? 0) >= this.lastSeen) {
      this.peers = result.peers;
      this.lastSeen = result.clock ?? 0;
      if (this.viewReporting && Array.isArray(result.peers)) this.emitViewChanges(result.peers);
    }
    if (result.capabilities) this.capabilities = {
      replies: result.capabilities.replies === true,
      reactionToggles: result.capabilities.reactionToggles === true,
      persistentEntries: result.capabilities.persistentEntries === true,
      pointComments: result.capabilities.pointComments === true,
    };
    const sequence = result.feedSeq ?? result.feed?.at(-1)?.id ?? 0;
    if (result.feed && sequence >= this.feedSeq) {
      this.feed = result.feed;
      if (Array.isArray(result.entries)) this.entries = result.entries;
      else {
        // Legacy hosts only return a rolling feed. Keep conversation items this
        // client has actually seen; history dropped before joining is unavailable.
        const known = new Map(this.entries.map(e => [e.id, e]));
        for (const e of result.feed) if (["comment", "chat", "reply"].includes(e.kind)) known.set(e.id, e);
        this.entries = [...known.values()].sort((a, b) => a.id - b.id).map(e => ({
          ...e, rootId: e.rootId ?? e.id, reactions: e.reactions ?? []
        }));
      }
      this.feedSeq = sequence;
    }

  }
  request(data) {
    return call(
      this.endpoint.origin,
      { ...data, rev: data.rev ?? this.rev, feedSeq: data.feedSeq ?? this.feedSeq },
      this.key,
      { signal: this.abort.signal },
    );
  }
  publish() {
    if (this.ended) return;
    const b = this.local.bounds,
      box = (row) => ({
        x: (row.x - b.x) / b.width,
        y: (row.y - b.y) / b.height,
        w: row.width / b.width,
        h: row.height / b.height,
      });
    const visible = index => {
      const visited = new Set();
      while (index >= 0) {
        if (visited.has(index)) return false;
        visited.add(index);
        const row = this.local.layers[index];
        if (!row || !row.visible) return false;
        index = row.parent ?? -1;
      }
      return true;
    };
    const myVer = String(this.affinityVersion?.version || "");
    const peers = this.peers.map(p => {
      const peerVer = String(p.affinityVersion?.version || "");
      const verTag = peerVer && myVer && peerVer !== myVer ? "版本 " + peerVer : "";
      return {
      ...p,
      action: verTag ? (p.action ? p.action + " · " : "") + verTag : p.action,
      boxes: p.selection.filter(visible).map(i => this.local.layers[i]).map(box),
      editBoxes: (p.edits || []).filter(edit => !p.selection.includes(edit.index) && visible(edit.index))
        .map(edit => ({ ...box(this.local.layers[edit.index]), index: edit.index,
          time: edit.time, text: edit.text })),
      };
    });
    const names = this.local.layers.map(l => l.name || "未命名图层");
    const layerName = entry => ({ ...entry, layer: entry.index != null ? names[entry.index] : undefined });
    const feed = this.feed.map(layerName), entries = this.entries.map(layerName);
    const anchor = event => {
      if (event.index == null) return event.at;
      if (!visible(event.index)) return null;
      const row = this.local.layers[event.index];
      return { x: (row.x + row.width - b.x) / b.width, y: (row.y - b.y) / b.height };
    };
    const marks = [];
    for (const entry of entries) {
      if (entry.kind !== "comment") continue;
      const at = anchor(entry);
      const participants = new Map();
      for (const author of [entry, ...entries.filter(e => e.kind === "reply" && (e.rootId ?? e.target) === entry.id)]) {
        const id = author.authorId ?? JSON.stringify([author.name, author.color]);
        if (!participants.has(id)) participants.set(id, { id, name: author.name, color: author.color });
      }
      if (at) marks.push({ kind: "comment", ...at, id: entry.id, name: entry.name,
        participants: [...participants.values()],
        color: entry.color, body: entry.body, time: entry.time,
        replyCount: entry.replyCount ?? entries.filter(e => e.kind === "reply" && (e.rootId ?? e.target) === entry.id).length,
        text: "评论 #" + entry.id });
    }
    const latestReactions = new Map();
    for (const event of feed) if (event.kind === "reaction") {
      const key = event.target == null ? "free:" + event.id :
        JSON.stringify([event.target, event.authorId ?? event.name, event.body]);
      latestReactions.set(key, event);
    }
    for (const event of latestReactions.values()) {
      if (event.reactionActive === false || Math.abs(Date.now() - event.time) >= 5000) continue;
      let source = event, rootId = event.rootId;
      if (event.target != null) {
        const target = entries.find(e => e.id === event.target);
        const root = target && entries.find(e => e.id === (target.rootId ?? target.id));
        if (!root || root.kind !== "comment") continue;
        source = root; rootId = root.id;
      }
      const at = anchor(source);
      if (at) marks.push({ kind: "reaction", ...at, id: event.id, name: event.name,
        color: event.color, body: event.body, text: event.body, time: event.time,
        target: event.target ?? null, rootId: rootId ?? null });
    }
    const update = {
      type: "state",
      capabilities: this.capabilities,
      peers,
      feed,
      entries,
      marks,
      paused: this.spectator ? "" : this.paused,
      status: this.status,
      spectator: this.spectator,
      spread: this.spread,
      roomClosed: this.roomClosed === true,
      selection: this.spectator ? [] : this.selection.map((i) => names[i]),
      calibratable: !this.spectator && !!this.snap && !this.paused && !this.status,
    };
    const fingerprint = JSON.stringify(update);
    if (fingerprint !== this.lastPublished) {
      this.emit(update);
      this.lastPublished = fingerprint;
    }
  }
  schedulePresence() {
    if (this.ended) return;
    this.presenceTimer = setTimeout(async () => {
      const verJson = JSON.stringify(this.affinityVersion || null);
      const sendVer = verJson !== this.sentAffinityVersionJson;
      const viewJson = JSON.stringify(this.localView ?? null);
      const sendView = !this.spectator && viewJson !== this.sentViewJson;
      try {
        const r = await this.request({
          op: "sync",
          cursor: this.spectator || this.paused ? null : this.cursor,
          selection: this.spectator || this.paused ? [] : this.selection,
          interaction: !this.spectator && !this.paused && this.interaction,
          ...(sendVer ? { affinityVersion: this.affinityVersion } : {}),
          ...(sendView ? { view: this.localView } : {}),
        });
        if (sendVer) this.sentAffinityVersionJson = verJson;
        if (sendView) this.sentViewJson = viewJson;
        this.accept(r);
        this.status = "";
        this.presenceFailures = 0;
      } catch (e) {
        this.presenceFailures = (this.presenceFailures || 0) + 1;
        if (e.code === "ROOM_CLOSED") {
          this.roomClosed = true;
          this.paused = e.message;
          this.status = e.message;
          clearTimeout(this.hostTimer);
        } else if (e.transient && this.presenceFailures < 3) {
          // Tolerate brief network/proxy hiccups without flashing a warning banner.
        } else {
          this.status = e.message;
        }
      }
      this.publish();
      if (!this.roomClosed) this.schedulePresence();
    }, 85);
  }
  scheduleHost() {
    if (this.ended || this.paused || this.spectator) return;
    this.hostTimer = setTimeout(async () => {
      try {
        await this.step();
        this.hostFailures = 0;
      } catch (e) {
        if (this.ended) return;
        this.hostFailures = (this.hostFailures || 0) + 1;
        if ((e.transient || e.code === "CANCELLED") && this.hostFailures < 5) {
          // Transient network timeout: retry next tick instead of permanently pausing sync.
        } else {
          this.paused = e.message;
          this.cursor = null;
          this.selection = [];
        }
      }
      this.publish();
      this.scheduleHost();
    }, 550);
  }
  async step() {
    if (this.spectator || this.ended) return;
    const snap = await this.slow("readingDocument", "正在读取文档，同步将在读取完成后继续…", () => this.host.snapshot({ preview: false }));
    if (this.ended) return;
    if (snap.documentId !== this.doc || (snap.spreadIndex ?? 0) !== this.spread)
      throw Error("活动文档或跨页已切换。请回到原文档后恢复");
    let local = boardOf(snap);
    const mine = diff(this.local, local).flatMap((op) => {
      const before = {},
        after = {};
      for (const key of Object.keys(op.after)) {
        if (this.remote.layers[op.index][key] === op.after[key]) continue;
        before[key] = op.before[key];
        after[key] = op.after[key];
      }
      return Object.keys(after).length
        ? [{ index: op.index, before, after }]
        : [];
    });
    if (mine.length) {
      const result = await this.request({ op: "edit", ops: mine });
      if (this.ended) return;
      this.accept(result);
    }
    const target = structuredClone(this.remote);
    const incoming = diff(local, target);
    let current = snap;
    for (const op of incoming) {
      if (this.ended) return;
      const layer = current.layers[op.index];
      // Check the unrounded host values against the expected 0.001 pt network precision.
      const expected = Object.fromEntries(
        Object.keys(op.before).map((k) => [k, layer[k]]),
      );
      if (
        Object.keys(expected).some(
          (k) => local.layers[op.index][k] !== op.before[k],
        )
      )
        throw Error("图层在应用期间发生变化，同步已暂停");
      current = await this.slow("applyingChanges", "正在将协作者的修改写入 Affinity…", () => this.host.apply({
        documentId: this.doc,
        layerId: layer.id,
        changes: op.after,
        expected,
      }));
      if (
        current.documentId !== this.doc ||
        (current.spreadIndex ?? 0) !== this.spread
      )
        throw Error("活动文档已切换");
      const applied = boardOf(current),
        planned = structuredClone(local);
      Object.assign(planned.layers[op.index], op.after);
      if (diff(planned, applied).length)
        throw Error("宿主结果与预期不同，已暂停后续写入");
      local = applied;
    }
    this.local = local;
    this.record(current);
  }
  setLocalView(view) {
    this.localView = view && typeof view === "object" && !Array.isArray(view) ? { ...view } : null;
    if (this.ended || this.spectator || !this.key) return;
    // Latest-value coalescing: at most one request in flight plus one pending
    // slot, so bursts of view updates never queue unbounded requests.
    // Transient failures are retried with bounded backoff; if still unsent after
    // pump retries, sentViewJson stays dirty so schedulePresence retries too.
    this.pendingViewSet = true;
    if (this.viewSending) return;
    this.viewSending = true;
    this.viewPush = (async () => {
      let failures = 0;
      try {
        while (!this.ended && !this.spectator && this.key) {
          const payload = this.localView;
          const payloadJson = JSON.stringify(payload ?? null);
          this.pendingViewSet = false;
          try {
            const r = await this.request({ op: "sync", view: payload });
            this.sentViewJson = payloadJson;
            this.accept(r);
            this.publish();
            failures = 0;
            if (payloadJson === JSON.stringify(this.localView ?? null) && !this.pendingViewSet) break;
          } catch {
            failures++;
            if (failures >= 4 || this.ended || this.spectator) break;
            await new Promise(resolve => setTimeout(resolve, 80 * failures));
            if (JSON.stringify(this.localView ?? null) !== payloadJson) failures = 0;
          }
        }
      } finally { this.viewSending = false; }
    })();
  }
  setViewReporting(enabled) {
    const on = enabled === true && !this.spectator;
    if (this.viewReporting === on) return;
    this.viewReporting = on;
    this.reportedViews.clear();
    // Emit existing peer views immediately so a stationary target is not missed.
    if (on && Array.isArray(this.peers)) this.emitViewChanges(this.peers);
  }
  emitViewChanges(peersList) {
    if (!this.viewReporting || this.spectator) return;
    for (const p of peersList) {
      if (!p || p.id === this.id) continue;
      if (!p.view || typeof p.view !== "object") { this.reportedViews.delete(p.id); continue; }
      const key = JSON.stringify(p.view);
      if (this.reportedViews.get(p.id) === key) continue;
      this.reportedViews.set(p.id, key);
      this.emit({ type: "view", from: p.id, view: p.view });
    }
  }
  async say(kind, text, target, at, requestId) {
    if (kind === "reply" && !this.capabilities.replies)
      throw Error("当前房间版本不支持文字回复。请升级房主后重试；也可另发普通发言");
    const explicitPoint = at !== undefined;
    let packet;
    if (this.spectator) {
      packet = { op: "say", kind, text, target, requestId };
      if (kind === "comment") {
        if (!explicitPoint || !at || ![at.x, at.y].every(n => Number.isFinite(n) && n >= 0 && n <= 1))
          throw Error("仅聊天模式发表评论需要指定有效点位");
        packet.index = null; packet.at = at; packet.anchor = "point";
      }
    } else {
      packet = {
        op: "say", kind, text, target, requestId,
        index: explicitPoint ? null : this.selection[0],
        at: explicitPoint ? at : this.cursor ?? this.lastPoint,
        ...(explicitPoint ? { anchor: "point" } : {}),
      };
    }
    // A manual retry must keep the original canvas anchor even if the selection moved.
    if (requestId) {
      this.unsent ??= new Map();
      if (!this.unsent.has(requestId)) this.unsent.set(requestId, packet);
    }
    const sentPacket = requestId ? this.unsent.get(requestId) : packet;
    let result;
    try {
      result = await this.request(sentPacket);
      if (requestId && this.unsent?.get(requestId) === sentPacket) this.unsent.delete(requestId);
    } catch (error) {
      result = await this.reactionFallbackResult(sentPacket, error);
    }
    this.accept(result);
    this.publish();
  }

  // Adjacent reaction fallback helper for legacy servers whitelisting only 5 emojis.
  // Judges by the actual packet kind sent (never re-fallbacks an already-chat retry),
  // and never catches accept/publish failures because those run outside the catch above.
  async reactionFallbackResult(sentPacket, error) {
    const text = typeof sentPacket?.text === "string" ? sentPacket.text.trim() : "";
    const requestId = sentPacket?.requestId;
    const explicitReject = error && !error.transient &&
      error.code !== "NETWORK_UNREACHABLE" && error.code !== "CANCELLED" &&
      !this.abort.signal.aborted && /消息无效/.test(error.message || "");
    if (sentPacket?.kind !== "reaction" || !explicitReject || !isValidReactionEmoji(text) ||
        ["👍", "❤️", "🎉", "👀", "✅"].includes(text)) throw error;

    this.reactionFallbacks ??= new Map();
    if (requestId && this.reactionFallbacks.has(requestId))
      return this.reactionFallbacks.get(requestId);

    let fallbackRequestId;
    if (typeof requestId === "string" && requestId) {
      let h = 0x811c9dc5;
      for (let i = 0; i < requestId.length; i++) {
        h ^= requestId.charCodeAt(i);
        h = Math.imul(h, 0x01000193) >>> 0;
      }
      fallbackRequestId = `${requestId.slice(0, 56)}:fb:${h.toString(36)}`.slice(0, 80);
    } else {
      fallbackRequestId = `fb:${globalThis.crypto?.randomUUID?.() ?? Math.random().toString(36).slice(2)}`;
    }
    const { anchor, ...rest } = sentPacket;
    const fallbackPacket = { ...rest, kind: "chat", text, requestId: fallbackRequestId };
    const inflight = (async () => {
      if (requestId) this.unsent?.set(requestId, fallbackPacket);
      const r = await this.request(fallbackPacket);
      if (requestId && this.unsent?.get(requestId) === fallbackPacket) this.unsent.delete(requestId);
      return r;
    })();
    if (requestId) {
      this.reactionFallbacks.set(requestId, inflight);
      try { return await inflight; } finally { this.reactionFallbacks.delete(requestId); }
    }
    return inflight;
  }

  async resume() {
    if (this.spectator) { this.paused = ""; this.status = ""; this.publish(); return; }
    if (!this.paused) return;
    clearTimeout(this.hostTimer);
    this.progress("resume", "checkingDocument", "正在检查房间连接、原文档与图层状态…");
    try {
      this.accept(await this.request({ op: "sync" }));
      try {
        await this.step();
      } catch (stepError) {
        if (stepError.code !== "STRUCTURE_MISMATCH") throw stepError;
        // True structural drift cannot be merged incrementally. Re-anchor mirrors
        // to the current server board and current local document WITHOUT writing
        // any stale ops into Affinity (index positions may have shifted).
        const full = await this.request({ op: "sync", rev: -1 });
        const fresh = await this.waiting(this.host.snapshot({ preview: false }));
        if (fresh.documentId !== this.doc || (fresh.spreadIndex ?? 0) !== this.spread)
          throw Error("活动文档或跨页已切换。请回到原文档后恢复");
        const freshLocal = boardOf(fresh);
        if (!full.board || !compatible(freshLocal, full.board))
          throw Object.assign(
            Error("两端图层结构仍不一致，请确认打开同一文档后重试。聊天发言不受影响"),
            { code: "STRUCTURE_MISMATCH" },
          );
        this.accept({ ...full, board: undefined });
        this.remote = structuredClone(full.board);
        this.rev = full.rev;
        this.local = freshLocal;
        this.record(fresh);
      }
      this.checkActive();
      this.paused = "";
      this.status = "";
      this.publish();
      this.emit({ type: "resumed" });
      this.scheduleHost();
    } catch (error) {
      this.paused = error.message;
      this.publish();
      throw error;
    } finally { this.progress("resume", "complete", "", false); }
  }
  cancel() {
    if (this.abort.signal.aborted) return;
    this.ended = true;
    this.abort.abort(Object.assign(Error("连接已取消"), { code: "CANCELLED" }));
    clearTimeout(this.presenceTimer);
    clearTimeout(this.hostTimer);
    this.host.close();
  }
  async close({ silent = false } = {}) {
    if (this.closing) return this.closing;
    if (!silent) this.progress("leave", "closingRoom", this.relay ? "正在结束房间…" : "正在离开房间…");
    this.cancel();
    this.closing = (async () => {
      if (this.key) await call(this.endpoint.origin, { op: "leave" }, this.key).catch(() => {});
      try { await this.relay?.close(); } catch {}
      if (!silent) this.progress("leave", "complete", "", false);
    })();
    return this.closing;
  }
}
