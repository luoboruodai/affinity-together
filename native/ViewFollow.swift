import AppKit
import Combine
import CoreGraphics
import Foundation

// MARK: - 纯数据模型（不含任何系统副作用）

enum ViewFollowFitTrigger: Equatable {
  case menuFit
  case shortcutFallback
  case failed
}

struct ViewFollowContext: Equatable {
  var pid: pid_t
  var windowAX: CGRect
  var canvasAX: CGRect
  var zoom: CGFloat?
  var documentToken: String
}

struct ViewFollowTarget: Equatable {
  var spread: Int
  var zoom: CGFloat
  var cx: CGFloat
  var cy: CGFloat

  var key: String {
    "\(spread)|\(zoom)|\(cx)|\(cy)"
  }

  nonisolated static func parse(_ dict: [String: Any]) -> ViewFollowTarget? {
    guard let spreadNumber = ViewFollowNumber.value(dict["spread"]),
      let zoom = ViewFollowNumber.value(dict["zoom"]),
      let cx = ViewFollowNumber.value(dict["cx"]),
      let cy = ViewFollowNumber.value(dict["cy"]),
      spreadNumber.rounded(.towardZero) == spreadNumber,
      spreadNumber >= 0, spreadNumber <= 100000,
      zoom >= 10, zoom <= 2000,
      abs(cx) <= 1e7, abs(cy) <= 1e7
    else { return nil }
    return ViewFollowTarget(
      spread: Int(spreadNumber), zoom: CGFloat(zoom), cx: CGFloat(cx), cy: CGFloat(cy))
  }
}

enum ViewFollowNumber {
  nonisolated static func value(_ raw: Any?) -> Double? {
    if raw is Bool { return nil }
    guard let n = raw as? NSNumber else {
      if let d = raw as? Double, d.isFinite { return d }
      if let i = raw as? Int { return Double(i) }
      return nil
    }
    let d = n.doubleValue
    return d.isFinite ? d : nil
  }
}

struct ViewFollowMapping: Equatable {
  var spread: Int
  var zoom: CGFloat  // 百分数，例如 41 表示 41%
  var center: CGPoint  // 当前画布中心对应的跨页坐标
  var canvasAX: CGRect
}

struct ViewFollowMatrixStep: Equatable {
  var next: ViewFollowMapping
  var zoomNotches: Int
  var panPixels: CGPoint
}

final class ViewFollowTask {
  private(set) var isCancelled = false
  private var onCancel: (() -> Void)?

  init(onCancel: (() -> Void)? = nil) {
    self.onCancel = onCancel
  }

  func setOnCancel(_ block: @escaping () -> Void) {
    if isCancelled { block() } else { onCancel = block }
  }

  func cancel() {
    guard !isCancelled else { return }
    isCancelled = true
    onCancel?()
    onCancel = nil
  }
}

// 所有外部系统访问都经 Runtime 注入；生产默认走 .live，纯函数测试传 mock。
struct ViewFollowRuntime {
  var isTrusted: () -> Bool
  var affinityPID: () -> pid_t?
  var frontmostPID: () -> pid_t?
  var frontmostAllowsExplicitAction: (pid_t) -> Bool
  var primaryScreenHeight: () -> CGFloat
  var readContext: (pid_t) -> ViewFollowContext?
  var performFit: (ViewFollowContext) -> ViewFollowFitTrigger
  var postZoomNotches: (Int, CGPoint, pid_t) -> Void
  var postPanPixels: (CGPoint, CGPoint, pid_t) -> Void
  var userInteracting: () -> Bool
  var schedule: (TimeInterval, @escaping () -> Void) -> ViewFollowTask
  var makeTimer: (TimeInterval, @escaping () -> Void) -> ViewFollowTask
}

@MainActor
final class ViewFollow: ObservableObject {
  @Published var followingMemberID: String?
  @Published var lastStatus: String = ""
  @Published private(set) var localShareActive = false
  var shareOnAlign = false

  var applyFitMapping: ((CGRect, CGFloat) -> Void)?
  var sendLocalView: (([String: Any]?) -> Void)?
  var spreadIndex: Int = 0
  var spreadBounds: CGRect = .zero
  // 可注入的本端实时跨页号（默认 nil 回退 spreadIndex）；S5/主控可在 Bridge/Overlay 层接线。
  var currentSpreadIndex: (() -> Int)? = nil

  private let runtime: ViewFollowRuntime
  private var timerTask: ViewFollowTask?
  private var localShareTask: ViewFollowTask?
  private var pendingTasks: [ViewFollowTask] = []
  private var generation: UInt = 0
  private var mapping: ViewFollowMapping?
  private var targetView: ViewFollowTarget?
  private var memberIDs: Set<String>?
  private var baselineWindow: ViewFollowContext?
  private weak var overlayRef: Overlay?

  // 本端视角分享：只在 shareOnAlign=true 快照的显式对齐成功后开启；失焦/停用/失效发 nil 撤销。
  private var lastLocalSentKey: String?
  private var shareBaselineWindow: ViewFollowContext?
  private var shareSelectionCenter: CGPoint?
  private var previousCommandedZoom: CGFloat?
  private var zoomStallCount = 0
  private var zoomDriveSuspended = false
  // 防反向失控：同一次跟随会话内累计连续异常缩放反馈，达到阈值后永久停缩放直到重新开启跟随。
  private var lastZoomFeedback: (notches: Int, beforeZoom: CGFloat, targetZoom: CGFloat, beforeError: CGFloat)?
  private var zoomErrorBadStreak = 0
  private var zoomDriveBlocked = false

