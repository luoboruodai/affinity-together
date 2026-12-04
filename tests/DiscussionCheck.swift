import AppKit
import Foundation

@main struct DiscussionCheck {
  static func main() throws {
    NSApplication.shared.setActivationPolicy(.accessory)
    let model = Bridge()
    let wire = Pipe()
    model.input = wire.fileHandleForWriting
    model.update(["type": "joined", "id": "b", "title": "封面"])
    let root: JSONObject = [
      "id": 12, "kind": "comment", "authorId": "a", "name": "林青", "color": "#7862F4",
      "body": "标题往上移一点？", "time": 1, "replyCount": 1,
    ]
    let reply: JSONObject = [
      "id": 13, "kind": "reply", "target": 12, "rootId": 12, "authorId": "b", "name": "阿岚",
      "body": "已经上移。", "time": 2, "reactions": [["emoji": "👍", "count": 1, "mine": true]],
    ]
    let marker: JSONObject = [
      "id": 12, "kind": "comment", "name": "林青", "color": "#7862F4", "body": "标题往上移一点？", "x": 0.3,
      "y": 0.4, "time": 1, "replyCount": 1,
    ]
    var second = marker
    second["id"] = 20
    model.update([
      "type": "state", "selection": ["标题"], "calibratable": true, "entries": [root, reply],
      "feed": [], "marks": [marker, second],
    ])
    assert(model.unread(model.entries[0]))
    let pins = model.overlay.pins
    pins.display(model.overlay.comments, in: CGRect(x: 60, y: 80, width: 600, height: 400))
    assert(pins.windows.count == 2 && pins.windows[12]!.frame != pins.windows[20]!.frame)
    func wait(_ seconds: Double) { RunLoop.current.run(until: Date().addingTimeInterval(seconds)) }
    pins.hover(12, entered: true)
    wait(0.12)
    assert(pins.preview == nil)
    pins.hover(12, entered: false)
    wait(0.45)
    assert(pins.preview == nil, "A brief pass must not open a stale pin")
    pins.hover(12, entered: true)
    wait(0.6)
    assert(pins.preview?.isVisible == true && pins.preview?.ignoresMouseEvents == false)
    let previewWindow = pins.preview
    let card = previewWindow!.frame
    pins.approach(CGPoint(x: card.midX, y: card.midY))
    assert(pins.preview === previewWindow, "The preview should stay open while reading it")
    pins.display(model.overlay.comments, in: CGRect(x: 60, y: 80, width: 600, height: 400))
    assert(pins.preview === previewWindow)
    pins.hover(12, entered: false)
    pins.hover(20, entered: true)
    assert(pins.preview === previewWindow)
    assert(pins.preview?.isVisible == true, "The neighbouring pin should open immediately")
    let button = pins.windows[12]!.contentView as! NSButton
    button.performClick(nil)
    assert(model.thread == 12 && !model.unread(model.entries[0]) && model.replies(12).count == 1)
    assert(pins.preview == nil)
    assert(model.entries[1].reactions.first?.mine == true)
    func receive() throws -> JSONObject {
      let bytes = wire.fileHandleForReading.availableData
      return try JSONSerialization.jsonObject(with: bytes) as! JSONObject
    }
    model.drafts[model.draftKey] = "请保留原字距。"
    model.post()
    let sent = try receive()
    assert(sent["kind"] as? String == "reply" && sent["target"] as? Int == 12)
    model.update(["type": "error", "requestId": sent["requestId"]!, "message": "测试错误"])
    assert(model.drafts[model.draftKey] == "请保留原字距。" && model.pending == nil)
    model.post()
    let retry = try receive()
    model.update(["type": "sent", "requestId": retry["requestId"]!])
    assert(model.drafts[model.draftKey] == nil)
    model.react("👍", to: 13)
    let targeted = try receive()
    assert(targeted["target"] as? Int == 13)
    model.choose(.comments)
    model.overlay.placed?(CGPoint(x: 0.6, y: 0.4))
    model.drafts[model.draftKey] = "放在这里。"
    model.post()
    let anchored = try receive()
    assert(anchored["at"] as? [String: Double] == ["x": 0.6, "y": 0.4])
    model.update(["type": "sent", "requestId": anchored["requestId"]!])
    assert(model.point == nil)
    model.choose(.chat)
    model.drafts[model.draftKey] = "我在。"
    model.post()
    let chat = try receive()
    assert(chat["kind"] as? String == "chat" && chat["target"] == nil && chat["at"] == nil)
    model.update(["type": "left"])
    assert(model.thread == nil && model.drafts.isEmpty && pins.windows.isEmpty)
    let exitModel = Bridge()
    let exitWire = Pipe()
    exitModel.input = exitWire.fileHandleForWriting
    var decisions = 0
    exitModel.confirmRoomExit = { _, reply in decisions += 1; reply(false) }
    let roomState: JSONObject = ["type": "state", "peers": [["id": "a"], ["id": "b"]]]
    exitModel.update(["type": "joined", "id": "a", "ownsRoom": true])
    exitModel.update(roomState)
    exitModel.leaveRoom()
    assert(decisions == 1 && exitModel.connected)
    var stale: ((Bool) -> Void)?
    exitModel.confirmRoomExit = { _, reply in stale = reply }
    exitModel.leaveRoom()
    exitModel.update(["type": "left"])
    exitModel.update(["type": "joined", "id": "c", "ownsRoom": false])
    stale?(true)
    exitModel.update(roomState)
    assert(!exitModel.needsRoomExitConfirmation)
    exitModel.leaveRoom()
    exitModel.update(["type": "joined", "id": "a", "ownsRoom": true])
    exitModel.update(["type": "state", "peers": [["id": "a"]]])
    assert(!exitModel.needsRoomExitConfirmation)
    exitModel.update(roomState)
    exitModel.confirmRoomExit = { _, reply in reply(true) }
    exitModel.leaveRoom()
    try exitWire.fileHandleForWriting.close()
    let commands = try exitWire.fileHandleForReading.readDataToEndOfFile().split(separator: 10).map {
      try JSONSerialization.jsonObject(with: Data($0)) as! JSONObject
    }
    assert(commands.filter { $0["op"] as? String == "leave" }.count == 2)
    for action in [RoomExit.leave, .quit] {
      let prompt = action.alert(title: "春季包装", otherMembers: 2)
      assert(prompt.informativeText.contains("2 位成员") && prompt.informativeText.contains("春季包装"))
      assert(prompt.buttons[0].keyEquivalent == "\u{1b}" && prompt.buttons[1].hasDestructiveAction)
    }
    print("PASS first pin delay, transient hover cancellation, immediate adjacent preview, host/guest/solo exit policy, stale session, leave/quit prompt actions")
    // Compare the delivered click location with its screen conversion. The pointer may be elsewhere by the time the app processes the event.
    let r = CGRect(x: 100, y: 100, width: 220, height: 140)
    let panel = PickPanel(contentRect: r, styleMask: .borderless, backing: .buffered, defer: false)
    let view = PickView(frame: CGRect(origin: .zero, size: r.size))
    panel.contentView = view
    var read: CGPoint?
    view.pick = { read = $0 }
    let click = NSEvent.mouseEvent(
      with: .leftMouseDown, location: CGPoint(x: 24, y: 92), modifierFlags: [], timestamp: 0,
      windowNumber: panel.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1)!
    view.mouseDown(with: click)
    assert(read == panel.convertPoint(toScreen: click.locationInWindow))
    print(
      "PASS overlapping pins remain individually reachable; hover preview; click opens the right thread; unread clears; rooted reply and individual reactions; failed message retains draft; acknowledged send clears draft; explicit point overrides selection; room chat stays separate; leaving clears state; calibration uses the click event coordinates."
    )
  }
}
