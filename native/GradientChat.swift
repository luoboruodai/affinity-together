import AppKit
import SwiftUI

/// Reference CSS uses 28px text. The existing utility panel uses 13pt text, so all
/// bubble geometry is converted by 13 / 28 (not macOS's screen backing scale).
/// A 680px column becomes 316pt; the 310–350pt panel further limits that column.
enum GradientChatStyle {
  static let scale: CGFloat = 13 / 28
  static let font = NSFont.systemFont(ofSize: 13, weight: .medium)
  // Converted geometry is snapped to the product's 4pt spacing grid.
  static let horizontalPadding: CGFloat = 12
  static let verticalPadding: CGFloat = 8
  static let radius: CGFloat = 20
  static let sideInset: CGFloat = 24
  // Pinterest ref-1/2/3: tight same-author stack (4pt) and clear cross-author group (12pt).
  static let insideGap: CGFloat = 4
  static let groupGap: CGFloat = 12
  // Warm cream/sage tokens: mine accentFill #CDE098 + ink, theirs surface + ≤6% member tint + hairline.
  static let mineFill = PanelPalette.accentFill
  static let bodyText = PanelPalette.ink
  static func theirsFill(memberHex: String) -> NSColor {
    let tint = memberColor(memberHex)
    let base = PanelPalette.surface
    let blend = 0.06
    return NSColor(srgbRed: tint.redComponent * blend + base.redComponent * (1 - blend),
                   green: tint.greenComponent * blend + base.greenComponent * (1 - blend),
                   blue: tint.blueComponent * blend + base.blueComponent * (1 - blend),
                   alpha: 1)
  }
  static func contrastRatio(_ a: NSColor, _ b: NSColor) -> Double {
    func linear(_ channel: CGFloat) -> Double {
      let c = Double(channel)
      return c <= 0.04045 ? c / 12.92 : pow((c + 0.055) / 1.055, 2.4)
    }
    func luminance(_ color: NSColor) -> Double {
      let srgb = color.usingColorSpace(.sRGB) ?? color
      return 0.2126 * linear(srgb.redComponent) + 0.7152 * linear(srgb.greenComponent)
        + 0.0722 * linear(srgb.blueComponent)
    }
    let high = max(luminance(a), luminance(b)), low = min(luminance(a), luminance(b))
    return (high + 0.05) / (low + 0.05)
  }
  static let spring = Animation.spring(response: 0.4, dampingFraction: 1.0)
  static let entrance = Animation.timingCurve(0.22, 1, 0.36, 1, duration: 0.28)
  static let theirs = Color(nsColor: PanelPalette.surface)
  // Retained symbol for compatibility; palette is flat, not a teal gradient.
  static let stops: [Gradient.Stop] = [
    .init(color: Color(nsColor: PanelPalette.accentFill), location: 0),
    .init(color: Color(nsColor: PanelPalette.accentFill), location: 1),
  ]
  private static let widthCache: NSCache<NSString, NSNumber> = {
    let cache = NSCache<NSString, NSNumber>(); cache.countLimit = 256; return cache
  }()
  /// Pure vertical slot inset between row slots (excludes footer/metadata slots removed from the tree).
  static func topInset(for index: Int, in entries: [Entry]) -> CGFloat {
    guard index > 0, index < entries.count else { return 0 }
    return GradientChatSnapshot.startsGroup(index, in: entries) ? groupGap : insideGap
  }
  static func chatFooterVisible(reactionCount: Int) -> Bool { reactionCount > 0 }

  static func bubbleWidth(_ text: String, viewport: CGFloat) -> CGFloat {
    let available = max(100, floor(min(316, viewport - 2 * sideInset) / 4) * 4)
    let key = "\(available):\(text)" as NSString
    if let cached = widthCache.object(forKey: key) { return CGFloat(cached.doubleValue) }
    let textWidth = available - 2 * horizontalPadding
    let measured = NativeTypography.layout(text, font: font, color: bodyText, width: textWidth)
    let result = min(available, max(32, ceil((measured.size.width + 2 * horizontalPadding) / 4) * 4))
    widthCache.setObject(NSNumber(value: Double(result)), forKey: key)
    return result
  }
}

