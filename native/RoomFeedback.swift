import AppKit
import SwiftUI

struct ReactionFailure: Identifiable, Equatable {
  let id: String, target: Int?, emoji: String
  var message: String
}

struct ActivityPromptLine: View {
  let prompt: Bridge.RoomActivityPrompt?
  var body: some View {
    if let prompt {
      HStack(spacing: 8) {
        Avatar(name: prompt.name, color: prompt.color, size: 16, halo: true)
        Text(prompt.text)
          .font(.system(size: 11.5)).lineLimit(1)
          .foregroundStyle(Color(nsColor: PanelPalette.secondary))
        Spacer(minLength: 0)
      }
      .padding(.horizontal, 16).padding(.vertical, 3)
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
  var friendlyTitle: String? = nil
  var lines = 1
  var retry: (() -> Void)?
  var retrying = false
  @State private var expanded = false
  var body: some View {
    if !message.isEmpty {
      HStack(alignment: .center, spacing: 8) {
        KubaiIcon("circle-alert", size: 13, tint: Color(nsColor: PanelPalette.coralInk))
          .accessibilityHidden(true)
        Button { expanded.toggle() } label: {
          Text(friendlyTitle ?? message)
            .font(.system(size: 11))
            .lineLimit(lines).multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .buttonStyle(.plain).accessibilityLabel(friendlyTitle ?? message).help(message)
          .popover(isPresented: $expanded) {
            BoundedPopover(width: 264) {
              VStack(alignment: .leading, spacing: 8) {
                if let friendlyTitle {
                  Text(friendlyTitle).font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Color(nsColor: PanelPalette.ink))
                    .fixedSize(horizontal: false, vertical: true)
                  Text("原始信息").font(.system(size: 10, weight: .medium))
                    .foregroundStyle(Color(nsColor: PanelPalette.secondary))
                }
                Text(message).font(.system(size: friendlyTitle == nil ? 12 : 11))
                  .foregroundStyle(friendlyTitle == nil ? Color(nsColor: PanelPalette.ink) : Color(nsColor: PanelPalette.secondary))
                  .textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
              }.padding(12)
            }
            .preferredColorScheme(.light)
          }
        if let retry {
          Button(action: retry) {
            Text(retrying ? "重试中" : "重试")
              .font(.system(size: 11, weight: .semibold))
              .foregroundStyle(Color(nsColor: PanelPalette.accentText))
              .padding(.horizontal, 9).frame(height: 22)
              .background(Capsule().fill(Color(nsColor: PanelPalette.surface)))
              .overlay(Capsule().strokeBorder(Color(nsColor: PanelPalette.hairline)))
              .frame(minHeight: 24).contentShape(Rectangle())
          }
          .buttonStyle(QuietPressStyle(scale: 0.96))
          .fixedSize().disabled(retrying)
        }
      }
      .padding(.horizontal, 9).padding(.vertical, 5)
      .frame(maxWidth: .infinity, alignment: .leading)
      .frame(minHeight: lines > 1 ? 34 : 26)
      .background(RoundedRectangle(cornerRadius: 8, style: .continuous)
        .fill(Color(nsColor: PanelPalette.coralSoft).opacity(0.72)))
      .foregroundStyle(Color(nsColor: PanelPalette.coralInk))
      .transition(.opacity)
      .onChange(of: message) { _, value in if value.isEmpty { expanded = false } }
    }
  }
}

struct ReplyHistoryButton: View {
  @ObservedObject var model: Bridge
  @Environment(\.panelSize) private var room
  @State private var open = false
  var body: some View {
    Button { open.toggle() } label: {
      KubaiIcon("bell", size: 15, tint: Color(nsColor: PanelPalette.secondary))
        .overlay(alignment: .topTrailing) {
          if model.replyInbox.unread > 0 {
            Circle().fill(Color(nsColor: PanelPalette.accentText)).frame(width: 6, height: 6)
              .offset(x: 3, y: -2)
          }
        }
        .frame(width: 28, height: 28).contentShape(Rectangle())
    }
    .buttonStyle(QuietPressStyle()).accessibilityLabel("回复提醒，\(model.replyInbox.unread) 条未读").help("回复提醒")
    .popover(isPresented: $open) {
      VStack(alignment: .leading, spacing: 8) {
        Text("回复提醒").font(.system(size: 13, weight: .semibold))
          .foregroundStyle(Color(nsColor: PanelPalette.ink))
        if model.replyInbox.history.isEmpty {
          EmptyStateView(kind: .allDone, size: .card, icon: "bell",
                         title: "暂无回复提醒", description: "别人回复你的讨论时会出现在这里")
            .padding(.vertical, 4)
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
            Text(messageTime(item.time)).font(.caption).monospacedDigit().foregroundStyle(Color(nsColor: PanelPalette.secondary))
            Button { model.replyInbox.dismiss(item.id) } label: {
              KubaiIcon("x", size: 11, tint: Color(nsColor: PanelPalette.secondary))
                .frame(width: 24, height: 24).contentShape(Rectangle())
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
        .background(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous)
          .fill(Color(nsColor: PanelPalette.surface)))
        .overlay(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous)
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
      KubaiIcon("check", size: 13, tint: Color(nsColor: PanelPalette.accentText))
      Text("已复制房间令牌").lineLimit(1)
    }
    .font(.callout).padding(.horizontal, 12).frame(height: 38)
    .background(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous)
      .fill(Color(nsColor: PanelPalette.surface)))
    .overlay(RoundedRectangle(cornerRadius: PanelGeometry.surface, style: .continuous)
      .strokeBorder(Color(nsColor: PanelPalette.hairline)))
    .shadow(color: Color(red: 0.24, green: 0.20, blue: 0.14).opacity(0.12), radius: 12, x: 0, y: 4)
    .onHover(perform: hovered).accessibilityElement(children: .combine)
  }
}
