import AppKit
import SwiftUI

struct ReactionFailure: Identifiable, Equatable {
  let id: String, target: Int?, emoji: String
  var message: String
}

enum RoomStatusTone: Equatable { case mint, accent, quiet, warning }

struct RoomStatusPresentation: Equatable {
  let label: String, compactLabel: String, icon: String
  let tone: RoomStatusTone
  let isSpectatorBadge: Bool, showsFollowMenu: Bool, showsIssuePopover: Bool

  static func make(spectator: Bool, leaving: Bool, fullWait: Bool, pause: String,
                   status: String, error: String, syncStage: String,
                   following: Bool, sharing: Bool = false) -> RoomStatusPresentation {
    let issue = [pause, status, error, syncStage].first(where: { !$0.isEmpty }) ?? ""
    if spectator {
      // A status badge is state, not an action (ui-ux-pro-max Compact Label Semantics).
      return .init(label: "仅聊天 · 文档不同", compactLabel: "仅聊天",
                   icon: "bubble.left.and.bubble.right", tone: .mint,
                   isSpectatorBadge: true, showsFollowMenu: false, showsIssuePopover: false)
    }
    if !issue.isEmpty || (leaving && !fullWait) {
      let label = !pause.isEmpty ? "同步暂停"
        : (!syncStage.isEmpty && issue == syncStage ? "正在同步"
          : (!leaving ? "连接提示" : "正在离开"))
      return .init(label: label, compactLabel: label, icon: "exclamationmark.circle",
                   tone: .warning, isSpectatorBadge: false, showsFollowMenu: false,
                   showsIssuePopover: true)
    }
    return .init(label: following ? "跟随中" : (sharing ? "分享中" : "跟随"),
                 compactLabel: following ? "跟随中" : (sharing ? "分享中" : "跟随"),
                 icon: following ? "viewfinder" : (sharing ? "paperplane" : "scope"),
                 tone: following || sharing ? .mint : .accent, isSpectatorBadge: false,
                 showsFollowMenu: true, showsIssuePopover: false)
  }
}

private final class MenuActionBox: NSObject {
  var run: () -> Void
  init(_ run: @escaping () -> Void) { self.run = run }
  @objc func invoke() { run() }
}
private final class RetainedMenu: NSMenu { var boxes: [AnyObject] = [] }

/// Native NSMenu anchored to its trigger: keyboard/Esc come free and the control stays an AXButton.
private struct FollowMenuButton: NSViewRepresentable {
  let title: String, symbol: String, color: NSColor, enabled: Bool
  let accessibilityTitle: String, helpText: String
  let makeMenu: () -> NSMenu

  final class Trigger: NSButton {
    var onMenu: (() -> Void)?
    override func mouseDown(with event: NSEvent) {
      guard isEnabled else { return }
      isHighlighted = true
      onMenu?()
      isHighlighted = false
    }
  }

  func makeCoordinator() -> MenuActionBox { MenuActionBox {} }

  private func popMenu(from button: Trigger) {
    guard button.isEnabled else { return }
    let menu = makeMenu()
    button.isHighlighted = true
    menu.popUp(positioning: nil,
               at: NSPoint(x: button.bounds.maxX - menu.size.width, y: button.bounds.maxY + 4),
               in: button)
    button.isHighlighted = false
  }

  func makeNSView(context: Context) -> Trigger {
    let button = Trigger(frame: CGRect(x: 0, y: 0, width: 76, height: 28))
    button.isBordered = false
    button.setButtonType(.momentaryPushIn)
    button.font = .systemFont(ofSize: 11, weight: .medium)
    button.alignment = .center
    button.imagePosition = .imageLeading
    button.imageScaling = .scaleProportionallyDown
    button.wantsLayer = true
    button.layer?.cornerRadius = PanelGeometry.control
    button.layer?.cornerCurve = .continuous
    button.target = context.coordinator
    button.action = #selector(MenuActionBox.invoke)
    context.coordinator.run = { [weak button] in
      guard let button else { return }
      self.popMenu(from: button)
    }
    button.onMenu = { context.coordinator.invoke() }
    return button
  }

  func updateNSView(_ button: Trigger, context: Context) {
    context.coordinator.run = { [weak button] in
      guard let button else { return }
      self.popMenu(from: button)
    }
    button.title = title
    button.isEnabled = enabled
    button.contentTintColor = color
    button.toolTip = helpText
    button.image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)
    button.setAccessibilityLabel(accessibilityTitle)
    button.setAccessibilityHelp(helpText)
    if button.superview != nil {
      button.setContentCompressionResistancePriority(.required, for: .horizontal)
      button.setContentHuggingPriority(.required, for: .horizontal)
    }
  }
}