/// A suffix appended after the first observed snapshot is a live arrival,
/// including the first message in an already-visible empty room. Initial loads
/// and prepended history never replay entrance motion.
struct GradientChatSnapshot {
  private(set) var ids: [Int] = []
  private var initialized = false
  func additions(in next: [Int]) -> Set<Int> {
    guard initialized, next.count > ids.count, Array(next.prefix(ids.count)) == ids else { return [] }
    return Set(next.dropFirst(ids.count))
  }
  mutating func replace(with next: [Int]) -> Set<Int> {
    let incoming = additions(in: next)
    ids = next; initialized = true
    return incoming
  }
  static func isLast(_ index: Int, in entries: [Entry]) -> Bool {
    index + 1 == entries.count || entries[index + 1].authorID != entries[index].authorID
      || entries[index + 1].kind == "reaction" || entries[index].kind == "reaction"
  }
  static func startsGroup(_ index: Int, in entries: [Entry]) -> Bool {
    index == 0 || entries[index - 1].authorID != entries[index].authorID
      || entries[index - 1].kind == "reaction" || entries[index].kind == "reaction"
  }
  /// Pure group-header predicate shared by layout gap and metadata visibility.
  static func showsMetadata(_ index: Int, in entries: [Entry]) -> Bool {
    startsGroup(index, in: entries)
  }
}

private struct GradientThreadLayout: Equatable {
  var height: CGFloat = 0
  var rows: [Int: CGRect] = [:]
  func normalized(order: [Int]) -> Self {
    var result = self
    // Use untransformed row sizes. FLIP affects presentation, never layout.
    var y = height - 16 - order.reduce(CGFloat.zero) { $0 + (rows[$1]?.height ?? 0) }
    for id in order {
      guard var rect = rows[id] else { continue }
      rect.origin.y = y; result.rows[id] = rect; y += rect.height
    }
    return result
  }
}
private struct GradientThreadLayoutKey: PreferenceKey {
  static var defaultValue = GradientThreadLayout()
  static func reduce(value: inout GradientThreadLayout, nextValue: () -> GradientThreadLayout) {
    let next = nextValue()
    value.height = max(value.height, next.height)
    value.rows.merge(next.rows) { _, rhs in rhs }
  }
}

final class GradientChatViewportStore {
  var viewport: (id: Int?, inset: CGFloat, top: CGFloat, bottom: Bool)?
}

