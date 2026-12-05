import AppKit
import SwiftUI

/// The same comment or chat bubble can travel between a room list and its detail.
struct DiscussionSharedGeometry: ViewModifier {
  let id: String?
  let namespace: Namespace.ID?
  let source: Bool

  @ViewBuilder func body(content: Content) -> some View {
    if let id, let namespace {
      content.matchedGeometryEffect(id: id, in: namespace, isSource: source)
    } else {
      content
    }
  }
}

private struct DiscussionListLayout: Equatable {
  var height: CGFloat = 0
  var rows: [Int: CGRect] = [:]
}
private struct DiscussionListLayoutKey: PreferenceKey {
  static var defaultValue = DiscussionListLayout()
  static func reduce(value: inout DiscussionListLayout, nextValue: () -> DiscussionListLayout) {
    let next = nextValue()
    value.height = max(value.height, next.height)
    value.rows.merge(next.rows) { _, new in new }
  }
}

final class DiscussionViewportStore {
  var viewport: (id: Int?, inset: CGFloat, top: CGFloat, bottom: Bool)?
}
final class DiscussionViewportRegistry {
  private var stores: [String: DiscussionViewportStore] = [:]
  func store(for key: String) -> DiscussionViewportStore {
    if let stored = stores[key] { return stored }
    let stored = DiscussionViewportStore(); stores[key] = stored; return stored
  }
}

/// Keeps the first visible row at the same pixel offset. Reply threads can also
/// follow the bottom while the reader remains there.
private final class DiscussionListPosition {
  weak var scrollView: NSScrollView?
  private var boundsObserver: NSObjectProtocol?
  private var frameObserver: NSObjectProtocol?
  private(set) var top: CGFloat = 0
  private(set) var anchorID: Int?
  private(set) var pinned = false
  var presentationOffsets: [Int: CGFloat] = [:]
  private var pending: (id: Int?, inset: CGFloat, bottom: Bool, fallbackTop: CGFloat)?
  private var layout = DiscussionListLayout()
  private let followBottom: Bool
  private let store: DiscussionViewportStore?

