import SwiftUI
import AppKit

enum MotionKind: String, CaseIterable, Identifiable {
  case popover = "弹层", navigation = "页面", toast = "复制确认", notice = "回复提醒", activity = "操作反馈", mark = "表情", preview = "悬浮预览"
  var id: Self { self }
  var defaults: MotionValues {
    switch self {
    case .popover: return .init(enter: 0.36, exit: 0.15, offset: 6, squash: 0.86, bounce: 1.45, damping: 28, stagger: 0.025)
    case .navigation: return .init(enter: 0.24, exit: 0.12, offset: 8, squash: 1, bounce: 1, damping: 32, stagger: 0.03)
    case .toast: return .init(enter: 0.26, exit: 0.14, offset: 12, squash: 0.96, bounce: 1, damping: 30, stagger: 0)
    case .notice: return .init(enter: 0.28, exit: 0.16, offset: 12, squash: 0.96, bounce: 1, damping: 30, stagger: 0.03)
    case .activity, .mark: return .init(enter: 0.16, exit: 0.14, offset: 4, squash: 0.97, bounce: 1, damping: 30, stagger: 0)
    case .preview: return .init(enter: 0.14, exit: 0.12, offset: 4, squash: 0.97, bounce: 1, damping: 30, stagger: 0)
    }
  }
}
struct MotionValues: Equatable, Codable {
  var enter: Double, exit: Double, offset: Double
  var squash: Double = 1
  var bounce: Double = 1
  var damping: Double = 30
  var stagger: Double = 0
  var speed: Double = 1
}
final class TogetherMotion: ObservableObject {
  static let shared = TogetherMotion()
  @Published var tokens: [MotionKind: MotionValues] = [:]
  @Published var slow = false
  @Published var replay: MotionKind?
  func values(_ kind: MotionKind) -> MotionValues { tokens[kind] ?? kind.defaults }
  func duration(_ kind: MotionKind, exiting: Bool = false) -> Double {
    let v = values(kind)
    return (exiting ? v.exit : v.enter) * v.speed * (slow ? 4 : 1)
  }
  func animation(_ kind: MotionKind, reduced: Bool, exiting: Bool = false) -> Animation {
    if reduced { return .easeOut(duration: 0.15) }
    let d = duration(kind, exiting: exiting)
    if exiting { return .easeIn(duration: d) }
    let v = values(kind)
    if kind == .popover && v.bounce > 1.01 {
      return .timingCurve(0.2, v.bounce, 0.35, 1, duration: d)
    }
    if kind == .toast || kind == .notice {
      let ratio = min(1.0, max(0.35, v.damping / (2.0 * sqrt(600.0))))
      let response = max(0.14, d * 0.95)
      return .spring(response: response, dampingFraction: ratio)
    }
    return .timingCurve(0.22, 1, 0.36, 1, duration: d)
  }
  func opacityDuration(_ kind: MotionKind, reduced: Bool, exiting: Bool = false) -> Double {
    reduced ? 0.15 : max(0.08, duration(kind, exiting: exiting) * (exiting ? 0.85 : 0.5))
  }
  func offset(_ kind: MotionKind) -> CGFloat { values(kind).offset }
  func squash(_ kind: MotionKind) -> CGFloat { values(kind).squash }
  func stagger(_ kind: MotionKind) -> Double {
    let v = values(kind)
    return v.stagger * v.speed * (slow ? 4 : 1)
  }
}

struct LivePageEntrance: ViewModifier {
  let key: String
  var kind: MotionKind = .navigation
  @ObservedObject private var motion = TogetherMotion.shared
  @Environment(\.accessibilityReduceMotion) private var reduced
  @State private var progress: Double = 1
  @State private var alpha: Double = 1
  func body(content: Content) -> some View {
    content
      .opacity(alpha)
      .offset(x: kind == .navigation && !reduced ? motion.offset(kind) * (1 - progress) : 0,
              y: kind == .notice && !reduced ? -motion.offset(kind) * (1 - progress) : 0)
      .onChange(of: key) { _, _ in play() }
      .onReceive(motion.$replay.dropFirst()) { if $0 == kind { play() } }
  }
  private func play() {
    var instant = Transaction(); instant.disablesAnimations = true
    withTransaction(instant) { progress = 0; alpha = 0 }
    DispatchQueue.main.async {
      withAnimation(motion.animation(kind, reduced: reduced)) { progress = 1 }
      withAnimation(.easeOut(duration: motion.opacityDuration(kind, reduced: reduced))) { alpha = 1 }
    }
  }
}