/// Tracks the native viewport, including scrollbar and trackpad scrolling. Bounds
/// are sampled before replacing a snapshot; pending layout restores a visible
/// row plus its pixel inset, instead of scrolling that row to its top.
private final class GradientChatScrollPosition {
  weak var scrollView: NSScrollView?
  private var observer: NSObjectProtocol?
  private var frameObserver: NSObjectProtocol?
  private(set) var top: CGFloat = 0
  private(set) var pinned = true
  var presentationOffsets: [Int: CGFloat] = [:]
  private var pending: (id: Int?, inset: CGFloat, bottom: Bool)? = (nil, 0, true)
  private var expectedIDs: Set<Int>?
  private var layout = GradientThreadLayout()
  private let store: GradientChatViewportStore?
  init(store: GradientChatViewportStore? = nil) {
    self.store = store
    if let saved = store?.viewport {
      top = saved.top
      pinned = saved.bottom
      // The ScrollView already defaults to the bottom. Reapplying a saved
      // bottom anchor after mount can override the reader's first scroll.
      pending = saved.bottom ? nil : (saved.id, saved.inset, false)
    }
  }
  deinit {
    if let observer { NotificationCenter.default.removeObserver(observer) }
    if let frameObserver { NotificationCenter.default.removeObserver(frameObserver) }
  }
  func attach(_ view: NSScrollView) {
    guard scrollView !== view else { return }
    if let observer { NotificationCenter.default.removeObserver(observer) }
    if let frameObserver { NotificationCenter.default.removeObserver(frameObserver) }
    scrollView = view
    view.contentView.postsBoundsChangedNotifications = true
    observer = NotificationCenter.default.addObserver(
      forName: NSView.boundsDidChangeNotification, object: view.contentView, queue: .main
    ) { [weak self] _ in self?.sample() }
    if let document = view.documentView {
      document.postsFrameChangedNotifications = true
      frameObserver = NotificationCenter.default.addObserver(
        forName: NSView.frameDidChangeNotification, object: document, queue: .main
      ) { [weak self] _ in self?.apply() }
    }
    apply()
  }
  private func sample() {
    guard let scroll = scrollView, let document = scroll.documentView else { return }
    let visible = scroll.contentView.bounds
    let maximum = max(0, document.bounds.height - visible.height)
    top = document.isFlipped ? visible.minY : maximum - visible.minY
    pinned = maximum - top <= 24
    if let anchor = layout.rows.sorted(by: { $0.value.minY < $1.value.minY })
      .first(where: { $0.value.maxY > top + 1 }) {
      store?.viewport = (anchor.key, top - anchor.value.minY, top, pinned)
    } else if pinned { store?.viewport = (nil, 0, top, true) }
  }
  func saveViewport() { sample() }
  func willReplace(nextIDs: [Int]) {
    sample()
    let anchor = layout.rows.sorted { $0.value.minY < $1.value.minY }
      .first { $0.value.maxY > top + 1 }
    pending = (anchor?.key, top - (anchor?.value.minY ?? top), pinned)
    expectedIDs = Set(nextIDs)
  }
  func update(_ next: GradientThreadLayout) {
    layout = next
    apply()
  }
  func projectedTop(for next: GradientThreadLayout, viewport: CGFloat) -> CGFloat {
    guard let pending else { return top }
    let maximum = max(0, next.height - viewport)
    if pending.bottom { return maximum }
    return min(maximum, max(0, pending.id.flatMap { next.rows[$0]?.minY }
      .map { $0 + pending.inset } ?? top))
  }
  private func apply() {
    guard let pending, let scroll = scrollView, let document = scroll.documentView,
          layout.height > 0, scroll.contentView.bounds.height > 0 else { return }
    // The preference can precede NSScrollView's document resize by a layout pass.
    // Wait for its frame notification before consuming the pending position.
    // SwiftUI can add a small native scroll-document inset after the measured
    // stack is laid out. A six-point inset must not defer restoration until the
    // next user scroll or the reader is pulled back to the old position.
    guard abs(document.bounds.height - layout.height) <= 8,
          expectedIDs == nil || expectedIDs == Set(layout.rows.keys) else { return }
    let maximum = max(0, document.bounds.height - scroll.contentView.bounds.height)
    let requested = pending.bottom ? maximum : pending.id.flatMap { layout.rows[$0]?.minY }
      .map { $0 + pending.inset } ?? top
    let target = min(maximum, max(0, requested))
    let y = document.isFlipped ? target : maximum - target
    self.pending = nil
    scroll.contentView.scroll(to: CGPoint(x: scroll.contentView.bounds.minX, y: y))
    scroll.reflectScrolledClipView(scroll.contentView)
    sample()
  }
}

private struct GradientChatDisplacement: GeometryEffect {
  var offset: CGFloat
  let id: Int
  let position: GradientChatScrollPosition
  var animatableData: CGFloat { get { offset } set { offset = newValue } }
  func effectValue(size: CGSize) -> ProjectionTransform {
    position.presentationOffsets[id] = offset
    return ProjectionTransform(CGAffineTransform(translationX: 0, y: offset))
  }
}

