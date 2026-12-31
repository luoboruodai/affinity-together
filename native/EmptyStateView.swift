import AppKit
import SwiftUI

enum EmptyStateKind: String, Equatable {
  case firstUse, noResults, allDone, failed, noAccess
}

enum EmptyStateSize: Equatable {
  case panel, card, row
}

enum EmptyStateCopy {
  /// Maps raw transport/server strings into person's words; raw detail belongs in popovers/logs.
  static func errorTitle(_ raw: String) -> String {
    let s = raw.lowercased()
    if s.contains("econnreset") || s.contains("socket") || s.contains("closed") || raw.contains("已退出") || raw.contains("已关闭") {
      return "连接断开了"
    }
    if s.contains("timeout") || s.contains("timedout") || s.contains("超时") { return "连接超时了" }
    if s.contains("enotfound") || s.contains("eai_again") || s.contains("network") || raw.contains("网络") {
      return "网络连接不可用"
    }
    if raw.contains("需要 Node") { return "协作服务未就绪" }
    if raw.contains("令牌") || raw.contains("房间不存在") { return "房间令牌有问题" }
    return "暂时连不上房间"
  }

  /// In-room status bar title: keeps specific/network mappings, but labels
  /// unmatched in-room failures (e.g. file writes) as an incomplete action
  /// instead of implying the room connection dropped.
  static func roomErrorTitle(_ raw: String) -> String {
    let title = errorTitle(raw)
    guard title == "暂时连不上房间" else { return title }
    let lower = raw.localizedLowercase
    if raw.contains("断开") || raw.contains("重连") || lower.contains("offline") { return "连接断开了" }
    return "操作未完成"
  }

  static func errorReassurance(_ raw: String) -> String {
    let title = errorTitle(raw)
    if title == "协作服务未就绪" { return "需要本机安装 Node.js 22 或更新版本，安装后重新打开面板。" }
    if title == "房间令牌有问题" { return "核对一下 10 位房间令牌，或让房主重新发一次。" }
    if title == "网络连接不可用" { return "检查网络或系统代理后重试，本地输入的草稿还在。" }
    return "连接恢复后会自动重新同步，本地输入的草稿还在。"
  }
}

struct EmptyStateView: View {
  let kind: EmptyStateKind
  let size: EmptyStateSize
  let icon: String?
  let title: String
  let description: String
  var primaryTitle: String? = nil
  var primaryEnabled: Bool = true
  var onPrimary: (() -> Void)? = nil
  var secondaryTitle: String? = nil
  var onSecondary: (() -> Void)? = nil
  var footnote: String? = nil
  var fillsContentArea: Bool = false
  var bottomReserve: CGFloat = 236

  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @Environment(\.panelSize) private var panelSize
  @State private var appeared = false

  var body: some View {
    Group {
      switch size {
      case .row: rowBody
      case .card, .panel: centeredBody
      }
    }
    .opacity(appeared ? 1 : 0)
    .offset(y: !appeared && !reduceMotion ? 6 : 0)
    .onAppear {
      withAnimation(.easeOut(duration: reduceMotion ? 0.15 : 0.3)) { appeared = true }
      if kind == .noResults {
        NSAccessibility.post(element: NSApplication.shared, notification: .announcementRequested,
                             userInfo: [.announcement: title, .priority: NSAccessibilityPriorityLevel.low.rawValue])
      }
    }
    .accessibilityElement(children: .contain)
  }

  private var tile: some View {
    let isAlert = kind == .failed
    let tileSize: CGFloat = size == .panel ? 60 : 48
    let iconSize: CGFloat = size == .panel ? 26 : 21
    let shape = RoundedRectangle(cornerRadius: size == .panel ? 18 : 14, style: .continuous)
    return ZStack {
      shape.fill(isAlert ? Color(nsColor: PanelPalette.coralSoft)
                 : Color(nsColor: PanelPalette.accentFill).opacity(0.3))
      shape.strokeBorder(Color(nsColor: PanelPalette.hairline).opacity(0.8), lineWidth: 1)
      KubaiIcon(icon ?? "message-circle", size: iconSize,
                tint: isAlert ? Color(nsColor: PanelPalette.coralInk) : Color(nsColor: PanelPalette.accentText))
    }
    .frame(width: tileSize, height: tileSize)
    .accessibilityHidden(true)
  }