struct PopoverEntrance: ViewModifier {
  var anchor: UnitPoint = .top
  @ObservedObject private var motion = TogetherMotion.shared
  @Environment(\.accessibilityReduceMotion) private var reduced
  @State private var open = false
  @State private var contentVisible = false
  func body(content: Content) -> some View {
    let squashY = reduced ? 1 : motion.squash(.popover)
    let squashX = reduced ? 1 : 0.96
    let shift = reduced ? 0 : -motion.offset(.popover)
      content
      .opacity(open ? (contentVisible ? 1 : 0.72) : 0)
      .offset(y: open ? 0 : shift)
      .scaleEffect(x: open ? 1 : squashX, y: open ? 1 : squashY, anchor: anchor)
      .onAppear { play() }
      // Container leads; inner content follows by one stagger tick (kubai 027e).
      .onReceive(motion.$replay.dropFirst()) { if $0 == .popover { play() } }
  }
  private func play() {
    var instant = Transaction(); instant.disablesAnimations = true
    withTransaction(instant) { open = false; contentVisible = false }
    DispatchQueue.main.async {
      withAnimation(motion.animation(.popover, reduced: reduced)) { open = true }
      let lag = reduced ? 0 : motion.stagger(.popover)
      DispatchQueue.main.asyncAfter(deadline: .now() + lag) {
        withAnimation(.easeOut(duration: motion.opacityDuration(.popover, reduced: reduced))) { contentVisible = true }
      }
    }
  }
}

/// Instant pointer-down response (Apple Design §1, Emil press 0.97 / 120ms); reduced motion drops scale.
struct QuietPressStyle: ButtonStyle {
  var scale: CGFloat = 0.97
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  func makeBody(configuration: Configuration) -> some View {
    configuration.label
      .scaleEffect(configuration.isPressed && !reduceMotion ? scale : 1)
      .opacity(configuration.isPressed ? 0.86 : 1)
      .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
  }
}

// Choose the wait independently of the content so fast acknowledgements never flash a spinner.
struct PendingGlyph<Idle: View>: View {
  let active: Bool
  @ViewBuilder let idle: () -> Idle
  @State private var visible = false
  @State private var since = Date.distantPast
  var body: some View {
    idle().opacity(visible ? 0 : 1)
      .overlay { if visible { ProgressView().controlSize(.small).accessibilityLabel("正在处理") } }
      .task(id: active) {
        if active && !visible {
          try? await Task.sleep(for: .milliseconds(300))
          guard !Task.isCancelled else { return }
          since = Date(); visible = true
        } else if !active && visible {
          let remaining = 0.5 - Date().timeIntervalSince(since)
          if remaining > 0 { try? await Task.sleep(for: .seconds(remaining)) }
          if !Task.isCancelled { visible = false }
        }
      }
  }
}
struct DelayedSpinner: View {
  let active: Bool
  var body: some View { PendingGlyph(active: active) { Color.clear.frame(width: 16, height: 16) }.allowsHitTesting(false) }
}
struct LateStatus: View {
  let text: String
  var delay = 1.0
  @State private var show = false
  var body: some View {
    Text(text).font(.caption).foregroundStyle(Color(nsColor: PanelPalette.secondary)).opacity(show ? 1 : 0)
      .task { try? await Task.sleep(for: .seconds(delay)); if !Task.isCancelled { show = true } }
  }
}

