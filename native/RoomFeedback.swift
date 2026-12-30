import AppKit
import SwiftUI

struct ReactionFailure: Identifiable, Equatable {
  let id: String, target: Int?, emoji: String
  var message: String
}

struct RoomStatusButton: View {
  @ObservedObject var model: Bridge
  @State private var details = false
  private var issue: String {
    [model.pause, model.status, model.error, model.syncStage].first(where: { !$0.isEmpty }) ?? ""
  }
  var body: some View {
    let aligned = model.overlay.rect != nil
    let title = model.spectator ? "仅聊天" : model.leaving && !WaitStyle.full ? "正在离开" : issue.isEmpty ? (aligned ? "已对齐" : "对齐画布") :
      (!model.pause.isEmpty ? "同步暂停" : !model.syncStage.isEmpty && issue == model.syncStage ? "正在同步" : "连接提示")
    Button {
      if model.spectator { return } else if issue.isEmpty { model.overlay.calibrate() } else { details.toggle() }
    } label: {
      Label(title, systemImage: model.spectator ? "bubble.left.and.bubble.right" : (issue.isEmpty ? "scope" : "exclamationmark.circle"))
        .font(.caption).lineLimit(1).fixedSize()
        .frame(width: 72, height: 28, alignment: .trailing).contentShape(Rectangle())
    }.buttonStyle(.plain)
      .disabled(!model.spectator && issue.isEmpty && !model.overlay.available)
      .foregroundStyle(model.spectator ? Color(nsColor: PanelPalette.accent) : (issue.isEmpty ? Color(nsColor: aligned ? PanelPalette.secondary : PanelPalette.accent) : .orange))
      .help(issue.isEmpty ? model.alignment : issue)
      .accessibilityHint(issue.isEmpty ? model.alignment : issue)
      .popover(isPresented: $details) {
        VStack(alignment: .leading, spacing: 8) {
          BoundedPopover(width: 224) { Text(issue).font(.callout).fixedSize(horizontal: false, vertical: true).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading) }
          if !model.pause.isEmpty {
            Button {
              model.restoring = true; model.send(["op": "resume"])
            } label: {
              PendingGlyph(active: model.restoring) {
                Text("检查并恢复").lineLimit(1)
              }
            }.disabled(model.restoring || model.roomClosed)
          }
        }.padding(12).frame(width: 248, alignment: .leading)
          .modifier(PopoverEntrance(anchor: .topTrailing)).preferredColorScheme(.dark)
      }.onChange(of: issue) { _, text in if text.isEmpty { details = false } }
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
    .font(.caption).foregroundStyle(.orange)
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
          Circle().fill(Color(nsColor: PanelPalette.accent)).frame(width: 6, height: 6)
            .offset(x: 3, y: -2)
        }
      }.frame(width: 28, height: 28).contentShape(Rectangle())
    }
    .buttonStyle(.plain).accessibilityLabel("回复提醒，\(model.replyInbox.unread) 条未读").help("回复提醒")
    .popover(isPresented: $open) {
      VStack(alignment: .leading, spacing: 8) {
        Text("回复提醒").font(.headline)
        if model.replyInbox.history.isEmpty {
          Text("暂无回复提醒").font(.callout).foregroundStyle(.secondary)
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
                      Text(item.body).font(.callout).lineLimit(2).foregroundStyle(.secondary)
                    }
                    if !item.read { Circle().fill(Color.accentColor).frame(width: 6, height: 6) }
                  }.frame(maxWidth: .infinity, alignment: .leading).padding(.vertical, 8).contentShape(Rectangle())
                }.buttonStyle(.plain)
                Divider()
              }
            }
          }.frame(height: min(CGFloat(model.replyInbox.history.count) * 66, 260, max(64, room.height - 176)))
        }
      }.padding(12).frame(width: min(268, max(100, room.width - 32)), alignment: .leading)
        .modifier(PopoverEntrance(anchor: .topTrailing)).preferredColorScheme(.dark)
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
            Text(messageTime(item.time)).font(.caption).monospacedDigit().foregroundStyle(.secondary)
            Button { model.replyInbox.dismiss(item.id) } label: {
              Image(systemName: "xmark").frame(width: 24, height: 24).contentShape(Rectangle())
            }.buttonStyle(.plain).accessibilityLabel("收起这条提醒").focused($focus, equals: .close(item.id))
          }
          Button { model.openThread(item.root) } label: {
            VStack(alignment: .leading, spacing: 4) {
              Text(item.body).lineLimit(3).multilineTextAlignment(.leading)
              Text("打开讨论").font(.caption).foregroundStyle(Color(nsColor: PanelPalette.accent))
            }.frame(maxWidth: .infinity, alignment: .leading).contentShape(Rectangle())
          }.buttonStyle(.plain).focused($focus, equals: .open(item.id))
        }
        .font(.callout).padding(12).frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous)
          .fill(Color(nsColor: PanelPalette.raised)))
        .overlay(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous).strokeBorder(.white.opacity(0.12)))
        .frame(height: spread || index == 0 ? nil : 12, alignment: .bottom)
        .clipped()
        .scaleEffect(spread || reduce ? 1 : 1 - 0.035 * CGFloat(index), anchor: .top)
        .allowsHitTesting(index == 0 || spread).accessibilityHidden(index > 0 && !spread)
        .transition(reduce ? .opacity : .asymmetric(
          insertion: .offset(y: -motion.offset(.notice)).combined(with: .scale(scale: motion.squash(.notice), anchor: .topTrailing)).combined(with: .opacity).animation(motion.animation(.notice, reduced: false)),
          removal: .offset(x: 16).combined(with: .opacity).animation(motion.animation(.notice, reduced: false, exiting: true))))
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
      Image(systemName: "checkmark").foregroundStyle(Color(nsColor: PanelPalette.accent))
      Text("已复制房间令牌").lineLimit(1)
    }
    .font(.callout).padding(.horizontal, 12).frame(height: 40)
    .background(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous)
      .fill(Color(nsColor: PanelPalette.raised)))
    .overlay(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous).strokeBorder(.white.opacity(0.12)))
    .onHover(perform: hovered).accessibilityElement(children: .combine)
  }
}
