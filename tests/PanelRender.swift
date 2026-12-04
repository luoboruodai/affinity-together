import AppKit
import SwiftUI

@main
struct PanelRender {
  static func main() throws {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let model = Bridge()
    model.ready = true
    let view = NSHostingView(rootView: PanelView(model: model))
    let panel = NSPanel(
      contentRect: CGRect(x: 0, y: 0, width: 334, height: 550),
      styleMask: [.titled, .utilityWindow], backing: .buffered, defer: false)
    panel.appearance = NSAppearance(named: .darkAqua)
    panel.contentView = view
    func render(_ name: String) throws {
      view.layoutSubtreeIfNeeded()
      panel.display()
      RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.1))
      view.layoutSubtreeIfNeeded()
      guard let b = view.bitmapImageRepForCachingDisplay(in: view.bounds) else {
        throw NSError(domain: "Render failed", code: 1)
      }
      view.cacheDisplay(in: view.bounds, to: b)
      guard let data = b.representation(using: .png, properties: [:]), data.count > 4000 else {
        throw NSError(domain: "Empty native panel", code: 2)
      }
      try data.write(
        to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent(name + ".png"))
    }
    try render("panel-start")
    model.update(["type": "joined", "id": "one", "title": "会合", "token": "fixture"])
    model.update([
      "type": "state",
      "peers": [
        ["id": "one", "name": "阿青", "color": "#7862F4", "action": "选中「圆形」"],
        ["id": "two", "name": "小林", "color": "#087C88", "action": "移动「标题」"],
      ],
      "feed": [
        [
          "id": 1, "kind": "comment", "name": "小林", "color": "#087C88", "body": "标题往上移一点？",
          "layer": "标题",
        ]
      ], "selection": ["圆形"], "calibratable": true,
    ])
    try render("panel-room")
    print(
      "PASS lobby and room native SwiftUI views rendered at normal panel width with sample data")
  }
}
