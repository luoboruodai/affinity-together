import AppKit
import SwiftUI

private final class ChatFixture: ObservableObject {
  @Published var entries: [Entry] = []
  @Published var identity = "fixture"
  @Published var reducedMotion = false
  var opened: Int?
}
private struct ChatFixtureView: View {
  @ObservedObject var fixture: ChatFixture
  let roots: Bool
  var body: some View {
    VStack(spacing: 0) {
      HStack(spacing: 8) {
        Text("发言").font(.system(size: 13, weight: .semibold))
        Spacer()
        Text("会合 · 3 人").font(.system(size: 11)).foregroundStyle(Color(nsColor: PanelPalette.secondary))
      }.padding(16)
      Divider()
      GradientChatThread(entries: fixture.entries, me: "me", identity: fixture.identity,
        metadata: { e in
          HStack(spacing: 4) {
            FitLabel(e.name, font: .systemFont(ofSize: 11, weight: .semibold), color: PanelPalette.primary)
            Text("14:32").font(.system(size: 10)).monospacedDigit().foregroundStyle(Color(nsColor: PanelPalette.secondary))
          }
        }, actions: { e in
          Menu { Button("👍") {} } label: {
            Image(systemName: "face.smiling").frame(width: 24, height: 20)
          }.menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
        }, footer: { e in
          if !e.reactions.isEmpty {
            HStack(spacing: 4) {
              ForEach(e.reactions) { reaction in
                Button("\(reaction.emoji) \(reaction.count)") {}.buttonStyle(.plain)
                  .font(.system(size: 11)).padding(4)
                  .background(Color.white.opacity(0.10), in: RoundedRectangle(cornerRadius: 4, style: .circular))
              }
            }
          }
          if roots && e.id == 3 {
            Button("2 条回复 · 打开"){ fixture.opened = e.id }.buttonStyle(.plain)
              .font(.system(size: 11)).foregroundStyle(Color(nsColor: PanelPalette.accent))
          }
        }, open: roots ? { e in fixture.opened = e.id } : nil,
        reduceMotionOverride: fixture.reducedMotion ? true : nil)
        .id(fixture.identity)
      Divider()
      HStack {
        Text(roots ? "向房间发言…" : "写回复…").font(.system(size: 13)).foregroundStyle(Color(nsColor: PanelPalette.secondary))
        Spacer()
        Image(systemName: "arrow.up").frame(width: 24, height: 24)
      }.padding(16)
    }.foregroundStyle(Color(nsColor: PanelPalette.primary))
      .background(Color(nsColor: PanelPalette.background))
      .environment(\.colorScheme, .dark)
  }
}