private struct GradientScrollProbe: NSViewRepresentable {
  let position: GradientChatScrollPosition
  final class Probe: NSView {
    var position: GradientChatScrollPosition?
    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      DispatchQueue.main.async { [weak self] in self?.connect() }
    }
    func connect() {
      if let scroll = enclosingScrollView { position?.attach(scroll); return }
      // The probe is attached to the viewport overlay, outside the scrolling
      // document, so it also mounts when the initial anchor is at the bottom.
      let point = convert(CGPoint(x: bounds.midX, y: bounds.midY), to: nil)
      func scroll(in view: NSView) -> NSScrollView? {
        if let candidate = view as? NSScrollView,
           candidate.bounds.contains(candidate.convert(point, from: nil)) { return candidate }
        return view.subviews.lazy.compactMap { scroll(in: $0) }.first
      }
      var parent = superview
      while let view = parent {
        if let candidate = scroll(in: view) { position?.attach(candidate); return }
        parent = view.superview
      }
    }
  }
  func makeNSView(context: Context) -> Probe {
    let view = Probe(); view.position = position; return view
  }
  func updateNSView(_ view: Probe, context: Context) {
    view.position = position
    DispatchQueue.main.async { [weak view] in view?.connect() }
  }
}

/// Only the existing room chat and its replies opt into this view. Callers retain
/// their author/time, reaction menu, reaction buttons and thread navigation.
/// Give each list/thread a distinct identity (and `.id(identity)` at the callsite).
struct ChatBubbleMenuItem: Identifiable {
  let id: String
  let title: String
  let run: () -> Void
}

struct GradientChatThread<Metadata: View, Actions: View, Footer: View>: View {
  let entries: [Entry]
  let me: String
  let identity: String
  let unread: (Entry) -> Bool
  let metadata: (Entry) -> Metadata
  let actions: (Entry) -> Actions
  let footer: (Entry) -> Footer
  let open: ((Entry) -> Void)?
  let sharedNamespace: Namespace.ID?
  let sharedRootID: Int?
  let focusReturnID: Int?
  let viewportStore: GradientChatViewportStore?
  let hasFooter: (Entry) -> Bool
  let menuItems: (Entry) -> [ChatBubbleMenuItem]
  private let reduceMotionOverride: Bool?
  @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
  private var reduceMotion: Bool { reduceMotionOverride ?? systemReduceMotion }
  @Namespace private var coordinateSpace
  @State private var snapshot = GradientChatSnapshot()
  @State private var arrivals: Set<Int> = []
  @State private var threadHeight: CGFloat = 1
  @State private var position: GradientChatScrollPosition
  @State private var previousLayout = GradientThreadLayout()
  @State private var flipOffsets: [Int: CGFloat] = [:]
  @State private var needsFLIP = false
  @AccessibilityFocusState private var focusedEntryID: Int?