struct DiscussionSkeleton: View {
  @Environment(\.accessibilityReduceMotion) private var reduced
  @State private var phase: CGFloat = -1
  var body: some View {
    let base = Color(nsColor: PanelPalette.raised)
    VStack(alignment: .leading, spacing: 0) {
      ForEach(0..<3, id: \.self) { idx in
        HStack(alignment: .top, spacing: 12) {
          Circle().fill(base).frame(width: 27, height: 27)
          VStack(alignment: .leading, spacing: 6) {
            RoundedRectangle(cornerRadius: 6, style: .continuous).fill(base).frame(width: idx == 1 ? 84 : 108, height: 10)
            RoundedRectangle(cornerRadius: 6, style: .continuous).fill(base).frame(width: idx == 2 ? 156 : 196, height: 12)
            RoundedRectangle(cornerRadius: 6, style: .continuous).fill(base).frame(width: idx == 0 ? 132 : 112, height: 12)
          }
          Spacer(minLength: 0)
        }
        .padding(.vertical, 12).padding(.horizontal, 16)
        Divider().padding(.leading, 52)
      }
    }
    .overlay {
      if !reduced {
        GeometryReader { geo in
          LinearGradient(colors: [.clear, Color(nsColor: PanelPalette.surface).opacity(0.85), .clear], startPoint: .leading, endPoint: .trailing)
            .frame(width: 180)
            .offset(x: phase * (geo.size.width + 180))
        }.allowsHitTesting(false).clipped()
      }
    }
    .onAppear {
      guard !reduced else { return }
      withAnimation(.linear(duration: 1.2).repeatForever(autoreverses: false)) { phase = 1 }
    }
    .accessibilityLabel("正在加载房间讨论")
  }
}

private struct AvailablePanelSize: EnvironmentKey {
  static let defaultValue = CGSize(width: 350, height: 570)
}
extension EnvironmentValues {
  var panelSize: CGSize {
    get { self[AvailablePanelSize.self] }
    set { self[AvailablePanelSize.self] = newValue }
  }
}
struct BoundedPopover<Content: View>: View {
  @Environment(\.panelSize) private var room
  let width: CGFloat
  @ViewBuilder var content: () -> Content
  var body: some View {
    // Stay inside window minus 16pt each side and never cover fixed top/bottom bars.
    let maxH = max(84, room.height - 176)
    ViewThatFits(in: .vertical) {
      content().fixedSize(horizontal: false, vertical: true)
      ScrollView { content() }
    }.frame(width: min(width, max(100, room.width - 32)))
      .frame(maxHeight: maxH, alignment: .topLeading)
      .fixedSize(horizontal: false, vertical: true)
  }
}

