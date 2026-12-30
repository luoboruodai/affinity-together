import AppKit
import SwiftUI

struct Person: Identifiable, Equatable {
  let id: String
  let name: String
  let color: String
  let action: String
  let spectator: Bool
  let relaxed: Bool
  let actionActive: Bool
  init(id: String, name: String, color: String, action: String,
       spectator: Bool = false, relaxed: Bool = false, actionActive: Bool = false) {
    self.id = id
    self.name = name
    self.color = color
    self.action = action
    self.spectator = spectator
    self.relaxed = relaxed
    self.actionActive = actionActive
  }
  var isChatOnly: Bool { spectator || relaxed }
}
struct Reaction: Identifiable, Equatable {
  let emoji: String, count: Int, mine: Bool
  var id: String { emoji }
}
struct Entry: Identifiable, Equatable {
  let id: Int, name: String, color: String, kind: String, body: String
  let layer: String?, target: Int?, rootID: Int?, authorID: String, time: Double
  let reactions: [Reaction]
  init(_ row: JSONObject) {
    id = row["id"] as? Int ?? 0
    name = row["name"] as? String ?? ""
    color = row["color"] as? String ?? ""
    kind = row["kind"] as? String ?? ""
    body = row["body"] as? String ?? ""
    layer = row["layer"] as? String
    target = row["target"] as? Int
    rootID = row["rootId"] as? Int
    authorID = row["authorId"] as? String ?? ""
    time = row["time"] as? Double ?? 0
    reactions = (row["reactions"] as? [JSONObject] ?? []).compactMap { r in
      guard let emoji = r["emoji"] as? String, let count = r["count"] as? Int, count > 0 else {
        return nil
      }
      return Reaction(emoji: emoji, count: count, mine: r["mine"] as? Bool ?? false)
    }
  }
}
enum RoomTab: String, CaseIterable {
  case comments = "评论"
  case chat = "发言"
  case activity = "动态"
}
final class Bridge: ObservableObject {
  @Published var connected = false
  @Published var busy = false
  private let relayURL = Bundle.main.object(forInfoDictionaryKey: "TogetherRoomService") as? String ?? ""
  @Published var stage = ""
  @Published var transferLoaded = 0
  @Published var transferTotal = 0
  @Published var transferETA: Int?
  @Published var stateLoaded = false
  @Published var leaving = false
  @Published var restoring = false
  @Published var syncStage = ""
  @Published var roomClosed = false
  private var baselinePending = true
  var pendingDraftKey: String? { outgoing?.key }
  func reactionPending(_ id: Int?) -> Bool { sendingReactions.values.contains { $0.target == id } }
  @Published private var optimisticReactions: [Int: [String: Bool]] = [:]
  func effectiveReactions(for entry: Entry) -> [Reaction] {
    guard let pending = optimisticReactions[entry.id], !pending.isEmpty else { return entry.reactions }
    var list = entry.reactions
    for (emoji, wantedMine) in pending {
      if let index = list.firstIndex(where: { $0.emoji == emoji }) {
        let cur = list[index]
        if cur.mine != wantedMine {
          let nextCount = cur.count + (wantedMine ? 1 : -1)
          if nextCount <= 0 { list.remove(at: index) }
          else { list[index] = Reaction(emoji: emoji, count: nextCount, mine: wantedMine) }
        }
      } else if wantedMine {
        list.append(Reaction(emoji: emoji, count: 1, mine: true))
      }
    }
    return list
  }
  @Published var ready = false
  @Published var title = ""
  @Published var status = ""
  @Published var pause = ""
  @Published var spectator = false
  @Published var chatOnlyJoin = false
  @Published var error = ""
  @Published var inviteError = ""
  @Published var draftFailures: [String: String] = [:]
  @Published var failedReactions: [ReactionFailure] = []
  @Published var replyInbox = RoomReplies()
  var discussionIsVisible: () -> Bool = { true }
  @Published var alignment = "画布尚未对齐"
  @Published var people: [Person] = []
  @Published var entries: [Entry] = []
  private var repliesByRoot: [Int: [Entry]] = [:]
  @Published var selection: [String] = []
  @Published var token = ""
  @Published var alternatives: [String: String] = [:]
  @Published var tab: RoomTab = .comments
  @Published var thread: Int? { didSet { overlay.pins.activeID = thread } }
  @Published var inlineReplyID: Int?
  var inlineReplyTarget: Entry? { inlineReplyID.flatMap { id in entries.first { $0.id == id } } }
  func beginInlineReply(to entry: Entry) {
    guard connected, !leaving, !roomClosed else { return }
    let rootTarget: Int
    if entry.kind == "reply" { rootTarget = entry.rootID ?? entry.target ?? entry.id }
    else if entry.kind == "comment" || entry.kind == "chat" { rootTarget = entry.id }
    else { return }
    inlineReplyID = rootTarget
    revealPanel?()
  }
  struct RoomActivityPrompt: Equatable {
    let name: String, color: String, detail: String
    var text: String { Bridge.activityLineText(name: name, action: detail) }
  }
  var activityPrompt: RoomActivityPrompt? {
    Bridge.activityPrompt(from: people, me: me)
  }
  static func activityPrompt(from people: [Person], me: String) -> RoomActivityPrompt? {
    // Only live actionActive members qualify — stale action text ("已取消选择" etc.) must stay silent.
    guard let active = people.first(where: {
      $0.id != me && !$0.isChatOnly && $0.actionActive
        && !$0.action.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }) else { return nil }
    return RoomActivityPrompt(name: active.name, color: active.color,
                              detail: active.action.trimmingCharacters(in: .whitespacesAndNewlines))
  }
  static func activityLineText(name: String, action: String) -> String {
    let clean = action.trimmingCharacters(in: .whitespacesAndNewlines)
    if clean.hasPrefix("正在") { return "\(name) \(clean)" }
    return "\(name) 正在操作 · \(clean)"
  }
  static func chatDraftsAfterSwitching(_ drafts: [String: String]) -> [String: String] {
    var next = drafts
    let source = drafts[RoomTab.comments.rawValue] ?? ""
    let target = drafts[RoomTab.chat.rawValue] ?? ""
    let hasSource = !source.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    let targetEmpty = target.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    if hasSource && targetEmpty {
      next[RoomTab.chat.rawValue] = source // copy only; comment draft stays saved under its own key
    }
    return next
  }
  static func switchToChatTitle(drafts: [String: String]) -> String {
    let source = drafts[RoomTab.comments.rawValue] ?? ""
    let target = drafts[RoomTab.chat.rawValue] ?? ""
    let hasSource = !source.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    let targetEmpty = target.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    if hasSource && targetEmpty { return "切到发言（带走草稿）" }
    if hasSource && !targetEmpty { return "切到发言（保留各自草稿）" }
    return "切到发言"
  }
  @Published var point: CGPoint?
  @Published var drafts: [String: String] = [:]
  @Published var seen: [Int: Int] = [:]
  @Published var pending: String?
  private var outgoing: (id: String, key: String, text: String, point: CGPoint?)?
  private var failedDraftIDs: [String: (id: String, text: String, point: CGPoint?)] = [:]
  @Published private var sendingReactions: [String: ReactionFailure] = [:]
  private var initialAlignment = false
  var revealPanel: (() -> Void)?
  private(set) var ownsRoom = false
  var confirmRoomExit: ((RoomExit, @escaping (Bool) -> Void) -> Void)?
  var otherMemberCount: Int { people.filter { $0.id != me }.count }
  var needsRoomExitConfirmation: Bool { connected && ownsRoom && otherMemberCount > 0 }

