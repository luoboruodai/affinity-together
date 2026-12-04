import AppKit

enum RoomExit {
  case leave, quit

  func alert(title: String, otherMembers: Int) -> NSAlert {
    let alert = NSAlert()
    alert.alertStyle = .warning
    alert.messageText = "结束这个协作房间？"
    let room = title.isEmpty || title == "<未命名>" ? "这个房间" : "「" + title + "」"
    alert.informativeText = "还有 \(otherMembers) 位成员在线。结束\(room)后，他们会断开连接，房间内的评论和发言记录会消失。"
    let cancel = alert.addButton(withTitle: "继续协作")
    let end = alert.addButton(withTitle: self == .quit ? "结束房间并退出" : "结束房间")
    cancel.keyEquivalent = "\u{1b}"
    end.keyEquivalent = ""
    end.hasDestructiveAction = true
    return alert
  }
}