  init(followBottom: Bool, store: DiscussionViewportStore?) {
    self.followBottom = followBottom
    self.store = store
    if let saved = store?.viewport {
      top = saved.top
      pinned = saved.bottom
      // The top of an index stays at the top even if newer comments arrived while it was closed.
      if saved.bottom || saved.top > 1 {
        pending = (saved.id, saved.inset, saved.bottom, saved.top)
      }
    }
  }
  deinit {
    if let boundsObserver { NotificationCenter.default.removeObserver(boundsObserver) }
    if let frameObserver { NotificationCenter.default.removeObserver(frameObserver) }
  }
  func attach(_ scroll: NSScrollView) {
    guard scrollView !== scroll else { return }
    if let boundsObserver { NotificationCenter.default.removeObserver(boundsObserver) }
    if let frameObserver { NotificationCenter.default.removeObserver(frameObserver) }
    scrollView = scroll
    scroll.contentView.postsBoundsChangedNotifications = true
    boundsObserver = NotificationCenter.default.addObserver(
      forName: NSView.boundsDidChangeNotification, object: scroll.contentView, queue: .main
    ) { [weak self] _ in self?.sample() }
    if let document = scroll.documentView {
      document.postsFrameChangedNotifications = true
      frameObserver = NotificationCenter.default.addObserver(
        forName: NSView.frameDidChangeNotification, object: document, queue: .main
      ) { [weak self] _ in self?.restore() }
    }
    restore()
    sample()
  }
  private func sample() {
    guard pending == nil, let scroll = scrollView, let document = scroll.documentView else { return }
    let visible = scroll.contentView.bounds
    let maximum = max(0, document.bounds.height - visible.height)
    top = document.isFlipped ? visible.minY : maximum - visible.minY
    pinned = followBottom && maximum - top < 24
    anchorID = layout.rows.sorted { $0.value.minY < $1.value.minY }
      .first { $0.value.maxY > top + 1 }?.key
    if let anchorID, let row = layout.rows[anchorID] {
      store?.viewport = (anchorID, top - row.minY, top, pinned)
    } else if pinned {
      store?.viewport = (nil, 0, top, true)
    }
  }
  func willReplace() {
    sample()
    let id = !followBottom && top <= 1 ? nil : anchorID
    let row = id.flatMap { layout.rows[$0] }
    pending = (id, top - (row?.minY ?? top), pinned, max(0, top))
  }
  func update(_ next: DiscussionListLayout) {
    layout = next
    restore()
  }
  func projectedTop(for next: DiscussionListLayout, viewport: CGFloat) -> CGFloat {
    guard let pending else { return top }
    let maximum = max(0, next.height - viewport)
    if pending.bottom { return maximum }
    return min(maximum, max(0, pending.id.flatMap { next.rows[$0]?.minY }
      .map { $0 + pending.inset } ?? pending.fallbackTop))
  }
  private func restore() {
    guard let pending, let scroll = scrollView, let document = scroll.documentView,
          abs(document.bounds.height - layout.height) < 1,
          scroll.contentView.bounds.height > 0 else { return }
    let maximum = max(0, document.bounds.height - scroll.contentView.bounds.height)
    let requested = pending.bottom ? maximum : pending.id.flatMap { layout.rows[$0]?.minY }
      .map { $0 + pending.inset } ?? pending.fallbackTop
    let target = min(maximum, max(0, requested))
    self.pending = nil
    scroll.contentView.scroll(to: CGPoint(x: scroll.contentView.bounds.minX,
                                          y: document.isFlipped ? target : maximum - target))
    scroll.reflectScrolledClipView(scroll.contentView)
    sample()
  }
}

private struct DiscussionRowDisplacement: GeometryEffect {
  var offset: CGFloat
  let id: Int
  let position: DiscussionListPosition
  var animatableData: CGFloat { get { offset } set { offset = newValue } }
  func effectValue(size: CGSize) -> ProjectionTransform {
    position.presentationOffsets[id] = offset
    return ProjectionTransform(CGAffineTransform(translationX: 0, y: offset))
  }
}

private struct DiscussionScrollProbe: NSViewRepresentable {
  let position: DiscussionListPosition
  final class Probe: NSView {
    var position: DiscussionListPosition?
    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      DispatchQueue.main.async { [weak self] in self?.connect() }
    }
    func connect() {
      if let scroll = enclosingScrollView { position?.attach(scroll); return }
      let point = convert(CGPoint(x: bounds.midX, y: bounds.midY), to: nil)
      func find(in view: NSView) -> NSScrollView? {
        if let scroll = view as? NSScrollView,
           scroll.bounds.contains(scroll.convert(point, from: nil)) { return scroll }
        return view.subviews.lazy.compactMap { find(in: $0) }.first
      }
      var parent = superview
      while let view = parent {
        if let scroll = find(in: view) { position?.attach(scroll); return }
        parent = view.superview
      }
    }
  }
  func makeNSView(context: Context) -> Probe {
    let view = Probe()
    view.position = position
    return view
  }
  func updateNSView(_ view: Probe, context: Context) {
    view.position = position
    DispatchQueue.main.async { [weak view] in view?.connect() }
  }
}

/// The room's comment index, activity feed and comment replies use the same
/// native viewport anchoring. All row frames are measured so a reorder can keep
/// the exact visible item in place, including when an earlier item moves away.
struct DiscussionList<Row: View, Placeholder: View, Tail: View>: View {
  let entries: [Entry]
  let followsBottom: Bool
  let row: (Entry) -> Row
  let empty: () -> Placeholder
  let tail: () -> Tail
  let viewportStore: DiscussionViewportStore?
  @State private var position: DiscussionListPosition
  @State private var previousLayout = DiscussionListLayout()
  @State private var incoming = Set<Int>()
  @State private var rowOffsets: [Int: CGFloat] = [:]
  @State private var observedEntries: [Entry]
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @Namespace private var space