struct RoomStatusButton: View {
  @ObservedObject var model: Bridge
  @ObservedObject private var follow: ViewFollow
  @Environment(\.panelSize) private var room
  @State private var details = false

  init(model: Bridge) {
    self.model = model
    _follow = ObservedObject(wrappedValue: model.viewFollowController)
  }

  private var issue: String {
    [model.pause, model.status, model.error, model.syncStage].first(where: { !$0.isEmpty }) ?? ""
  }
  private func toneColor(_ tone: RoomStatusTone) -> NSColor {
    switch tone {
    case .mint, .accent: return PanelPalette.accentText
    case .quiet: return PanelPalette.secondary
    case .warning: return PanelPalette.coralInk
    }
  }
  private var followHelp: String {
    var parts = [model.alignment]
    if !follow.lastStatus.isEmpty { parts.append(follow.lastStatus) }
    parts.append("菜单含自动识别对齐、跟随在线成员、退出跟随和手动框选")
    return parts.joined(separator: "。")
  }

  var body: some View {
    let state = RoomStatusPresentation.make(
      spectator: model.spectator, leaving: model.leaving, fullWait: WaitStyle.full,
      pause: model.pause, status: model.status, error: model.error, syncStage: model.syncStage,
      following: follow.followingMemberID != nil, sharing: follow.localShareActive)
    if state.isSpectatorBadge {
      let compact = room.width < 370
      HStack(spacing: 5) {
        Image(systemName: state.icon).font(.system(size: 11, weight: .medium))
        Text(compact ? state.compactLabel : state.label).font(.caption).lineLimit(1).fixedSize()
      }
      .foregroundStyle(Color(nsColor: PanelPalette.ink))
      .padding(.horizontal, 8).frame(width: compact ? 80 : 122, height: 28)
      .background(Capsule().fill(Color(nsColor: PanelPalette.accentFill)))
      .overlay(Capsule().strokeBorder(Color(nsColor: PanelPalette.hairline), lineWidth: 1))
      .help("仅聊天 · 文档不同：未下载或写入对方图层，聊天与回应照常")
      .accessibilityElement(children: .ignore)
      .accessibilityLabel("仅聊天 · 文档不同")
      .accessibilityHint("未下载或写入对方图层，聊天与回应照常")
    } else if state.showsFollowMenu {
      FollowMenuButton(
        title: state.label, symbol: state.icon, color: toneColor(state.tone),
        enabled: !model.leaving,
        accessibilityTitle: follow.followingMemberID != nil ? "跟随中，打开跟随菜单"
          : (follow.localShareActive ? "正在分享视角，打开菜单" : "对齐画布"),
        helpText: followHelp, makeMenu: buildFollowMenu)
        .frame(width: 76, height: 28, alignment: .trailing)
        .accessibilityValue(follow.followingMemberID != nil ? "跟随中" : "")
        .accessibilityHint(followHelp)
    } else {
      Button { details.toggle() } label: {
        Label(state.label, systemImage: state.icon)
          .font(.caption).lineLimit(1)
          .frame(width: 76, height: 28, alignment: .trailing).contentShape(Rectangle())
      }.buttonStyle(.plain)
        .foregroundStyle(Color(nsColor: toneColor(state.tone)))
        .help(issue)
        .accessibilityHint(issue)
        .popover(isPresented: $details) {
          BoundedPopover(width: 248) {
            VStack(alignment: .leading, spacing: 8) {
              Text(issue).font(.callout).fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
              if !model.pause.isEmpty {
                Button {
                  model.restoring = true; model.send(["op": "resume"])
                } label: {
                  PendingGlyph(active: model.restoring) { Text("检查并恢复").lineLimit(1) }
                }.disabled(model.restoring || model.roomClosed)
              }
            }
          }.padding(12).modifier(PopoverEntrance(anchor: .topTrailing)).preferredColorScheme(.light)
        }
        .onChange(of: issue) { _, text in if text.isEmpty { details = false } }
    }
  }

