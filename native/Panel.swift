import AppKit
import SwiftUI

private let ink = Color(nsColor: PanelPalette.ink)
private let quiet = Color(nsColor: PanelPalette.secondary)
private let accent = Color(nsColor: PanelPalette.accentText)

struct Avatar: View {
  let name: String, color: String
  var size: CGFloat = 26
  var halo: Bool = false
  var online: Bool = false
  var textColor: Color? = nil
  private var pastelRing: Color {
    let member = memberColor(color).usingColorSpace(.sRGB) ?? PanelPalette.secondary
    let bg = PanelPalette.background.usingColorSpace(.sRGB) ?? PanelPalette.background
    let t: CGFloat = 0.24
    let mixed = NSColor(srgbRed: member.redComponent * t + bg.redComponent * (1 - t),
                        green: member.greenComponent * t + bg.greenComponent * (1 - t),
                        blue: member.blueComponent * t + bg.blueComponent * (1 - t),
                        alpha: 1)
    return Color(nsColor: mixed)
  }
  private var defaultInk: Color {
    let bg = memberColor(color)
    return GradientChatStyle.contrastRatio(bg, .white) >= GradientChatStyle.contrastRatio(bg, PanelPalette.ink)
      ? .white : Color(nsColor: PanelPalette.ink)
  }
  var body: some View {
    Text(String(name.prefix(1)).uppercased()).font(.system(size: size * 0.45, weight: .semibold))
      .foregroundStyle(textColor ?? defaultInk).frame(width: size, height: size)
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
    HStack(spacing: 8) {
      if !people.isEmpty {
        Button { showPeople.toggle() } label: {
          HStack(spacing: -overlap) {
            ForEach(people.prefix(4)) { person in
              Avatar(name: person.name, color: person.color, size: diameter)
                .overlay(Circle().strokeBorder(clusterEdge, lineWidth: 1.5))
            }
          }
          .frame(minWidth: CGFloat(min(people.count, 4)) * (diameter - overlap), minHeight: 30, alignment: .leading)
          .contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityLabel("在线成员：\(people.count) 人")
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
        KubaiIcon(copied ? "check" : "plus", size: 12, tint: copied ? accent : ink)
          .frame(width: diameter, height: diameter)
          .background(Circle().fill(Color(nsColor: PanelPalette.raised)))
          .overlay(Circle().strokeBorder(clusterEdge, lineWidth: 1.5))
          .frame(width: 30, height: 30, alignment: .leading).contentShape(Rectangle())
      }
      .buttonStyle(QuietPressStyle()).disabled(!canInvite)
      .accessibilityLabel("邀请，复制房间令牌").accessibilityValue(copied ? "已复制" : "")
      .help(canInvite ? "复制房间令牌" : "加入房间后可邀请")
      Text("\(people.count) 人在线")
        .font(.caption).monospacedDigit().lineLimit(1).fixedSize()
        .foregroundStyle(quiet)
    }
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

private struct ReactionPopoverContent: View {
  @ObservedObject var model: Bridge
  let targetID: Int?
  let dismiss: () -> Void

  private var failures: [ReactionFailure] {
    model.failedReactions.filter { $0.target == targetID }
  }

  var body: some View {
    VStack(spacing: 0) {
      if !failures.isEmpty {
        VStack(alignment: .leading, spacing: 6) {
          ForEach(failures.prefix(3)) { failure in
            HStack(alignment: .center, spacing: 8) {
              Text("\(failure.emoji) \(failure.message)")
                .font(.system(size: 11))
                .foregroundStyle(Color(nsColor: PanelPalette.coralInk))
                .lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
              Button("重试") { model.react(failure.emoji, to: targetID) }
                .buttonStyle(QuietPressStyle()).font(.caption)
                .foregroundStyle(Color(nsColor: PanelPalette.accentText))
                .disabled(model.reactionPending(targetID))
            }
          }
        }
        .padding(10)
        .background(Color(nsColor: PanelPalette.coralSoft).opacity(0.7))
      }
      EmojiPickerView(
        onPick: { emoji in react(emoji) },
        onReact: { emoji in react(emoji) })
    }
    .background(Color(nsColor: PanelPalette.surface))
    .preferredColorScheme(.light)
  }

  private func react(_ emoji: String) {
    model.react(emoji, to: targetID)
    dismiss()
  }
}

private struct ReactionTarget: Identifiable {
  let id: Int
}

private struct ReactionPickerButton: View {
  @ObservedObject var model: Bridge
  let targetID: Int?
  @State private var open = false

  private var failures: [ReactionFailure] {
    model.failedReactions.filter { $0.target == targetID }
  }

  var body: some View {
    Button { open.toggle() } label: {
      PendingGlyph(active: model.reactionPending(targetID)) {
        KubaiIcon(failures.isEmpty ? "smile" : "circle-alert", size: 14,
                  tint: failures.isEmpty ? quiet : Color(nsColor: PanelPalette.coralInk))
          .frame(width: 24, height: 24)
      }
      .frame(width: 24, height: 24)
    }
    .buttonStyle(QuietPressStyle(scale: 0.92))
    .contentShape(Rectangle())
    .popover(isPresented: $open) {
      ReactionPopoverContent(model: model, targetID: targetID) { open = false }
    }
    .accessibilityLabel(failures.isEmpty ? (targetID.map { "回应 #\($0)" } ?? "表情回应") : "回应失败，查看并重试")
    .help(failures.first?.message ?? (targetID.map { _ in "选择表情回应这条消息" } ?? "选择表情"))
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
  @State private var contextReactTarget: ReactionTarget?
  @State private var discussionSourceID: Int?
  @AccessibilityFocusState private var detailFocused: Bool
  @AccessibilityFocusState private var commentFocusedID: Int?
  @State private var chatReturnFocusID: Int?
  @State private var discussionViewports = DiscussionViewportRegistry()
  @State private var roomChatViewport = GradientChatViewportStore()
  @Namespace private var discussionNamespace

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
  private func tabButton(_ title: String, selected: Bool, action: @escaping () -> Void) -> some View {
    Button(action: action) {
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
      InlineIssue(
        message: model.error,
        friendlyTitle: model.error.isEmpty ? nil : "\(EmptyStateCopy.errorTitle(model.error))，\(EmptyStateCopy.errorReassurance(model.error))",
        lines: 3)
      Spacer(minLength: 4)
    }.padding(20)
      .frame(maxWidth: .infinity, alignment: .topLeading)
      .animation(motion.animation(.navigation, reduced: reduceMotion), value: joining)
      .onChange(of: model.inviteError) { _, value in if !value.isEmpty { editingInvite = true } }
  }

  @ViewBuilder private var room: some View {
    VStack(alignment: .leading, spacing: 8) {
      HStack(spacing: 8) {
        SharedHeading(["", "<未命名>"].contains(model.title) ? "未命名文档" : model.title,
                      font: .systemFont(ofSize: 15, weight: .semibold), color: PanelPalette.primary, lines: 2)
          .frame(maxWidth: .infinity, alignment: .leading)
        ReplyHistoryButton(model: model)
        S2MenuButton(sections: roomMenuSections, width: 204,
                     labelText: "房间菜单", helpText: "房间与对齐选项") {
          KubaiIcon("more-horizontal", size: 15, tint: quiet)
            .frame(width: 28, height: 28).contentShape(Rectangle())
        }
      }
      HStack(spacing: 8) {
        if WaitStyle.full && model.leaving {
          Text(model.ownsRoom ? "正在结束房间" : "正在离开房间").font(.callout)
            .foregroundStyle(quiet).frame(height: 28)
        } else {
          RoomPresence(people: model.people, copied: copied,
                       canInvite: !model.token.isEmpty && !model.roomClosed && !model.leaving) {
            copy(model.token)
          }.fixedSize()
        }
        Spacer(minLength: 0)
      }
    }.padding(.horizontal, 16).padding(.top, 10).padding(.bottom, 10)

    Divider()
    if let root = model.root {
      HStack(spacing: 8) {
        Button { closeDiscussion(root.id) } label: {
          KubaiIcon("chevron-left", size: 14, tint: quiet)
            .frame(width: 28, height: 28).contentShape(Rectangle())
        }
        .buttonStyle(QuietPressStyle()).accessibilityLabel("返回" + model.tab.rawValue).help("返回" + model.tab.rawValue)
        Text(root.kind == "chat" ? "发言回复" : "评论 #" + String(root.id))
          .fontWeight(.semibold).monospacedDigit().lineLimit(1).fixedSize()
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

    StatusBarView(model: model)
      .padding(.horizontal, 16)
      .padding(.top, 6)
      .padding(.bottom, model.tab != .activity ? 0 : 8)
    if model.tab != .activity {
      composer
    }
  }

  private var roomMenuSections: [[S2MenuItem]] {
    var sections: [[S2MenuItem]] = []
    if !model.alternatives.isEmpty {
      let items = model.alternatives.keys.sorted().compactMap { key -> S2MenuItem? in
        guard let token = model.alternatives[key] else { return nil }
        return S2MenuItem(id: "token-" + key, title: "复制 \(key) 令牌") { copy(token) }
      }
      if !items.isEmpty { sections.append(items) }
    }
    sections.append([
      S2MenuItem(id: "manual-align", title: "两点框选对齐画布…", enabled: model.overlay.available) {
        model.manualCalibrateCanvas()
      },
      S2MenuItem(id: "leave", title: model.leaving ? "正在离开房间" : "离开房间",
                 enabled: !model.leaving, warning: true) { model.leaveRoom() },
    ])
    sections.append([
      S2MenuItem(id: "quit", title: "退出 Together") { NSApp.terminate(nil) },
    ])
    return sections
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
    if reduceMotion { return .easeOut(duration: 0.12) }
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
    let duration = reduceMotion ? 0.14 : (kind == "chat" ? 0.24 : 0.26)
    DispatchQueue.main.asyncAfter(deadline: .now() + duration) {
      guard model.thread == nil, discussionSourceID == id else { return }
      if NSWorkspace.shared.isVoiceOverEnabled {
        if model.tab == .chat { chatReturnFocusID = id }
        else { commentFocusedID = id }
      }
      discussionSourceID = nil
    }
  }

  private var centralCommentEmptyShowing: Bool {
    model.thread == nil && model.tab == .comments && model.stateLoaded
      && !model.entries.contains(where: { $0.kind == "comment" })
  }

  private func switchToChatKeepingDraft() {
    model.drafts = Bridge.chatDraftsAfterSwitching(model.drafts)
    model.choose(.chat)
    composing = true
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
      if !model.stateLoaded {
        DiscussionSkeleton()
      } else if model.spectator {
        EmptyStateView(kind: .firstUse, size: .panel, icon: "message-circle",
                       title: "仅聊天 · 未绑定画布",
                       description: "仅聊天模式只同步聊天与回应，不同步画布图层。切到「发言」参与讨论，已写的评论草稿会保留。",
                       primaryTitle: "切到发言",
                       onPrimary: switchToChatKeepingDraft,
                       fillsContentArea: true, bottomReserve: 236)
      } else {
        let canPick = Bridge.commentPointPickEnabled(spectator: model.spectator,
                                                     overlayAvailable: model.overlay.available)
        EmptyStateView(kind: .firstUse, size: .panel, icon: "pin",
                       title: "还没有评论",
                       description: canPick ? "选一个图层，或点「画布选点」标出位置。"
                         : "画布尚未连接或未就绪，暂时不能选点。可先切到「发言」边聊边看，评论草稿会保留。",
                       primaryTitle: "画布选点", primaryEnabled: canPick,
                       onPrimary: { model.overlay.placeComment() },
                       secondaryTitle: "切到发言",
                       onSecondary: switchToChatKeepingDraft,
                       fillsContentArea: true, bottomReserve: 236)
      }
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
          .foregroundStyle(quiet)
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
        actions: { e in reactionMenu(e.id) },
        footer: { e in reactionChips(e) },
        open: root == nil ? { model.markThreadRead($0.id) } : nil,
        sharedNamespace: reduceMotion ? nil : discussionNamespace,
        sharedRootID: reduceMotion ? nil : discussionSourceID,
        focusReturnID: root == nil ? chatReturnFocusID : nil,
        viewportStore: root == nil ? roomChatViewport : nil,
        hasFooter: { e in
          GradientChatStyle.chatFooterVisible(reactionCount: model.effectiveReactions(for: e).count)
        },
        menuItems: { e in
          var items = [ChatBubbleMenuItem(id: "emoji-\(e.id)", title: "表情回应…") {
            self.contextReactTarget = ReactionTarget(id: e.id)
          }]
          if root == nil && e.kind == "chat" {
            items.append(ChatBubbleMenuItem(id: "reply-\(e.id)", title: "回复 \(e.name)") {
              model.beginInlineReply(to: e)
            })
            let count = relatives(e).count
            if count > 0 {
              items.append(ChatBubbleMenuItem(id: "view-\(e.id)", title: "查看 \(count) 条回复") {
                self.openDiscussion(e.id)
              })
            }
            items.append(ChatBubbleMenuItem(id: "read-\(e.id)", title: "标记已读") {
              model.markThreadRead(e.id)
            })
          }
          return items
        })
        .id(identity)
        .popover(item: $contextReactTarget) { target in
          ReactionPopoverContent(model: model, targetID: target.id) { contextReactTarget = nil }
        }
        .overlay {
          if entries.isEmpty {
            if !model.stateLoaded { DiscussionSkeleton().allowsHitTesting(false) }
            else {
              EmptyStateView(kind: .firstUse, size: .panel, icon: "message-square",
                             title: "还没有发言",
                             description: "在这块画布下边聊边改，先说第一句吧。",
                             primaryTitle: "写第一句",
                             onPrimary: { composing = true })
                .padding(.horizontal, 12)
            }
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
        .modifier(DiscussionSharedGeometry(id: !reduceMotion && discussionSourceID == e.id ? "comment-\(e.id)" : nil,
                                           namespace: discussionNamespace, source: true))
    }.buttonStyle(.plain).accessibilityLabel(label).accessibilityFocused($commentFocusedID, equals: e.id)
  }

  private func byline(_ e: Entry) -> some View {
    HStack(spacing: 8) {
      FitLabel(e.name, font: .systemFont(ofSize: 12, weight: .semibold), color: PanelPalette.primary)
      Text(messageTime(e.time)).font(.caption).monospacedDigit().lineLimit(1).fixedSize().foregroundStyle(quiet)
    }
  }

  private var activities: some View {
    DiscussionList(entries: Array(model.entries.filter { $0.kind == "event" }.reversed()),
      row: { e in message(e, interactions: false) },
      empty: {
        EmptyStateView(kind: .firstUse, size: .panel, icon: "clock",
                       title: "暂无动态",
                       description: "成员的移动、选中和修改会出现在这里",
                       fillsContentArea: true, bottomReserve: 184)
      }, tail: { EmptyView() },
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
      tail: {
        if replies.isEmpty {
          EmptyStateView(kind: .firstUse, size: .row, icon: nil,
                         title: "还没有回复，在下方写下第一句", description: "")
        }
      },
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
        id: !reduceMotion && e.id == discussionSourceID && e.kind == "comment" ? "comment-\(e.id)" : nil,
        namespace: discussionNamespace, source: false))
  }

  private func reactionChips(_ entry: Entry) -> some View {
    let rows = Bridge.reactionRows(model.effectiveReactions(for: entry))
    return VStack(alignment: .trailing, spacing: 4) {
      ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
        HStack(spacing: 4) {
          ForEach(row) { r in chipButton(r, on: entry.id) }
        }
      }
    }
  }

  private func chipButton(_ r: Reaction, on id: Int) -> some View {
    Button { model.react(r.emoji, to: id) } label: {
      Text("\(r.emoji) \(r.count)").monospacedDigit().lineLimit(1).fixedSize().font(.caption)
        .foregroundStyle(ink)
        .padding(.horizontal, 7).padding(.vertical, 3)
        .background {
          ZStack {
            Capsule(style: .circular).fill(r.mine ? accent : Color(nsColor: PanelPalette.hairline))
            Capsule(style: .circular)
              .fill(r.mine ? Color(nsColor: PanelPalette.chipMineFill) : Color(nsColor: PanelPalette.surface))
              .padding(1)
          }
        }
    }
    .buttonStyle(QuietPressStyle(scale: 0.96))
    .contentTransition(reduceMotion ? .identity : .numericText())
    .animation(.easeOut(duration: 0.15), value: r.count)
    .accessibilityLabel("\(r.emoji)，\(r.count) 人，" + (r.mine ? "撤回回应" : "添加回应"))
  }

  private func reactionMenu(_ id: Int?) -> some View {
    ReactionPickerButton(model: model, targetID: id)
  }

  private var composer: some View {
    let replying = model.thread != nil || model.inlineReplyID != nil
    let comment = !replying && model.tab == .comments
    let key = model.draftKey
    let draft = Binding<String>(get: { model.drafts[key] ?? "" }, set: { model.drafts[key] = $0 })
    let hasDraft = !draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    let enabled = model.canPost && hasDraft && model.pending == nil
    let placeholder = replying ? "写回复…" : comment ? "写评论…" : "向房间发言…"
    return VStack(alignment: .leading, spacing: 6) {
      if let target = model.inlineReplyTarget {
        HStack(spacing: 6) {
          KubaiIcon("corner-up-left", size: 12, tint: accent)
          Text("回复 \(target.name)").font(.caption).fontWeight(.medium).lineLimit(1).fixedSize()
            .foregroundStyle(ink)
          Text(target.body).font(.caption).lineLimit(1).foregroundStyle(quiet)
          Spacer(minLength: 4)
          Button { model.cancelInlineReply() } label: {
            KubaiIcon("x", size: 11, tint: quiet)
              .frame(width: 24, height: 24).contentShape(Rectangle())
          }.buttonStyle(QuietPressStyle()).accessibilityLabel("取消回复目标")
        }
        .padding(.leading, 10).padding(.trailing, 4).frame(height: 32)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous)
          .fill(Color(nsColor: PanelPalette.raised)))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous)
          .strokeBorder(Color(nsColor: PanelPalette.hairline)))
      }
      if comment && model.inlineReplyID == nil && model.commentNeedsChatFallback && !centralCommentEmptyShowing {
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
            Button(switchTitle, action: switchToChatKeepingDraft).foregroundStyle(accent)
              .accessibilityLabel(switchTitle)
            Spacer(minLength: 0)
          }.buttonStyle(QuietPressStyle()).font(.caption).lineLimit(1).fixedSize()
        }
        .padding(.horizontal, 10).padding(.vertical, 7)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous)
          .fill(Color(nsColor: PanelPalette.raised).opacity(0.7)))
      }
      HStack(alignment: .center, spacing: 8) {
        Button { showEmojiPicker.toggle() } label: {
          let emojiShape = RoundedRectangle(cornerRadius: 10, style: .continuous)
          KubaiIcon("smile", size: 17, tint: Color(nsColor: PanelPalette.coralInk))
            .frame(width: 34, height: 34)
            .background(emojiShape.fill(Color(nsColor: PanelPalette.coralSoft)))
            .overlay(emojiShape.strokeBorder(Color(nsColor: PanelPalette.hairline)))
        }
        .buttonStyle(QuietPressStyle())
        .popover(isPresented: $showEmojiPicker) {
          EmojiPickerView(onPick: { emoji in
            model.drafts[key] = (model.drafts[key] ?? "") + emoji
            showEmojiPicker = false
            composing = true
          })
          .preferredColorScheme(.light)
        }
        .accessibilityLabel("插入表情")
        .help("插入表情")

        HStack(spacing: 6) {
          if comment && model.inlineReplyID == nil && !model.commentNeedsChatFallback {
            HStack(spacing: 2) {
              KubaiIcon(model.point == nil ? "palette" : "pin", size: 11, tint: accent)
                .padding(.leading, 6)
              FitLabel(model.point != nil ? "画布位置" : model.selection.first ?? "图层",
                       font: .systemFont(ofSize: 10), color: PanelPalette.secondary)
                .frame(maxWidth: 96)
              Button { model.point = nil } label: {
                KubaiIcon("x", size: 10, tint: quiet)
                  .frame(width: 24, height: 24).contentShape(Rectangle())
              }.buttonStyle(.plain).accessibilityLabel("取消画布位置")
                .opacity(model.point == nil ? 0 : 1)
                .disabled(model.point == nil).allowsHitTesting(model.point != nil)
              Button { model.overlay.placeComment() } label: {
                KubaiIcon("crosshair", size: 11, tint: accent)
                  .frame(width: 24, height: 24).contentShape(Rectangle())
              }.buttonStyle(.plain).help("画布选点")
                .accessibilityLabel("画布选点").disabled(!model.overlay.available)
            }
            .padding(.trailing, 2).frame(height: 28)
            .background(Capsule().fill(Color(nsColor: PanelPalette.raised)))
            .layoutPriority(1)
          }
          TextField(placeholder, text: draft).textFieldStyle(.plain).focused($composing)
            .foregroundStyle(ink)
            .onSubmit { model.post() }.accessibilityLabel(placeholder)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, 12).frame(height: 34)
        .background {
          ZStack {
            Capsule(style: .circular).fill(composing ? accent : Color(nsColor: PanelPalette.hairline))
            Capsule(style: .circular).fill(Color(nsColor: PanelPalette.surface)).padding(1)
          }
        }
        .frame(maxWidth: .infinity)

        let sendShape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        Button {
          model.post()
        } label: {
          PendingGlyph(active: model.pendingDraftKey == key) {
            KubaiIcon("arrow-up", size: 15, tint: enabled ? ink : quiet)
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
    }.padding(.horizontal, 16).padding(.top, 6).padding(.bottom, 10)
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