  nonisolated static let wheelZoomFactor: CGFloat = 1.12
  nonisolated static let maxZoomNotchesPerTick = 5
  nonisolated static let maxPanPixelsPerTick: CGFloat = 120
  nonisolated static let followTickInterval: TimeInterval = 0.22
  nonisolated static let localShareInterval: TimeInterval = 0.4

  init() {
    self.runtime = .live
  }

  init(runtime: ViewFollowRuntime) {
    self.runtime = runtime
  }

  // MARK: - 纯函数（离线单测入口）

  // 解析窗口标题末尾的 “@ 41%” / “@ 41.25%”。
  nonisolated static func parseZoomPercent(_ title: String) -> CGFloat? {
    let pattern = #"@\s*(\d+(?:\.\d+)?)%\s*$"#
    guard let re = try? NSRegularExpression(pattern: pattern, options: []) else { return nil }
    let ns = title as NSString
    let range = NSRange(location: 0, length: ns.length)
    guard let match = re.firstMatch(in: title, options: [], range: range),
      match.numberOfRanges >= 2
    else { return nil }
    let value = ns.substring(with: match.range(at: 1))
    guard let percent = Double(value), percent.isFinite, percent >= 10, percent <= 2000
    else { return nil }
    return CGFloat(percent)
  }