  private func buildFollowMenu() -> NSMenu {
    let menu = RetainedMenu()
    menu.autoenablesItems = false
    @discardableResult
    func item(_ title: String, enabled: Bool = true, action: @escaping () -> Void) -> NSMenuItem {
      let box = MenuActionBox(action)
      menu.boxes.append(box)
      let entry = NSMenuItem(title: title, action: #selector(MenuActionBox.invoke), keyEquivalent: "")
      entry.target = box
      entry.isEnabled = enabled
      menu.addItem(entry)
      return entry
    }
    if !follow.lastStatus.isEmpty {
      let note = item(String(follow.lastStatus.prefix(30)), enabled: false) {}
      note.toolTip = follow.lastStatus
    }
    item("自动识别对齐", enabled: model.connected && !model.spectator && model.overlay.available) {
      model.autoAlignCanvas()
    }
    item("对齐并分享视角", enabled: model.connected && !model.spectator && model.overlay.available) {
      model.autoAlignAndShareView()
    }
    if follow.localShareActive {
      item("正在分享本端视角", enabled: false) {}
    }
    item("停止分享视角", enabled: follow.localShareActive) { model.stopFollowing() }
    menu.addItem(.separator())
    let candidates = model.followCandidates
    if candidates.isEmpty {
      item("暂无可跟随成员", enabled: false) {}
    } else {
      for person in candidates {
        let entry = item("跟随 \(person.name)") { model.followMember(person.id) }
        entry.state = follow.followingMemberID == person.id ? .on : .off
        entry.toolTip = person.name
      }
    }
    item("退出跟随", enabled: follow.followingMemberID != nil) { model.stopFollowing() }
    menu.addItem(.separator())
    item("手动框选对齐画布…", enabled: model.overlay.available) { model.manualCalibrateCanvas() }
    return menu
  }
}

struct FollowStatusLine: View {
  @ObservedObject private var follow: ViewFollow
  private let model: Bridge
  @Environment(\.accessibilityReduceMotion) private var reduceMotion

  init(model: Bridge) {
    self.model = model
    _follow = ObservedObject(wrappedValue: model.viewFollowController)
  }

  var body: some View {
    let visible = follow.followingMemberID != nil || follow.localShareActive || !follow.lastStatus.isEmpty
    if visible {
      HStack(spacing: 8) {
        let fallback = follow.localShareActive ? "正在分享本端视角" : "正在跟随成员视角"
        Text(follow.lastStatus.isEmpty ? fallback : follow.lastStatus)
          .font(.caption).lineLimit(1).foregroundStyle(Color(nsColor: PanelPalette.secondary))
          .help(follow.lastStatus).accessibilityLabel(follow.lastStatus)
        Spacer(minLength: 4)
        if follow.followingMemberID != nil {
          Button("退出跟随") { model.stopFollowing() }
            .buttonStyle(QuietPressStyle()).font(.caption).lineLimit(1).fixedSize()
            .foregroundStyle(Color(nsColor: PanelPalette.accentText))
            .accessibilityLabel("退出跟随成员视角")
        } else if follow.localShareActive {
          Button("停止分享") { model.stopFollowing() }
            .buttonStyle(QuietPressStyle()).font(.caption).lineLimit(1).fixedSize()
            .foregroundStyle(Color(nsColor: PanelPalette.accentText))
            .accessibilityLabel("停止分享本端视角")
        }
      }
      .padding(.top, 2).frame(maxWidth: .infinity, alignment: .leading)
      .transition(.opacity)
      .animation(.easeOut(duration: reduceMotion ? 0.15 : 0.2), value: visible)
    }
  }
}

/// ref-3 quiet presence line: rendered ONLY for live actionActive peers; nil leaves zero height in the tree.
struct ActivityPromptLine: View {
  let prompt: Bridge.RoomActivityPrompt?
  var body: some View {
    if let prompt {
      HStack(spacing: 8) {
        Avatar(name: prompt.name, color: prompt.color, size: 16, halo: true)
        Text(prompt.text)
          .font(.system(size: 12)).lineLimit(1)
          .foregroundStyle(Color(nsColor: PanelPalette.secondary))
        Spacer(minLength: 0)
      }
      .padding(.horizontal, 16).padding(.vertical, 2)
      .frame(maxWidth: .infinity, alignment: .leading)
      .accessibilityElement(children: .combine)
      .transition(.opacity)
    }
  }
}

struct ReplyNotice: Identifiable, Equatable {
  let id: Int, root: Int, author: String, color: String, body: String
  let time: Double
  var read: Bool
  var dismissed = false
}

struct RoomReplies {
  private var newest: Int?
  private(set) var history: [ReplyNotice] = []
  var unread: Int { history.filter { !$0.read }.count }
  var cards: [ReplyNotice] { history.filter { !$0.read && !$0.dismissed } }
  func needsSnapshot(_ entries: [Entry]) -> Bool {
    newest == nil || (entries.last?.id ?? 0) > (newest ?? 0)
  }
  mutating func receive(_ entries: [Entry], me: String, visibleRoot: Int?) -> [ReplyNotice] {
    let prior = newest
    newest = max(newest ?? 0, entries.last?.id ?? 0)
    guard let prior else { return [] }
    let mine = Set(entries.filter { $0.authorID == me && ($0.kind == "comment" || $0.kind == "chat") }.map(\.id))
    let added = entries.compactMap { entry -> ReplyNotice? in
      guard entry.id > prior, entry.kind == "reply", entry.authorID != me,
            let root = entry.rootID ?? entry.target, mine.contains(root) else { return nil }
      return ReplyNotice(id: entry.id, root: root, author: entry.name, color: entry.color,
                         body: entry.body, time: entry.time, read: root == visibleRoot)
    }
    history.insert(contentsOf: added.reversed(), at: 0)
    return added.filter { !$0.read }
  }
  func hasUnread(root: Int) -> Bool { history.contains { $0.root == root && !$0.read } }
  mutating func read(root: Int) {
    for index in history.indices where history[index].root == root { history[index].read = true }
  }
  mutating func dismiss(_ id: Int) {
    if let index = history.firstIndex(where: { $0.id == id }) { history[index].dismissed = true }
  }
}

struct InlineIssue: View {
  let message: String
  var lines = 1
  var retry: (() -> Void)?
  var retrying = false
  @State private var expanded = false
  var body: some View {
    HStack(alignment: .center, spacing: 8) {
      if !message.isEmpty {
        Image(systemName: "exclamationmark.circle").accessibilityHidden(true)
        Button {
          expanded.toggle()
        } label: {
          Text(message).lineLimit(lines).multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
        }.buttonStyle(.plain).accessibilityLabel(message).help(message)
          .popover(isPresented: $expanded) {
            BoundedPopover(width: 236) {
              Text(message).font(.callout).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true).padding(12)
            }
          }
        if let retry {
          Button("重试", action: retry).buttonStyle(.bordered).controlSize(.small)
            .foregroundStyle(Color(nsColor: PanelPalette.primary)).fixedSize().disabled(retrying)
        }
      } else { Spacer(minLength: 0) }
    }
    .frame(maxWidth: .infinity, alignment: .leading).frame(height: lines > 1 ? 36 : 20)
    .font(.caption).foregroundStyle(Color(nsColor: PanelPalette.coralInk))
    .accessibilityHidden(message.isEmpty)
    .onChange(of: message) { _, value in if value.isEmpty { expanded = false } }
  }
}