#if TOGETHER_TUNING
struct MotionEditor: View {
  @ObservedObject var motion = TogetherMotion.shared
  @State private var kind = MotionKind.popover
  private func overshootPeak(y1: Double) -> (percent: Double, atFraction: Double) {
    var bestY = 1.0, bestT = 1.0
    for i in 1...100 {
      let t = Double(i) / 100.0
      let u = 1 - t
      let y = 3 * u * u * t * y1 + 3 * u * t * t * 1.0 + t * t * t
      if y > bestY { bestY = y; bestT = t }
    }
    return ((bestY - 1.0) * 100.0, bestT)
  }
  var body: some View {
    let v = motion.values(kind)
    let peak = overshootPeak(y1: kind == .popover ? v.bounce : 1.0)
    VStack(alignment: .leading, spacing: 10) {
      Picker("组件", selection: $kind) { ForEach(MotionKind.allCases) { Text($0.rawValue).tag($0) } }
      slider("出现", \.enter, 0.08...0.6, "ms", factor: 1000)
      slider("消失", \.exit, 0.08...0.4, "ms", factor: 1000)
      slider("位移", \.offset, 0...24, "pt")
      if kind == .popover {
        slider("挤压", \.squash, 0.5...1.0, "×")
        slider("回弹", \.bounce, 1.0...2.2, "")
      }
      if kind == .toast || kind == .notice {
        slider("阻尼", \.damping, 16...50, "")
      }
      if kind == .navigation || kind == .notice || kind == .popover {
        slider("错峰", \.stagger, 0...0.08, "ms", factor: 1000)
      }
      slider("倍率", \.speed, 0.5...2, "×")
      Canvas { ctx, size in
        var path = Path()
        let baseline = size.height * 0.22
        let span = size.height * 0.72
        path.move(to: .init(x: 0, y: baseline + span))
        let c1y = baseline + span * (1 - (kind == .popover ? v.bounce : 1.0))
        path.addCurve(to: .init(x: size.width, y: baseline),
                      control1: .init(x: size.width * 0.2, y: c1y),
                      control2: .init(x: size.width * 0.35, y: baseline))
        ctx.stroke(path, with: .color(Color(nsColor: PanelPalette.accentText)), lineWidth: 2)
        if peak.percent > 0.2 {
          let px = size.width * peak.atFraction
          let py = baseline - span * (peak.percent / 100.0)
          ctx.fill(Path(ellipseIn: CGRect(x: px - 3, y: py - 3, width: 6, height: 6)), with: .color(Color(nsColor: PanelPalette.coralInk)))
        }
      }.frame(height: 52)
      HStack {
        Text("到达终点  \(Int(motion.duration(kind) * 1000)) ms").font(.caption).monospacedDigit()
        if peak.percent > 0.2 {
          Text(String(format: "峰值 +%.1f%% @ %d ms", peak.percent, Int(motion.duration(kind) * peak.atFraction * 1000)))
            .font(.caption).foregroundStyle(Color(nsColor: PanelPalette.coralInk)).monospacedDigit()
        }
      }
      HStack {
        Picker("播放速度", selection: $motion.slow) { Text("1×").tag(false); Text("0.25×").tag(true) }.pickerStyle(.segmented).labelsHidden()
        Button("重播") { motion.replay = kind }
        if v != kind.defaults {
          Button("重置") { motion.tokens[kind] = nil; motion.replay = kind }
        }
        Button("复制参数") {
          let encoder = JSONEncoder(); encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
          if let data = try? encoder.encode([kind.rawValue: v]), let text = String(data: data, encoding: .utf8) {
            NSPasteboard.general.clearContents(); NSPasteboard.general.setString(text, forType: .string)
          }
        }
      }
    }.padding(16).frame(width: 400).preferredColorScheme(.light)
  }
  private func slider(_ name: String, _ key: WritableKeyPath<MotionValues, Double>, _ range: ClosedRange<Double>, _ unit: String, factor: Double = 1) -> some View {
    let value = Binding(get: { motion.values(kind)[keyPath: key] }, set: { var v = motion.values(kind); v[keyPath: key] = $0; motion.tokens[kind] = v })
    return HStack {
      Text(name).frame(width: 44, alignment: .leading)
      Slider(value: value, in: range, onEditingChanged: { if !$0 { motion.replay = kind } })
        .background(GeometryReader { geo in
          Rectangle().fill(Color(nsColor: PanelPalette.muted)).frame(width: 1, height: 5)
            .offset(x: 8 + (geo.size.width - 16) * (kind.defaults[keyPath: key] - range.lowerBound) / (range.upperBound - range.lowerBound), y: geo.size.height - 3)
        })
      let fmt = (unit == "×" || unit.isEmpty) ? "%.2f %@" : "%.0f %@"
      Text(String(format: fmt, value.wrappedValue * factor, unit).trimmingCharacters(in: .whitespaces))
        .monospacedDigit().frame(width: 64, alignment: .trailing).padding(4).background(.quaternary, in: RoundedRectangle(cornerRadius: 4))
    }
  }
}
#endif


enum WaitStyle {
  static let full = Bundle.main.object(forInfoDictionaryKey: "TogetherWaitProfile") as? String != "entry"
}