  nonisolated static func documentToken(fromTitle title: String) -> String {
    let pattern = #"\s*@\s*\d+(?:\.\d+)?%\s*$"#
    guard let re = try? NSRegularExpression(pattern: pattern, options: []) else {
      return title.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    let ns = title as NSString
    let range = NSRange(location: 0, length: ns.length)
    let stripped = re.stringByReplacingMatches(
      in: title, options: [], range: range, withTemplate: "")
    return stripped.trimmingCharacters(in: .whitespacesAndNewlines)
  }

  nonisolated static func sameWindowIdentity(_ a: ViewFollowContext, _ b: ViewFollowContext) -> Bool {
    a.pid == b.pid && !a.documentToken.isEmpty && a.documentToken == b.documentToken
  }

  nonisolated static func isFitMenuTitle(_ title: String) -> Bool {
    let normalized = title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    return ["适应", "适合屏幕", "适应画布", "fit", "fit to screen", "fit to canvas"].contains(normalized)
  }

  nonisolated static func isZoomMenuTitle(_ title: String) -> Bool {
    let normalized = title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    return ["缩放", "缩放比例", "zoom"].contains(normalized)
  }

  // AX（左上原点）矩形转 AppKit 全局屏幕（左下原点）矩形。
  nonisolated static func appKitRect(fromAX axRect: CGRect, primaryHeight: CGFloat) -> CGRect {
    CGRect(
      x: axRect.minX, y: primaryHeight - axRect.maxY,
      width: axRect.width, height: axRect.height)
  }

  // 「适应」后按标题 zoom% 推算完整跨页在 AppKit 全局屏幕坐标中的位置。
  nonisolated static func fitMapping(
    canvasAX: CGRect, spreadBounds: CGRect, zoomPercent: CGFloat, primaryHeight: CGFloat
  ) -> (rect: CGRect, zoom: CGFloat)? {
    guard canvasAX.width > 20, canvasAX.height > 20,
      spreadBounds.width.isFinite, spreadBounds.height.isFinite,
      spreadBounds.width > 1, spreadBounds.height > 1,
      zoomPercent.isFinite, zoomPercent >= 10, zoomPercent <= 2000,
      primaryHeight.isFinite, primaryHeight > 0
    else { return nil }
    let rawScale = zoomPercent / 100
    let maxScale = min(
      canvasAX.width / spreadBounds.width, canvasAX.height / spreadBounds.height)
    let scale = min(rawScale, maxScale)
    guard scale > 0 else { return nil }
    let width = spreadBounds.width * scale
    let height = spreadBounds.height * scale
    let axRect = CGRect(
      x: canvasAX.midX - width / 2, y: canvasAX.midY - height / 2,
      width: width, height: height)
    let effectiveZoom = (scale * 10000).rounded() / 100
    return (appKitRect(fromAX: axRect, primaryHeight: primaryHeight), effectiveZoom)
  }

  // 每次 tick 的缩放滚轮格数（负值缩小、正值放大）。
  // 滚轮是离散大步进：只有步进后的对数误差能比当前至少缩小 15% 才动，防相邻两档来回震荡。
  nonisolated static func zoomDelta(current: CGFloat, target: CGFloat) -> Int {
    guard current.isFinite, target.isFinite, current > 0, target > 0 else { return 0 }
    let currentErr = abs(log(Double(current) / Double(target)))
    if currentErr <= log(1.02) { return 0 }
    let raw = log(Double(target) / Double(current)) / log(Double(wheelZoomFactor))
    let steps = max(-maxZoomNotchesPerTick, min(maxZoomNotchesPerTick, Int(raw.rounded())))
    guard steps != 0 else { return 0 }
    let candidate = Double(current) * pow(Double(wheelZoomFactor), Double(steps))
    let candidateErr = abs(log(candidate / Double(target)))
    guard candidateErr <= currentErr * 0.85 else { return 0 }
    return steps
  }

  // 目标焦点距当前视口中心的屏幕像素偏移（AX 屏幕方向），超出单步上限则等比截断。
  nonisolated static func panDeltaPixels(
    currentCenter: CGPoint, targetCenter: CGPoint, zoom: CGFloat,
    maxPixels: CGFloat = ViewFollow.maxPanPixelsPerTick
  ) -> CGPoint {
    guard zoom.isFinite, zoom > 0, maxPixels > 0 else { return .zero }
    let scale = zoom / 100
    let dx = (targetCenter.x - currentCenter.x) * scale
    let dy = (targetCenter.y - currentCenter.y) * scale
    guard dx.isFinite, dy.isFinite else { return .zero }
    let distance = hypot(dx, dy)
    if distance < 4 { return .zero }
    if distance > maxPixels {
      let k = maxPixels / distance
      return CGPoint(x: dx * k, y: dy * k)
    }
    return CGPoint(x: dx, y: dy)
  }

  // 像素偏移换算为滚轮增量（单位像素）。符号约定需在真机联调时复核一次。
  nonisolated static func wheelDelta(forPanPixels pan: CGPoint) -> (vertical: Int32, horizontal: Int32) {
    (Int32((-pan.y).rounded()), Int32((-pan.x).rounded()))
  }

  // 映射矩阵单步推进：跨页不一致直接不动；内部中心与缩放闭环更新。
  nonisolated static func matrixStep(
    current: ViewFollowMapping, target: ViewFollowTarget, canvasAX: CGRect
  ) -> ViewFollowMatrixStep {
    let safeCanvas = canvasAX.width > 0 && canvasAX.height > 0 ? canvasAX : current.canvasAX
    guard target.spread == current.spread else {
      return ViewFollowMatrixStep(
        next: ViewFollowMapping(
          spread: current.spread, zoom: current.zoom, center: current.center,
          canvasAX: safeCanvas),
        zoomNotches: 0, panPixels: .zero)
    }
    let boundedZoom = min(2000, max(10, target.zoom))
    let notches = zoomDelta(current: current.zoom, target: boundedZoom)
    var nextZoom = current.zoom * pow(wheelZoomFactor, CGFloat(notches))
    nextZoom = min(2000, max(10, nextZoom))

    let pan = panDeltaPixels(
      currentCenter: current.center, targetCenter: CGPoint(x: target.cx, y: target.cy),
      zoom: current.zoom)
    let scale = current.zoom / 100
    let nextCenter = CGPoint(
      x: current.center.x + pan.x / scale, y: current.center.y + pan.y / scale)
    return ViewFollowMatrixStep(
      next: ViewFollowMapping(
        spread: current.spread, zoom: nextZoom, center: nextCenter, canvasAX: safeCanvas),
      zoomNotches: notches, panPixels: pan)
  }

  // peer.boxes 为相对 spreadBounds 的 0…1 归一化矩形，取其几何中心转为跨页点坐标。
  nonisolated static func selectionCenter(
    box: [String: Any], spreadBounds: CGRect
  ) -> CGPoint? {
    guard spreadBounds.width > 0, spreadBounds.height > 0,
      let x = ViewFollowNumber.value(box["x"]),
      let y = ViewFollowNumber.value(box["y"]),
      let w = ViewFollowNumber.value(box["w"]),
      let h = ViewFollowNumber.value(box["h"]),
      x >= -0.5, y >= -0.5, x <= 1.5, y <= 1.5, w >= 0, h >= 0, w <= 2, h <= 2
    else { return nil }
    return CGPoint(
      x: spreadBounds.minX + (x + w / 2) * spreadBounds.width,
      y: spreadBounds.minY + (y + h / 2) * spreadBounds.height)
  }

  // MARK: - 自动识别对齐（仅用户显式触发）

  @discardableResult
  func autoAlign(spreadBounds: CGRect, overlay: Overlay) -> Bool {
    // 一次性快照：仅本次有效，调用即消费复位，普通自动对齐默认 false 不分享。
    let shareSnapshot = shareOnAlign
    shareOnAlign = false
    halt(status: "正在自动识别对齐…")
    self.spreadBounds = spreadBounds
    overlayRef = overlay
    guard spreadBounds.width.isFinite, spreadBounds.height.isFinite,
      spreadBounds.width > 1, spreadBounds.height > 1
    else {
      lastStatus = "跨页尺寸无效，无法自动对齐"
      return false
    }
    guard overlay.available else {
      lastStatus = "请先连接 Affinity 文档"
      return false
    }
    guard runtime.isTrusted() else {
      lastStatus = "需要辅助功能权限才能自动识别对齐"
      return false
    }
    guard let pid = runtime.affinityPID() else {
      lastStatus = "未找到运行中的 Affinity"
      return false
    }
    guard runtime.frontmostAllowsExplicitAction(pid) else {
      lastStatus = "请先切到 Affinity 窗口再点自动识别对齐"
      return false
    }
    guard let ctx = runtime.readContext(pid), ctx.pid == pid else {
      lastStatus = "读不到 Affinity 窗口或中央画布，请确认窗口未被最小化"
      return false
    }

    let trigger = runtime.performFit(ctx)
    switch trigger {
    case .failed:
      lastStatus = "无法触发「视图 → 缩放 → 适应」或 ⌘0"
      return false
    case .menuFit:
      lastStatus = "已触发「适应」，正在读取画布映射…"
    case .shortcutFallback:
      lastStatus = "未找到「适应」菜单项，已回退快捷键 ⌘0，正在计算映射…"
    }

    let token = generation
    let task = runtime.schedule(0.35) { [weak self] in
      // 即便闭包被延迟投递，停止/重置后的 generation 变化也会拦住它。
      guard let self, self.generation == token else { return }
      self.finishAutoAlign(
        pid: pid, baseline: ctx, spreadBounds: spreadBounds, overlay: overlay,
        shareSnapshot: shareSnapshot)
    }
    pendingTasks.append(task)
    return true
  }

  private func finishAutoAlign(
    pid: pid_t, baseline: ViewFollowContext, spreadBounds: CGRect, overlay: Overlay,
    shareSnapshot: Bool
  ) {
    guard runtime.isTrusted(), runtime.frontmostPID() == pid,
      let freshPID = runtime.affinityPID(), freshPID == pid,
      let current = runtime.readContext(pid), current.pid == pid,
      ViewFollow.sameWindowIdentity(baseline, current)
    else {
      lastStatus = "Affinity 窗口或前台状态已变化，已取消自动对齐"
      return
    }
    guard let zoom = current.zoom else {
      lastStatus = "窗口标题缺少缩放百分比，请改用两点手动对齐"
      return
    }
    guard let fit = ViewFollow.fitMapping(
      canvasAX: current.canvasAX, spreadBounds: spreadBounds, zoomPercent: zoom,
      primaryHeight: runtime.primaryScreenHeight())
    else {
      lastStatus = "画布映射参数异常，请改用两点手动对齐"
      return
    }
    if let applyFitMapping {
      applyFitMapping(fit.rect, fit.zoom)
    } else {
      overlay.attach(fit.rect)
    }
    mapping = ViewFollowMapping(
      spread: spreadIndex, zoom: fit.zoom,
      center: CGPoint(x: spreadBounds.midX, y: spreadBounds.midY),
      canvasAX: current.canvasAX)
    lastStatus = "已自动识别对齐（缩放 \(Int(fit.zoom.rounded()))%）"
    // 显式对齐成功后持续报告本端视角变化；跟随中绝不开启本端回传。
    if shareSnapshot && followingMemberID == nil {
      startLocalViewSharing(overlay: overlay)
    }
  }

  private func startLocalViewSharing(overlay: Overlay) {
    localShareTask?.cancel()
    localShareActive = true
    lastLocalSentKey = nil
    shareBaselineWindow = runtime.affinityPID().flatMap { runtime.readContext($0) }
    shareSelectionCenter = nil
    overlayRef = overlay
    lastStatus = "本端视角分享中（焦点为选中/跨页中心近似，非精确像素视口，停用即撤销）"
    emitLocalViewIfNeeded()
    let token = generation
    localShareTask = runtime.makeTimer(ViewFollow.localShareInterval) { [weak self] in
      guard let self, self.generation == token, self.localShareActive else { return }
      self.localShareTick()
    }
  }

  // AX 无 pan 偏移接口，焦点取选中中心（若有）或跨页中心近似，并在 payload 标注 approximate。
  private func localViewPayload(ctx: ViewFollowContext) -> [String: Any]? {
    guard let zoom = ctx.zoom else { return nil }
    let center = shareSelectionCenter ?? CGPoint(
      x: spreadBounds.midX, y: spreadBounds.midY)
    return [
      "spread": spreadIndex,
      "zoom": Double((zoom * 100).rounded() / 100),
      "cx": Double((center.x * 1000).rounded() / 1000),
      "cy": Double((center.y * 1000).rounded() / 1000),
      "approximate": true,
    ]
  }

  private func emitLocalViewIfNeeded() {
    guard localShareActive, followingMemberID == nil,
      let pid = runtime.affinityPID(), let ctx = runtime.readContext(pid),
      let payload = localViewPayload(ctx: ctx)
    else { return }
    let key = "\(payload["spread"] ?? 0)|\(payload["zoom"] ?? 0)|\(payload["cx"] ?? 0)|\(payload["cy"] ?? 0)"
    guard key != lastLocalSentKey else { return }  // 同值不重发
    lastLocalSentKey = key
    sendLocalView?(payload)
  }

  private func localShareTick() {
    guard localShareActive, followingMemberID == nil else { return }
    guard runtime.isTrusted(), let pid = runtime.affinityPID(),
      runtime.frontmostPID() == pid,
      overlayRef?.available != false,
      let ctx = runtime.readContext(pid), ctx.pid == pid,
      let baseline = shareBaselineWindow, ViewFollow.sameWindowIdentity(baseline, ctx),
      ctx.zoom != nil
    else {
      // 失焦、权限关闭、窗口/文档失效或缩放不可读：立即发 nil 撤销并停止分享。
      stopLocalViewSharing(retract: true, reason: "已撤销本端视角分享（失焦或状态失效）")
      return
    }
    emitLocalViewIfNeeded()
  }

  private func stopLocalViewSharing(retract: Bool, reason: String? = nil) {
    let shouldRetract = localShareActive || lastLocalSentKey != nil
    localShareActive = false
    localShareTask?.cancel()
    localShareTask = nil
    lastLocalSentKey = nil
    shareBaselineWindow = nil
    shareSelectionCenter = nil
    if retract && shouldRetract { sendLocalView?(nil) }
    if let reason { lastStatus = reason }
  }

  // MARK: - 跟随成员

  func startFollowing(
    memberID: String, overlay: Overlay,
    onSendView: @escaping ([String: Any]) -> Void
  ) {
    // onSendView 故意不在跟随时调用：不把被跟随者的视角回传给他或刷屏房间。
    halt(status: "")
    guard !memberID.isEmpty else {
      lastStatus = "成员 ID 无效，未开始跟随"
      return
    }
    guard runtime.isTrusted() else {
      lastStatus = "需要辅助功能权限才能跟随成员"
      return
    }
    guard overlay.available else {
      lastStatus = "请先连接 Affinity 文档"
      return
    }
    guard let pid = runtime.affinityPID(),
      runtime.frontmostPID() == pid,
      let ctx = runtime.readContext(pid), ctx.pid == pid
    else {
      lastStatus = "请让 Affinity 保持前台可见后再开始跟随"
      return
    }
    guard memberIDs?.contains(memberID) != false else {
      lastStatus = "该成员已离线，未开始跟随"
      return
    }

    // 已知参考起点：必须先触发「适应」，不能拿任意当前平移位置假定为跨页中心。
    let trigger = runtime.performFit(ctx)
    guard trigger != .failed else {
      lastStatus = "无法执行「适应」参考对齐，未开始跟随（请先手动对齐或切到 Affinity 前台）"
      return
    }

    // 同步置 followingMemberID 供 Bridge 立即读取；参考映射建立前不开 Timer、不发任何事件。
    followingMemberID = memberID
    overlayRef = overlay
    baselineWindow = ctx
    mapping = nil
    lastStatus = trigger == .shortcutFallback
      ? "已用 ⌘0 回退执行参考适应，正在建立跟随基准…"
      : "正在执行参考适应，建立跟随基准…"
    let token = generation
    let task = runtime.schedule(0.35) { [weak self] in
      guard let self, self.generation == token,
        self.followingMemberID == memberID
      else { return }
      self.finishFollowReference(memberID: memberID, baseline: ctx, pid: pid)
    }
    pendingTasks.append(task)
  }

  private func finishFollowReference(
    memberID: String, baseline: ViewFollowContext, pid: pid_t
  ) {
    guard runtime.isTrusted(), let currentPID = runtime.affinityPID(), currentPID == pid,
      runtime.frontmostPID() == pid,
      !runtime.userInteracting(),
      let ctx = runtime.readContext(pid), ctx.pid == pid,
      ViewFollow.sameWindowIdentity(baseline, ctx),
      let zoom = ctx.zoom
    else {
      let manual = runtime.userInteracting()
      stopFollowing()
      lastStatus = manual
        ? "参考适应期间有手动操作，已取消跟随"
        : "参考适应后窗口/前台/缩放状态不满足，已取消跟随"
      return
    }
    guard memberIDs?.contains(memberID) != false else {
      stopFollowing()
      lastStatus = "成员已离线，未开始跟随"
      return
    }
    // 参考「适应」后跨页居中：以真实标题 zoom 和 spreadBounds 中心作为已知基准。
    baselineWindow = ctx
    mapping = ViewFollowMapping(
      spread: currentSpreadIndex?() ?? spreadIndex, zoom: zoom,
      center: CGPoint(x: spreadBounds.midX, y: spreadBounds.midY), canvasAX: ctx.canvasAX)
    lastStatus = "正在跟随成员视角（位置为选中/跨页中心近似，点退出跟随可停止）"
    let token = generation
    timerTask = runtime.makeTimer(ViewFollow.followTickInterval) { [weak self] in
      guard let self, self.generation == token else { return }
      self.followTick(memberID: memberID)
    }
  }

  func stopFollowing() {
    let wasFollowing = followingMemberID != nil
    let wasSharing = localShareActive || lastLocalSentKey != nil
    halt(status: wasFollowing ? "已退出跟随" : (wasSharing ? "已停止视角分享" : lastStatus))
  }

  func reset() {
    halt(status: "")
    memberIDs = nil
  }

  private func halt(status: String) {
    stopLocalViewSharing(retract: true)
    generation &+= 1
    timerTask?.cancel()
    timerTask = nil
    for task in pendingTasks { task.cancel() }
    pendingTasks.removeAll()
    followingMemberID = nil
    targetView = nil
    mapping = nil
    baselineWindow = nil
    resetZoomSessionGuard()
    lastStatus = status
  }

  func receiveRemoteView(
    _ view: [String: Any], from memberID: String, overlay: Overlay
  ) {
    guard followingMemberID == memberID,
      memberIDs?.contains(memberID) != false,
      let parsed = ViewFollowTarget.parse(view)
    else { return }
    if targetView?.key == parsed.key { return }  // 同一视口不重复驱动
    targetView = parsed
    resetZoomDriveGuard()  // 只复位瞬时无响应计数；防反向失控本会话锁存不复位
    overlayRef = overlay
  }

  func handleStateMessage(_ dict: [String: Any]) {
    if dict["roomClosed"] as? Bool == true || dict["type"] as? String == "left" {
      reset()
      return
    }
    if localShareActive {
      if let selectionBoxes = dict["selectionBoxes"] as? [[String: Any]],
        let first = selectionBoxes.first
      {
        shareSelectionCenter = ViewFollow.selectionCenter(box: first, spreadBounds: spreadBounds)
      } else {
        shareSelectionCenter = nil
      }
    }
    guard let rawPeers = dict["peers"] as? [[String: Any]] else { return }
    memberIDs = Set(rawPeers.compactMap { $0["id"] as? String }.filter { !$0.isEmpty })

    guard let followed = followingMemberID else { return }
    guard memberIDs?.contains(followed) == true else {
      stopFollowing()
      lastStatus = "成员已离线，已退出跟随"
      return
    }
    guard let peer = rawPeers.first(where: { ($0["id"] as? String) == followed })
    else { return }

    if let viewDict = peer["view"] as? [String: Any],
      let remote = ViewFollowTarget.parse(viewDict)
    {
      if targetView?.key != remote.key {
        targetView = remote
        resetZoomDriveGuard()
      }
      return
    }
    // 远端无 view 时降级到其首个选中图层中心，只平移、不强改本地缩放（位置为近似）。
    if let boxes = peer["boxes"] as? [[String: Any]], let first = boxes.first,
      let center = ViewFollow.selectionCenter(box: first, spreadBounds: spreadBounds)
    {
      let fallback = ViewFollowTarget(
        spread: currentSpreadIndex?() ?? spreadIndex,
        zoom: mapping?.zoom ?? 100, cx: center.x, cy: center.y)
      if targetView?.key != fallback.key {
        targetView = fallback
        resetZoomDriveGuard()
      }
    } else {
      // state 中该成员已撤回 view 且没有可用选区 boxes：必须清掉旧目标，停止继续驱动。
      targetView = nil
      resetZoomDriveGuard()
    }
  }

  private func followTick(memberID: String) {
    guard followingMemberID == memberID else { return }
    guard runtime.isTrusted() else {
      stopFollowing()
      lastStatus = "辅助功能权限不可用，已退出跟随"
      return
    }
    guard let pid = runtime.affinityPID(), overlayRef?.available != false else {
      stopFollowing()
      lastStatus = "Affinity 或文档连接已失效，已退出跟随"
      return
    }
    guard runtime.frontmostPID() == pid else {
      cancelPendingTasksOnly()
      lastStatus = "已暂停跟随：Affinity 不在前台"
      return
    }
    // 用户手动操作保护：立即退出跟随、取消 Timer 和挂起任务，不再使用失真的内部映射。
    if runtime.userInteracting() {
      stopFollowing()
      lastStatus = "检测到画布手动操作，已退出跟随"
      return
    }
    guard let currentMapping = mapping, let ctx = runtime.readContext(pid), ctx.pid == pid,
      let baseline = baselineWindow, ViewFollow.sameWindowIdentity(baseline, ctx)
    else {
      if mapping != nil {
        stopFollowing()
        lastStatus = "Affinity 窗口或文档身份变化，已退出跟随"
      }
      return
    }
    guard memberIDs?.contains(memberID) != false else {
      stopFollowing()
      lastStatus = "成员已离线，已退出跟随"
      return
    }
    guard let target = targetView else { return }
    let localSpread = currentSpreadIndex?() ?? spreadIndex
    guard target.spread == localSpread else {
      lastStatus = "成员位于另一跨页，暂不发送视角事件"
      return
    }
    if ctx.windowAX != baseline.windowAX || ctx.canvasAX != currentMapping.canvasAX {
      // 窗口刚移动过时先对齐内部画布框，本拍不叠加事件。
      baselineWindow = ctx
      var updated = currentMapping
      updated.canvasAX = ctx.canvasAX
      if let z = ctx.zoom { updated.zoom = z }
      mapping = updated
      return
    }

    var liveCurrent = currentMapping
    if let z = ctx.zoom { liveCurrent.zoom = z }  // 用标题真实 zoom% 修正内部矩阵

    // 防反向失控评估：上一拍发过缩放后，方向相反或（同目标下）误差绝对值变大计一次异常。
    evaluateZoomFeedback(liveZoom: liveCurrent.zoom, targetZoom: target.zoom)

    // 缩放完全无响应的瞬时停顿保护（连续 3 拍无变化暂挂缩放）。
    if stepNeedsZoomCheck(currentZoom: liveCurrent.zoom, targetZoom: target.zoom) {
      if let prev = previousCommandedZoom, abs(prev - liveCurrent.zoom) < 0.05 {
        zoomStallCount += 1
      } else {
        zoomStallCount = 0
      }
      if zoomStallCount >= 3 { zoomDriveSuspended = true }
    }
    previousCommandedZoom = liveCurrent.zoom

    var step = ViewFollow.matrixStep(current: liveCurrent, target: target, canvasAX: ctx.canvasAX)
    if (zoomDriveBlocked || zoomDriveSuspended) && step.zoomNotches != 0 {
      step = ViewFollowMatrixStep(
        next: ViewFollowMapping(
          spread: step.next.spread, zoom: liveCurrent.zoom, center: step.next.center,
          canvasAX: step.next.canvasAX),
        zoomNotches: 0, panPixels: step.panPixels)
    }
    if step.zoomNotches == 0 && step.panPixels == .zero {
      mapping = step.next
      updateZoomGuardStatus(targetZoom: target.zoom, blockedOrStalled: zoomDriveBlocked || zoomDriveSuspended)
      return
    }
    // 发事件前最后一刻复核前台进程、画布、身份与实时本端跨页。
    guard runtime.frontmostPID() == pid,
      let verify = runtime.readContext(pid),
      ViewFollow.sameWindowIdentity(ctx, verify),
      target.spread == (currentSpreadIndex?() ?? spreadIndex)
    else {
      cancelPendingTasksOnly()
      lastStatus = "前台、窗口或本端跨页已变化，已取消本次视角事件"
      return
    }
    let anchor = CGPoint(x: verify.canvasAX.midX, y: verify.canvasAX.midY)
    if step.zoomNotches != 0 {
      runtime.postZoomNotches(step.zoomNotches, anchor, pid)
      lastZoomFeedback = (
        notches: step.zoomNotches, beforeZoom: liveCurrent.zoom,
        targetZoom: target.zoom, beforeError: abs(target.zoom - liveCurrent.zoom))
    }
    if step.panPixels != .zero {
      runtime.postPanPixels(step.panPixels, anchor, pid)
    }
    mapping = step.next
    updateZoomGuardStatus(targetZoom: target.zoom, blockedOrStalled: zoomDriveBlocked || zoomDriveSuspended)
  }

  private func evaluateZoomFeedback(liveZoom: CGFloat, targetZoom: CGFloat) {
    guard !zoomDriveBlocked, let pending = lastZoomFeedback else { return }
    lastZoomFeedback = nil  // 一条命令只评估一次反馈
    let delta = liveZoom - pending.beforeZoom
    let moved = abs(delta) > 0.05
    let signOpposite =
      (pending.notches > 0 && delta < -0.05) || (pending.notches < 0 && delta > 0.05)
    let sameTarget = abs(pending.targetZoom - targetZoom) < 0.001
    let errorNow = abs(targetZoom - liveZoom)
    let errorGrew = moved && sameTarget && errorNow > pending.beforeError + 0.05
    if signOpposite || errorGrew {
      zoomErrorBadStreak += 1
    } else {
      zoomErrorBadStreak = 0
    }
    if zoomErrorBadStreak >= 2 { zoomDriveBlocked = true }
  }

  private func updateZoomGuardStatus(targetZoom: CGFloat, blockedOrStalled: Bool) {
    if !blockedOrStalled {
      if lastStatus.hasPrefix("成员位于另一跨页") || lastStatus.hasPrefix("已暂停跟随") {
        lastStatus = "正在跟随成员视角（位置为选中/跨页中心近似，点退出跟随可停止）"
      }
      return
    }
    if zoomDriveBlocked {
      lastStatus = "滚轮缩放方向不符或误差增大，已停止缩放驱动（继续平移跟随）"
    } else {
      lastStatus = "滚轮缩放未生效，已暂停缩放驱动（继续平移跟随）"
    }
  }

  private func stepNeedsZoomCheck(currentZoom: CGFloat, targetZoom: CGFloat) -> Bool {
    !zoomDriveBlocked && !zoomDriveSuspended
      && ViewFollow.zoomDelta(current: currentZoom, target: targetZoom) != 0
  }

  // 新目标视角：只复位瞬时无响应计数，绝不清除防反向锁存。
  private func resetZoomDriveGuard() {
    previousCommandedZoom = nil
    zoomStallCount = 0
    zoomDriveSuspended = false
  }

  // 整个跟随会话重置（halt/startFollowing）：连同防反向锁存一起清零。
  private func resetZoomSessionGuard() {
    resetZoomDriveGuard()
    lastZoomFeedback = nil
    zoomErrorBadStreak = 0
    zoomDriveBlocked = false
  }

  private func cancelPendingTasksOnly() {
    for task in pendingTasks { task.cancel() }
    pendingTasks.removeAll()
  }
}

// MARK: - 真实 AX / CGEvent 实现（仅 .live 闭包内运行，测试从不调用）

private extension ViewFollowRuntime {
  static var live: ViewFollowRuntime {
    ViewFollowRuntime(
      isTrusted: { AXIsProcessTrusted() },
      affinityPID: {
        NSRunningApplication.runningApplications(withBundleIdentifier: affinityID)
          .first?.processIdentifier
      },
      frontmostPID: { NSWorkspace.shared.frontmostApplication?.processIdentifier },
      frontmostAllowsExplicitAction: { pid in
        let front = NSWorkspace.shared.frontmostApplication?.processIdentifier
        return front == pid || front == ProcessInfo.processInfo.processIdentifier
      },
      primaryScreenHeight: { NSScreen.screens.first?.frame.height ?? 0 },
      readContext: liveReadContext(pid:),
      performFit: livePerformFit(ctx:),
      postZoomNotches: { notches, anchor, pid in
        guard notches != 0, NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
          let event = CGEvent(
            scrollWheelEvent2Source: nil, units: .line, wheelCount: 1,
            wheel1: Int32(notches), wheel2: 0, wheel3: 0)
        else { return }
        event.location = anchor
        event.flags = CGEventFlags.maskControl
        event.setIntegerValueField(
          .scrollWheelEventFixedPtDeltaAxis1, value: Int64(notches) << 16)
        event.postToPid(pid)
      },
      postPanPixels: { pan, anchor, pid in
        let wheel = ViewFollow.wheelDelta(forPanPixels: pan)
        guard (wheel.vertical != 0 || wheel.horizontal != 0),
          NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
          let event = CGEvent(
            scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 2,
            wheel1: wheel.vertical, wheel2: wheel.horizontal, wheel3: 0)
        else { return }
        event.location = anchor
        event.postToPid(pid)
      },
      userInteracting: { NSEvent.pressedMouseButtons != 0 },
      schedule: { delay, body in
        let holder = ViewFollowTask()
        let work = DispatchWorkItem { [weak holder] in
          guard let holder, !holder.isCancelled else { return }
          body()
        }
        holder.setOnCancel { work.cancel() }
        DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: work)
        return holder
      },
      makeTimer: { interval, body in
        let holder = ViewFollowTask()
        let timer = Timer(timeInterval: interval, repeats: true) { [weak holder] _ in
          guard let holder, !holder.isCancelled else { return }
          body()
        }
        holder.setOnCancel { timer.invalidate() }
        RunLoop.main.add(timer, forMode: .common)
        return holder
      }
    )
  }