  init(entries: [Entry], me: String, identity: String,
       unread: @escaping (Entry) -> Bool = { _ in false },
       @ViewBuilder metadata: @escaping (Entry) -> Metadata,
       @ViewBuilder actions: @escaping (Entry) -> Actions,
       @ViewBuilder footer: @escaping (Entry) -> Footer,
       open: ((Entry) -> Void)? = nil, reduceMotionOverride: Bool? = nil,
       sharedNamespace: Namespace.ID? = nil, sharedRootID: Int? = nil,
       focusReturnID: Int? = nil, viewportStore: GradientChatViewportStore? = nil,
       hasFooter: @escaping (Entry) -> Bool = { _ in true },
       menuItems: @escaping (Entry) -> [ChatBubbleMenuItem] = { _ in [] }) {
    self.entries = entries; self.me = me; self.identity = identity
    self.unread = unread
    self.metadata = metadata; self.actions = actions; self.footer = footer; self.open = open
    self.reduceMotionOverride = reduceMotionOverride
    self.sharedNamespace = sharedNamespace; self.sharedRootID = sharedRootID
    self.focusReturnID = focusReturnID
    self.viewportStore = viewportStore
    self.hasFooter = hasFooter; self.menuItems = menuItems
    _position = State(initialValue: GradientChatScrollPosition(store: viewportStore))
  }
  var body: some View {
    // Classify the incoming snapshot before constructing its new rows. onChange
    // commits it after this render, which is too late for a child's onAppear.
    let liveArrivals = arrivals.union(snapshot.additions(in: entries.map(\.id)))
    GeometryReader { viewport in
      ScrollView {
        VStack(spacing: 0) {
          ForEach(Array(entries.enumerated()), id: \.element.id) { index, entry in
            let mine = entry.authorID == me && !me.isEmpty
            GradientChatRow(entry: entry, mine: mine, showsMetadata: GradientChatSnapshot.showsMetadata(index, in: entries),
              unread: unread(entry),
              width: GradientChatStyle.bubbleWidth(entry.body, viewport: viewport.size.width),
              threadHeight: max(viewport.size.height, threadHeight), space: coordinateSpace,
              arriving: liveArrivals.contains(entry.id), reduceMotion: reduceMotion,
              sharedNamespace: sharedNamespace,
              sharedID: entry.id == sharedRootID ? "chat-\(entry.id)" : nil,
              sharedSource: open != nil, hasFooter: hasFooter(entry), menuItems: menuItems(entry),
              metadata: metadata(entry), actions: actions(entry), footer: footer(entry),
              open: entry.kind == "chat" ? open.map { action in { action(entry) } } : nil)
              .padding(.top, GradientChatStyle.topInset(for: index, in: entries))
              .id(entry.id)
              .accessibilityFocused($focusedEntryID, equals: entry.id)
              .background(GeometryReader { geometry in
                Color.clear.preference(key: GradientThreadLayoutKey.self,
                  value: .init(rows: [entry.id: geometry.frame(in: .named(coordinateSpace))]))
              })
              .modifier(GradientChatDisplacement(offset: flipOffsets[entry.id] ?? 0,
                                                id: entry.id, position: position))
              .transition(.asymmetric(insertion: .identity, removal: reduceMotion ? .opacity : .modifier(
                active: GradientChatExit(progress: 0), identity: GradientChatExit(progress: 1))
                .animation(.easeIn(duration: 0.18))))
          }
        }
        .padding(.horizontal, GradientChatStyle.sideInset)
        .padding(.vertical, 16)
        .frame(maxWidth: .infinity, minHeight: viewport.size.height, alignment: .top)
        .background(GeometryReader { geometry in
          Color.clear.preference(key: GradientThreadLayoutKey.self,
            value: .init(height: geometry.size.height))
        })
        .coordinateSpace(name: coordinateSpace)
      }
      .defaultScrollAnchor(.bottom)
      .overlay(alignment: .topLeading) {
        GradientScrollProbe(position: position).frame(width: 1, height: 1).allowsHitTesting(false)
      }
      .onPreferenceChange(GradientThreadLayoutKey.self) { layout in
        let layout = layout.normalized(order: entries.map(\.id))
        if needsFLIP && !previousLayout.rows.isEmpty {
          let scrollDelta = position.projectedTop(for: layout, viewport: viewport.size.height) - position.top
          var nextOffsets: [Int: CGFloat] = [:]
          for entry in entries {
            if let before = previousLayout.rows[entry.id], let after = layout.rows[entry.id] {
              nextOffsets[entry.id] = (position.presentationOffsets[entry.id] ?? 0)
                + before.minY - after.minY + scrollDelta
            }
          }
          // A new suffix travels with its preceding group, leaving a full-sized
          // reserved slot throughout its own blur/scale entrance.
          let precedingShift = entries.reversed().compactMap { nextOffsets[$0.id] }.first ?? 0
          for entry in entries where nextOffsets[entry.id] == nil { nextOffsets[entry.id] = precedingShift }
          var transaction = Transaction(); transaction.disablesAnimations = true
          withTransaction(transaction) { flipOffsets = reduceMotion ? [:] : nextOffsets }
          DispatchQueue.main.async {
            withAnimation(reduceMotion ? nil : GradientChatStyle.spring) { flipOffsets = [:] }
          }
        }
        previousLayout = layout
        needsFLIP = false
        if abs(threadHeight - layout.height) > 0.5 { threadHeight = layout.height }
        // AppKit's document size follows SwiftUI's preference pass.
        DispatchQueue.main.async { position.update(layout) }
      }
      .onAppear { _ = snapshot.replace(with: entries.map(\.id)) }
      .onDisappear { position.saveViewport() }
      .onChange(of: focusReturnID) { _, id in
        if let id { DispatchQueue.main.async { focusedEntryID = id } }
      }
      .onChange(of: entries) { _, next in
        let ids = next.map(\.id)
        position.willReplace(nextIDs: ids)
        needsFLIP = true
        arrivals.formUnion(snapshot.replace(with: ids))
        arrivals.formIntersection(ids)
      }
      .accessibilityIdentifier("gradient-chat-" + identity)
    }
  }
}

