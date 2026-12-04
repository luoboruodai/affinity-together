import AppKit

@main struct CommentHoverCheck {
  static func main() throws {
    NSApplication.shared.setActivationPolicy(.accessory)
    let screen = NSScreen.main!.visibleFrame
    let board = CGRect(x: screen.midX - 310, y: screen.midY - 210, width: 620, height: 420)
    let pins = CommentPins()
    defer { pins.clear() }
    let message: JSONObject = ["kind": "comment", "id": 31, "name": "Lin", "color": "#7862F4",
                               "body": "Please check the title.", "x": 0.10, "y": 0.48, "replyCount": 1]
    let excluded = CGRect(x: board.minX + 110, y: board.midY - 65, width: 280, height: 165)
    pins.exclusion = { excluded }
    pins.display([CanvasComment(message)!], in: board)
    let pin = pins.windows[31]!.frame
    let near = CGPoint(x: pin.minX - 5, y: pin.midY)
    pins.approach(near)
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.35))
    guard let preview = pins.preview, preview.isVisible,
          !preview.frame.intersects(excluded), board.contains(preview.frame) else {
      throw NSError(domain: "The pin is visible and an alternate side has room, but no preview appeared", code: 1)
    }
    let away = CGPoint(x: board.maxX - 1, y: board.maxY - 1)
    pins.approach(away)
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.10))
    pins.approach(CGPoint(x: preview.frame.midX, y: preview.frame.midY))
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.30))
    precondition(pins.preview === preview && preview.isVisible, "Crossing the gap dismissed the card")
    pins.approach(away)
    RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.35))
    precondition(pins.preview == nil, "Leaving the pin and preview should dismiss it")
    print("PASS nearby pointer opens the comment outside an obstructed narrow strip")
  }
}