  init(entries: [Entry], followsBottom: Bool = false,
       @ViewBuilder row: @escaping (Entry) -> Row,
       @ViewBuilder empty: @escaping () -> Placeholder,
       @ViewBuilder tail: @escaping () -> Tail,
       viewportStore: DiscussionViewportStore? = nil) {
    self.entries = entries
    self.followsBottom = followsBottom
    self.row = row
    self.empty = empty
    self.tail = tail
    self.viewportStore = viewportStore
    _position = State(initialValue: DiscussionListPosition(followBottom: followsBottom, store: viewportStore))
    _observedEntries = State(initialValue: entries)
  }
  var body: some View {
    ScrollView {
        VStack(alignment: .leading, spacing: 0) {
          if entries.isEmpty { empty() }
          ForEach(Array(entries.enumerated()), id: \.element.id) { index, entry in
            let hidden = incoming.contains(entry.id)
            row(entry).id(entry.id)
              .opacity(hidden ? 0 : 1)
              .offset(y: !reduceMotion && hidden ? 8 : 0)
              .animation(reduceMotion ? .easeOut(duration: 0.15) : .timingCurve(0.22, 1, 0.36, 1, duration: 0.22).delay(Double(min(index, 7)) * TogetherMotion.shared.stagger(.navigation)), value: hidden)
              .background(GeometryReader { geometry in
                Color.clear.preference(key: DiscussionListLayoutKey.self,
                  value: DiscussionListLayout(rows: [entry.id: geometry.frame(in: .named(space))]))
              })
              .modifier(DiscussionRowDisplacement(offset: rowOffsets[entry.id] ?? 0,
                                                  id: entry.id, position: position))
          }
          tail()
        }
        .background(GeometryReader { geometry in
          Color.clear.preference(key: DiscussionListLayoutKey.self,
            value: DiscussionListLayout(height: geometry.size.height))
        })
        .background(alignment: .topLeading) {
          DiscussionScrollProbe(position: position).frame(width: 1, height: 1).allowsHitTesting(false)
        }
        .coordinateSpace(name: space)
    }
      .onPreferenceChange(DiscussionListLayoutKey.self) { next in
        let changed = observedEntries != entries
        if changed {
          position.willReplace()
          let old = Set(observedEntries.map(\.id))
          if !previousLayout.rows.isEmpty && !old.isEmpty {
            let added = Set(entries.map(\.id)).subtracting(old)
            if !added.isEmpty {
              incoming.formUnion(added)
              DispatchQueue.main.async {
                withAnimation(.easeOut(duration: reduceMotion ? 0.15 : 0.20)) { incoming.subtract(added) }
              }
            }
          }
          observedEntries = entries
        }
        if changed && !previousLayout.rows.isEmpty {
          let delta = position.projectedTop(for: next, viewport: position.scrollView?.contentView.bounds.height ?? 0)
            - position.top
          var offsets: [Int: CGFloat] = [:]
          for entry in entries {
            if let before = previousLayout.rows[entry.id], let after = next.rows[entry.id] {
              offsets[entry.id] = (position.presentationOffsets[entry.id] ?? 0)
                + before.minY - after.minY + delta
            }
          }
          var transaction = Transaction(); transaction.disablesAnimations = true
          withTransaction(transaction) { rowOffsets = reduceMotion ? [:] : offsets }
          DispatchQueue.main.async {
            withAnimation(reduceMotion ? nil : .timingCurve(0.22, 1, 0.36, 1, duration: 0.3)) {
              rowOffsets = [:]
            }
          }
        }
        previousLayout = next
        position.update(next)
      }
  }
}
