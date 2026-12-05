import AppKit

@main struct RoomFeedbackCheck {
  @MainActor static func main() throws {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let pasteboard = NSPasteboard.withUniqueName()
    defer { pasteboard.releaseGlobally() }
    let model = Bridge(pasteboard: pasteboard)
    let wire = Pipe()
    model.input = wire.fileHandleForWriting
    func next() throws -> JSONObject {
      try JSONSerialization.jsonObject(with: wire.fileHandleForReading.availableData) as! JSONObject
    }
    func entry(_ id: Int, _ author: String, _ kind: String, _ root: Int? = nil) -> JSONObject {
      var item: JSONObject = ["id": id, "authorId": author, "kind": kind, "body": "讨论 \(id)", "name": author]
      if let root { item["rootId"] = root }
      return item
    }
    model.update(["type": "joined", "id": "林青"])
    precondition(!model.stateLoaded, "Initial room join before first state should show skeleton")
    model.update(["type": "progress", "operation": "start", "stage": "sharingDocument", "active": true, "loaded": 512, "total": 1024, "eta": 2])
    model.busy = true
    model.update(["type": "progress", "operation": "start", "stage": "sharingDocument", "active": true, "loaded": 512, "total": 1024, "eta": 2])
    precondition(model.stage == "正在上传房间文档" && model.transferLoaded == 512 && model.transferTotal == 1024 && model.transferETA == 2)
    model.update(["type": "progress", "operation": "start", "stage": "downloadingDocument", "active": true, "loaded": 256, "total": 1024])
    precondition(model.stage == "正在下载房主文档" && model.transferLoaded == 256)
    model.update(["type": "progress", "operation": "start", "stage": "openingDocument", "active": true])
    precondition(model.stage == "正在打开协作文档" && model.transferTotal == 0)
    model.busy = false
    var entries = [entry(1, "林青", "chat"), entry(2, "林青", "comment"), entry(3, "阿岚", "chat"),
                   entry(4, "阿岚", "reply", 1)]
    func sync() { model.update(["type": "state", "entries": entries, "feed": []]) }
    sync()
    precondition(model.stateLoaded)
    precondition(model.replyInbox.history.isEmpty)
    entries += [entry(5, "阿岚", "reply", 1), entry(6, "舒宁", "reply", 2),
                entry(7, "林青", "reply", 2), entry(8, "舒宁", "reply", 3), entry(9, "阿岚", "reply", 2)]
    sync(); sync()
    precondition(model.replyInbox.cards.map(\.id) == [9,6,5])
    model.replyInbox.dismiss(9)
    precondition(model.replyInbox.unread == 3 && model.replyInbox.history.count == 3)
    model.openThread(2)
    precondition(model.tab == .comments && model.replyInbox.cards.map(\.id) == [5])
    model.discussionIsVisible = { false }
    entries.append(entry(10, "舒宁", "reply", 2))
    sync()
    precondition(model.replyInbox.cards.map(\.id) == [10,5])
    model.discussionIsVisible = { true }; model.noteRead()
    entries.append(entry(11, "舒宁", "reply", 2))
    sync()
    precondition(model.replyInbox.cards.map(\.id) == [5] && model.replyInbox.history.count == 5)
    model.openThread(1)
    precondition(model.tab == .chat && model.replyInbox.unread == 0)
    model.drafts[model.draftKey] = "保持原间距。"
    model.post()
    let original = try next()["requestId"] as! String
    model.openThread(2)
    model.update(["type": "error", "requestId": original, "message": "未收到回执"])
    precondition(model.draftFailures["thread-1"] != nil && model.draftFailures[model.draftKey] == nil)
    model.openThread(1); model.post()
    let retry = try next()
    precondition(retry["requestId"] as? String == original && retry["target"] as? Int == 1)
    model.drafts[model.draftKey] = "修改后的草稿"
    model.update(["type": "sent", "requestId": original])
    precondition(model.draftFailures.isEmpty && model.drafts[model.draftKey] == "修改后的草稿")
    model.react("👍", to: 2); let thumb = try next()["requestId"] as! String
    precondition(model.effectiveReactions(for: model.entries.first(where: { $0.id == 2 })!).contains(where: { $0.emoji == "👍" && $0.count == 1 && $0.mine }), "Optimistic reaction must appear immediately")
    model.react("✅", to: 1); let check = try next()["requestId"] as! String
    model.update(["type": "error", "requestId": check, "message": "未送达"])
    precondition(!model.effectiveReactions(for: model.entries.first(where: { $0.id == 1 })!).contains(where: { $0.emoji == "✅" }), "Failed optimistic reaction must roll back")
    model.update(["type": "sent", "requestId": thumb])
    precondition(model.failedReactions.map(\.target) == [1])
    model.react("✅", to: 1)
    let repeated = try next()["requestId"] as! String
    precondition(repeated == check && model.failedReactions.isEmpty)
    model.update(["type": "sent", "requestId": check])
    precondition(model.copy("本机测试") && pasteboard.string(forType: .string) == "本机测试")
    model.update(["type": "left"])
    precondition(model.replyInbox.history.isEmpty && model.draftFailures.isEmpty && model.failedReactions.isEmpty)
    model.update(["type": "error", "field": "invite", "message": "令牌无效"])
    precondition(model.inviteError == "令牌无效" && model.error.isEmpty)
    print("PASS snapshot baseline, burst, author/root filtering, hidden-panel reply, read/dismiss/history/leave, per-draft and per-reaction receipts, clipboard, invite field")
    let overlay = Overlay()
    let win = NSPanel(contentRect: .init(x: 200,y: 200,width: 350,height: 300), styleMask: [.borderless,.nonactivatingPanel], backing: .buffered,defer: false)
    overlay.panel = win
    win.contentView = overlay.ink
    win.orderFront(nil)
    defer { overlay.clear("") }
    let long = String(repeating: "设计协作者", count: 15)
    for (x,y) in [(0.01,0.01),(0.98,0.01),(0.01,0.98),(0.98,0.98)] {
      overlay.ink.peers = [["id":"a","name":long,"action":"移动"+long,"cursor":["x":x,"y":y]]]
      let view = overlay.ink
      let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds)!
      view.cacheDisplay(in: view.bounds, to: bitmap)
      precondition(view.clippedTags.map(\.id) == ["a/name"], "The complete activity must wrap")
      guard let activity = view.activityFrames["a"] else { preconditionFailure("Missing activity") }
      precondition(activity.height > 20)
      let frames = [view.clippedTags[0].frame, activity]
      precondition(frames.allSatisfy(view.bounds.contains) && !frames[0].intersects(frames[1]))
    }
    var peer = overlay.ink.peers[0]
    peer["action"] = String(repeating: long, count: 12)
    overlay.ink.peers = [peer]
    RunLoop.current.run(until: Date().addingTimeInterval(0.04))
    overlay.ink.display()
    let labels = overlay.ink.clippedTags
    precondition(labels.map(\.id) == ["a/name","a/action"], "Only overflow beyond canvas height needs full text help")
    let t = Date()
    func visibleTip() -> NSWindow? { app.windows.first { $0.isVisible && ($0.identifier?.rawValue.hasPrefix("a/") ?? false) } }
    overlay.updateTagHelp(labels[0], at: t)
    let moving = Ink.ClippedTag(frame: labels[0].frame.offsetBy(dx: 1,dy: 0),text:long,id:"a/name")
    overlay.updateTagHelp(moving, at: t.addingTimeInterval(0.32))
    precondition(visibleTip() == nil)
    overlay.updateTagHelp(moving, at: t.addingTimeInterval(0.51))
    let tip = visibleTip()
    precondition(tip?.ignoresMouseEvents == true)
    overlay.updateTagHelp(nil, at: t.addingTimeInterval(0.52))
    overlay.updateTagHelp(labels[1], at: t.addingTimeInterval(0.90))
    precondition(visibleTip() === tip && tip?.identifier?.rawValue == "a/action")
    overlay.updateTagHelp(nil, at: t.addingTimeInterval(0.92))
    let dismissalDeadline = Date().addingTimeInterval(1)
    while visibleTip() != nil && Date() < dismissalDeadline {
      RunLoop.current.run(until: Date().addingTimeInterval(0.01))
    }
    precondition(visibleTip() == nil, "Dismissed tooltip must close after its exit animation")
    overlay.updateTagHelp(labels[0], at: t.addingTimeInterval(1.34))
    precondition(visibleTip() == nil)
    let sample: JSONObject = ["id":"a","name":"青","action":"移动标题","cursor":["x":0.5,"y":0.5],"edits":[["text":"移动标题","time":1234.0]]]
    overlay.ink.peers = [sample]
    RunLoop.current.run(until: Date().addingTimeInterval(2.42))
    overlay.ink.expireCursorActions()
    RunLoop.current.run(until: Date().addingTimeInterval(0.22))
    func hasActivity() -> Bool {
      let ink = overlay.ink
      ink.cacheDisplay(in: ink.bounds, to: ink.bitmapImageRepForCachingDisplay(in: ink.bounds)!)
      return ink.activityFrames["a"] != nil
    }
    overlay.ink.peers = [sample]
    precondition(!hasActivity(), "Repeated snapshots must not re-open old activity")
    var later = sample
    later["edits"] = [["text":"移动标题","time":5678.0]]
    overlay.ink.peers = [later]
    RunLoop.current.run(until: Date().addingTimeInterval(0.04))
    precondition(hasActivity(), "A new move with the same wording must show again")
    print("PASS independent cursor name and activity in all four corners, moving-tag cold delay, warm reuse and expiry")
  }
}