  nonisolated static func axAttribute(_ element: AXUIElement, _ name: String) -> Any? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, name as CFString, &value) == .success
    else { return nil }
    return value as Any
  }

  nonisolated static func axChildren(_ element: AXUIElement) -> [AXUIElement] {
    (axAttribute(element, kAXChildrenAttribute) as? [AXUIElement]) ?? []
  }

  nonisolated static func axFrame(_ element: AXUIElement) -> CGRect? {
    guard let posRaw = axAttribute(element, kAXPositionAttribute),
      let sizeRaw = axAttribute(element, kAXSizeAttribute),
      CFGetTypeID(posRaw as CFTypeRef) == AXValueGetTypeID(),
      CFGetTypeID(sizeRaw as CFTypeRef) == AXValueGetTypeID()
    else { return nil }
    var point = CGPoint.zero
    var size = CGSize.zero
    guard AXValueGetValue(posRaw as! AXValue, .cgPoint, &point),
      AXValueGetValue(sizeRaw as! AXValue, .cgSize, &size)
    else { return nil }
    let rect = CGRect(origin: point, size: size)
    return rect.width > 0 && rect.height > 0 ? rect : nil
  }

  nonisolated static func findCanvasSplitGroup(
    under root: AXUIElement, windowFrame: CGRect
  ) -> CGRect? {
    var queue: [(AXUIElement, Int)] = [(root, 0)]
    var best: CGRect?
    var visited = 0
    while !queue.isEmpty && visited < 700 {
      let (node, depth) = queue.removeFirst()
      visited += 1
      if let role = axAttribute(node, kAXRoleAttribute) as? String,
        role == (kAXSplitGroupRole as String), let r = axFrame(node),
        r.width > 120, r.height > 100,
        windowFrame.insetBy(dx: -4, dy: -4).contains(r)
      {
        if best.map({ r.width * r.height > $0.width * $0.height }) ?? true {
          best = r
        }
      }
      if depth < 10 {
        for child in axChildren(node) { queue.append((child, depth + 1)) }
      }
    }
    return best
  }

  nonisolated static func liveReadContext(pid: pid_t) -> ViewFollowContext? {
    guard AXIsProcessTrusted(), pid > 0 else { return nil }
    let app = AXUIElementCreateApplication(pid)
    let focused = (axAttribute(app, kAXFocusedWindowAttribute) as! AXUIElement?)
    let windows = (axAttribute(app, kAXWindowsAttribute) as? [AXUIElement]) ?? []
    var candidates: [AXUIElement] = []
    if let focused { candidates.append(focused) }
    candidates.append(
      contentsOf: windows.filter { w in focused.map { f in CFEqual(w, f) != true } ?? true })

    var chosen: (AXUIElement, CGRect)? = nil
    for window in candidates {
      guard let frame = axFrame(window), frame.width > 220, frame.height > 180 else { continue }
      chosen = (window, frame)
      break
    }
    guard let (window, windowFrame) = chosen,
      let canvasAX = findCanvasSplitGroup(under: window, windowFrame: windowFrame)
    else { return nil }
    let title = (axAttribute(window, kAXTitleAttribute) as? String) ?? ""
    return ViewFollowContext(
      pid: pid, windowAX: windowFrame, canvasAX: canvasAX,
      zoom: ViewFollow.parseZoomPercent(title),
      documentToken: ViewFollow.documentToken(fromTitle: title))
  }

  nonisolated static func findFitMenuItem(in app: AXUIElement) -> AXUIElement? {
    guard let menuBar = axAttribute(app, kAXMenuBarAttribute) else { return nil }
    var queue: [(AXUIElement, Int)] = axChildren(menuBar as! AXUIElement).map { ($0, 0) }
    var visited = 0
    while !queue.isEmpty && visited < 400 {
      let (node, depth) = queue.removeFirst()
      visited += 1
      if let title = axAttribute(node, kAXTitleAttribute) as? String,
        ViewFollow.isFitMenuTitle(title)
      {
        return node
      }
      if depth < 6 { queue.append(contentsOf: axChildren(node).map { ($0, depth + 1) }) }
    }
    return nil
  }

  nonisolated static func livePerformFit(ctx: ViewFollowContext) -> ViewFollowFitTrigger {
    guard AXIsProcessTrusted(), ctx.pid > 0 else { return .failed }
    // 菜单与回退快捷键前再核一次前台身份。
    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == ctx.pid else {
      return .failed
    }
    let app = AXUIElementCreateApplication(ctx.pid)
    if let item = findFitMenuItem(in: app),
      AXUIElementPerformAction(item, kAXPressAction as CFString) == .success
    {
      return .menuFit
    }
    // 找不到菜单项时回退 ⌘0，仅向目标 pid 投递。
    guard let down = CGEvent(keyboardEventSource: nil, virtualKey: 29, keyDown: true),
      let up = CGEvent(keyboardEventSource: nil, virtualKey: 29, keyDown: false)
    else { return .failed }
    down.flags = CGEventFlags.maskCommand
    up.flags = CGEventFlags.maskCommand
    down.postToPid(ctx.pid)
    up.postToPid(ctx.pid)
    return .shortcutFallback
  }
}
