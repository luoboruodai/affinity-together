import AppKit
import SwiftUI

private let ink = Color(nsColor: PanelPalette.ink)
private let quiet = Color(nsColor: PanelPalette.secondary)
private let accent = Color(nsColor: PanelPalette.accentText)
private let symbols = ["👍", "❤️", "🎉", "👀", "✅"]

struct Avatar: View {
  let name: String, color: String
  var size: CGFloat = 26
  var halo: Bool = false
  var online: Bool = false
  var textColor: Color? = nil
  private var pastelRing: Color {
    let index = name.unicodeScalars.reduce(0) { $0 &+ Int($1.value) } % PanelPalette.pastelHalos.count
    return Color(nsColor: PanelPalette.pastelHalos[index])
  }
  var body: some View {
    Text(String(name.prefix(1)).uppercased()).font(.system(size: size * 0.45, weight: .semibold))
      .foregroundStyle(textColor ?? .white).frame(width: size, height: size)
      .background(Circle().fill(Color(nsColor: memberColor(color))))
      .background { if halo { Circle().fill(pastelRing).frame(width: size + 8, height: size + 8) } }
      .overlay(alignment: .bottomTrailing) {
        if online {
          Circle().fill(Color(nsColor: PanelPalette.online)).frame(width: 8, height: 8)
            .overlay(Circle().strokeBorder(Color(nsColor: PanelPalette.surface), lineWidth: 1.5))
            .offset(x: 3, y: 3)
        }
      }
      .accessibilityHidden(true)
  }
}
struct RoomPresence: View {
  let people: [Person]
  let copied: Bool
  let canInvite: Bool
  let invite: () -> Void
  @State private var showPeople = false
  private let diameter: CGFloat = 25
  private let overlap: CGFloat = 4
  private var clusterEdge: Color { Color(nsColor: PanelPalette.background) }