@main
struct GradientChatCheck {
  static func entry(_ id: Int, _ author: String, _ text: String, reaction: Bool = false) -> Entry {
    Entry(["id": id, "authorId": author, "kind": "chat", "name": author == "me" ? "阿青" : "小林", "body": text,
      "time": 1_700_000_000.0, "reactions": reaction ? [["emoji": "👍", "count": 2, "mine": true]] : []])
  }
  static func pump(_ seconds: Double = 0.15) {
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
    let output = URL(fileURLWithPath: CommandLine.arguments.dropFirst().first ?? NSTemporaryDirectory())
    try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
    var snapshot = GradientChatSnapshot()
    precondition(snapshot.replace(with: []).isEmpty)
    precondition(snapshot.replace(with: [1]) == [1], "First live message in an empty room must enter")
    precondition(snapshot.replace(with: [0, 1]).isEmpty, "Prepending history must not replay")
    precondition(snapshot.replace(with: [0, 1, 2, 3]) == [2, 3])
    precondition(snapshot.replace(with: [0, 3]).isEmpty, "Removal isn't a live arrival")
    let groups = [entry(1, "me", "A"), entry(2, "me", "B"), entry(3, "other", "C")]
    precondition(!GradientChatSnapshot.isLast(0, in: groups))
    precondition(GradientChatSnapshot.isLast(1, in: groups))
    precondition(GradientChatSnapshot.startsGroup(2, in: groups))
    for width in [CGFloat(310), 334, 350] {
      let measured = GradientChatStyle.bubbleWidth(String(repeating: "检查中文和 Affinity 24 px 的混合排版。", count: 8), viewport: width)
      precondition(measured <= width - 48 && measured.truncatingRemainder(dividingBy: 4) == 0)
    }
    let fixture = ChatFixture()
    fixture.entries = [
      entry(1, "other", "标题上移了 24 px，看看现在的留白。"),
      entry(2, "other", "「共同创作」这行保留原来的字重。"),
      entry(3, "me", "这一版很清楚。", reaction: true),
      entry(4, "me", "我来检查窄面板中的换行与数字 1280 × 720。"),
      entry(5, "other", "好，我继续调整图形。Please keep the title and the shared canvas in sync.")]
    let hosting = NSHostingView(rootView: ChatFixtureView(fixture: fixture, roots: true))
    let panel = NSPanel(contentRect: CGRect(x: 0, y: 0, width: 334, height: 650),
      styleMask: [.titled, .utilityWindow], backing: .buffered, defer: false)
    panel.appearance = NSAppearance(named: .darkAqua)
    panel.contentView = hosting
    panel.orderFront(nil)
    func render(_ name: String) throws {
      hosting.layoutSubtreeIfNeeded(); panel.display(); pump()
      guard let bitmap = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds) else { fatalError("No bitmap") }
      hosting.cacheDisplay(in: hosting.bounds, to: bitmap)
      guard let data = bitmap.representation(using: .png, properties: [:]), data.count > 4000 else { fatalError("Empty render") }
      try data.write(to: output.appendingPathComponent(name + ".png"))
    }
    if CommandLine.arguments.contains("--arrival-timing") {
      func energy(white: Bool = false) -> Double {
        hosting.layoutSubtreeIfNeeded(); panel.display()
        let bitmap = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds)!
        hosting.cacheDisplay(in: hosting.bounds, to: bitmap)
        var total = 0.0
        for y in stride(from: 0, to: bitmap.pixelsHigh, by: 4) {
          for x in stride(from: 0, to: bitmap.pixelsWide, by: 4) {
            if let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) {
              total += white ? max(0, color.redComponent - 0.5)
                : max(0, color.greenComponent - color.redComponent - 0.05)
            }
          }
        }
        return total
      }
      fixture.entries = []; fixture.identity = "timed-live"
      pump(0.3)
      fixture.entries.append(entry(101, "me", "First live arrival"))
      pump(0.04)
      let early = energy()
      pump(0.06)
      let middle = energy()
      pump(0.7)
      let settled = energy()
      guard let firstText = descendants(hosting).compactMap({ $0 as? NSTextView }).first(where: { $0.string == "First live arrival" }) else {
        fatalError("First live message must have a visible native text view")
      }
      func distanceFromTop(_ text: NSTextView) -> CGFloat {
        let rect = text.convert(text.bounds, to: hosting)
        return hosting.isFlipped ? rect.minY - hosting.bounds.minY : hosting.bounds.maxY - rect.maxY
      }
      let firstInset = distanceFromTop(firstText)
      precondition(firstInset >= 0 && firstInset < hosting.bounds.height / 2, "A short conversation must begin at the top")
      precondition(early < middle && middle < settled, "Live entrance must have distinct native presentation frames")
      print("NATIVE FIRST LIVE early=\(early) middle=\(middle) settled=\(settled)")
      fixture.entries.append(entry(102, "me", "Second live arrival"))
      pump(0.04)
      let secondEarly = energy()
      pump(0.7)
      let secondSettled = energy()
      guard let secondText = descendants(hosting).compactMap({ $0 as? NSTextView }).first(where: { $0.string == "Second live arrival" }) else {
        fatalError("Second live message is missing")
      }
      precondition(distanceFromTop(secondText) > firstInset && abs(distanceFromTop(firstText) - firstInset) < 3,
                   "Appending below a short conversation must preserve the first bubble")
      precondition(secondEarly < secondSettled * 0.95, "A later live append must animate")
      fixture.entries = [entry(201, "me", "Initial history")]; fixture.identity = "timed-history"
      pump(0.04)
      let initialEarly = energy()
      pump(0.7)
      let initialSettled = energy()
      precondition(abs(initialEarly - initialSettled) < initialSettled * 0.01,
                   "Initial history must be fully visible immediately")
      fixture.entries = []; fixture.identity = "timed-long"
      pump(0.2)
      let long = String(repeating: "「共同创作」中的标点与 Affinity 24 px 保持完整，长回复按最终宽度排版。", count: 4)
      fixture.entries = [entry(301, "other", long)]
      pump(0.08)
      let longEarly = energy(white: true)
      for i in 0..<6 {
        fixture.entries = [Entry(["id": 301, "authorId": "other", "kind": "chat", "name": "小林",
                                  "body": long, "time": Double(i), "color": "snapshot-\(i)"])]
        pump(0.04)
      }
      pump(2)
      let longSettled = energy(white: true)
      fixture.entries = [entry(301, "other", long)]
      pump(0.05)
      let repeated = energy(white: true)
      precondition(longEarly < longSettled && abs(repeated - longSettled) < longSettled * 0.01,
                   "Fast snapshots must let a long arrival finish without retriggering")
      print("PASS native timed entrance: first and subsequent live append; initial history immediate; long reply completes across fast snapshots and does not replay")
      panel.close()
      return
    }
    for width in [CGFloat(310), 334, 350] {
      panel.setContentSize(CGSize(width: width, height: 650)); pump(0.25)
      try render("gradient-native-\(Int(width))")
    }
    // Exercise the actual SwiftUI/AppKit scroll view, rather than only a reducer.
    fixture.entries = (1...24).map { entry($0, $0 % 3 == 0 ? "me" : "other", "消息 \($0)：保持协作画布中的标题和正文排版清晰，检查每条回复的完整内容。") }
    fixture.identity = "scroll-check"
    pump(0.7)
    try render("gradient-native-initial-history")
    guard let scroll = descendants(hosting).compactMap({ $0 as? NSScrollView })
      .first(where: { ($0.documentView?.bounds.height ?? 0) > $0.contentView.bounds.height + 100 }),
      let document = scroll.documentView else { fatalError("Fixture did not create a scrollable thread") }
    func top() -> CGFloat {
      let maximum = max(0, document.bounds.height - scroll.contentView.bounds.height)
      return document.isFlipped ? scroll.contentView.bounds.minY : maximum - scroll.contentView.bounds.minY
    }
    func go(_ offset: CGFloat) {
      let maximum = max(0, document.bounds.height - scroll.contentView.bounds.height)
      scroll.contentView.scroll(to: CGPoint(x: 0, y: document.isFlipped ? offset : maximum - offset))
      scroll.reflectScrolledClipView(scroll.contentView); pump()
    }
    func atBottom() -> Bool { abs(document.bounds.height - scroll.contentView.bounds.height - top()) < 3 }
    precondition(atBottom(), "Initial history must open at the bottom: top=\(top()) height=\(document.bounds.height)")
    go(180)
    let before = top()
    fixture.entries.append(entry(25, "other", "新增发言不能抢走正在阅读历史的位置。"))
    pump(0.8)
    precondition(abs(top() - before) < 3, "Arrival stole history position: \(before) -> \(top())")
    go(max(0, document.bounds.height - scroll.contentView.bounds.height))
    fixture.entries.append(entry(26, "me", "在底部时应继续跟随。"))
    pump(0.8)
    precondition(atBottom(), "Pinned arrival did not follow the bottom")
    go(180)
    let historyBefore = top()
    let heightBefore = document.bounds.height
    fixture.entries.insert(entry(-1, "other", "更早的一条历史记录。"), at: 0)
    pump(0.8)
    let expected = historyBefore + document.bounds.height - heightBefore
    precondition(abs(top() - expected) < 3, "Prepend must preserve visible row/inset: \(top()) expected \(expected)")
    try render("gradient-native-history-position")
    // New long remote reply, including its stable pre-laid-out word animation.
    go(max(0, document.bounds.height - scroll.contentView.bounds.height))
    fixture.entries.append(entry(27, "other", String(repeating: "「共同创作」中的标点、数字 24 px 与英文 Affinity 保持完整。我们会继续检查窄面板中的长回复，确保文字入场时不重新换行。", count: 2)))
    pump(0.22)
    try render("gradient-native-long-arrival")
    let longText = fixture.entries.last!.body
    let textDuringArrival = descendants(hosting).compactMap { $0 as? NSTextView }.first { $0.string == longText }
    let arrivalMeasure = textDuringArrival?.bounds.size
    pump(2)
    try render("gradient-native-long-settled")
    let settledText = descendants(hosting).compactMap { $0 as? NSTextView }.first { $0.string == longText }
    precondition(settledText != nil && settledText?.bounds.size == arrivalMeasure,
                 "Long reply must keep its final native text measure during reveal")
    precondition(settledText?.isSelectable == false, "Room roots stay passive labels so clicks can open replies")
    go(300)
    let removalBefore = top(), removalHeight = document.bounds.height
    fixture.entries.removeFirst()
    pump(0.7)
    precondition(abs(top() - (removalBefore + document.bounds.height - removalHeight)) < 3,
                 "Snapshot removal above the viewport must preserve the reading anchor")
    try render("gradient-native-after-removal")
    fixture.identity = "reentry"
    pump(0.5)
    try render("gradient-native-reentry")
    let reentryScroll = descendants(hosting).compactMap { $0 as? NSScrollView }
      .first { ($0.documentView?.bounds.height ?? 0) > $0.contentView.bounds.height + 100 }!
    let reentryDocument = reentryScroll.documentView!
    precondition(abs(reentryDocument.bounds.height - reentryScroll.contentView.bounds.height - reentryScroll.contentView.bounds.minY) < 3,
                 "Re-entering populated history must land at bottom")
    fixture.reducedMotion = true
    hosting.rootView = ChatFixtureView(fixture: fixture, roots: false)
    fixture.identity = "detail-reduced-motion"
    fixture.entries.append(entry(28, "other", "减少动态效果时保留淡入，文字仍能直接选择和拷贝。"))
    pump(0.5)
    try render("gradient-native-detail-reduced-motion")
    guard let selectable = descendants(hosting).compactMap({ $0 as? NSTextView })
      .first(where: { $0.string == fixture.entries.last!.body }) else { fatalError("No native detail body") }
    precondition(selectable.isSelectable, "Detail body must keep native selection")
    panel.makeFirstResponder(selectable)
    selectable.setSelectedRange(NSRange(location: 0, length: (selectable.string as NSString).length))
    let pasteboard = NSPasteboard.withUniqueName()
    let types = selectable.writablePasteboardTypes
    let wrote = selectable.writeSelection(to: pasteboard, types: types)
    let copied = pasteboard.string(forType: .string)
      ?? pasteboard.string(forType: NSPasteboard.PasteboardType("NSStringPboardType"))
    precondition(wrote && copied == fixture.entries.last!.body,
                 "Copy must preserve the complete original source: wrote=\(wrote) types=\(types) selection=\(selectable.selectedRange()) copied=\(copied as Any)")
    pasteboard.releaseGlobally()
    panel.close()
    print("PASS snapshot arrival/history/removal policy; first live message; sender grouping; 310/334/350pt grid; native initial/reentry bottom; preserve history on arrival/removal; follow pinned bottom; preserve row/inset on prepend; stable long-reply text measure; reduced-motion detail renderer; native selection and exact source copy to isolated pasteboard")
  }
}
