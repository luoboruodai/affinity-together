import AppKit
import SwiftUI

enum StatusBarMode: String, Equatable { case normal, progress, warning }

enum StatusProgress {
  static func fraction(loaded: Int, total: Int) -> Double? {
    guard total > 0 else { return nil }
    return min(1, max(0, Double(loaded) / Double(total)))
  }

  static func percentText(_ fraction: Double?) -> String {
    guard let fraction else { return "" }
    return "\(Int((min(1, max(0, fraction)) * 100).rounded()))%"
  }

  static func etaText(_ seconds: Int?) -> String {
    guard let seconds, seconds >= 0 else { return "" }
    if seconds == 0 { return "即将完成" }
    if seconds < 60 { return "约 \(seconds) 秒" }
    let minutes = seconds / 60
    let rest = seconds % 60
    return rest == 0 ? "约 \(minutes) 分" : "约 \(minutes) 分 \(rest) 秒"
  }

  static func byteLabel(_ bytes: Int) -> String {
    if bytes >= 1024 * 1024 { return String(format: "%.1f MB", Double(bytes) / 1048576.0) }
    if bytes >= 1024 { return "\(bytes / 1024) KB" }
    return "\(max(0, bytes)) B"
  }

  static func isAligned(_ alignment: String) -> Bool {
    alignment.contains("已自动识别对齐") || alignment.contains("已对齐") || alignment.contains("画布尺寸")
  }

}

struct StatusBarPresentation: Equatable {
  let mode: StatusBarMode
  let title: String
  let detail: String
  let icon: String
  let showsDot: Bool
  let progress: Double?
  let percentText: String
  let etaText: String
  let showsResume: Bool
  let canCancel: Bool

