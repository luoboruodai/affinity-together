import SwiftUI
import AppKit

enum MotionKind: String, CaseIterable, Identifiable {
  case navigation = "页面", toast = "复制确认", notice = "回复提醒", activity = "操作反馈", mark = "表情", preview = "悬浮预览"
  var id: Self { self }
  var defaults: MotionValues {
    switch self {
    case .navigation: return .init(enter: 0.24, exit: 0.12, offset: 8)
    case .toast: return .init(enter: 0.22, exit: 0.12, offset: 8)
    case .notice: return .init(enter: 0.28, exit: 0.16, offset: 12)
    case .activity, .mark: return .init(enter: 0.16, exit: 0.14, offset: 4)
    case .preview: return .init(enter: 0.14, exit: 0.12, offset: 4)
    }
  }
}
struct MotionValues: Equatable, Codable {
  var enter: Double, exit: Double, offset: Double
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
    reduced ? .easeOut(duration: 0.15) : .timingCurve(0.22, 1, 0.36, 1, duration: duration(kind, exiting: exiting))
  }
  func offset(_ kind: MotionKind) -> CGFloat { values(kind).offset }
}

struct LivePageEntrance: ViewModifier {
  let key: String
  var kind: MotionKind = .navigation
  @ObservedObject private var motion = TogetherMotion.shared
  @Environment(\.accessibilityReduceMotion) private var reduced
  @State private var progress: Double = 1
  func body(content: Content) -> some View {
    content.opacity(progress).offset(x: kind == .navigation && !reduced ? motion.offset(kind) * (1-progress) : 0,
                                    y: kind == .notice && !reduced ? -motion.offset(kind) * (1-progress) : 0)
      .onChange(of: key) { _, _ in play() }
      .onReceive(motion.$replay.dropFirst()) { if $0 == kind { play() } }
  }
  private func play() {
    var instant = Transaction(); instant.disablesAnimations = true
    withTransaction(instant) { progress = 0 }
    DispatchQueue.main.async { withAnimation(motion.animation(kind, reduced: reduced)) { progress = 1 } }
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
    Text(text).font(.caption).foregroundStyle(.secondary).opacity(show ? 1 : 0)
      .task { try? await Task.sleep(for: .seconds(delay)); if !Task.isCancelled { show = true } }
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
    ViewThatFits(in: .vertical) {
      content().fixedSize(horizontal: false, vertical: true)
      ScrollView { content() }
    }.frame(width: min(width, max(100, room.width - 32)))
      .frame(maxHeight: max(64, room.height - 64), alignment: .topLeading)
      .fixedSize(horizontal: false, vertical: true)
  }
}

#if TOGETHER_TUNING
struct MotionEditor: View {
  @ObservedObject var motion = TogetherMotion.shared
  @State private var kind = MotionKind.activity
  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      Picker("组件", selection: $kind) { ForEach(MotionKind.allCases) { Text($0.rawValue).tag($0) } }
      slider("出现", \.enter, 0.05...0.8, "ms", factor: 1000)
      slider("消失", \.exit, 0.05...0.8, "ms", factor: 1000)
      slider("位移", \.offset, 0...24, "pt")
      slider("时长倍率", \.speed, 0.5...2, "×")
      Canvas { ctx, size in
        var path = Path()
        path.move(to: .init(x: 0, y: size.height))
        path.addCurve(to: .init(x: size.width, y: 0), control1: .init(x: size.width * 0.22, y: 0), control2: .init(x: size.width * 0.36, y: 0))
        ctx.stroke(path, with: .color(.mint), lineWidth: 2)
      }.frame(height: 44)
      Text("到达终点  " + String(Int(motion.duration(kind) * 1000)) + " ms").font(.caption).monospacedDigit()
      HStack {
        Picker("播放速度", selection: $motion.slow) { Text("1×").tag(false); Text("0.25×").tag(true) }.pickerStyle(.segmented).labelsHidden()
        Button("重播") { motion.replay = kind }
        if motion.values(kind) != kind.defaults {
          Button("重置") { motion.tokens[kind] = nil; motion.replay = kind }
        }
        Button("复制参数") {
          let encoder = JSONEncoder(); encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
          if let data = try? encoder.encode([kind.rawValue: motion.values(kind)]), let text = String(data: data, encoding: .utf8) {
            NSPasteboard.general.clearContents(); NSPasteboard.general.setString(text, forType: .string)
          }
        }
      }
    }.padding(16).frame(width: 380).preferredColorScheme(.dark)
  }
  private func slider(_ name: String, _ key: WritableKeyPath<MotionValues, Double>, _ range: ClosedRange<Double>, _ unit: String, factor: Double = 1) -> some View {
    let value = Binding(get: { motion.values(kind)[keyPath: key] }, set: { var v = motion.values(kind); v[keyPath: key] = $0; motion.tokens[kind] = v })
    return HStack {
      Text(name).frame(width: 52, alignment: .leading)
      Slider(value: value, in: range, onEditingChanged: { if !$0 { motion.replay = kind } })
        .background(GeometryReader { geo in
          Rectangle().fill(.secondary).frame(width: 1, height: 5)
            .offset(x: 8 + (geo.size.width - 16) * (kind.defaults[keyPath: key] - range.lowerBound) / (range.upperBound - range.lowerBound), y: geo.size.height - 3)
        })
      Text(String(format: unit == "×" ? "%.2f %@" : "%.0f %@", value.wrappedValue * factor, unit)).monospacedDigit().frame(width: 62, alignment: .trailing).padding(4).background(.quaternary, in: RoundedRectangle(cornerRadius: 4))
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
  var body: some View {
    VStack(spacing: 8) {
      Button(action: start) {
        Text(joining ? "加入房间" : "创建房间").lineLimit(1)
          .frame(maxWidth: .infinity)
          .overlay(alignment: .trailing) {
            if model.busy && phase == 1 {
              if reduced { Image(systemName: "hourglass").padding(.trailing,12) }
              else { ProgressView().controlSize(.small).padding(.trailing,12) }
            }
          }
      }.buttonStyle(.borderedProminent).buttonBorderShape(.capsule).controlSize(.large)
        .disabled(!allowed || !model.ready)
        .accessibilityValue(model.busy ? "正在处理" : "")
      HStack(spacing: 8) {
        if model.busy {
          if phase >= 2 {
            Text(model.stage + (phase == 3 ? "，仍可取消" : "")).font(.caption).lineLimit(2)
              .foregroundStyle(.secondary)
          }
          Spacer(minLength: 0)
          Button("取消") { model.cancelStart() }.buttonStyle(.plain)
        } else if showStartup && !model.ready && model.error.isEmpty {
          Text("正在启动本地协作服务").font(.caption).foregroundStyle(.secondary)
        }
      }.font(.callout).frame(maxWidth: .infinity, alignment: .leading).frame(height: 32)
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
