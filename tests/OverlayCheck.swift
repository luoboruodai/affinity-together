import AppKit

// Run while Affinity is open. Reads public window metadata and draws synthetic peer ink.
@main
struct OverlayCheck {
  static func main() throws {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    guard
      let host = NSRunningApplication.runningApplications(withBundleIdentifier: affinityID).first
    else { throw NSError(domain: "Open Affinity before this check", code: 1) }
    let former = NSWorkspace.shared.frontmostApplication
    host.activate(options: [])
    defer {
      if former?.processIdentifier != host.processIdentifier { former?.activate(options: []) }
    }
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.35))
    let overlay = Overlay()
    guard let f = overlay.nativeFrame, let primary = NSScreen.screens.first else {
      throw NSError(domain: "No visible Affinity window", code: 2)
    }
    let center = CGPoint(x: f.midX, y: primary.frame.height - f.midY)
    overlay.available = true
    overlay.ink.peers = [
      [
        "name": "测试成员", "color": "#176954", "cursor": ["x": 0.4, "y": 0.5],
        "boxes": [["x": 0.1, "y": 0.1, "w": 0.6, "h": 0.7]],
      ]
    ]
    overlay.attach(CGRect(x: center.x - 110, y: center.y - 75, width: 220, height: 150))
    defer { overlay.clear("") }
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.2))
    guard let p = overlay.panel, let rect = overlay.rect, p.frame == rect,
      overlay.ink.bounds.size == rect.size, p.isVisible, p.ignoresMouseEvents,
      p.styleMask.contains(.nonactivatingPanel),
      NSWorkspace.shared.frontmostApplication?.processIdentifier == host.processIdentifier
    else { throw NSError(domain: "Overlay lost Affinity focus or mouse passthrough", code: 3) }
    let ink = overlay.ink
    guard let bmp = ink.bitmapImageRepForCachingDisplay(in: ink.bounds) else {
      throw NSError(domain: "Drawing failed", code: 4)
    }
    ink.cacheDisplay(in: ink.bounds, to: bmp)
    if CommandLine.arguments.count > 1 {
      try bmp.representation(using: .png, properties: [:])?.write(
        to: URL(fileURLWithPath: CommandLine.arguments[1]))
    }
    let descriptions =
      CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID) as? [[String: Any]] ?? []
    precondition(
      descriptions.contains { ($0[kCGWindowNumber as String] as? Int) == p.windowNumber })
    print(
      "PASS native Affinity foreground, registered visible AppKit overlay, click-through flag and labeled ink rendered"
    )
    let expected = CGRect(x: center.x - 110, y: center.y - 75, width: 220, height: 150)
    let corners = [
      CGPoint(x: expected.minX, y: expected.maxY),
      CGPoint(x: expected.maxX, y: expected.minY),
      CGPoint(x: expected.maxX, y: expected.maxY),
      CGPoint(x: expected.minX, y: expected.minY),
    ]
    let comment: JSONObject = [
      "kind": "comment", "id": 1, "x": 0.6, "y": 0.4,
      "name": "校准回归", "color": "#176954", "body": "锚点", "time": 1.0,
    ]
    overlay.comments = [CanvasComment(comment)!]
    for (name, first, second) in [
      ("normal", corners[0], corners[1]),
      ("both axes reversed", corners[1], corners[0]),
      ("x reversed", corners[2], corners[3]),
      ("y reversed", corners[3], corners[2]),
    ] {
      overlay.clear("")
      overlay.showPicker()
      guard let picker = overlay.picker, let pickView = picker.contentView as? PickView else {
        throw NSError(domain: "Calibration picker missing", code: 5)
      }
      // Exercise the production two-point completion path without moving the
      // user's pointer. PickView's event-to-screen conversion is tested separately.
      picker.orderOut(nil)
      pickView.pick?(first)
      pickView.pick?(second)
      guard let actual = overlay.rect, let panel = overlay.panel,
        actual.size == expected.size,
        abs(actual.minX - expected.minX) <= 1,
        abs(actual.minY - expected.minY) <= 1,
        panel.frame == actual, overlay.ink.bounds.size == actual.size,
        let pin = overlay.pins.windows[1], actual.contains(pin.frame)
      else { throw NSError(domain: "Invalid calibration geometry: " + name, code: 6) }
      print("CALIBRATION \(name) rect=\(actual) pin=\(pin.frame)")
    }
    overlay.clear("")
    overlay.showPicker()
    let smallPicker = overlay.picker!
    let smallView = smallPicker.contentView as! PickView
    smallPicker.orderOut(nil)
    smallView.pick?(center)
    smallView.pick?(CGPoint(x: center.x - 10, y: center.y + 10))
    precondition(overlay.rect == nil && smallView.first == nil,
                 "A reversed pick smaller than 25pt must reset without creating a canvas")
    print("PASS normal and three reversed corner orders retain positive overlay size and contained comment pins; undersized picks reset")

  }
}