  var body: some View {
    HStack(spacing: 0) {
      if !people.isEmpty {
        Button {
          showPeople.toggle()
        } label: {
          HStack(spacing: -overlap) {
            ForEach(people.prefix(4)) { person in
              Avatar(name: person.name, color: person.color, size: diameter)
                .overlay(Circle().strokeBorder(clusterEdge, lineWidth: 1.5))
            }
          }
          // The invite owns the shared four points, including its leading rim.
          .frame(width: CGFloat(min(people.count, 4)) * (diameter - overlap),
                 height: 44, alignment: .leading)
          .contentShape(Rectangle())
        }.buttonStyle(.plain).accessibilityLabel("在线成员：\(people.count) 人")
          .help("查看在线成员")
          .popover(isPresented: $showPeople) {
            BoundedPopover(width: 260) {
              VStack(alignment: .leading, spacing: 12) {
              ForEach(people) { person in
                HStack(spacing: 8) {
                  Avatar(name: person.name, color: person.color, size: 23, halo: true, online: true)
                  VStack(alignment: .leading, spacing: 4) {
                    FitLabel(person.name, font: .systemFont(ofSize: 13, weight: .medium), color: PanelPalette.primary)
                    SharedBody(person.action, font: .systemFont(ofSize: 10), color: PanelPalette.secondary)
                  }
                  Spacer(minLength: 0)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(person.name)
                .accessibilityValue(person.action)
              }
            }.padding(16)
            }.modifier(PopoverEntrance(anchor: .topLeading)).preferredColorScheme(.light)
          }
      }
      Button(action: invite) {
        Image(systemName: copied ? "checkmark" : "plus")
          .font(.system(size: 13, weight: .semibold))
          .foregroundStyle(copied ? accent : ink)
          .frame(width: diameter, height: diameter)
          .background(Circle().fill(Color(nsColor: PanelPalette.raised)))
          .overlay(Circle().strokeBorder(clusterEdge, lineWidth: 1.5))
          .frame(width: 44, height: 44, alignment: .leading).contentShape(Rectangle())
      }.buttonStyle(.plain).disabled(!canInvite)
        .accessibilityLabel("邀请，复制房间令牌").accessibilityValue(copied ? "已复制" : "")
        .help(canInvite ? "复制房间令牌" : "加入房间后可邀请")
      Text("\(people.count) 人在线")
        .font(.caption).monospacedDigit().lineLimit(1).fixedSize()
        .foregroundStyle(quiet)
    }
  }
}
private struct IconButton: View {
  let symbol: String, label: String, action: () -> Void
  var body: some View {
    Button(action: action) {
      Image(systemName: symbol).font(.system(size: 14, weight: .medium)).frame(
        width: 28, height: 28
      ).contentShape(Rectangle())
    }.buttonStyle(QuietPressStyle()).foregroundStyle(quiet).accessibilityLabel(label).help(label)
  }
}
private struct TabBounds: PreferenceKey {
  static var defaultValue: [String: Anchor<CGRect>] { [:] }
  static func reduce(value: inout [String: Anchor<CGRect>], nextValue: () -> [String: Anchor<CGRect>]) {
    value.merge(nextValue(), uniquingKeysWith: { _, new in new })
  }
}

private struct TabUnderline: ViewModifier {
  let selected: String
  let duration: Double
  @Environment(\.accessibilityReduceMotion) private var reduce
  func body(content: Content) -> some View {
    content.overlayPreferenceValue(TabBounds.self) { bounds in
      GeometryReader { geometry in
        if let anchor = bounds[selected] {
          let rect = geometry[anchor]
          let line = Rectangle().fill(ink).frame(width: rect.width, height: 2)
            .offset(x: rect.minX, y: rect.maxY - 2)
          if reduce {
            ZStack(alignment: .topLeading) { line.id(selected).transition(.opacity) }
              .animation(.easeOut(duration: 0.15), value: selected)
          } else { line.animation(.easeInOut(duration: duration), value: selected) }
        }
      }.allowsHitTesting(false).accessibilityHidden(true)
    }
  }
}

struct PanelView: View {
  @ObservedObject var model: Bridge
  @State private var name = NSUserName()
  @State private var invite = ""
  @State private var joining = true
  @ObservedObject private var motion = TogetherMotion.shared
  @State private var copied = false
  @State private var copyFeedbackTask: Task<Void, Never>?
  @State private var toastHovered = false
  @State private var toastRemaining: TimeInterval = 3
  @State private var toastDeadline: TimeInterval = 0
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @FocusState private var editingInvite: Bool
  @FocusState private var composing: Bool
  @State private var showEmojiPicker = false
  @Environment(\.accessibilityReduceMotion) private var reduceNavigationMotion
  @Namespace private var discussionNamespace
  @State private var discussionSourceID: Int?
  @AccessibilityFocusState private var detailFocused: Bool
  @AccessibilityFocusState private var commentFocusedID: Int?
  @State private var chatReturnFocusID: Int?
  @State private var discussionViewports = DiscussionViewportRegistry()
  @State private var roomChatViewport = GradientChatViewportStore()
  var body: some View {
    GeometryReader { panel in
    VStack(alignment: .leading, spacing: 0) {
      if model.connected { VStack(alignment: .leading, spacing: 0) { room }.transition(pageTransition) }
      else { ScrollView { lobby }.transition(pageTransition) }
    }
    .frame(minWidth: 285, minHeight: 375).frame(
      maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading
    )
    .environment(\.panelSize, panel.size)
    }
    .background(Color(nsColor: PanelPalette.background)).foregroundStyle(ink)
    .preferredColorScheme(.light).environment(\.colorScheme, .light).tint(accent)
    .animation(motion.animation(.navigation, reduced: reduceMotion), value: model.connected)
    .onReceive(motion.$replay.dropFirst()) { preset in
      if preset == .toast && model.connected {
        copied = false
        DispatchQueue.main.async { copied = true; toastRemaining = 3; expireToast() }
      }
    }
    .onDisappear { copyFeedbackTask?.cancel() }
    .onChange(of: model.thread) { _, value in
      if value != nil {
        composing = true
        if value != discussionSourceID { discussionSourceID = nil }
        DispatchQueue.main.async { detailFocused = true }
      }
    }
    .onChange(of: model.point) { _, value in if value != nil { composing = true } }
    .onChange(of: model.inlineReplyID) { _, newValue in if newValue != nil { composing = true } }
    .onChange(of: model.connected) { _, active in
      if !active {
        joining = true
        invite = ""
        copied = false
        copyFeedbackTask?.cancel()
        toastHovered = false
        discussionViewports = DiscussionViewportRegistry()
        roomChatViewport = GradientChatViewportStore()
        discussionSourceID = nil
        chatReturnFocusID = nil
      }
    }
  }
  private var pageTransition: AnyTransition {
    reduceMotion ? .opacity : .asymmetric(insertion: .offset(x: motion.offset(.navigation)).combined(with: .opacity),
                                          removal: .opacity.animation(motion.animation(.navigation, reduced: false, exiting: true)))
  }
  private var tabDuration: Double {
    if reduceMotion { return 0.15 }
    return NSApp.currentEvent?.type == .keyDown ? 0.1 : motion.duration(.navigation)
  }
  private func tabButton(_ title: String, selected: Bool, action: @escaping () -> Void) -> some View
  {
    Button(action: action) {
      // Constant weight avoids horizontal tab shift on selection (kubai 028e); underline + ink carry state.
      Text(title).font(.system(size: 13, weight: .medium)).lineLimit(1).fixedSize()
        .foregroundStyle(selected ? ink : quiet)
        .padding(.vertical, 8)
    }.buttonStyle(.plain).accessibilityAddTraits(selected ? .isSelected : [])
      .anchorPreference(key: TabBounds.self, value: .bounds) { [title: $0] }
  }
  private func switchLobby(_ join: Bool) {
    guard !model.busy else { return }
    joining = join
    model.inviteError = ""
    model.error = ""
  }
  private var lobby: some View {
    VStack(alignment: .leading, spacing: 20) {
      SharedHeading("Together", font: .systemFont(ofSize: 25, weight: .semibold), color: PanelPalette.primary)
      HStack(spacing: 20) {
        tabButton("加入房间", selected: joining) { switchLobby(true) }
        tabButton("创建房间", selected: !joining) { switchLobby(false) }
      }.frame(maxWidth: .infinity, alignment: .leading).overlay(alignment: .bottom) { Divider() }
        .modifier(TabUnderline(selected: joining ? "加入房间" : "创建房间", duration: tabDuration))
      VStack(alignment: .leading, spacing: 0) {
        VStack(alignment: .leading, spacing: 8) {
          Text("你的名字").font(.callout)
          TextField("昵称", text: $name).textFieldStyle(RoomFieldStyle())
        }
        if joining {
          VStack(alignment: .leading, spacing: 8) {
            Text("邀请令牌").font(.callout)
            TextField("粘贴 10 位房间令牌", text: $invite).textFieldStyle(RoomFieldStyle())
              .focused($editingInvite)
              .onChange(of: invite) { _, _ in model.inviteError = "" }
            InlineIssue(message: model.inviteError)
          }
          .padding(.top, 20)
          .transition(.opacity)
        }
      }
      SharedBody(joining ? "打开 Affinity，粘贴令牌后将自动下载并打开房主的文档副本。" : "创建房间会分享当前文档的副本。把 10 位令牌发给协作者即可。", font: .systemFont(ofSize: 12), color: PanelPalette.secondary)
      RoomEntryAction(model: model, joining: joining,
                      allowed: !name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && (!joining || !invite.isEmpty)) {
        guard !model.busy else { return }
        model.start(joining ? "join" : "create", name, invite)
      }
      InlineIssue(message: model.error)
      Spacer(minLength: 4)
    }.padding(20)
      .frame(maxWidth: .infinity, alignment: .topLeading)
      .animation(motion.animation(.navigation, reduced: reduceMotion), value: joining)
      .onChange(of: model.inviteError) { _, value in if !value.isEmpty { editingInvite = true } }
  }
  @ViewBuilder private var room: some View {
    VStack(alignment: .leading, spacing: 0) {
      HStack(spacing: 8) {
        SharedHeading(["", "<未命名>"].contains(model.title) ? "未命名文档" : model.title,
                      font: .systemFont(ofSize: 15, weight: .semibold), color: PanelPalette.primary, lines: 2)
          .frame(maxWidth: .infinity, alignment: .leading)
        Spacer(minLength: 4)
        ReplyHistoryButton(model: model)
        Menu {
          if !model.alternatives.isEmpty {
            ForEach(model.alternatives.keys.sorted(), id: \.self) { key in
              if let token = model.alternatives[key] {
                Button("复制 " + key + " 令牌") { copy(token) }
              }
            }
            Divider()
          }
          Button("两点框选对齐画布…") { model.manualCalibrateCanvas() }.disabled(!model.overlay.available)
          Button(model.leaving ? "正在离开房间" : "离开房间") { model.leaveRoom() }.disabled(model.leaving)
          Divider()
          Button("退出 Together") { NSApp.terminate(nil) }
        } label: {
          Image(systemName: "ellipsis").frame(width: 22, height: 25)
        }.menuIndicator(.hidden)
          .menuStyle(.borderlessButton).fixedSize().accessibilityLabel("房间菜单")
      }
      HStack(spacing: 8) {
        if WaitStyle.full && model.leaving {
          Text(model.ownsRoom ? "正在结束房间" : "正在离开房间").font(.callout)
            .foregroundStyle(quiet).frame(height: 28)
        } else {
        RoomPresence(people: model.people, copied: copied, canInvite: !model.token.isEmpty && !model.roomClosed && !model.leaving) {
          copy(model.token)
        }.fixedSize()
        }
        Spacer(minLength: 0)
        RoomStatusButton(model: model)
      }
      FollowStatusLine(model: model)
    }.padding(.horizontal, 16).padding(.vertical, 12)

    Divider()
    if let root = model.root {
      HStack(spacing: 8) {
        IconButton(symbol: "chevron.left", label: "返回" + model.tab.rawValue) {
          closeDiscussion(root.id)
        }
        Text(root.kind == "chat" ? "发言回复" : "评论 #" + String(root.id)).fontWeight(.semibold).monospacedDigit().lineLimit(1).fixedSize()
          .accessibilityFocused($detailFocused)
        if let layer = root.layer, root.kind == "comment" {
          FitLabel(layer, font: .systemFont(ofSize: 13), color: PanelPalette.secondary)
        }
        Spacer()
      }.padding(.horizontal, 8).frame(height: 38)
      Divider()
      contentArea { if root.kind == "chat" { chat(root) } else { conversation(root) } }
    } else {
      HStack(spacing: 20) {
        ForEach(RoomTab.allCases, id: \.self) { tab in
          tabButton(tab.rawValue, selected: model.tab == tab) {
            model.choose(tab)
            composing = false
          }
        }
        Spacer()
      }.padding(.horizontal, 16)
        .modifier(TabUnderline(selected: model.tab.rawValue, duration: tabDuration))
      Divider()
      contentArea { switch model.tab {
      case .activity: activities
      case .comments: roots
      case .chat: chat(nil)
      } }
    }
    if model.tab != .activity {
      Divider()
      composer
    }
  }
  private func contentArea<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
    content()
      .modifier(LivePageEntrance(key: model.tab.rawValue + "/" + String(model.thread ?? 0)))
      .frame(maxWidth: .infinity, maxHeight: .infinity)
      .overlay(alignment: .topTrailing) {
        if !model.replyInbox.cards.isEmpty {
          ReplyStack(model: model, reduce: reduceMotion)
            .padding(16).padding(.bottom, copied ? 56 : 0)
            .animation(motion.animation(.notice, reduced: reduceMotion), value: model.replyInbox.cards.map(\.id))
        }
      }
      .overlay(alignment: .bottom) {
        if copied {
          InviteToast { inside in
            guard inside != toastHovered else { return }
            toastHovered = inside
            if inside {
              toastRemaining = max(0, toastDeadline - ProcessInfo.processInfo.systemUptime)
              copyFeedbackTask?.cancel()
            } else { expireToast() }
          }.padding(.bottom, 16)
            .transition(reduceMotion ? .opacity : .offset(y: motion.offset(.toast)).combined(with: .scale(scale: motion.squash(.toast), anchor: .bottom)).combined(with: .opacity))
        }
      }
      .animation(motion.animation(.toast, reduced: reduceMotion, exiting: !copied), value: copied)
  }
  private func relatives(_ e: Entry) -> [Entry] { model.replies(e.id) }
  private func discussionAnimation(for id: Int) -> Animation {
    if reduceNavigationMotion { return .easeOut(duration: 0.12) }
    let duration = model.entries.first { $0.id == id }?.kind == "chat" ? 0.22 : 0.24
    return .timingCurve(0.32, 0.72, 0, 1, duration: duration)
  }
  private func openDiscussion(_ id: Int) {
    discussionSourceID = id
    chatReturnFocusID = nil
    withAnimation(discussionAnimation(for: id)) { model.openThread(id) }
  }
  private func closeDiscussion(_ id: Int) {
    let kind = model.root?.kind
    withAnimation(discussionAnimation(for: id)) { model.thread = nil }
    composing = false
    let duration = reduceNavigationMotion ? 0.14 : (kind == "chat" ? 0.24 : 0.26)
    DispatchQueue.main.asyncAfter(deadline: .now() + duration) {
      guard model.thread == nil, discussionSourceID == id else { return }
      if NSWorkspace.shared.isVoiceOverEnabled {
        if model.tab == .chat { chatReturnFocusID = id }
        else { commentFocusedID = id }
      }
      discussionSourceID = nil
    }
  }
  private var roots: some View {
    let rows = model.entries.filter { $0.kind == "comment" }.sorted {
      (relatives($0).last?.id ?? $0.id) > (relatives($1).last?.id ?? $1.id)
    }
    return DiscussionList(entries: rows, row: { e in
      VStack(spacing: 0) {
        rootRow(e)
        HStack(spacing: 14) {
          inlineReplyButton(e)
          viewRepliesButton(e)
          Spacer(minLength: 0)
        }
        .padding(.leading, 55).padding(.trailing, 16).frame(height: 28)
        Divider().padding(.leading, 52)
      }
    }, empty: {
      if !model.stateLoaded { DiscussionSkeleton() } else { empty("暂无评论") }
    }, tail: { EmptyView() },
       viewportStore: discussionViewports.store(for: "comments"))
  }
  private var myDisplayName: String {
    model.entries.first(where: { $0.authorID == model.me })?.name ?? "我"
  }
  private func inlineReplyButton(_ e: Entry) -> some View {
    Button {
      model.beginInlineReply(to: e)
      composing = true
    } label: {
      HStack(spacing: 6) {
        Avatar(name: myDisplayName, color: "#CDE098", size: 16, textColor: ink)
        Text("回复…").font(.caption).lineLimit(1).fixedSize()
          .foregroundStyle(Color(nsColor: PanelPalette.secondary))
      }.padding(.vertical, 3).contentShape(Rectangle())
    }
    .buttonStyle(QuietPressStyle(scale: 0.97))
    .accessibilityLabel("内联回复 \(e.name)：\(String(e.body.prefix(24)))")
    .accessibilityHint("只聚焦底部输入框并设为回复目标，不跳转页面")
  }
  @ViewBuilder private func viewRepliesButton(_ e: Entry) -> some View {
    let count = relatives(e).count
    if count > 0 {
      Button { openDiscussion(e.id) } label: {
        Text("查看 \(count) 条回复").font(.caption).monospacedDigit().lineLimit(1).fixedSize()
          .foregroundStyle(accent)
          .padding(.vertical, 3).contentShape(Rectangle())
      }
      .buttonStyle(QuietPressStyle(scale: 0.97))
      .accessibilityLabel("查看 \(count) 条既有回复")
      .accessibilityHint("打开回复详情页")
    }
  }
  private func chat(_ root: Entry?) -> some View {
    let entries = root.map { [$0] + relatives($0) } ?? model.entries.filter {
      $0.kind == "chat" || ($0.kind == "reaction" && $0.target == nil)
    }
    let identity = model.me + (root.map { "-thread-" + String($0.id) } ?? "-room")
    return VStack(spacing: 0) {
    GradientChatThread(entries: entries, me: model.me, identity: identity,
      unread: { root == nil && $0.kind == "chat" && model.unread($0) },
      metadata: { e in
        HStack(spacing: 6) {
          Avatar(name: e.name, color: e.color, size: 20, halo: true)
          byline(e)
        }
      },
      actions: { e in
        reactionMenu(e.id)
      }, footer: { e in
        // Footer carries reaction chips ONLY. Zero-reaction bubbles have no footer slot at all,
        // so same-author continuation bubbles are truly 4pt apart.
        reactionChips(e)
      }, open: root == nil ? { model.markThreadRead($0.id) } : nil,
      sharedNamespace: reduceNavigationMotion ? nil : discussionNamespace,
      sharedRootID: reduceNavigationMotion ? nil : discussionSourceID,
      focusReturnID: root == nil ? chatReturnFocusID : nil,
      viewportStore: root == nil ? roomChatViewport : nil,
      hasFooter: { e in
        GradientChatStyle.chatFooterVisible(reactionCount: model.effectiveReactions(for: e).count)
      },
      menuItems: { e in
        // Every bubble gets the 5 whitelisted reactions via context menu (unique IDs, never jumps).
        var items = symbols.enumerated().map { index, symbol in
          ChatBubbleMenuItem(id: "react-\(e.id)-\(index)", title: "回应 \(symbol)") {
            model.react(symbol, to: e.id)
          }
        }
        if root == nil && e.kind == "chat" {
          items.append(ChatBubbleMenuItem(id: "reply-\(e.id)", title: "回复 \(e.name)") {
            model.beginInlineReply(to: e) // root onChange(inlineReplyID) focuses composer; never jumps
          })
          let count = relatives(e).count
          if count > 0 {
            items.append(ChatBubbleMenuItem(id: "view-\(e.id)", title: "查看 \(count) 条回复") {
              self.openDiscussion(e.id) // explicit menu action only, never on bubble click
            })
          }
          items.append(ChatBubbleMenuItem(id: "read-\(e.id)", title: "标记已读") {
            model.markThreadRead(e.id)
          })
        }
        return items
      })
      .id(identity)
      .overlay(alignment: .topLeading) {
        if entries.isEmpty {
          if !model.stateLoaded { DiscussionSkeleton().allowsHitTesting(false) }
          else { empty("暂无发言").allowsHitTesting(false) }
        }
      }
    ActivityPromptLine(prompt: model.activityPrompt)
    }
  }
  @ViewBuilder private func summary(_ entry: Entry) -> some View {
    let count = relatives(entry).count
    let reactions = model.effectiveReactions(for: entry)
    if count > 0 || !reactions.isEmpty {
      HStack(spacing: 8) {
        if count > 0 { Text("\(count) 条回复").monospacedDigit().lineLimit(1) }
        ForEach(reactions) { r in
          Text("\(r.emoji) \(r.count)").monospacedDigit().lineLimit(1).fixedSize()
        }
      }.font(.caption).foregroundStyle(quiet)
    }
  }
  private func rootRow(_ e: Entry) -> some View {
    let kind = e.kind == "chat" ? "发言" : "评论"
    let label = "打开\(kind) #\(e.id)，\(e.name)，\(e.body)"
    return Button {
      openDiscussion(e.id)
    } label: {
      HStack(alignment: .top, spacing: 12) {
        Avatar(name: e.name, color: e.color, size: 27, halo: true)
        VStack(alignment: .leading, spacing: 4) {
          if e.kind == "comment" {
            FitLabel("#\(e.id)  " + (e.layer ?? "画布"),
                     font: .monospacedDigitSystemFont(ofSize: 10, weight: .regular), color: PanelPalette.secondary)
          }
          byline(e)
          SharedBody(e.body, font: .systemFont(ofSize: 13), color: PanelPalette.primary, lines: 3,
                     highlightMentions: true)
          summary(e)
        }
        Spacer(minLength: 4)
        reactionMenu(e.id)
        if model.unread(e) {
          Circle().fill(accent).frame(width: 6, height: 6).padding(.top, 4).accessibilityLabel("未读")
        }
      }.padding(.vertical, 12).padding(.horizontal, 16).frame(
        maxWidth: .infinity, alignment: .leading
      ).contentShape(Rectangle())
        .modifier(DiscussionSharedGeometry(id: !reduceNavigationMotion && discussionSourceID == e.id ? "comment-\(e.id)" : nil,
                                           namespace: discussionNamespace, source: true))
    }.buttonStyle(.plain).accessibilityLabel(label).accessibilityFocused($commentFocusedID, equals: e.id)
  }
  private func byline(_ e: Entry) -> some View {
    HStack(spacing: 8) {
      FitLabel(e.name, font: .systemFont(ofSize: 12, weight: .semibold), color: PanelPalette.primary)
      Text(messageTime(e.time)).font(.caption).monospacedDigit().lineLimit(1).fixedSize().foregroundStyle(quiet)
    }
  }
  private func empty(_ text: String) -> some View {
    Text(text).font(.callout).foregroundStyle(quiet).padding(.horizontal, 16).padding(.vertical, 24)
  }
  private var activities: some View {
    DiscussionList(entries: Array(model.entries.filter { $0.kind == "event" }.reversed()),
      row: { e in message(e, interactions: false) },
      empty: { EmptyView() }, tail: { EmptyView() },
      viewportStore: discussionViewports.store(for: "activity"))
  }
  private func conversation(_ root: Entry) -> some View {
    let replies = relatives(root)
    return DiscussionList(entries: [root] + replies, followsBottom: true,
      row: { e in
        VStack(spacing: 0) {
          message(e, interactions: true)
          if e.id == root.id { Divider() }
        }
      }, empty: { EmptyView() },
      tail: { if replies.isEmpty { empty("暂无回复") } },
      viewportStore: discussionViewports.store(for: "comment-\(root.id)"))
  }
  private func message(_ e: Entry, interactions: Bool) -> some View {
    HStack(alignment: .top, spacing: 8) {
      Avatar(name: e.name, color: e.color, size: 24, halo: true)
      VStack(alignment: .leading, spacing: 4) {
        HStack(spacing: 8) {
          byline(e)
          Spacer()
          if interactions { reactionMenu(e.id) }
        }
        SharedBody(e.body, font: .systemFont(ofSize: 13), color: PanelPalette.primary, selectable: true,
                   highlightMentions: true)
        if interactions && !model.effectiveReactions(for: e).isEmpty {
          reactionChips(e)
        }
      }.frame(maxWidth: .infinity, alignment: .leading)
    }.padding(.horizontal, 16).padding(.vertical, 8)
      .modifier(DiscussionSharedGeometry(
        id: !reduceNavigationMotion && e.id == discussionSourceID && e.kind == "comment" ? "comment-\(e.id)" : nil,
        namespace: discussionNamespace, source: false))
  }
  private func reactionChips(_ entry: Entry) -> some View {
    // At most 3 compact pills per row; ghost +☺ sits on the last chip row, never a new line.
    let rows = Bridge.reactionRows(model.effectiveReactions(for: entry))
    return VStack(alignment: .trailing, spacing: 4) {
      ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
        HStack(spacing: 4) {
          ForEach(row) { r in chipButton(r, on: entry.id) }
          if index == rows.count - 1 {
            reactionMenu(entry.id)
              .scaleEffect(0.85).frame(width: 20, height: 20)
              .accessibilityLabel("添加回应到 #\(entry.id)")
          }
        }
      }
    }
  }
  private func chipButton(_ r: Reaction, on id: Int) -> some View {
    Button { model.react(r.emoji, to: id) } label: {
      Text("\(r.emoji) \(r.count)").monospacedDigit().lineLimit(1).fixedSize().font(.caption)
        .foregroundStyle(ink)
        .padding(.horizontal, 7).padding(.vertical, 3)
        .background(Capsule().fill(r.mine ? Color(nsColor: PanelPalette.chipMineFill) : Color(nsColor: PanelPalette.surface)))
        .overlay(Capsule().strokeBorder(
          r.mine ? accent : Color(nsColor: PanelPalette.hairline), lineWidth: 1))
    }
    .buttonStyle(QuietPressStyle(scale: 0.96))
    .contentTransition(reduceMotion ? .identity : .numericText())
    .animation(.easeOut(duration: 0.15), value: r.count)
    .accessibilityLabel("\(r.emoji)，\(r.count) 人，" + (r.mine ? "撤回回应" : "添加回应"))
  }
  private func reactionMenu(_ id: Int?) -> some View {
    let failures = model.failedReactions.filter { $0.target == id }
    return Menu {
      if !failures.isEmpty {
        ForEach(failures) { failure in
          Text(failure.message)
          Button("重试 " + failure.emoji) { model.react(failure.emoji, to: id) }
        }
        Divider()
      }
      ForEach(symbols, id: \.self) { symbol in Button(symbol) { model.react(symbol, to: id) } }
    } label: {
      PendingGlyph(active: model.reactionPending(id)) { Image(systemName: failures.isEmpty ? "face.smiling" : "exclamationmark.circle")
        .foregroundStyle(failures.isEmpty ? quiet : Color(nsColor: PanelPalette.coralInk)).frame(width: 24, height: 21) }
    }
    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize().foregroundStyle(quiet)
    .accessibilityLabel(failures.isEmpty ? (id.map { "回应 #\($0)" } ?? "发送表情标记") : "回应失败，查看并重试")
    .help(failures.first?.message ?? (id == nil ? "发送表情标记" : "回应这条消息"))
  }
  private var composer: some View {
    let replying = model.thread != nil || model.inlineReplyID != nil
    let comment = !replying && model.tab == .comments
    let key = model.draftKey
    let draft = Binding<String>(get: { model.drafts[key] ?? "" }, set: { model.drafts[key] = $0 })
    let hasDraft = !draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    let enabled = model.canPost && hasDraft && model.pending == nil
    let placeholder = replying ? "写回复…" : comment ? "写评论…" : "向房间发言…"
    let inputShape = Capsule(style: .continuous)
    return VStack(alignment: .leading, spacing: 6) {
      if let target = model.inlineReplyTarget {
        HStack(spacing: 6) {
          Image(systemName: "arrowshape.turn.up.left").font(.caption).foregroundStyle(accent)
          Text("回复 \(target.name)").font(.caption).fontWeight(.medium).lineLimit(1).fixedSize()
            .foregroundStyle(ink)
          Text(target.body).font(.caption).lineLimit(1).foregroundStyle(quiet)
          Spacer(minLength: 4)
          Button { model.cancelInlineReply() } label: {
            Image(systemName: "xmark").font(.system(size: 10, weight: .semibold))
              .frame(width: 22, height: 22).contentShape(Rectangle())
          }.buttonStyle(QuietPressStyle()).accessibilityLabel("取消回复目标")
        }
        .padding(.leading, 10).padding(.trailing, 4).frame(height: 30)
        .background(RoundedRectangle(cornerRadius: PanelGeometry.control, style: .continuous)
          .fill(Color(nsColor: PanelPalette.raised)))
        .overlay(RoundedRectangle(cornerRadius: PanelGeometry.control, style: .continuous)
          .strokeBorder(Color(nsColor: PanelPalette.hairline)))
      }
      if comment && model.inlineReplyID == nil && model.commentNeedsChatFallback {
        let canPick = Bridge.commentPointPickEnabled(spectator: model.spectator,
                                                     overlayAvailable: model.overlay.available)
        VStack(alignment: .leading, spacing: 4) {
          SharedBody(
            model.spectator ? "仅聊天模式不带画布点位；可切到「发言」，评论草稿会保留。" : "还没有评论点位：可先画布选点，或切到「发言」。",
            font: .systemFont(ofSize: 11), color: PanelPalette.secondary, lines: 2)
            .frame(maxWidth: .infinity, alignment: .leading)
          HStack(spacing: 14) {
            Button("画布选点") { model.overlay.placeComment() }
              .disabled(!canPick)
              .foregroundStyle(canPick ? accent : Color(nsColor: PanelPalette.muted))
              .accessibilityLabel("画布选点添加评论位置")
            let switchTitle = Bridge.switchToChatTitle(drafts: model.drafts)
            Button(switchTitle) {
              model.drafts = Bridge.chatDraftsAfterSwitching(model.drafts)
              model.choose(.chat)
              composing = true
            }.foregroundStyle(accent)
              .accessibilityLabel(switchTitle)
            Spacer(minLength: 0)
          }.buttonStyle(QuietPressStyle()).font(.caption).lineLimit(1).fixedSize()
        }
        .padding(.vertical, 2)
      }
      HStack(alignment: .center, spacing: 8) {
        // ref-2/ref-6: left rounded-square uispace emoji key.
        Button { showEmojiPicker.toggle() } label: {
          let emojiShape = RoundedRectangle(cornerRadius: 10, style: .continuous)
          Image(systemName: "face.smiling").font(.system(size: 14, weight: .medium))
            .foregroundStyle(Color(nsColor: PanelPalette.coralInk)).frame(width: 34, height: 34)
            .background(emojiShape.fill(Color(nsColor: PanelPalette.coralSoft)))
            .overlay(emojiShape.strokeBorder(Color(nsColor: PanelPalette.hairline)))
        }
        .buttonStyle(QuietPressStyle())
        .popover(isPresented: $showEmojiPicker) {
          EmojiPickerView { emoji in
            model.drafts[key] = (model.drafts[key] ?? "") + emoji
            showEmojiPicker = false
            composing = true
          }
          .preferredColorScheme(.light)
        }
        .accessibilityLabel("插入表情")
        .help("插入表情")
        // Middle capsule field with inline anchor chip (ref-5/ref-6); fixed hairline avoids focus jump.
        HStack(spacing: 6) {
          if comment && model.inlineReplyID == nil && !model.commentNeedsChatFallback {
            HStack(spacing: 4) {
              Image(systemName: model.point == nil ? "square.2.layers.3d" : "mappin")
                .font(.system(size: 10)).foregroundStyle(accent)
              FitLabel(model.point != nil ? "画布位置" : model.selection.first ?? "图层",
                       font: .systemFont(ofSize: 10), color: PanelPalette.secondary)
                .frame(maxWidth: 104)
              Button {
                model.point = nil
              } label: {
                Image(systemName: "xmark").font(.system(size: 9, weight: .semibold))
                  .frame(width: 18, height: 18).contentShape(Rectangle())
              }.buttonStyle(.plain).accessibilityLabel("取消画布位置").opacity(model.point == nil ? 0 : 1)
                .disabled(model.point == nil).allowsHitTesting(model.point != nil)
              Button { model.overlay.placeComment() } label: {
                Image(systemName: "scope").font(.system(size: 10))
                  .frame(width: 20, height: 20).contentShape(Rectangle())
              }.buttonStyle(.plain).foregroundStyle(accent).help("画布选点")
                .accessibilityLabel("画布选点").disabled(!model.overlay.available)
            }
            .padding(.leading, 8).padding(.trailing, 2).frame(height: 24)
            .background(Capsule().fill(Color(nsColor: PanelPalette.raised)))
            .layoutPriority(1)
          }
          TextField(placeholder, text: draft).textFieldStyle(.plain).focused($composing)
            .foregroundStyle(ink)
            .onSubmit { model.post() }.accessibilityLabel(placeholder)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, 12).frame(height: 34)
        .background(inputShape.fill(Color(nsColor: PanelPalette.surface)))
        .overlay(inputShape.strokeBorder(
          composing ? accent : Color(nsColor: PanelPalette.hairline), lineWidth: 1))
        .frame(maxWidth: .infinity)
        // Coral/sage pair from ref-2: accentFill square-rounded send key with explicit ink arrow.
        let sendShape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        Button {
          model.post()
        } label: {
          PendingGlyph(active: model.pendingDraftKey == key) {
            Image(systemName: "arrow.up").font(.system(size: 13, weight: .bold))
              .foregroundStyle(enabled ? ink : Color(nsColor: PanelPalette.secondary))
          }
          .frame(width: 34, height: 34)
          .background(sendShape.fill(enabled ? Color(nsColor: PanelPalette.accentFill) : Color(nsColor: PanelPalette.raised)))
          .overlay(sendShape.strokeBorder(
            enabled ? Color.clear : Color(nsColor: PanelPalette.hairline), lineWidth: 1))
        }.buttonStyle(QuietPressStyle(scale: 0.94)).disabled(!enabled)
        .accessibilityLabel(replying ? "发送回复" : comment ? "发布评论" : "发送发言")
        .help("发送")
      }.padding(.vertical, 2)
      InlineIssue(message: model.draftFailures[key] ?? "", lines: 2, retry: model.canPost ? { model.post() } : nil, retrying: model.pendingDraftKey == key)
    }.padding(.horizontal, 16).padding(.vertical, 8)
  }
  private func copy(_ s: String) {
    guard model.copy(s) else { return }
    copied = true
    toastRemaining = 3
    NSAccessibility.post(
      element: NSApplication.shared, notification: .announcementRequested,
      userInfo: [.announcement: "已复制房间令牌", .priority: NSAccessibilityPriorityLevel.medium.rawValue])
    expireToast()
  }
  private func expireToast() {
    copyFeedbackTask?.cancel()
    guard !toastHovered else { return }
    let duration = toastRemaining
    toastDeadline = ProcessInfo.processInfo.systemUptime + duration
    copyFeedbackTask = Task { @MainActor in
      try? await Task.sleep(for: .seconds(duration))
      if !Task.isCancelled { copied = false }
    }
  }
}