struct RoomEntryAction: View {
  @ObservedObject var model: Bridge
  let joining: Bool
  let allowed: Bool
  let start: () -> Void
  @Environment(\.accessibilityReduceMotion) private var reduced
  @State private var phase = 0
  @State private var showStartup = false
  private var transferFraction: Double? {
    guard model.transferTotal > 0 else { return nil }
    return min(1, max(0, Double(model.transferLoaded) / Double(model.transferTotal)))
  }
  private func byteLabel(_ bytes: Int) -> String {
    if bytes >= 1024 * 1024 { return String(format: "%.1f MB", Double(bytes) / 1048576.0) }
    if bytes >= 1024 { return "\(bytes / 1024) KB" }
    return "\(bytes) B"
  }
  var body: some View {
    let hasProgress = model.busy && phase >= 1 && transferFraction != nil
    VStack(spacing: 8) {
      let entryEnabled = allowed && model.ready && !model.busy
      Button(action: start) {
        Text(joining ? "加入房间" : "创建房间").font(.system(size: 13, weight: .semibold)).lineLimit(1)
          .foregroundStyle(entryEnabled ? Color(nsColor: PanelPalette.ink) : Color(nsColor: PanelPalette.secondary))
          .frame(maxWidth: .infinity).frame(height: 38)
          .background(Capsule().fill(entryEnabled ? Color(nsColor: PanelPalette.accentFill) : Color(nsColor: PanelPalette.raised)))
          .overlay(Capsule().strokeBorder(entryEnabled ? Color.clear : Color(nsColor: PanelPalette.hairline)))
          .overlay(alignment: .trailing) {
            if model.busy && phase == 1 && !hasProgress {
              if reduced { Image(systemName: "hourglass").padding(.trailing, 12) }
              else { ProgressView().controlSize(.small).tint(Color(nsColor: PanelPalette.ink)).padding(.trailing, 12) }
            }
          }
      }.buttonStyle(QuietPressStyle(scale: 0.98))
        .disabled(!entryEnabled)
        .accessibilityValue(model.busy ? "正在处理" : "")
      VStack(alignment: .leading, spacing: 4) {
        HStack(spacing: 8) {
          if model.busy {
            if let frac = transferFraction, phase >= 1 {
              let pct = Int((frac * 100).rounded())
              let etaText = model.transferETA.map { "约 \($0) 秒" } ?? "正在估算…"
              Text("\(model.stage) \(pct)%  (\(byteLabel(model.transferLoaded))/\(byteLabel(model.transferTotal)) · \(etaText))")
                .font(.caption).monospacedDigit().lineLimit(2).foregroundStyle(Color(nsColor: PanelPalette.secondary))
            } else if phase >= 2 {
              Text(model.stage + (phase == 3 ? "，耗时较长，仍可取消" : "")).font(.caption).lineLimit(2)
                .foregroundStyle(Color(nsColor: PanelPalette.secondary))
            }
            Spacer(minLength: 0)
            Button("取消") { model.cancelStart() }.buttonStyle(.plain)
          } else if showStartup && !model.ready && model.error.isEmpty {
            Text("正在启动本地协作服务").font(.caption).foregroundStyle(Color(nsColor: PanelPalette.secondary))
          }
        }.font(.callout).frame(maxWidth: .infinity, alignment: .leading)
        if let frac = transferFraction, hasProgress {
          GeometryReader { geo in
            ZStack(alignment: .leading) {
              Capsule().fill(Color(nsColor: PanelPalette.raised))
              Capsule().fill(Color(nsColor: PanelPalette.accentFill)).frame(width: max(4, geo.size.width * frac))
                .overlay(Capsule().strokeBorder(Color(nsColor: PanelPalette.hairline)))
            }
          }.frame(height: 4).animation(reduced ? nil : .easeOut(duration: 0.16), value: frac)
        }
      }.frame(minHeight: 36, alignment: .topLeading)
    }
    .task(id: model.busy) {
      phase = 0
      guard model.busy else { return }
      do {
        try await Task.sleep(for: .milliseconds(300)); phase = 1
        try await Task.sleep(for: .milliseconds(700)); phase = 2
        try await Task.sleep(for: .seconds(9)); phase = 3
      } catch {}
    }
    .task(id: model.ready) {
      showStartup = false
      guard !model.ready else { return }
      do { try await Task.sleep(for: .milliseconds(300)); showStartup = true } catch {}
    }
  }
}
