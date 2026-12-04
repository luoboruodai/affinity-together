import AppKit
import SwiftUI

private final class DiscussionFixture: ObservableObject {
  @Published var entries: [Entry] = []
  @Published var followBottom = false
}
private struct DiscussionFixtureView: View {
  @ObservedObject var fixture: DiscussionFixture
  var body: some View {
    DiscussionList(entries: fixture.entries, followsBottom: fixture.followBottom,
      row: { entry in
        HStack {
          Text("#\(entry.id)").frame(width: 40, alignment: .leading)
          Text(entry.body).lineLimit(1)
          Spacer(minLength: 0)
        }.frame(height: 48).padding(.horizontal, 12)
          .foregroundStyle(Color(nsColor: PanelPalette.primary))
      }, empty: { Text("暂无评论") }, tail: { EmptyView() })
      .id(fixture.followBottom)
      .frame(width: 334, height: 320)
      .background(Color(nsColor: PanelPalette.background))
  }
}
@main struct DiscussionNavigationCheck {
  static func entry(_ id: Int) -> Entry {
    Entry(["id": id, "kind": "comment", "name": "阿岚", "authorId": "other", "body": "评论 \(id)", "time": 0.0])
  }
  static func pump(_ seconds: Double = 0.25) {
    let until = Date(timeIntervalSinceNow: seconds)
    repeat {
      for window in NSApp.windows { window.contentView?.layoutSubtreeIfNeeded(); window.display() }
      RunLoop.current.run(until: min(until, Date(timeIntervalSinceNow: 0.02)))
    } while Date() < until
  }
  static func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
  static func main() throws {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let fixture = DiscussionFixture()
    fixture.entries = (1...30).map(entry)
    let hosting = NSHostingView(rootView: DiscussionFixtureView(fixture: fixture))
    let panel = NSPanel(contentRect: CGRect(x: 0, y: 0, width: 334, height: 320),
      styleMask: [.titled, .utilityWindow], backing: .buffered, defer: false)
    panel.contentView = hosting
    panel.orderFront(nil)
    pump(0.6)
    guard let initialScroll = descendants(hosting).compactMap({ $0 as? NSScrollView }).first,
      let initialDocument = initialScroll.documentView else { fatalError("Discussion list did not mount") }
    var scroll = initialScroll
    var document = initialDocument
    func top() -> CGFloat {
      let maximum = max(0, document.bounds.height - scroll.contentView.bounds.height)
      return document.isFlipped ? scroll.contentView.bounds.minY : maximum - scroll.contentView.bounds.minY
    }
    func go(_ offset: CGFloat) {
      let maximum = max(0, document.bounds.height - scroll.contentView.bounds.height)
      scroll.contentView.scroll(to: CGPoint(x: 0, y: document.isFlipped ? offset : maximum - offset))
      scroll.reflectScrolledClipView(scroll.contentView)
      pump(0.3)
    }
    let output = URL(fileURLWithPath: CommandLine.arguments.dropFirst().first ?? NSTemporaryDirectory())
    try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
    func render(_ name: String) throws {
      hosting.layoutSubtreeIfNeeded(); panel.display(); pump()
      guard let bitmap = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds) else { fatalError("No bitmap") }
      hosting.cacheDisplay(in: hosting.bounds, to: bitmap)
      guard let data = bitmap.representation(using: .png, properties: [:]) else { fatalError("No PNG") }
      try data.write(to: output.appendingPathComponent(name + ".png"))
    }
    go(384)
    try render("discussion-before-prepend")
    let before = top(), oldHeight = document.bounds.height
    fixture.entries.insert(entry(0), at: 0)
    pump(0.7)
    let expected = before + document.bounds.height - oldHeight
    print("prepend: before=\(before), after=\(top()), expected=\(expected)")
    precondition(abs(top() - expected) < 3, "Prepend shifted the visible comment")
    try render("discussion-after-prepend")
    go(384)
    let reorderBefore = top()
    func visiblePixels() -> [UInt8] {
      hosting.layoutSubtreeIfNeeded(); panel.display()
      guard let bitmap = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds) else { fatalError("No viewport bitmap") }
      hosting.cacheDisplay(in: hosting.bounds, to: bitmap)
      var values: [UInt8] = []
      for y in stride(from: 0, to: bitmap.pixelsHigh, by: 2) {
        for x in stride(from: 20, to: min(300, bitmap.pixelsWide), by: 2) {
          let white = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB)?.redComponent ?? 0
          values.append(UInt8(max(0, min(255, Int(white * 255)))))
        }
      }
      return values
    }
    let visualBefore = visiblePixels()
    var reordered = fixture.entries
    let moved = reordered.remove(at: 2)
    reordered.insert(moved, at: 20)
    fixture.entries = reordered
    pump(0.7)
    let reorderExpected = reorderBefore - 48
    let visualAfter = visiblePixels()
    let changedPixels = zip(visualBefore, visualAfter).filter { abs(Int($0) - Int($1)) > 45 }.count
    print("reorder: before=\(reorderBefore), after=\(top()), expected=\(reorderExpected)")
    print("reorder visual changed pixels=\(changedPixels)")
    precondition(changedPixels < 80, "Reorder changed visible rows while reading")
    try render("discussion-after-reorder")
    go(0)
    fixture.entries.insert(entry(80), at: 0)
    pump(0.4)
    precondition(abs(top()) < 1, "A reader at the top should see the new first row")
    go(336)
    fixture.entries.remove(at: 7)
    pump(0.4)
    precondition(abs(top() - 336) < 2, "An expired activity row should retain a nearby reading offset")
    print("PASS new first row at the top and fallback on activity expiry")
    fixture.followBottom = true
    pump(0.4)
    guard let replyScroll = descendants(hosting).compactMap({ $0 as? NSScrollView }).first,
      let replyDocument = replyScroll.documentView else { fatalError("Reply list did not mount") }
    scroll = replyScroll; document = replyDocument
    go(max(0, document.bounds.height - scroll.contentView.bounds.height))
    fixture.entries.append(entry(31))
    pump(0.6)
    let maximum = document.bounds.height - scroll.contentView.bounds.height
    precondition(abs(top() - maximum) < 3, "Pinned reply list did not follow the new reply")
    go(384)
    let historyBefore = top()
    fixture.entries.append(entry(32))
    pump(0.6)
    precondition(abs(top() - historyBefore) < 3, "New reply stole reading position")
    try render("discussion-replies-preserve-history")
    panel.close()
    let bridge = Bridge(pasteboard: .withUniqueName())
    bridge.connected = true
    bridge.title = "春季包装联审"
    bridge.me = "me"
    let samples: [JSONObject] = [
      ["id": 12, "kind": "comment", "name": "林青", "authorId": "me", "color": "#7163DB", "body": "主视觉的留白请帮我确认。", "layer": "主视觉卡片", "time": 1_700_000_000.0],
      ["id": 13, "kind": "reply", "name": "阿岚", "authorId": "other", "color": "#087E89", "body": "留白清楚，主视觉可以继续。", "target": 12, "time": 1_700_000_060.0],
      ["id": 40, "kind": "chat", "name": "阿岚", "authorId": "other", "color": "#087E89", "body": "右侧的图注还需要留多少空间？", "time": 1_700_000_120.0],
      ["id": 41, "kind": "reply", "name": "林青", "authorId": "me", "color": "#7163DB", "body": "先留 24 pt。", "target": 40, "time": 1_700_000_180.0],
    ]
    bridge.update(["type": "state", "entries": samples, "peers": [
      ["id": "me", "name": "林青", "color": "#7163DB", "action": "选中「主视觉卡片」"],
      ["id": "other", "name": "阿岚", "color": "#087E89", "action": "调整「图注」"],
    ]])
    let roomHosting = NSHostingView(rootView: PanelView(model: bridge))
    let roomPanel = NSPanel(contentRect: CGRect(x: 0, y: 0, width: 360, height: 680),
      styleMask: [.titled, .utilityWindow], backing: .buffered, defer: false)
    roomPanel.appearance = NSAppearance(named: .darkAqua)
    roomPanel.contentView = roomHosting
    roomPanel.orderFront(nil)
    func captureRoom(_ name: String) throws {
      guard let bitmap = roomHosting.bitmapImageRepForCachingDisplay(in: roomHosting.bounds) else { fatalError("No room bitmap") }
      roomHosting.cacheDisplay(in: roomHosting.bounds, to: bitmap)
      guard let data = bitmap.representation(using: .png, properties: [:]) else { fatalError("No room PNG") }
      try data.write(to: output.appendingPathComponent(name + ".png"))
    }
    func renderRoom(_ name: String) throws { pump(0.35); try captureRoom(name) }
    try renderRoom("discussion-room-comments")
    func click(_ x: CGFloat, _ yFromTop: CGFloat, settle: Double = 0.35) {
      let point = CGPoint(x: x, y: roomPanel.contentView!.bounds.height - yFromTop)
      for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
        guard let event = NSEvent.mouseEvent(with: type, location: point,
          modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
          windowNumber: roomPanel.windowNumber, context: nil, eventNumber: 0,
          clickCount: 1, pressure: 1) else { fatalError("No synthetic mouse event") }
        NSApp.sendEvent(event)
      }
      pump(settle)
    }
    roomPanel.makeKeyAndOrderFront(nil)
    click(150, 190, settle: 0.17)
    print("in-panel comment click thread=\(String(describing: bridge.thread))")
    precondition(bridge.thread == 12, "Comment row did not open via the native panel")
    try captureRoom("discussion-comment-transition-mid")
    try renderRoom("discussion-inpanel-comment-detail")
    click(22, 115)
    precondition(bridge.thread == nil, "Native back button did not return to comments")
    try renderRoom("discussion-inpanel-comment-return")
    bridge.openThread(12) // The canvas pin and notification use this direct entry point.
    pump(0.2)
    precondition(bridge.root?.id == 12 && bridge.tab == .comments)
    try renderRoom("discussion-direct-comment-detail")
    bridge.choose(.chat)
    try renderRoom("discussion-room-chat")
    guard let bubble = descendants(roomHosting).compactMap({ $0 as? NSTextView }).first(where: {
      $0.string == samples[2]["body"] as? String
    }) else { fatalError("The first room message did not mount") }
    let bubbleBox = bubble.convert(bubble.bounds, to: nil)
    click(bubbleBox.midX, roomHosting.bounds.height - bubbleBox.midY, settle: 0.15)
    precondition(bridge.thread == 40, "Chat bubble did not open via the native panel")
    try captureRoom("discussion-chat-transition-mid")
    try renderRoom("discussion-inpanel-chat-detail")
    click(22, 115)
    precondition(bridge.thread == nil, "Native back button did not return to chat")
    try renderRoom("discussion-inpanel-chat-return")
    bridge.openThread(40)
    pump(0.2)
    precondition(bridge.root?.id == 40 && bridge.tab == .chat)
    try renderRoom("discussion-direct-chat-detail")
    bridge.thread = nil
    bridge.openThread(40)
    bridge.thread = nil
    pump(0.25)
    precondition(bridge.root == nil && bridge.tab == .chat, "Rapid return left a stale detail")
    let moreComments: [JSONObject] = (1000...1029).map { id in
      ["id": id, "kind": "comment", "name": "阿岚", "authorId": "other", "body": "检查图层与评论 \(id)", "layer": "图层 \(id)", "time": 1_700_001_000.0]
    }
    bridge.update(["type": "state", "entries": samples + moreComments])
    bridge.choose(.comments)
    pump(0.4)
    func activeScroll() -> NSScrollView {
      guard let found = descendants(roomHosting).compactMap({ $0 as? NSScrollView })
        .first(where: { ($0.documentView?.bounds.height ?? 0) > $0.contentView.bounds.height + 100 })
      else { fatalError("No scrollable discussion list") }
      return found
    }
    func offset(_ scroll: NSScrollView) -> CGFloat {
      let doc = scroll.documentView!
      let maximum = max(0, doc.bounds.height - scroll.contentView.bounds.height)
      return doc.isFlipped ? scroll.contentView.bounds.minY : maximum - scroll.contentView.bounds.minY
    }
    func moveScroll(_ view: NSScrollView, to target: CGFloat) {
      let doc = view.documentView!
      let maximum = max(0, doc.bounds.height - view.contentView.bounds.height)
      view.contentView.scroll(to: CGPoint(x: 0, y: doc.isFlipped ? target : maximum - target))
      view.reflectScrolledClipView(view.contentView)
      print("scroll to \(target): immediate=\(offset(view)), max=\(maximum), flipped=\(doc.isFlipped)")
      pump(0.2)
      print("scroll after layout: \(offset(view))")
    }
    moveScroll(activeScroll(), to: 430)
    let commentBefore = offset(activeScroll())
    precondition(abs(commentBefore - 430) < 3, "Comment list must retain a manual scroll before opening a thread")
    try renderRoom("discussion-comments-middle-before")
    click(150, 190)
    precondition(bridge.thread != nil, "Middle comment did not open")
    click(22, 115)
    precondition(bridge.thread == nil, "Middle comment did not return")
    pump(0.3)
    let commentAfter = offset(activeScroll())
    print("comment return: \(commentBefore) -> \(commentAfter)")
    precondition(abs(commentAfter - commentBefore) < 3, "Comment index lost its reading position")
    try renderRoom("discussion-comments-middle-return")
    let moreChats: [JSONObject] = (2000...2029).map { id in
      ["id": id, "kind": "chat", "name": "阿岚", "authorId": "other", "body": "图注空间检查 \(id)", "time": 1_700_002_000.0]
    }
    bridge.update(["type": "state", "entries": samples + moreChats])
    bridge.choose(.chat)
    pump(1.0)
    moveScroll(activeScroll(), to: 450)
    let chatBefore = offset(activeScroll())
    precondition(abs(chatBefore - 450) < 3, "Room chat snapped away from the requested history position")
    try renderRoom("discussion-chat-middle-before")
    click(130, 400)
    precondition(bridge.thread != nil, "Middle chat bubble did not open")
    click(22, 115)
    precondition(bridge.thread == nil, "Middle chat did not return")
    pump(0.3)
    let chatAfter = offset(activeScroll())
    print("chat return: \(chatBefore) -> \(chatAfter)")
    precondition(abs(chatAfter - chatBefore) < 3, "Room chat lost its reading position")
    try renderRoom("discussion-chat-middle-return")
    roomPanel.close()
    print("PASS native discussion index anchor across prepend/reorder; reply bottom follow and history preservation; direct canvas/notification entry; in-panel open/return; middle-scroll return; rapid return")
  }
}
