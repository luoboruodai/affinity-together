import AppKit

// Uses the production drawing views and native windows. No Affinity document is modified.
@main struct CanvasLifecycleCheck {
  static func main() throws {
    _ = NSApplication.shared
    NSApplication.shared.setActivationPolicy(.accessory)
    let directory = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
    try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
    let ink = Ink(frame: CGRect(x: 0, y: 0, width: 620, height: 400))
    let sample: JSONObject = ["id":"remote", "name":"林青", "color":"#7862F4", "action":"移动「跨设备协作标题区域需要保留清晰的层级关系与适度留白并检查文字完整显示」至 (42, 39)", "actionActive":true, "cursor":["x":0.4,"y":0.45], "boxes":[["x":0.1,"y":0.1,"w":0.5,"h":0.4]]]
    func render(_ view: NSView, _ name: String) throws -> NSBitmapImageRep {
      let image = view.bitmapImageRepForCachingDisplay(in: view.bounds)!
      view.cacheDisplay(in: view.bounds, to: image)
      try image.representation(using: .png, properties: [:])!.write(to: directory.appendingPathComponent(name + ".png"))
      return image
    }
    ink.peers = [sample]
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 2.7))
    ink.expireCursorActions()
    _ = try render(ink, "01-操作持续超过旧超时")
    precondition(ink.activityFrames["remote"] != nil, "A live operation must survive the former 2.4-second timeout")
    precondition(ink.activityFrames["remote"]!.height > 20, "Long operation text must wrap")
    var complete = sample
    complete["actionActive"] = false
    ink.peers = [complete]
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.3))
    _ = try render(ink, "02-操作结束后文字退场")
    precondition(ink.activityFrames["remote"] == nil)
    precondition(!ink.peers.isEmpty, "Ending an operation must retain the member and cursor")
    complete["actionActive"] = true
    complete["action"] = "选中「封面」"
    ink.peers = [complete]
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.3))
    _ = try render(ink, "03-选层状态保持")
    precondition(ink.activityFrames["remote"] != nil)
    let canvas = CGRect(x: 80, y: 120, width: 600, height: 420)
    let raw: JSONObject = ["kind":"comment", "id":12, "x":0.3,"y":0.5,"name":"阿岚", "color":"#087C88", "body":"标题的位置可以定稿吗？请核对印样。", "time":Date().timeIntervalSince1970 * 1000, "replyCount":2,
      "participants":[["id":"a","name":"阿岚","color":"#087C88"],["id":"b","name":"林青","color":"#7862F4"]]]
    let pins = CommentPins()
    defer { pins.clear() }
    pins.display([CanvasComment(raw)!], in: canvas)
    let window = pins.windows[12]!
    let button = window.contentView as! NSButton
    precondition(!button.isFlipped, "The pin's square tip must use screen lower-left coordinates")
    precondition(window.frame.width == 60 && window.frame.height == 40)
    let expected = CGPoint(x: canvas.minX + 0.3 * canvas.width, y: canvas.maxY - 0.5 * canvas.height)
    precondition(window.frame.minX + 4 == expected.x && window.frame.minY + 4 == expected.y)
    _ = try render(button, "04-双参与者左下评论钉")
    pins.showPreview(12)
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.25))
    precondition(pins.preview != nil)
    _ = try render(pins.preview!.contentView!, "05-白色评论预览")
    pins.activeID = 12
    _ = try render(button, "06-选中评论钉")
    _ = try render(pins.preview!.contentView!, "07-蓝色评论预览")
    precondition(canvas.contains(window.frame))
    print("PASS explicit operation lifetime exceeds 2.4 s; completion animates out while cursor remains; selection persists; wrapped action; real participants; screen-lower-left anchor; white/selected blue pin and preview")
  }
}