  static func make(connected: Bool, spectator: Bool, leaving: Bool, roomClosed: Bool,
                   busy: Bool, stage: String, syncStage: String, restoring: Bool, stateLoaded: Bool,
                   transferLoaded: Int, transferTotal: Int, transferETA: Int?,
                   pause: String, status: String, error: String,
                   alignment: String, onlineCount: Int,
                   followingName: String?, localShareActive: Bool, followStatus: String) -> StatusBarPresentation {
    let cleanPause = pause.trimmingCharacters(in: .whitespacesAndNewlines)
    let cleanStatus = status.trimmingCharacters(in: .whitespacesAndNewlines)
    let cleanError = error.trimmingCharacters(in: .whitespacesAndNewlines)
    let fraction = StatusProgress.fraction(loaded: transferLoaded, total: transferTotal)
    let byteDetail = transferTotal > 0
      ? "\(StatusProgress.byteLabel(transferLoaded)) / \(StatusProgress.byteLabel(transferTotal))"
      : ""

    if roomClosed {
      return .init(mode: .warning, title: "房间已结束",
                   detail: "房主已结束这个房间。已有讨论仍可查看，离开房间后可加入新房间。",
                   icon: "info", showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }

    var progressTitle: String? = nil
    if busy { progressTitle = stage.isEmpty ? "正在准备" : stage }
    else if !syncStage.isEmpty { progressTitle = syncStage }
    else if restoring { progressTitle = "正在检查并恢复同步…" }
    else if alignment.contains("正在对齐") { progressTitle = "正在对齐画布…" }
    else if connected && !stateLoaded { progressTitle = "正在读取房间数据…" }
    if let progressTitle {
      let detailParts = [byteDetail, StatusProgress.etaText(fraction == nil ? nil : transferETA)].filter { !$0.isEmpty }
      return .init(mode: .progress, title: progressTitle,
                   detail: detailParts.isEmpty ? progressTitle : "\(progressTitle) · \(detailParts.joined(separator: " · "))",
                   icon: "loader-circle", showsDot: false, progress: fraction,
                   percentText: StatusProgress.percentText(fraction),
                   etaText: fraction != nil ? StatusProgress.etaText(transferETA) : "",
                   showsResume: false, canCancel: busy)
    }

    if !cleanPause.isEmpty || !cleanStatus.isEmpty || !cleanError.isEmpty {
      let rawParts = [cleanPause, cleanStatus, cleanError].filter { !$0.isEmpty }
      var friendly = EmptyStateCopy.roomErrorTitle(cleanError)
      if !cleanPause.isEmpty { friendly = "画布同步已暂停" }
      else if !cleanStatus.isEmpty {
        let lower = cleanStatus.localizedLowercase
        friendly = cleanStatus.contains("断开") || cleanStatus.contains("重连") || lower.contains("offline")
          ? "连接中断，正在重连" : "网络连接有波动"
      }
      return .init(mode: .warning, title: friendly, detail: rawParts.joined(separator: "\n\n"),
                   icon: "circle-alert", showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: !cleanPause.isEmpty, canCancel: false)
    }

    if leaving {
      return .init(mode: .normal, title: "正在离开房间…", detail: "正在离开当前房间",
                   icon: "clock", showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }
    if spectator {
      return .init(mode: .normal, title: "仅聊天 · 文档不同",
                   detail: "仅聊天模式未下载或写入对方图层，聊天与回应照常",
                   icon: "message-circle", showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }
    if let followingName, !followingName.isEmpty {
      return .init(mode: .normal, title: "跟随\(followingName)中",
                   detail: followStatus.isEmpty ? "正在跟随 \(followingName) 的画布视角" : followStatus,
                   icon: "cursor", showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }
    if localShareActive {
      return .init(mode: .normal, title: "正在分享本端视角",
                   detail: followStatus.isEmpty ? "成员可将画布对齐到你的视角" : followStatus,
                   icon: "eye", showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }
    if !followStatus.isEmpty {
      return .init(mode: .normal, title: followStatus, detail: followStatus,
                   icon: followStatus.contains("未能") || followStatus.contains("无法") ? "info" : "crosshair",
                   showsDot: false, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }
    if StatusProgress.isAligned(alignment) {
      return .init(mode: .normal, title: "已对齐 · \(onlineCount) 人在线", detail: alignment,
                   icon: "", showsDot: true, progress: nil, percentText: "", etaText: "",
                   showsResume: false, canCancel: false)
    }
    return .init(mode: .normal, title: "已连接 · \(onlineCount) 人在线",
                 detail: alignment.isEmpty ? "画布尚未对齐" : alignment,
                 icon: "", showsDot: true, progress: nil, percentText: "", etaText: "",
                 showsResume: false, canCancel: false)
  }
}

struct S2MenuItem: Identifiable {
  let id: String
  let title: String
  var enabled: Bool = true
  var checked: Bool? = nil
  var warning: Bool = false
  let action: () -> Void
}

/// Custom popover menu so Kubai icons keep exact size/tint (native NSMenu overrides them to thick black).
struct S2MenuButton<Label: View>: View {
  let sections: [[S2MenuItem]]
  var width: CGFloat = 210
  let labelText: String
  var valueText: String = ""
  let helpText: String
  @ViewBuilder let label: () -> Label
  @State private var open = false

  var body: some View {
    Button { open.toggle() } label: { label() }
      .buttonStyle(QuietPressStyle(scale: 0.95))
      .accessibilityLabel(labelText)
      .accessibilityValue(valueText)
      .help(helpText)
      .popover(isPresented: $open) {
        VStack(alignment: .leading, spacing: 2) {
          ForEach(Array(sections.enumerated()), id: \.offset) { index, section in
            if index > 0 {
              Divider().overlay(Color(nsColor: PanelPalette.hairline)).padding(.vertical, 3)
            }
            ForEach(section) { item in
              Button {
                guard item.enabled else { return }
                open = false
                item.action()
              } label: {
                HStack(spacing: 8) {
                  Text(item.title)
                    .font(.system(size: 12, weight: item.checked == true ? .semibold : .regular))
                    .foregroundStyle(!item.enabled ? Color(nsColor: PanelPalette.secondary).opacity(0.7)
                                     : item.warning ? Color(nsColor: PanelPalette.coralInk)
                                     : Color(nsColor: PanelPalette.ink))
                    .lineLimit(1)
                  Spacer(minLength: 10)
                  if item.checked == true {
                    KubaiIcon("check", size: 12, tint: Color(nsColor: PanelPalette.accentText))
                  }
                }
                .padding(.horizontal, 10).frame(maxWidth: .infinity, minHeight: 30, alignment: .leading)
                .contentShape(Rectangle())
              }
              .buttonStyle(S2MenuRowStyle())
              .disabled(!item.enabled)
              .accessibilityLabel(item.title)
              .accessibilityValue(item.checked.map { $0 ? "已选中" : "未选中" } ?? "")
            }
          }
        }
        .padding(6)
        .frame(width: width)
        .background(Color(nsColor: PanelPalette.surface))
        .preferredColorScheme(.light)
      }
  }
}

private struct S2MenuRowStyle: ButtonStyle {
  @State private var hovering = false
  func makeBody(configuration: Configuration) -> some View {
    configuration.label
      .background(RoundedRectangle(cornerRadius: 6, style: .continuous)
        .fill(hovering && !configuration.isPressed ? Color(nsColor: PanelPalette.raised) : (configuration.isPressed ? Color(nsColor: PanelPalette.raised) : Color.clear)))
      .onHover { hovering = $0 }
  }
}

/// Shared capsule progress bar used by lobby start and in-room sync/align transitions.
struct StatusProgressCapsule: View {
  let title: String
  let fraction: Double?
  let percentText: String
  let etaText: String
  var detail: String = ""
  var height: CGFloat = 30
  var cancel: (() -> Void)? = nil
  var onTap: (() -> Void)? = nil

  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @State private var indeterminatePhase: CGFloat = 0

  private let ink = Color(nsColor: PanelPalette.ink)
  private let secondary = Color(nsColor: PanelPalette.secondary)
  private let accentText = Color(nsColor: PanelPalette.accentText)

  var body: some View {
    let shape = Capsule(style: .continuous)
    ZStack(alignment: .leading) {
      Capsule(style: .circular).fill(Color(nsColor: PanelPalette.hairline))
      shape.fill(Color(nsColor: PanelPalette.surface)).padding(1)
      GeometryReader { geo in
        let trackWidth = max(0, geo.size.width)
        let trackHeight = max(0, geo.size.height)
        ZStack(alignment: .topLeading) {
          if let fraction {
            let clamped = min(1, max(0, fraction))
            let fillWidth = min(trackWidth, trackWidth * clamped)
            shape.fill(Color(nsColor: PanelPalette.accentFill).opacity(0.72))
              .frame(width: fillWidth, height: trackHeight, alignment: .leading)
          } else {
            let segmentWidth = min(trackWidth, max(min(44, trackWidth), trackWidth * 0.32))
            let travel = max(0, trackWidth - segmentWidth)
            let offsetX = reduceMotion ? travel * 0.5 : indeterminatePhase * travel
            shape.fill(Color(nsColor: PanelPalette.accentFill).opacity(0.5))
              .frame(width: segmentWidth, height: trackHeight, alignment: .leading)
              .offset(x: offsetX)
          }
        }
        .frame(width: trackWidth, height: trackHeight, alignment: .topLeading)
      }
      .padding(1)
      .allowsHitTesting(false)

      HStack(spacing: 6) {
        Text(title)
          .font(.system(size: 11, weight: .medium))
          .foregroundStyle(ink)
          .lineLimit(1)
          .truncationMode(.tail)
          .layoutPriority(0)
        Spacer(minLength: 4)
        ViewThatFits(in: .horizontal) {
          HStack(spacing: 6) { percentLabel; etaLabel }
          percentLabel
        }
        if let cancel {
          Button(action: cancel) {
            Text("取消")
              .font(.system(size: 11, weight: .medium))
              .foregroundStyle(accentText)
              .padding(.horizontal, 4)
              .frame(minWidth: 28, minHeight: 24)
              .contentShape(Rectangle())
          }
          .buttonStyle(QuietPressStyle(scale: 0.96))
          .fixedSize()
          .layoutPriority(3)
          .accessibilityLabel("取消当前操作")
          .help("取消")
        }
      }
      .padding(.leading, 12).padding(.trailing, cancel == nil ? 12 : 8)
    }
    .frame(height: height)
    .clipShape(shape)
    .contentShape(shape)
    .onTapGesture { onTap?() }
    .onAppear { startIndeterminate() }
    .onChange(of: fraction == nil) { _, _ in startIndeterminate() }
    .onChange(of: reduceMotion) { _, _ in startIndeterminate() }
    .animation(reduceMotion ? nil : .easeOut(duration: 0.18), value: fraction ?? 0)
    .accessibilityElement(children: .contain)
  }

  @ViewBuilder private var percentLabel: some View {
    if !percentText.isEmpty {
      Text(percentText)
        .font(.system(size: 11, weight: .semibold).monospacedDigit())
        .foregroundStyle(ink)
        .fixedSize().layoutPriority(2)
    }
  }

  @ViewBuilder private var etaLabel: some View {
    if !etaText.isEmpty {
      Text(etaText)
        .font(.system(size: 11).monospacedDigit())
        .foregroundStyle(secondary)
        .fixedSize().layoutPriority(1)
    }
  }

  private func startIndeterminate() {
    if fraction == nil && !reduceMotion {
      var reset = Transaction()
      reset.disablesAnimations = true
      withTransaction(reset) { indeterminatePhase = 0 }
      DispatchQueue.main.async {
        withAnimation(.easeInOut(duration: 1.1).repeatForever(autoreverses: true)) {
          indeterminatePhase = 1
        }
      }
    } else {
      var reset = Transaction()
      reset.disablesAnimations = true
      withTransaction(reset) { indeterminatePhase = 0 }
    }
  }
}

struct StatusBarView: View {
  @ObservedObject var model: Bridge
  @ObservedObject private var follow: ViewFollow
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @State private var details = false

  init(model: Bridge) {
    self.model = model
    _follow = ObservedObject(wrappedValue: model.viewFollowController)
  }

  private var followingName: String? {
    guard let id = follow.followingMemberID else { return nil }
    return model.people.first(where: { $0.id == id })?.name ?? "成员"
  }

  private var state: StatusBarPresentation {
    StatusBarPresentation.make(
      connected: model.connected, spectator: model.spectator, leaving: model.leaving,
      roomClosed: model.roomClosed, busy: model.busy, stage: model.stage,
      syncStage: model.syncStage, restoring: model.restoring, stateLoaded: model.stateLoaded,
      transferLoaded: model.transferLoaded, transferTotal: model.transferTotal,
      transferETA: model.transferETA, pause: model.pause, status: model.status,
      error: model.error, alignment: model.alignment, onlineCount: model.people.count,
      followingName: followingName, localShareActive: follow.localShareActive,
      followStatus: follow.lastStatus)
  }

  var body: some View {
    Group {
      switch state.mode {
      case .progress:
        StatusProgressCapsule(
          title: state.title, fraction: state.progress,
          percentText: state.percentText, etaText: state.etaText, detail: state.detail,
          height: 28, cancel: state.canCancel ? { model.cancelStart() } : nil,
          onTap: state.canCancel ? nil : { details.toggle() })
          .popover(isPresented: $details) { detailPopover }
          .accessibilityLabel(state.title)
          .accessibilityValue([state.percentText, state.etaText].filter { !$0.isEmpty }.joined(separator: "，"))
      case .warning:
        warningBar
      case .normal:
        normalBar
      }
    }
    .animation(reduceMotion ? nil : .spring(response: 0.3, dampingFraction: 0.9),
               value: state.mode)
    .onChange(of: state.mode) { _, mode in if mode != .warning { details = false } }
  }

  private var normalBar: some View {
    HStack(spacing: 4) {
      Button { details.toggle() } label: {
        HStack(spacing: 7) {
          if state.showsDot {
            Circle().fill(Color(nsColor: PanelPalette.online)).frame(width: 7, height: 7)
              .overlay(Circle().strokeBorder(Color(nsColor: PanelPalette.surface), lineWidth: 1.5))
          } else {
            KubaiIcon(state.icon.isEmpty ? "info" : state.icon, size: 13,
                      tint: Color(nsColor: PanelPalette.accentText))
          }
          Text(state.title)
            .font(.system(size: 11, weight: .medium))
            .foregroundStyle(Color(nsColor: PanelPalette.ink))
            .lineLimit(1).truncationMode(.tail)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
      }
      .buttonStyle(.plain)
      .accessibilityLabel(state.title)
      .accessibilityHint("点击查看画布与视角详情")
      Spacer(minLength: 4)
      if !model.spectator {
        iconAction("crosshair", label: "自动对齐画布", enabled: !model.leaving && model.connected,
                   hint: model.overlay.available ? "自动识别跨页并对齐画布" : "尚未检测到 Affinity 画布，点击尝试自动识别") {
          model.autoAlignCanvas()
        }
        S2MenuButton(sections: [followMenuSection], width: 204,
                     labelText: "跟随与视角菜单",
                     valueText: follow.followingMemberID != nil ? "跟随中" : "",
                     helpText: "跟随成员或退出跟随") {
          let active = follow.followingMemberID != nil
          KubaiIcon(active ? "cursor" : "users", size: 14,
                    tint: active ? Color(nsColor: PanelPalette.accentText) : Color(nsColor: PanelPalette.secondary))
            .frame(width: 24, height: 24)
            .background(RoundedRectangle(cornerRadius: 6, style: .continuous)
              .fill(active ? Color(nsColor: PanelPalette.accentFill).opacity(0.45) : Color.clear))
            .contentShape(Rectangle())
        }
      }
      S2MenuButton(sections: settingsMenuSections, width: 214,
                   labelText: "画布与视角设置", helpText: "画布对齐与视角选项") {
        KubaiIcon("sliders", size: 14, tint: Color(nsColor: PanelPalette.secondary))
          .frame(width: 24, height: 24).contentShape(Rectangle())
      }
    }
    .padding(.leading, 10).padding(.trailing, 6)
    .frame(height: 28)
    .background(RoundedRectangle(cornerRadius: 10, style: .continuous)
      .fill(Color(nsColor: PanelPalette.raised).opacity(0.72)))
    .accessibilityElement(children: .contain)
    .popover(isPresented: $details) { detailPopover }
    .help(state.detail)
  }

  private var followMenuSection: [S2MenuItem] {
    var items: [S2MenuItem] = model.followCandidates.map { person in
      let isCurrent = follow.followingMemberID == person.id
      return S2MenuItem(id: "follow-" + person.id, title: "跟随 \(person.name)", checked: isCurrent) {
        if isCurrent { model.stopFollowing() } else { model.followMember(person.id) }
      }
    }
    if items.isEmpty {
      items.append(S2MenuItem(id: "no-candidates", title: "暂无可跟随成员", enabled: false) {})
    }
    items.append(S2MenuItem(id: "stop-follow", title: "退出跟随",
                            enabled: follow.followingMemberID != nil) { model.stopFollowing() })
    return items
  }

  private var settingsMenuSections: [[S2MenuItem]] {
    [[
      S2MenuItem(id: "auto-align", title: "自动识别对齐", enabled: !model.spectator && model.connected) {
        model.autoAlignCanvas()
      },
      S2MenuItem(id: "manual-align", title: "两点框选对齐画布…",
                 enabled: !model.spectator && model.overlay.available) { model.manualCalibrateCanvas() },
    ], [
      S2MenuItem(id: "share-align", title: "对齐并分享视角", enabled: !model.spectator && model.connected) {
        model.autoAlignAndShareView()
      },
      S2MenuItem(id: "stop-share", title: "停止分享视角", enabled: follow.localShareActive) {
        model.stopFollowing()
      },
    ]]
  }

  private func iconAction(_ icon: String, label: String, enabled: Bool, hint: String,
                          action: @escaping () -> Void) -> some View {
    Button(action: action) {
      KubaiIcon(icon, size: 14, tint: enabled ? Color(nsColor: PanelPalette.secondary) : Color(nsColor: PanelPalette.muted))
        .frame(width: 24, height: 24).contentShape(Rectangle())
    }
    .buttonStyle(QuietPressStyle(scale: 0.94))
    .disabled(!enabled)
    .opacity(enabled ? 1 : 0.55)
    .accessibilityLabel(label)
    .help(enabled ? hint : "当前不可用：\(hint)")
  }

  private var warningBar: some View {
    HStack(spacing: 6) {
      KubaiIcon(state.icon, size: 13, tint: Color(nsColor: PanelPalette.coralInk))
      Button { details.toggle() } label: {
        Text(state.title)
          .font(.system(size: 11, weight: .medium))
          .foregroundStyle(Color(nsColor: PanelPalette.coralInk))
          .lineLimit(1).truncationMode(.tail)
          .frame(maxWidth: .infinity, alignment: .leading)
          .contentShape(Rectangle())
      }
      .buttonStyle(.plain)
      .accessibilityLabel(state.title)
      .accessibilityHint("点击查看详情与复制")
      .help(state.detail)
      if state.showsResume {
        Button {
          model.restoring = true
          model.send(["op": "resume"])
        } label: {
          PendingGlyph(active: model.restoring) {
            Text("恢复").font(.system(size: 11, weight: .semibold))
          }
          .foregroundStyle(Color(nsColor: PanelPalette.ink))
          .padding(.horizontal, 9).frame(height: 22)
          .background(Capsule().fill(Color(nsColor: PanelPalette.surface)))
          .overlay(Capsule().strokeBorder(Color(nsColor: PanelPalette.hairline)))
          .frame(minWidth: 40, minHeight: 24).contentShape(Rectangle())
        }
        .buttonStyle(QuietPressStyle(scale: 0.96))
        .disabled(model.restoring)
        .accessibilityLabel("恢复同步")
      }
    }
    .padding(.leading, 9).padding(.trailing, state.showsResume ? 4 : 10)
    .frame(height: 28)
    .background(RoundedRectangle(cornerRadius: 10, style: .continuous)
      .fill(Color(nsColor: PanelPalette.coralSoft)))
    .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous)
      .strokeBorder(Color(nsColor: PanelPalette.coralFill).opacity(0.35), lineWidth: 1))
    .popover(isPresented: $details) { detailPopover }
  }

  private var detailPopover: some View {
    BoundedPopover(width: 280) {
      VStack(alignment: .leading, spacing: 10) {
        HStack(spacing: 6) {
          KubaiIcon(state.mode == .warning ? "circle-alert" : "info", size: 13,
                    tint: state.mode == .warning ? Color(nsColor: PanelPalette.coralInk) : Color(nsColor: PanelPalette.accentText))
          Text(state.mode == .warning ? "连接详情" : "当前状态")
            .font(.system(size: 12, weight: .semibold))
            .foregroundStyle(Color(nsColor: PanelPalette.ink))
        }
        Text(state.mode == .warning ? state.detail : [model.alignment, follow.lastStatus, state.detail].filter { !$0.isEmpty }.joined(separator: "\n"))
          .font(.system(size: 11.5))
          .foregroundStyle(Color(nsColor: PanelPalette.secondary))
          .fixedSize(horizontal: false, vertical: true)
          .textSelection(.enabled)
          .frame(maxWidth: .infinity, alignment: .leading)
        HStack(spacing: 12) {
          Button("复制详情") {
            _ = model.copy(state.mode == .warning ? state.detail : model.alignment)
          }
          .buttonStyle(QuietPressStyle()).font(.caption)
          .foregroundStyle(Color(nsColor: PanelPalette.accentText))
          if state.showsResume {
            Button("恢复同步") {
              model.restoring = true
              model.send(["op": "resume"])
              details = false
            }
            .buttonStyle(QuietPressStyle()).font(.caption)
            .foregroundStyle(Color(nsColor: PanelPalette.accentText))
            .disabled(model.restoring)
          }
          Spacer(minLength: 0)
        }
      }
      .padding(12)
    }
    .preferredColorScheme(.light)
  }
}