private struct BubbleContextMenu: ViewModifier {
  let items: [ChatBubbleMenuItem]
  func body(content: Content) -> some View {
    if items.isEmpty {
      content
    } else {
      content.contextMenu { ForEach(items) { item in Button(item.title) { item.run() } } }
    }
  }
}

private struct GradientChatExit: AnimatableModifier {
  var progress: CGFloat
  var animatableData: CGFloat { get { progress } set { progress = newValue } }
  func body(content: Content) -> some View {
    // Exit retraces the entrance direction without the old 1.12 scale-up / 24px blur.
    content.opacity(progress).scaleEffect(0.97 + 0.03 * progress)
      .blur(radius: 4 * (1 - progress))
  }
}

private struct GradientChatRow<Metadata: View, Actions: View, Footer: View>: View {
  let entry: Entry
  let mine: Bool
  let showsMetadata: Bool
  let unread: Bool
  let width: CGFloat
  let threadHeight: CGFloat
  let space: Namespace.ID
  let arriving: Bool
  let reduceMotion: Bool
  let sharedNamespace: Namespace.ID?
  let sharedID: String?
  let sharedSource: Bool
  let hasFooter: Bool
  let menuItems: [ChatBubbleMenuItem]
  let metadata: Metadata
  let actions: Actions
  let footer: Footer
  let open: (() -> Void)?
  @State private var visible = false