struct ReplyHistoryButton: View {
  @ObservedObject var model: Bridge
  @Environment(\.panelSize) private var room
  @State private var open = false
  var body: some View {
    Button {
      open.toggle()
    } label: {
      Image(systemName: "bell").overlay(alignment: .topTrailing) {
        if model.replyInbox.unread > 0 {
          Circle().fill(Color(nsColor: PanelPalette.accentText)).frame(width: 6, height: 6)
            .offset(x: 3, y: -2)
        }
      }.frame(width: 28, height: 28).contentShape(Rectangle())
    }
    .buttonStyle(.plain).accessibilityLabel("回复提醒，\(model.replyInbox.unread) 条未读").help("回复提醒")
    .popover(isPresented: $open) {
      VStack(alignment: .leading, spacing: 8) {
        Text("回复提醒").font(.headline)
        if model.replyInbox.history.isEmpty {
          Text("暂无回复提醒").font(.callout).foregroundStyle(Color(nsColor: PanelPalette.secondary))
        } else {
          ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
              ForEach(model.replyInbox.history) { item in
                Button {
                  open = false
                  model.openThread(item.root)
                } label: {
                  HStack(alignment: .top, spacing: 8) {
                    Avatar(name: item.author, color: item.color, size: 24)
                    VStack(alignment: .leading, spacing: 4) {
                      HStack { Text(item.author).lineLimit(1); Spacer(); Text(messageTime(item.time)).font(.caption).monospacedDigit() }
                      Text(item.body).font(.callout).lineLimit(2).foregroundStyle(Color(nsColor: PanelPalette.secondary))
                    }
                    if !item.read { Circle().fill(Color(nsColor: PanelPalette.accentText)).frame(width: 6, height: 6) }
                  }.frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 8).contentShape(Rectangle())
                }.buttonStyle(.plain)
                Divider()
              }
            }
          }.frame(height: min(CGFloat(model.replyInbox.history.count) * 66, 260, max(64, room.height - 176)))
        }
      }.padding(12).frame(width: min(268, max(100, room.width - 32)), alignment: .leading)
        .modifier(PopoverEntrance(anchor: .topTrailing)).preferredColorScheme(.light)
    }
  }
}