  private var centeredBody: some View {
    VStack(spacing: 0) {
      if icon != nil { tile }
      Text(title)
        .font(.system(size: size == .panel ? 14 : 13, weight: .semibold))
        .foregroundStyle(Color(nsColor: PanelPalette.ink))
        .multilineTextAlignment(.center)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.top, icon != nil ? 14 : 0)
      if !description.isEmpty {
        Text(description)
          .font(.system(size: 12))
          .foregroundStyle(Color(nsColor: PanelPalette.secondary))
          .multilineTextAlignment(.center)
          .lineSpacing(2)
          .fixedSize(horizontal: false, vertical: true)
          .padding(.top, 6)
          .padding(.horizontal, 8)
      }
      if primaryTitle != nil || secondaryTitle != nil {
        HStack(spacing: 12) {
          if let primaryTitle, onPrimary != nil {
            Button(primaryTitle, action: onPrimary!)
              .buttonStyle(.plain)
              .font(.system(size: 12, weight: .semibold))
              .foregroundStyle(primaryEnabled ? Color(nsColor: PanelPalette.ink) : Color(nsColor: PanelPalette.secondary))
              .padding(.horizontal, 14).frame(minHeight: 28)
              .background(Capsule().fill(primaryEnabled
                         ? Color(nsColor: PanelPalette.accentFill) : Color(nsColor: PanelPalette.raised)))
              .overlay(Capsule().strokeBorder(primaryEnabled ? Color.clear : Color(nsColor: PanelPalette.hairline)))
              .disabled(!primaryEnabled)
          }
          if let secondaryTitle, let onSecondary {
            Button(secondaryTitle, action: onSecondary)
              .buttonStyle(QuietPressStyle())
              .font(.system(size: 12, weight: .medium))
              .foregroundStyle(Color(nsColor: PanelPalette.accentText))
              .frame(minHeight: 28).padding(.horizontal, 4)
          }
        }
        .padding(.top, 14)
      }
      if let footnote, !footnote.isEmpty {
        Text(footnote)
          .font(.system(size: 11))
          .foregroundStyle(Color(nsColor: PanelPalette.secondary))
          .multilineTextAlignment(.center)
          .fixedSize(horizontal: false, vertical: true)
          .padding(.top, 8)
      }
    }
    .padding(.horizontal, 20)
    .padding(.vertical, 24)
    .frame(maxWidth: .infinity)
    .frame(height: fillsContentArea ? max(220, panelSize.height - bottomReserve) : nil, alignment: .center)
    .transition(.opacity)
  }

  private var rowBody: some View {
    HStack(spacing: 6) {
      if let icon {
        KubaiIcon(icon, size: 13, tint: Color(nsColor: PanelPalette.secondary))
      }
      Text(title)
        .font(.system(size: 11.5))
        .foregroundStyle(Color(nsColor: PanelPalette.secondary))
        .lineLimit(1).truncationMode(.tail)
      Spacer(minLength: 6)
      if let primaryTitle, let onPrimary {
        Button(primaryTitle, action: onPrimary)
          .buttonStyle(QuietPressStyle())
          .font(.system(size: 11, weight: .semibold))
          .foregroundStyle(primaryEnabled ? Color(nsColor: PanelPalette.accentText) : Color(nsColor: PanelPalette.secondary))
          .padding(.horizontal, 6).frame(minHeight: 24)
          .background(RoundedRectangle(cornerRadius: 6, style: .continuous)
            .fill(primaryEnabled ? Color(nsColor: PanelPalette.accentFill).opacity(0.38) : Color.clear))
          .disabled(!primaryEnabled)
      }
    }
    .padding(.horizontal, 14)
    .padding(.vertical, 10)
    .frame(maxWidth: .infinity, alignment: .leading)
  }
}