  var body: some View {
    HStack(spacing: 0) {
      if mine { Spacer(minLength: 0) }
      VStack(alignment: mine ? .trailing : .leading, spacing: 4) {
        if showsMetadata {
          HStack(alignment: .center, spacing: 4) {
            if mine { Spacer(minLength: 0) }
            if let open {
              Button(action: open) { metadata }.buttonStyle(.plain)
                .accessibilityLabel("标记发言已读")
            } else { metadata }
            if !mine { Spacer(minLength: 0) }
            actions
          }.frame(width: max(168, width))
        }
        GradientChatBody(text: entry.body, width: width - 2 * GradientChatStyle.horizontalPadding,
          mine: mine, selectable: open == nil,
          revealWords: arriving && !mine && entry.body.count > 80 && !reduceMotion)
          .padding(.horizontal, GradientChatStyle.horizontalPadding)
          .padding(.vertical, GradientChatStyle.verticalPadding)
          .frame(width: width, alignment: .leading)
          .modifier(BubbleContextMenu(items: menuItems))
          .overlay(alignment: .topLeading) {
            if !showsMetadata {
              // Always-visible compact action in the outer gutter beside the bubble. Placed via
              // .overlay, it adds ZERO layout height/width to the row and never covers body text.
              actions
                .frame(width: 20, height: 20)
                .scaleEffect(0.85)
                .background(Circle().fill(Color(nsColor: PanelPalette.surface)))
                .overlay(Circle().strokeBorder(Color(nsColor: PanelPalette.hairline), lineWidth: 0.75)
                  .allowsHitTesting(false))
                .offset(x: width + 2, y: 4)
            }
          }
          .background(GeometryReader { geometry in
            GradientChatPaint(mine: mine, tintHex: entry.color,
              top: geometry.frame(in: .named(space)).minY, threadHeight: threadHeight,
              arrival: !arriving || visible ? 1 : 0, reduceMotion: reduceMotion)
          })
          .overlay(RoundedRectangle(cornerRadius: GradientChatStyle.radius, style: .continuous)
            .strokeBorder(Color(nsColor: PanelPalette.hairline)))
          .overlay(alignment: .topTrailing) {
            if unread {
              Circle().fill(Color(nsColor: PanelPalette.accentText)).frame(width: 6, height: 6)
                .offset(x: 1, y: -1).accessibilityLabel("未读").allowsHitTesting(false)
            }
          }
          .modifier(GradientOpenMessage(open: open))
          .modifier(DiscussionSharedGeometry(id: sharedID, namespace: sharedNamespace,
                                             source: sharedSource))
          .modifier(GradientChatOpening(progress: !arriving || visible ? 1 : 0,
            enabled: arriving && !mine && entry.body.count > 80 && !reduceMotion))
        if hasFooter {
          footer.frame(maxWidth: max(168, width), alignment: mine ? .trailing : .leading)
        }
      }.frame(width: max(168, width), alignment: mine ? .trailing : .leading)
      .modifier(GradientChatEntrance(progress: !arriving || visible ? 1 : 0,
                                     reduceMotion: reduceMotion))
      .accessibilityElement(children: .contain)
      .accessibilityIdentifier("gradient-message-\(entry.id)")
      .accessibilityAction(named: "拷贝消息") { NSPasteboard.general.clearContents(); NSPasteboard.general.setString(entry.body, forType: .string) }
      .onAppear {
        guard arriving else { visible = true; return }
        let animation = !mine && entry.body.count > 80
          ? Animation.timingCurve(0.22, 1, 0.36, 1, duration: 0.36) : GradientChatStyle.entrance
        withAnimation(reduceMotion ? .easeOut(duration: 0.15) : animation) { visible = true }
      }
      if !mine { Spacer(minLength: 0) }
    }
  }
}

private struct GradientOpenMessage: ViewModifier {
  let open: (() -> Void)?
  @ViewBuilder func body(content: Content) -> some View {
    if let open {
      Button(action: open) { content.contentShape(Rectangle()) }
        .buttonStyle(.plain).accessibilityLabel("标记已读")
    } else { content }
  }
}

private struct GradientChatOpening: AnimatableModifier {
  var progress: CGFloat
  let enabled: Bool
  var animatableData: CGFloat { get { progress } set { progress = newValue } }
  @ViewBuilder func body(content: Content) -> some View {
    if enabled {
      content.mask(alignment: .topLeading) {
        Rectangle().scaleEffect(x: max(0.16, progress), y: max(0.10, progress), anchor: .topLeading)
      }
    } else { content }
  }
}

private struct GradientChatEntrance: AnimatableModifier {
  var progress: CGFloat
  let reduceMotion: Bool
  var animatableData: CGFloat { get { progress } set { progress = newValue } }
  func body(content: Content) -> some View {
      content.opacity(min(1, progress / 0.55))
      .offset(y: reduceMotion ? 0 : -8 * (1 - progress))
      .scaleEffect(reduceMotion ? 1 : 0.97 + 0.03 * progress, anchor: .topLeading)
      .blur(radius: reduceMotion ? 0 : 8 * (1 - progress))
  }
}