struct ReplyStack: View {
  @ObservedObject var model: Bridge
  @ObservedObject private var motion = TogetherMotion.shared
  let reduce: Bool
  @State private var expanded = false
  private enum NoticeControl: Hashable { case open(Int), close(Int) }
  @FocusState private var focus: NoticeControl?
  var body: some View {
    let cards = Array(model.replyInbox.cards.prefix(3))
    let spread = expanded || focus != nil
    let list = VStack(alignment: .trailing, spacing: spread ? 8 : 0) {
      ForEach(Array(cards.enumerated()), id: \.element.id) { index, item in
        VStack(alignment: .leading, spacing: 8) {
          HStack(spacing: 8) {
            Avatar(name: item.author, color: item.color, size: 24)
            Text(item.author).fontWeight(.semibold).lineLimit(1)
            Spacer(minLength: 4)
            Text(messageTime(item.time)).font(.caption).monospacedDigit().foregroundStyle(Color(nsColor: PanelPalette.muted))
            Button { model.replyInbox.dismiss(item.id) } label: {
              Image(systemName: "xmark").frame(width: 24, height: 24).contentShape(Rectangle())
            }.buttonStyle(.plain).accessibilityLabel("收起这条提醒").focused($focus, equals: .close(item.id))
          }
          Button { model.openThread(item.root) } label: {
            VStack(alignment: .leading, spacing: 4) {
              Text(item.body).lineLimit(3).multilineTextAlignment(.leading)
              Text("打开讨论").font(.caption).foregroundStyle(Color(nsColor: PanelPalette.accentText))
            }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
          }.buttonStyle(.plain).focused($focus, equals: .open(item.id))
        }
        .font(.callout).padding(12).frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 16, style: .continuous)
          .fill(Color(nsColor: PanelPalette.surface)))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous)
          .strokeBorder(Color(nsColor: PanelPalette.hairline)))
        .shadow(color: Color(red: 0.24, green: 0.20, blue: 0.14).opacity(index == 0 ? 0.12 : 0), radius: 12, x: 0, y: 4)
        .frame(height: spread || index == 0 ? nil : 12, alignment: .bottom)
        .clipped()
        .scaleEffect(spread || reduce ? 1 : 1 - 0.035 * CGFloat(index), anchor: .top)
        .allowsHitTesting(index == 0 || spread).accessibilityHidden(index > 0 && !spread)
        .transition(reduce ? .opacity : .asymmetric(
          insertion: .offset(y: -motion.offset(.notice)).combined(with: .scale(scale: motion.squash(.notice), anchor: .topTrailing)).combined(with: .opacity).animation(motion.animation(.notice, reduced: false)),
          removal: .offset(y: -motion.offset(.notice)).combined(with: .opacity).animation(motion.animation(.notice, reduced: false, exiting: true))))
      }
    }
    ViewThatFits(in: .vertical) {
      list.fixedSize(horizontal: false, vertical: true)
      ScrollView { list }
    }
    .modifier(LivePageEntrance(key: "reply-stack", kind: .notice))
    .frame(maxWidth: 320).onHover { expanded = $0 }
    .onExitCommand {
      switch focus {
      case .open(let id), .close(let id): model.replyInbox.dismiss(id)
      case nil: break
      }
    }
    .animation(reduce ? .easeOut(duration: 0.15) : .easeOut(duration: 0.20), value: spread)
    .onChange(of: cards.isEmpty) { _, empty in if empty { expanded = false; focus = nil } }
  }
}

struct InviteToast: View {
  let hovered: (Bool) -> Void
  var body: some View {
    HStack(spacing: 8) {
      Image(systemName: "checkmark").foregroundStyle(Color(nsColor: PanelPalette.accentText))
      Text("已复制房间令牌").lineLimit(1)
    }
    .font(.callout).padding(.horizontal, 12).frame(height: 40)
    .background(RoundedRectangle(cornerRadius: 16, style: .continuous)
      .fill(Color(nsColor: PanelPalette.surface)))
    .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous)
      .strokeBorder(Color(nsColor: PanelPalette.hairline)))
    .shadow(color: Color(red: 0.24, green: 0.20, blue: 0.14).opacity(0.12), radius: 12, x: 0, y: 4)
    .onHover(perform: hovered).accessibilityElement(children: .combine)
  }
}