  func leaveRoom() {
    guard !leaving else { return }
    func leave() { leaving = true; send(["op": "leave"]) }
    guard needsRoomExitConfirmation else { leave(); return }
    let originalMember = me
    confirmRoomExit?(.leave) { [weak self] accepted in
      guard accepted, let self, self.connected, self.me == originalMember else { return }
      self.leaving = true
      self.send(["op": "leave"])
    }
  }
  let overlay = Overlay()
  private var viewReportingEnabled = false
  private var lastRemoteViewKeys: [String: String] = [:]
  @MainActor lazy var viewFollow: ViewFollow = {
    let controller = ViewFollow()
    controller.applyFitMapping = { [weak self] rect, zoom in
      self?.overlay.applyFitMapping(rect, zoom: zoom)
    }
    controller.sendLocalView = { [weak self] view in
      self?.sendViewPayload(view)
    }
    controller.currentSpreadIndex = { [weak controller] in controller?.spreadIndex ?? 0 }
    return controller
  }()
  var followCandidates: [Person] {
    Bridge.filterFollowCandidates(people, me: me)
  }
  static func filterFollowCandidates(_ people: [Person], me: String) -> [Person] {
    people.filter { !$0.id.isEmpty && $0.id != me && !$0.isChatOnly }
  }
  static func followState(_ state: JSONObject, raw: [JSONObject], me: String) -> JSONObject {
    var next = state
    next["selectionBoxes"] = raw.first(where: { ($0["id"] as? String) == me })?["boxes"] ?? []
    return next
  }
  var canFollowControls: Bool { connected && !spectator }
  var commentNeedsChatFallback: Bool {
    thread == nil && inlineReplyID == nil && tab == .comments
      && (spectator || !overlay.available || (point == nil && selection.isEmpty))
  }
  var viewFollowController: ViewFollow {
    MainActor.assumeIsolated { viewFollow }
  }
  private func onMainActor(_ work: @escaping @MainActor () -> Void) {
    if Thread.isMainThread { MainActor.assumeIsolated { work() } }
    else { DispatchQueue.main.async { MainActor.assumeIsolated { work() } } }
  }
  private func setViewReporting(_ enabled: Bool) {
    guard viewReportingEnabled != enabled else { return }
    viewReportingEnabled = enabled
    send(["op": "viewReporting", "enabled": enabled])
  }
  private func sendViewPayload(_ view: [String: Any]?) {
    guard !spectator else { return }
    var message: JSONObject = ["op": "view"]
    message["view"] = view.map { $0 as Any } ?? NSNull()
    send(message)
  }
  func autoAlignCanvas() { runAutoAlign(share: false) }
  func autoAlignAndShareView() { runAutoAlign(share: true) }
  private func runAutoAlign(share: Bool) {
    onMainActor { [weak self] in
      guard let self else { return }
      guard self.connected, !self.spectator else {
        self.viewFollowController.lastStatus = "当前为仅聊天状态，无需对齐画布"
        return
      }
      self.stopFollowing()
      let controller = self.viewFollowController
      // ViewFollow snapshots shareOnAlign at entry and resets it; stopFollowing also clears it,
      // so set the flag AFTER stopping the previous follow/share.
      controller.shareOnAlign = share
      _ = controller.autoAlign(spreadBounds: controller.spreadBounds, overlay: self.overlay)
    }
  }
  func manualCalibrateCanvas() {
    onMainActor { [weak self] in
      guard let self else { return }
      self.stopFollowing()
      self.overlay.calibrate()
    }
  }
  func followMember(_ id: String) {
    onMainActor { [weak self] in
      guard let self else { return }
      guard self.connected, !self.spectator else {
        self.viewFollowController.lastStatus = "仅聊天状态下不跟随画布视角"
        return
      }
      guard !id.isEmpty, self.followCandidates.contains(where: { $0.id == id }) else {
        self.stopFollowing()
        self.viewFollowController.lastStatus = "该成员已离线或为仅聊天，无法跟随"
        return
      }
      if self.viewFollowController.followingMemberID != id {
        self.viewFollowController.stopFollowing()
        self.setViewReporting(false)
        self.lastRemoteViewKeys.removeAll()
      }
      self.viewFollowController.startFollowing(memberID: id, overlay: self.overlay) { [weak self] view in
        self?.sendViewPayload(view)
      }
      let active = self.viewFollowController.followingMemberID == id
      self.setViewReporting(active)
      if !active && self.viewFollowController.lastStatus.isEmpty {
        self.viewFollowController.lastStatus = "未能开始跟随，请确认 Affinity 在前台并已连接文档"
      }
    }
  }
  func stopFollowing() {
    onMainActor { [weak self] in
      guard let self else { return }
      self.viewFollowController.stopFollowing()
      self.setViewReporting(false)
      self.lastRemoteViewKeys.removeAll()
    }
  }
  @MainActor private func resetFollowing(clearStatus: Bool) {
    let controller = viewFollowController
    let wasReporting = viewReportingEnabled
    controller.reset()
    viewReportingEnabled = false
    lastRemoteViewKeys.removeAll()
    if wasReporting { send(["op": "viewReporting", "enabled": false]) }
    if clearStatus { controller.lastStatus = "" }
  }
  static func spreadRect(from value: Any?) -> CGRect? {
    guard let dict = value as? JSONObject,
      let x = numberValue(dict["x"]), let y = numberValue(dict["y"]),
      let w = numberValue(dict["width"]), let h = numberValue(dict["height"]),
      w > 1, h > 1
    else { return nil }
    return CGRect(x: x, y: y, width: w, height: h)
  }
  static func numberValue(_ raw: Any?) -> CGFloat? {
    if raw is Bool { return nil }
    if let n = raw as? NSNumber, n.doubleValue.isFinite { return CGFloat(n.doubleValue) }
    if let d = raw as? Double, d.isFinite { return CGFloat(d) }
    return nil
  }
  static func viewEventKey(from: String, view: JSONObject) -> String? {
    guard let spread = numberValue(view["spread"]), spread.rounded(.towardZero) == spread,
      let zoom = numberValue(view["zoom"]), let cx = numberValue(view["cx"]),
      let cy = numberValue(view["cy"])
    else { return nil }
    return "\(from)|\(spread)|\(zoom)|\(cx)|\(cy)"
  }
  static func draftKeyFor(thread: Int?, inlineReplyID: Int?, tab: RoomTab) -> String {
    if let thread { return "thread-\(thread)" }
    if let inlineReplyID { return "inline-\(inlineReplyID)" }
    return tab.rawValue
  }
  static func reactionRows(_ items: [Reaction], maxPerRow: Int = 3) -> [[Reaction]] {
    guard maxPerRow > 0, !items.isEmpty else { return [] }
    return stride(from: 0, to: items.count, by: maxPerRow).map {
      Array(items[$0..<min(items.count, $0 + maxPerRow)])
    }
  }
  static func commentPointPickEnabled(spectator: Bool, overlayAvailable: Bool) -> Bool {
    !spectator && overlayAvailable
  }
  static func applySentDraft(drafts: [String: String], itemKey: String, sentText: String,
                             currentDraftKey: String) -> (drafts: [String: String], clearsInlineTarget: Bool) {
    var next = drafts
    var clearTarget = false
    if next[itemKey] == sentText {
      next[itemKey] = nil
      if itemKey == currentDraftKey { clearTarget = true }
    }
    return (next, clearTarget)
  }
  var draftKey: String { Bridge.draftKeyFor(thread: thread, inlineReplyID: inlineReplyID, tab: tab) }
  func cancelInlineReply() {
    // Drafts and failure states stay under their per-target draftKey so re-targeting restores them.
    inlineReplyID = nil
  }
  var root: Entry? { entries.first { $0.id == thread } }
  func replies(_ id: Int) -> [Entry] { repliesByRoot[id] ?? [] }
  func unread(_ e: Entry) -> Bool {
    let last = ([e] + replies(e.id)).filter { $0.authorID != me }.map(\.id).max() ?? 0
    return last > (seen[e.id] ?? 0)
  }
  func markThreadRead(_ id: Int) {
    let last = ([id] + replies(id).map(\.id)).max() ?? id
    if (seen[id] ?? 0) < last { seen[id] = last }
  }
  func openThread(_ id: Int) {
    guard let entry = entries.first(where: { $0.id == id }) else { return }
    inlineReplyID = nil
    thread = id
    tab = entry.kind == "chat" ? .chat : .comments
    revealPanel?()
    noteRead()
  }
  func noteRead() {
    guard discussionIsVisible() else { return }
    if let id = thread {
      if replyInbox.hasUnread(root: id) { replyInbox.read(root: id) }
      let last = ([id] + replies(id).map(\.id)).max() ?? id
      if (seen[id] ?? 0) < last { seen[id] = last }
    } else if tab == .chat {
      // Root chat list is on screen: visible conversations are already read.
      for entry in entries where entry.kind == "chat" { markThreadRead(entry.id) }
    }
  }
  func choose(_ value: RoomTab) {
    thread = nil
    inlineReplyID = nil
    tab = value
    noteRead()
  }
  var canPost: Bool {
    guard !leaving && !roomClosed else { return false }
    if thread == nil && inlineReplyID == nil && tab == .comments {
      return !spectator && overlay.available && (point != nil || !selection.isEmpty)
    }
    return connected
  }
  func post() {
    let key = draftKey
    let raw = drafts[key] ?? ""
    let text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard pending == nil, canPost, !text.isEmpty else { return }
    let replyTarget = thread ?? inlineReplyID
    let outgoingPoint = replyTarget == nil ? point : nil
    let previous = failedDraftIDs[key]
    let id: String
    if let previous, previous.text == raw, previous.point == outgoingPoint { id = previous.id }
    else { id = UUID().uuidString }
    var msg: JSONObject = [
      "op": "say", "kind": replyTarget != nil ? "reply" : tab == .comments ? "comment" : "chat",
      "text": text, "requestId": id,
    ]
    if let replyTarget { msg["target"] = replyTarget }
    if replyTarget == nil, tab == .comments, let point { msg["at"] = ["x": point.x, "y": point.y] }
    pending = id
    outgoing = (id, key, raw, outgoingPoint)
    if previous?.id != id { draftFailures[key] = nil }
    error = ""
    send(msg)
  }
  func react(_ emoji: String, to id: Int? = nil) {
    guard connected, !leaving, !roomClosed, !sendingReactions.values.contains(where: { $0.target == id && $0.emoji == emoji }) else { return }
    let previous = failedReactions.first { $0.target == id && $0.emoji == emoji }
    let request = previous ?? ReactionFailure(id: UUID().uuidString, target: id, emoji: emoji, message: "")
    failedReactions.removeAll { $0.id == request.id }
    sendingReactions[request.id] = request
    if let id, let entry = entries.first(where: { $0.id == id }) {
      let currentMine = effectiveReactions(for: entry).first(where: { $0.emoji == emoji })?.mine ?? false
      var map = optimisticReactions[id] ?? [:]
      map[emoji] = !currentMine
      optimisticReactions[id] = map
    }
    var msg: JSONObject = ["op": "say", "kind": "reaction", "text": emoji, "requestId": request.id]
    if let id { msg["target"] = id }
    error = ""
    send(msg)
  }
  var me = "", process: Process?, input: FileHandle?, buffer = Data(), closing = false
  let readQueue = DispatchQueue(label: "together.bridge.output")
  private let pasteboard: NSPasteboard
  init(pasteboard: NSPasteboard = .general) {
    self.pasteboard = pasteboard
    overlay.pins.open = { [weak self] id in self?.openThread(id) }
    overlay.placed = { [weak self] point in
      self?.choose(.comments)
      self?.point = point
      self?.revealPanel?()
    }
    overlay.interaction = { [weak self] active in self?.send(["op": "interaction", "active": active]) }
    overlay.pointer = { [weak self] p in
      let at: Any = p.map { ["x": $0.x, "y": $0.y] as [String: CGFloat] } as Any? ?? NSNull()
      self?.send(["op": "cursor", "at": at])
    }
    overlay.onChange = { [weak self] in
      self?.alignment = $0
      if self?.overlay.rect == nil { self?.send(["op": "cursor", "at": NSNull(), "reset": true]) }
    }
  }
  func launch() {
    guard let resource = Bundle.main.resourceURL else { return }
    let env = ProcessInfo.processInfo.environment
    let bins: [String?] =
      [
        resource.deletingLastPathComponent().appendingPathComponent("Helpers/node").path,
        env["TOGETHER_NODE"], "/opt/homebrew/bin/node", "/usr/local/bin/node",
        NSHomeDirectory() + "/.volta/bin/node",
      ] + (env["PATH"] ?? "").split(separator: ":").map { String($0) + "/node" }
    guard
      let bin = bins.compactMap({ $0 }).first(where: {
        FileManager.default.isExecutableFile(atPath: $0)
      })
    else {
      error = "需要 Node.js 22 或更新版本。安装后重新打开面板"
      return
    }
    let p = Process()
    let out = Pipe()
    let stdin = Pipe()
    p.executableURL = URL(fileURLWithPath: bin)
    p.arguments = [resource.appendingPathComponent("core/main.mjs").path]
    p.currentDirectoryURL = resource
    if let folder = Bundle.main.object(forInfoDictionaryKey: "TogetherCopyFolder") as? String,
      !folder.isEmpty
    {
      var childEnv = env
      childEnv["TOGETHER_COPY_FOLDER"] = folder
      p.environment = childEnv
    }
    p.standardOutput = out
    p.standardInput = stdin
    input = stdin.fileHandleForWriting
    out.fileHandleForReading.readabilityHandler = { [weak self] h in
      let data = h.availableData
      if data.isEmpty {
        h.readabilityHandler = nil
        return
      }
      self?.readQueue.async { [weak self] in self?.receive(data) }
    }
    p.terminationHandler = { [weak self] _ in
      DispatchQueue.main.async {
        guard let self, !self.closing else { return }
        self.resetFollowing(clearStatus: true)
        self.ready = false
        self.busy = false
        self.connected = false
        self.pending = nil
        self.outgoing = nil
        self.overlay.clear("连接已关闭")
        self.error = "本地连接已退出。请确认 Node.js 22+ 并重新打开面板"
      }
    }
    do {
      try p.run()
      process = p
    } catch { self.error = error.localizedDescription }
  }
  func receive(_ data: Data) {
    buffer.append(data)
    while let n = buffer.firstIndex(of: 10) {
      let line = buffer.prefix(upTo: n)
      let obj = (try? JSONSerialization.jsonObject(with: line)) as? JSONObject
      buffer.removeSubrange(...n)
      if let obj { DispatchQueue.main.async { self.update(obj) } }
    }
  }
  func update(_ v: JSONObject) {
    switch v["type"] as? String {
    case "ready":
      ready = true
    case "progress":
      let active = v["active"] as? Bool ?? false
      let op = v["operation"] as? String
      if op == "start" && busy && active {
        switch v["stage"] as? String {
        case "resolvingInvite": stage = "正在查找房间"
        case "sharingDocument": stage = (v["total"] as? Int ?? 0) > 0 ? "正在上传房间文档" : "正在准备共享文档"
        case "downloadingDocument": stage = "正在下载房主文档"
        case "openingDocument": stage = "正在打开协作文档"
        case "readingDocument": stage = "正在读取 Affinity 文档"
        case "creatingRoom": stage = "正在创建房间"
        case "joiningRoom": stage = "正在核对文档并加入房间"
        default: break
        }
        if let total = v["total"] as? Int, total > 0 {
          transferTotal = total
          transferLoaded = v["loaded"] as? Int ?? 0
          transferETA = v["eta"] as? Int
        } else {
          transferTotal = 0; transferLoaded = 0; transferETA = nil
        }
      } else if op == "start" && !active {
        transferTotal = 0; transferLoaded = 0; transferETA = nil
      }
      if op == "sync" { syncStage = active ? (v["message"] as? String ?? "") : "" }
      if op == "resume" { restoring = active }
      if op == "leave" { leaving = active }
    case "cancelled": busy = false; stage = ""; transferTotal = 0; transferLoaded = 0; transferETA = nil
    case "resumed": restoring = false
    case "joined":
      leaving = false; restoring = false
      transferTotal = 0; transferLoaded = 0; transferETA = nil
      stateLoaded = false
      optimisticReactions = [:]
      replyInbox = RoomReplies()
      inviteError = ""
      roomClosed = false
      baselinePending = true
      stage = ""
      ownsRoom = v["ownsRoom"] as? Bool == true
      initialAlignment = process?.isRunning == true
      busy = false
      connected = true
      error = ""
      pause = ""
      spectator = v["spectator"] as? Bool ?? false
      status = ""
      me = v["id"] as? String ?? ""
      title = v["title"] as? String ?? ""
      token = v["token"] as? String ?? ""
      onMainActor { [weak self] in
        guard let self else { return }
        self.resetFollowing(clearStatus: true)
        let controller = self.viewFollowController
        if let spread = Bridge.numberValue(v["spread"] ?? v["spreadIndex"]), spread >= 0 {
          controller.spreadIndex = Int(spread)
        }
        if let bounds = Bridge.spreadRect(from: v["bounds"]) {
          controller.spreadBounds = bounds
        }
      }
      alternatives = [:]
      for a in v["alternatives"] as? [[String: String]] ?? [] {
        if let k = a["name"], let value = a["token"] { alternatives[k] = value }
      }
    case "left":
      onMainActor { [weak self] in self?.resetFollowing(clearStatus: true) }
      spectator = false
      ownsRoom = false
      roomClosed = false; syncStage = ""; restoring = false; leaving = false; stage = ""
      transferTotal = 0; transferLoaded = 0; transferETA = nil
      stateLoaded = false
      optimisticReactions = [:]
      connected = false
      busy = false
      initialAlignment = false
      thread = nil
      inlineReplyID = nil
      tab = .comments
      point = nil
      seen = [:]
      drafts = [:]
      draftFailures = [:]
      failedDraftIDs = [:]
      sendingReactions = [:]
      failedReactions = []
      replyInbox = RoomReplies()
      inviteError = ""
      pending = nil
      outgoing = nil
      overlay.ink.resetFeedback()
      overlay.comments = []
      people = []
      repliesByRoot.removeAll()
      entries = []
      selection = []
      token = ""
      error = ""
      overlay.available = false
      overlay.clear("画布尚未对齐")
    case "sent":
      if WaitStyle.full {
        let spoken = v["requestId"] as? String == outgoing?.id ? "消息已发送" : "回应已发送"
        NSAccessibility.post(element: NSApplication.shared, notification: .announcementRequested,
          userInfo: [.announcement: spoken, .priority: NSAccessibilityPriorityLevel.low.rawValue])
      }
      if let id = v["requestId"] as? String, let done = sendingReactions.removeValue(forKey: id) {
        if let target = done.target {
          optimisticReactions[target]?[done.emoji] = nil
          if optimisticReactions[target]?.isEmpty == true { optimisticReactions[target] = nil }
        }
      }
      if let item = outgoing, item.id == v["requestId"] as? String {
        failedDraftIDs[item.key] = nil
        draftFailures[item.key] = nil
        let outcome = Bridge.applySentDraft(drafts: drafts, itemKey: item.key, sentText: item.text,
                                            currentDraftKey: draftKey)
        drafts = outcome.drafts
        if outcome.clearsInlineTarget { inlineReplyID = nil }
        if item.key == RoomTab.comments.rawValue && point == item.point { point = nil }
        pending = nil
        outgoing = nil
      }
    case "error":
      let message = v["message"] as? String ?? "发生错误"
      if let id = v["requestId"] as? String, var reaction = sendingReactions.removeValue(forKey: id) {
        if let target = reaction.target {
          optimisticReactions[target]?[reaction.emoji] = nil
          if optimisticReactions[target]?.isEmpty == true { optimisticReactions[target] = nil }
        }
        reaction.message = message
        failedReactions.append(reaction)
      } else if let item = outgoing, item.id == v["requestId"] as? String {
        draftFailures[item.key] = message
        failedDraftIDs[item.key] = (item.id, item.text, item.point)
        pending = nil
        outgoing = nil
      } else if v["field"] as? String == "invite" {
        inviteError = message
      } else {
        error = message
      }
      NSAccessibility.post(element: NSApplication.shared, notification: .announcementRequested,
        userInfo: [.announcement: message, .priority: NSAccessibilityPriorityLevel.medium.rawValue])
      busy = false; restoring = false; leaving = false; stage = ""
      transferTotal = 0; transferLoaded = 0; transferETA = nil
    case "state":
      stateLoaded = true
      if let closed = v["roomClosed"] as? Bool, roomClosed != closed { roomClosed = closed }
      let raw = v["peers"] as? [JSONObject] ?? []
      let list = raw.map {
        Person(
          id: $0["id"] as? String ?? "", name: $0["name"] as? String ?? "",
          color: $0["color"] as? String ?? "", action: $0["action"] as? String ?? "",
          spectator: $0["spectator"] as? Bool ?? false,
          relaxed: $0["relaxed"] as? Bool ?? false,
          actionActive: $0["actionActive"] as? Bool ?? false)
      }
      if list != people { people = list }
      let feed = v["feed"] as? [JSONObject] ?? []
      let conversation = v["entries"] as? [JSONObject]
      let data =
        conversation.map { items in
          items
            + feed.filter {
              ($0["kind"] as? String) == "event"
                || (($0["kind"] as? String) == "reaction" && !($0["target"] is Int))
            }
        } ?? feed
      let rows = data.map(Entry.init).sorted { $0.id < $1.id }
      if conversation != nil || v["feed"] != nil, replyInbox.needsSnapshot(rows) {
        let added = replyInbox.receive(rows, me: me, visibleRoot: discussionIsVisible() ? thread : nil)
        if let last = added.last {
          NSAccessibility.post(element: NSApplication.shared, notification: .announcementRequested,
            userInfo: [.announcement: last.author + " 回复了你的讨论", .priority: NSAccessibilityPriorityLevel.medium.rawValue])
        }
      }
      if baselinePending && (conversation != nil || v["feed"] != nil) {
        let chatRoots = Set(rows.filter { $0.kind == "chat" }.map(\.id))
        for entry in rows {
          let root = entry.rootID ?? entry.target ?? entry.id
          if chatRoots.contains(root) { seen[root] = max(seen[root] ?? 0, entry.id) }
        }
        baselinePending = false
      }
      if rows != entries {
        repliesByRoot = Dictionary(
          grouping: rows.filter { $0.kind == "reply" }, by: { $0.rootID ?? $0.target ?? -1 })
        entries = rows
        noteRead()
      }
      let s = v["selection"] as? [String] ?? []
      if selection != s { selection = s }
      spectator = v["spectator"] as? Bool ?? false
      if spectator { setViewReporting(false) }
      onMainActor { [weak self] in
        guard let self else { return }
        let controller = self.viewFollowController
        if let followed = controller.followingMemberID {
          let peer = raw.first { ($0["id"] as? String) == followed }
          let chatOnly = (peer?["spectator"] as? Bool ?? false) || (peer?["relaxed"] as? Bool ?? false)
          if chatOnly || self.spectator {
            self.stopFollowing()
            controller.lastStatus = "成员进入仅聊天状态，已退出跟随"
          }
        }
        if let spread = Bridge.numberValue(v["spread"]), spread >= 0,
          spread.rounded(.towardZero) == spread
        {
          controller.spreadIndex = Int(spread)
        }
        // Real state only carries peers[].boxes; ViewFollow reads local selectionBoxes.
        controller.handleStateMessage(Bridge.followState(v, raw: raw, me: self.me))
      }
      let msg = spectator ? "" : (v["paused"] as? String ?? "")
      let net = v["status"] as? String ?? ""
      if pause != msg { pause = msg }
      if status != net { status = net }
      overlay.available = v["calibratable"] as? Bool ?? false
      if !overlay.available {
        point = nil
        if overlay.rect != nil || overlay.picker != nil { overlay.clear("请在连接恢复后重新对齐") }
      }
      if initialAlignment && overlay.available {
        initialAlignment = false
        overlay.calibrate()
      }
      overlay.ink.marks = v["marks"] as? [JSONObject] ?? []
      overlay.comments = overlay.ink.marks.compactMap(CanvasComment.init)
      overlay.ink.peers = raw.filter { ($0["id"] as? String) != me && !(($0["spectator"] as? Bool ?? false) || ($0["relaxed"] as? Bool ?? false)) }
      overlay.ink.needsDisplay = true
    case "view":
      let from = v["from"] as? String ?? ""
      guard connected, !spectator, !from.isEmpty, from != me,
        let view = v["view"] as? JSONObject,
        let key = Bridge.viewEventKey(from: from, view: view)
      else { break }
      let matchesFollow = MainActor.assumeIsolated {
        viewFollowController.followingMemberID == from
      }
      guard matchesFollow, lastRemoteViewKeys[from] != key else { break }
      lastRemoteViewKeys[from] = key
      onMainActor { [weak self] in
        guard let self else { return }
        self.viewFollowController.receiveRemoteView(view, from: from, overlay: self.overlay)
      }
    default: break
    }
  }
  func send(_ obj: JSONObject) {
    do {
      guard let input else { throw CocoaError(.fileWriteUnknown) }
      try input.write(contentsOf: JSONSerialization.data(withJSONObject: obj) + Data([10]))
    } catch {
      var problem: JSONObject = ["type": "error", "message": "连接已关闭"]
      problem["requestId"] = obj["requestId"]
      update(problem)
    }
  }
  func stop() {
    onMainActor { [weak self] in self?.resetFollowing(clearStatus: true) }
    closing = true
    overlay.clear("")
    try? input?.close()
    input = nil
  }
  func start(_ mode: String, _ name: String, _ token: String) {
    guard !busy else { return }
    busy = true
    stage = mode == "join" ? "正在校验房间令牌" : "正在准备房间"
    inviteError = ""
    error = ""
    send([
      "op": "start", "mode": mode, "name": name, "transport": "relay",
      "relayURL": relayURL.trimmingCharacters(in: .whitespacesAndNewlines),
      "token": token.trimmingCharacters(in: .whitespacesAndNewlines),
      "allowAnyBaseline": true, "allowSpectatorFallback": true, "relaxedJoin": chatOnlyJoin,
    ])
  }
  func cancelStart() { if busy { send(["op": "cancel"]) } }
  @discardableResult
  func copy(_ text: String) -> Bool {
    guard !text.isEmpty else { return false }
    pasteboard.clearContents()
    return pasteboard.setString(text, forType: .string)
  }
}