/// Tail-free continuous-radius pastel-inspired bubbles translated to dark graphite.
private struct GradientChatPaint: View, Animatable {
  let mine: Bool
  var tintHex: String
  var top: CGFloat
  var threadHeight: CGFloat
  var arrival: CGFloat
  let reduceMotion: Bool
  var animatableData: AnimatablePair<CGFloat, AnimatablePair<CGFloat, CGFloat>> {
    get { .init(top, .init(threadHeight, arrival)) }
    set { top = newValue.first; threadHeight = newValue.second.first; arrival = newValue.second.second }
  }
  var body: some View {
    RoundedRectangle(cornerRadius: GradientChatStyle.radius, style: .continuous)
      .fill(Color(nsColor: mine ? GradientChatStyle.mineFill : GradientChatStyle.theirsFill(memberHex: tintHex)))
  }
}

/// Native typography lays out the complete text at its final measure. During a
/// long remote arrival, cropped glyph fragments animate over that immutable
/// layout; the original selectable NSTextView remains the interaction surface.
private struct GradientChatBody: View {
  let text: String
  let width: CGFloat
  let mine: Bool
  let selectable: Bool
  let revealWords: Bool
  @State private var artwork: GradientWordArtwork?
  @State private var started = Date()
  @State private var finished = false
  var body: some View {
    SharedBody(text, font: GradientChatStyle.font,
      color: GradientChatStyle.bodyText,
      selectable: selectable, highlightMentions: true)
      .frame(width: width, alignment: .leading)
      .opacity(revealWords && !finished ? 0 : 1)
      .overlay(alignment: .topLeading) {
        if revealWords && !finished, let artwork {
          TimelineView(.animation(minimumInterval: 1 / 60)) { timeline in
            let elapsed = timeline.date.timeIntervalSince(started)
            Canvas { context, _ in
              for (index, rects) in artwork.fragments.enumerated() {
                let raw = min(1, max(0, (elapsed - 0.16 - Double(index) * 0.014) / 0.32))
                let progress = 1 - pow(1 - raw, 3)
                for rect in rects {
                  context.drawLayer { layer in
                    layer.opacity = progress
                    layer.addFilter(.blur(radius: 8 * (1 - progress)))
                    layer.translateBy(x: 0, y: 6 * (1 - progress))
                    layer.clip(to: Path(rect))
                    layer.draw(artwork.image, at: .zero, anchor: .topLeading)
                  }
                }
              }
            }
          }.allowsHitTesting(false).accessibilityHidden(true)
        }
      }
      .task(id: revealWords) {
        guard revealWords else { finished = true; return }
        artwork = GradientWordArtwork(text: text, width: width)
        started = Date()
        let duration = 0.16 + Double(max(0, (artwork?.fragments.count ?? 1) - 1)) * 0.014 + 0.32
        try? await Task.sleep(nanoseconds: UInt64(duration * 1_000_000_000))
        if !Task.isCancelled { finished = true; artwork = nil }
      }
  }
}

private final class GradientWordArtwork {
  let image: Image
  let fragments: [[CGRect]]
  init(text: String, width: CGFloat) {
    let layout = NativeTypography.layout(text, font: GradientChatStyle.font,
      color: GradientChatStyle.bodyText, width: width, mentionColor: PanelPalette.accentText)
    let bitmap = NSImage(size: CGSize(width: width, height: max(1, layout.size.height)))
    bitmap.lockFocusFlipped(true)
    layout.draw(at: .zero)
    bitmap.unlockFocus()
    image = Image(nsImage: bitmap)
    let source = text as NSString
    var ranges: [NSRange] = []
    source.enumerateSubstrings(in: NSRange(location: 0, length: source.length), options: .byWords) {
      _, _, enclosing, _ in ranges.append(enclosing)
    }
    // Include leading punctuation/whitespace and all separators in the next word.
    var start = 0
    var fragments: [[CGRect]] = []
    for (index, range) in ranges.enumerated() {
      let end = index == ranges.count - 1 ? source.length : NSMaxRange(range)
      let full = NSRange(location: start, length: max(0, end - start))
      fragments.append(layout.rects(forCharacterRange: full))
      start = end
    }
    if fragments.isEmpty { fragments = [layout.rects(forCharacterRange: NSRange(location: 0, length: source.length))] }
    self.fragments = fragments
  }
}
