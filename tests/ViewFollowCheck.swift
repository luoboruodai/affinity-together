import AppKit
import Foundation

// 离线测试专用 Overlay 替身：不创建任何窗口、Timer 或全局事件监听。
final class Overlay {
  var available = true
  var attached: CGRect?
  func attach(_ r: CGRect) { attached = r }
}

let affinityID = "com.canva.affinity.test-double"

private func near(_ a: CGFloat, _ b: CGFloat, _ eps: CGFloat = 0.01) -> Bool {
  abs(a - b) <= eps
}

private final class Recorder {
  var payloads: [[String: Any]?] = []
  var fitCount = 0
  var nonNil: [[String: Any]] { payloads.compactMap { $0 } }
  var nilCount: Int { payloads.filter { $0 == nil }.count }
}

@MainActor
private final class MockHost {
  var trusted = true
  var pid: pid_t = 4242
  var front: pid_t = 4242
  var allowsExplicit = true
  var interacting = false
  var zoomResponds = true
  var reverseZoom = false
  var ctx: ViewFollowContext?
  var fitResult: ViewFollowFitTrigger = .menuFit

  var fitCalls = 0
  var zoomCalls: [(steps: Int, pid: pid_t)] = []
  var panCalls: [(pan: CGPoint, pid: pid_t)] = []
  var scheduled: [(task: ViewFollowTask, body: () -> Void)] = []
  var timers: [(task: ViewFollowTask, body: () -> Void)] = []

  func makeRuntime() -> ViewFollowRuntime {
    ViewFollowRuntime(
      isTrusted: { self.trusted },
      affinityPID: { self.pid },
      frontmostPID: { self.front },
      frontmostAllowsExplicitAction: { _ in self.allowsExplicit },
      primaryScreenHeight: { 1000 },
      readContext: { _ in self.ctx },
      performFit: { _ in self.fitCalls += 1; return self.fitResult },
      postZoomNotches: { steps, _, pid in
        self.zoomCalls.append((steps, pid))
        if self.zoomResponds {
          let currentZoom = self.ctx?.zoom ?? 100
          let effectiveSteps = self.reverseZoom ? -steps : steps
          let updated = min(2000, max(10, currentZoom * pow(1.12, CGFloat(effectiveSteps))))
          self.ctx?.zoom = updated
        }
      },
      postPanPixels: { pan, _, pid in self.panCalls.append((pan, pid)) },
      userInteracting: { self.interacting },
      schedule: { _, body in
        let task = ViewFollowTask()
        self.scheduled.append((task, body))
        return task
      },
      makeTimer: { _, body in
        let task = ViewFollowTask()
        self.timers.append((task, body))
        return task
      })
  }

  func resetCounters() {
    zoomCalls.removeAll()
    panCalls.removeAll()
  }

  func runAllScheduled() {
    let snapshot = scheduled
    for item in snapshot { item.body() }
  }

  func tickTimers() {
    for item in timers { item.body() }
  }

  var eventCount: Int { zoomCalls.count + panCalls.count }
}

@main
@MainActor
struct ViewFollowCheck {
  static func check(_ condition: Bool, _ label: String) throws {
    if !condition {
      throw NSError(
        domain: "ViewFollowCheck", code: 1,
        userInfo: [NSLocalizedDescriptionKey: "FAIL: \(label)"])
    }
    print("ok - \(label)")
  }

  static func main() throws {
    setvbuf(stdout, nil, _IONBF, 0)
    // 1. 标题缩放百分比解析（纯函数）
    try check(ViewFollow.parseZoomPercent("Affinity - 测试test @ 41%") == 41, "标题 41%")
    try check(ViewFollow.parseZoomPercent("图稿 @ 41.25%  ") == 41.25, "小数缩放 41.25%")
    try check(ViewFollow.parseZoomPercent("a@b - 设计 @ 80%") == 80, "标题内多个 @ 取末尾缩放")
    try check(ViewFollow.parseZoomPercent("图 @ 10%") == 10, "协议下限 10% 合法")
    for bad in ["无缩放", "41%", "@ 0%", "@ -10%", "@ 4%", "@ 5%", "@ 9%", "@ 2001%", "@ 3000%", "@ 12abc%", "@ 1.2.3%"] {
      try check(ViewFollow.parseZoomPercent(bad) == nil, "拒绝非法标题 \(bad)")
    }
    try check(
      ViewFollow.documentToken(fromTitle: "设计稿@v2 - Affinity @ 125%") == "设计稿@v2 - Affinity",
      "documentToken 剥离缩放但保留中文与内部 @")

    // 2. 坐标换算与自动 fit 映射（纯函数）
    let canvas = CGRect(x: 100, y: 200, width: 800, height: 600)
    let spread = CGRect(x: 10, y: 20, width: 1600, height: 1000)
    let fit = ViewFollow.fitMapping(
      canvasAX: canvas, spreadBounds: spread, zoomPercent: 40, primaryHeight: 1000)
    try check(fit != nil, "fitMapping 正常返回")
    if let fit {
      try check(near(fit.zoom, 40) && near(fit.rect.width, 640) && near(fit.rect.height, 400),
        "40% 缩放尺寸正确")
      try check(near(fit.rect.midX, canvas.midX), "跨页水平居中于画布")
      // axRect = (280, 300, 640, 400) → AppKit minY = 1000 - 700 = 300, maxY = 1000 - 300 = 700
      try check(near(fit.rect.minY, 300) && near(fit.rect.maxY, 700), "AppKit 左下原点 y 换算精确")
    }
    let capped = ViewFollow.fitMapping(
      canvasAX: canvas, spreadBounds: spread, zoomPercent: 100, primaryHeight: 1000)
    try check(capped != nil && near(capped!.zoom, 50) && near(capped!.rect.width, 800)
      && near(capped!.rect.height, 500), "超出画布时等比限制在画布内并同步有效缩放")
    try check(
      ViewFollow.fitMapping(canvasAX: canvas, spreadBounds: .zero, zoomPercent: 40, primaryHeight: 1000)
        == nil, "零尺寸跨页拒绝 fit")

    // 3. zoomDelta / panDeltaPixels / matrixStep（纯函数）
    try check(ViewFollow.zoomDelta(current: 100, target: 100) == 0, "相同缩放零步")
    try check(ViewFollow.zoomDelta(current: 100, target: 101) == 0, "2% 死区内不缩放")
    try check(ViewFollow.zoomDelta(current: 157.35, target: 150) == 0, "越过目标后反向一格更差则不震荡")
    try check(ViewFollow.zoomDelta(current: 50, target: 200) > 0, "放大返回正格数")
    try check(ViewFollow.zoomDelta(current: 200, target: 50) < 0, "缩小返回负格数")
    try check(ViewFollow.zoomDelta(current: 1, target: 2000) <= ViewFollow.maxZoomNotchesPerTick,
      "单拍缩放格数有上限")
    try check(ViewFollow.zoomDelta(current: 0, target: 100) == 0, "非法当前缩放不动作")

    let pan = ViewFollow.panDeltaPixels(
      currentCenter: CGPoint(x: 500, y: 500), targetCenter: CGPoint(x: 600, y: 500), zoom: 50)
    try check(near(pan.x, 50) && near(pan.y, 0), "按缩放比例换算像素偏移")
    try check(
      ViewFollow.panDeltaPixels(
        currentCenter: .zero, targetCenter: CGPoint(x: 4, y: 0), zoom: 50) == .zero,
      "像素死区内不平移")
    let farPan = ViewFollow.panDeltaPixels(
      currentCenter: .zero, targetCenter: CGPoint(x: 100000, y: 0), zoom: 100)
    try check(near(hypot(farPan.x, farPan.y), ViewFollow.maxPanPixelsPerTick, 0.1), "单拍平移距离截断")
    let wheel = ViewFollow.wheelDelta(forPanPixels: CGPoint(x: 40, y: -20))
    try check(wheel.horizontal == -40 && wheel.vertical == 20, "滚轮方向映射确定")

    let baseMapping = ViewFollowMapping(
      spread: 1, zoom: 100, center: CGPoint(x: 100, y: 100), canvasAX: canvas)
    let mismatch = ViewFollow.matrixStep(
      current: baseMapping, target: ViewFollowTarget(spread: 2, zoom: 200, cx: 900, cy: 900),
      canvasAX: canvas)
    try check(mismatch.zoomNotches == 0 && mismatch.panPixels == .zero, "跨页不一致 matrixStep 不动")
    let lowZoomStep = ViewFollow.matrixStep(
      current: ViewFollowMapping(spread: 1, zoom: 50, center: CGPoint(x: 100, y: 100), canvasAX: canvas),
      target: ViewFollowTarget(spread: 1, zoom: 5, cx: 100, cy: 100), canvasAX: canvas)
    try check(lowZoomStep.next.zoom >= 10, "matrixStep 直接输入低 zoom 也钳制到协议下限 10")

    var loopMap = baseMapping
    let targetView = ViewFollowTarget(spread: 1, zoom: 150, cx: 1200, cy: 600)
    var converged = false
    for _ in 0..<80 {
      let s = ViewFollow.matrixStep(current: loopMap, target: targetView, canvasAX: canvas)
      loopMap = s.next
      if s.zoomNotches == 0 && s.panPixels == .zero { converged = true; break }
    }
    try check(converged, "matrixStep 有限步收敛，不无限发事件")
    try check(abs(log(Double(loopMap.zoom) / 150.0)) < 0.06
      && hypot(loopMap.center.x - 1200, loopMap.center.y - 600) < 30,
      "收敛后映射矩阵进入单档量化容差内")

    // 4. view 与选区中心校验
    try check(ViewFollowTarget.parse(["spread": 1, "zoom": 42.5, "cx": 10, "cy": -20]) != nil, "合法 view")
    try check(ViewFollowTarget.parse(["spread": 0, "zoom": 10, "cx": 0, "cy": 0]) != nil, "view zoom=10 下限通过")
    for bad in [
      ["spread": true, "zoom": 100, "cx": 0, "cy": 0],
      ["spread": 1.5, "zoom": 100, "cx": 0, "cy": 0],
      ["spread": 1, "zoom": 3, "cx": 0, "cy": 0],
      ["spread": 1, "zoom": 5, "cx": 0, "cy": 0],
      ["spread": 1, "zoom": 9.99, "cx": 0, "cy": 0],
      ["spread": 1, "zoom": 5000, "cx": 0, "cy": 0],
      ["spread": 1, "zoom": 100, "cx": 2e7, "cy": 0],
    ] as [[String: Any]] {
      try check(ViewFollowTarget.parse(bad) == nil, "拒绝非法 view \(bad)")
    }
    let sel = ViewFollow.selectionCenter(
      box: ["x": 0.2, "y": 0.4, "w": 0.4, "h": 0.2],
      spreadBounds: CGRect(x: 10, y: 20, width: 1000, height: 500))
    try check(sel.map { near($0.x, 410) && near($0.y, 270) } == true, "选区归一化中心转跨页点坐标")

    // 5. autoAlign 门禁、延迟取消、失焦取消、快捷键回退
    let sampleCtx = ViewFollowContext(
      pid: 4242, windowAX: CGRect(x: 0, y: 50, width: 1448, height: 823),
      canvasAX: canvas, zoom: 40, documentToken: "设计稿 - Affinity")

    func makeMock() -> (MockHost, ViewFollow, Overlay, Recorder) {
      let host = MockHost()
      host.ctx = sampleCtx
      let vf = ViewFollow(runtime: host.makeRuntime())
      let overlay = Overlay()
      let recorder = Recorder()
      vf.applyFitMapping = { _, _ in recorder.fitCount += 1 }
      vf.sendLocalView = { recorder.payloads.append($0) }
      return (host, vf, overlay, recorder)
    }

    do {
      let (host, vf, overlay, _) = makeMock()
      host.trusted = false
      try check(!vf.autoAlign(spreadBounds: spread, overlay: overlay) && host.fitCalls == 0,
        "无 AX 权限时 autoAlign 拒绝且不触发菜单")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      overlay.available = false
      try check(!vf.autoAlign(spreadBounds: spread, overlay: overlay) && host.fitCalls == 0,
        "文档未连接时 autoAlign 拒绝")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      host.allowsExplicit = false
      try check(!vf.autoAlign(spreadBounds: spread, overlay: overlay) && host.fitCalls == 0,
        "显式触发前台不满足时 autoAlign 拒绝")
    }
    do {
      let (host, vf, overlay, rec) = makeMock()
      try check(vf.autoAlign(spreadBounds: spread, overlay: overlay), "合法 autoAlign 接受触发")
      try check(host.fitCalls == 1, "映射延迟到 UI 稳定后再应用")
      host.runAllScheduled()
      try check(!vf.localShareActive && rec.payloads.isEmpty, "普通自动对齐默认不分享本端视角")
    }
    do {
      let (host, vf, overlay, rec) = makeMock()
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      vf.stopFollowing()
      try check(host.scheduled.allSatisfy { $0.task.isCancelled }, "停止会取消挂起的延迟任务")
      host.runAllScheduled()  // 即便延迟闭包仍被调用
      try check(rec.fitCount == 0 && rec.payloads.isEmpty, "停止后延迟闭包零副作用（不应用映射、不上报）")
    }
    do {
      let (host, vf, overlay, rec) = makeMock()
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      host.front = 9999  // 切到别的 App
      host.runAllScheduled()
      try check(rec.fitCount == 0 && vf.lastStatus.contains("取消"), "自动对齐完成前失焦则取消映射")
    }
    do {
      let (host, vf, overlay, rec) = makeMock()
      host.fitResult = .shortcutFallback
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      host.runAllScheduled()
      try check(rec.fitCount == 1 && vf.lastStatus.contains("已自动识别"), "回退快捷键后仍完成自动对齐")
    }

    // 5b. shareOnAlign 一次性快照 + 显式对齐后的持续本端视角分享
    do {
      let (host, vf, overlay, rec) = makeMock()
      vf.spreadIndex = 2
      // 普通自动对齐不分享；只有调用前显式设 shareOnAlign=true 才分享，且调用即复位
      vf.shareOnAlign = true
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      try check(vf.shareOnAlign == false, "shareOnAlign 在调用时立即复位 false")
      host.runAllScheduled()
      try check(vf.localShareActive && rec.nonNil.count == 1 && rec.nilCount == 0,
        "shareOnAlign 快照为 true 时对齐成功后立即报告一次并开启 localShareActive")

      let shareTimer = host.timers.last!.body
      shareTimer()
      shareTimer()
      try check(rec.payloads.count == 1, "视角未变化时定时器不重发")

      // 标题缩放变化 → 按变化发送新 zoom
      host.ctx?.zoom = 55
      shareTimer()
      try check(rec.nonNil.count == 2 && (rec.nonNil.last?["zoom"] as? Double) == 55, "缩放变化触发新视角上报")
      try check(rec.nonNil.last?["spread"] as? Int == 2 && rec.nonNil.last?["approximate"] as? Bool == true,
        "本端视角标注 spread 与 approximate（pan 不可读）")

      // 选中中心更新焦点 cx/cy（S5 注入 selectionBoxes）
      host.handleStateMessageForTest(vf)
      shareTimer()
      let last = rec.nonNil.last!
      // spread.x = 10, w = 1600, box 中心 x = 0.2+0.1 = 0.3 → 10 + 480 = 490
      try check((last["cx"] as? Double) == 490, "S5 selectionBoxes 选中中心更新本端视角 cx")

      // 失焦撤销：发 nil 且 localShareActive=false、停止后续发送
      host.front = 7777
      shareTimer()
      try check(rec.nilCount == 1 && !vf.localShareActive && host.timers.last!.task.isCancelled,
        "失焦立即发 nil 撤销、清 localShareActive 并取消分享 Timer")
      host.front = 4242
      shareTimer()
      try check(rec.nonNil.count == 3, "失焦撤销后未重新显式开启分享不恢复发送")

      // 一次性快照：下一次未设 true 的普通对齐不再分享，并先撤销上一次
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      try check(vf.shareOnAlign == false, "一次性 shareOnAlign 不会残留到下次调用")
      host.runAllScheduled()
      try check(!vf.localShareActive && rec.nilCount == 1 && rec.nonNil.count == 3,
        "未设 shareOnAlign 的下一次对齐停止分享且不再发非 nil")

      // stopFollowing 即使不在跟随成员，也必须停止分享并清状态
      vf.shareOnAlign = true
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      host.runAllScheduled()
      try check(vf.localShareActive, "shareOnAlign=true 再次开启分享")
      vf.stopFollowing()
      try check(!vf.localShareActive && rec.nilCount == 2, "stopFollowing 同时停止分享、发 nil 并清 localShareActive")

      // reset 发 nil 撤销
      vf.shareOnAlign = true
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      host.runAllScheduled()
      vf.handleStateMessage(["roomClosed": true])
      try check(!vf.localShareActive && rec.nilCount == 3, "房间关闭 reset 发 nil 撤销")

      // 缩放读不到视为失效 → 撤销
      vf.shareOnAlign = true
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      host.runAllScheduled()
      host.ctx?.zoom = nil
      host.timers.last!.body()
      try check(!vf.localShareActive && rec.nilCount == 4, "标题缩放不可读时发 nil 撤销")

      // 开启跟随时先撤销本端分享，且跟随时绝不回传
      host.ctx?.zoom = 40
      vf.shareOnAlign = true
      _ = vf.autoAlign(spreadBounds: spread, overlay: overlay)
      host.runAllScheduled()
      let beforeFollowCount = rec.payloads.count
      host.handleStateMessageForPeers(vf)
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.runAllScheduled()
      try check(!vf.localShareActive && rec.nilCount == 5, "开启跟随前撤销本端视角分享")
      let followTimer = host.timers.last!.body
      vf.receiveRemoteView(["spread": 2, "zoom": 120, "cx": 400, "cy": 300], from: "m1", overlay: overlay)
      for _ in 0..<10 { followTimer() }
      try check(rec.payloads.count == beforeFollowCount + 1, "跟随时本端视角零回传（只多一次 nil 撤销）")
    }

    // 6. 跟随严格身份防护、参考适应起点、停止取消、手动操作退出、实时跨页、防反向失控
    func startReadyFollow() -> (host: MockHost, vf: ViewFollow, overlay: Overlay) {
      let (host, vf, overlay, _) = makeMock()
      host.ctx = ViewFollowContext(
        pid: 4242, windowAX: sampleCtx.windowAX, canvasAX: canvas, zoom: 100,
        documentToken: "设计稿 - Affinity")
      vf.spreadIndex = 0
      vf.spreadBounds = CGRect(x: 0, y: 0, width: 1000, height: 800)
      host.trusted = true
      host.front = 4242
      host.handleStateMessageForPeers(vf)
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.runAllScheduled()
      return (host, vf, overlay)
    }

    do {
      let (host, vf, overlay, _) = makeMock()
      try check(vf.followingMemberID == nil && host.timers.isEmpty, "初始化不自动开启跟随")
      host.front = 8888
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      try check(vf.followingMemberID == nil && host.timers.isEmpty, "Affinity 非前台时拒绝开启跟随")
    }

    // 6a. 参考「适应」起点：触发后才进入延迟准备，准备期零事件，完成才开 Timer
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx?.zoom = 180  // 任意起始缩放，必须经参考适应重建基准
      vf.spreadIndex = 0
      vf.spreadBounds = CGRect(x: 0, y: 0, width: 1000, height: 800)
      vf.handleStateMessage(["peers": [["id": "m1"]]])
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      try check(host.fitCalls == 1 && vf.followingMemberID == "m1", "startFollowing 先触发参考适应")
      try check(host.timers.isEmpty && host.scheduled.count == 1, "参考适应稳定延迟前不开跟随 Timer")
      vf.receiveRemoteView(["spread": 0, "zoom": 150, "cx": 900, "cy": 700], from: "m1", overlay: overlay)
      host.tickTimers()
      try check(host.eventCount == 0, "参考适应延迟期间即使收到远端 view 也零事件")
      host.runAllScheduled()
      try check(!host.timers.isEmpty && vf.followingMemberID == "m1", "参考适应稳定后建立基准并开启跟随 Timer")
      try check(vf.lastStatus.contains("近似") && vf.lastStatus.contains("退出跟随"),
        "跟随文案如实标注选中/跨页中心近似")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx?.zoom = 100
      vf.handleStateMessage(["peers": [["id": "m1"]]])
      host.fitResult = .failed
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      try check(vf.followingMemberID == nil && host.timers.isEmpty && host.scheduled.isEmpty,
        "参考适应菜单与快捷键回退均失败时拒绝启动跟随")
      try check(vf.lastStatus.contains("未开始跟随"), "参考适应失败给出明确拒绝提示")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx?.zoom = 100
      vf.handleStateMessage(["peers": [["id": "m1"]]])
      host.fitResult = .shortcutFallback
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      try check(vf.lastStatus.contains("⌘0"), "参考适应快捷键回退时提示 ⌘0")
      host.runAllScheduled()
      try check(vf.followingMemberID == "m1" && !host.timers.isEmpty, "参考适应快捷键回退成功后仍可进入跟随")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx?.zoom = 100
      vf.handleStateMessage(["peers": [["id": "m1"]]])
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.front = 9999
      host.runAllScheduled()
      try check(vf.followingMemberID == nil && host.timers.isEmpty, "参考适应延迟期间失焦则取消跟随不开 Timer")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx?.zoom = 100
      vf.handleStateMessage(["peers": [["id": "m1"]]])
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      vf.stopFollowing()
      try check(host.scheduled.allSatisfy { $0.task.isCancelled }, "参考适应准备期 stopFollowing 取消挂起任务")
      host.runAllScheduled()
      try check(vf.followingMemberID == nil && host.timers.isEmpty, "参考适应准备期停止后手动触发闭包也不启动 Timer")
    }
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx?.zoom = 100
      vf.handleStateMessage(["peers": [["id": "m1"]]])
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.ctx?.documentToken = "另一份文档 - Affinity"
      host.runAllScheduled()
      try check(vf.followingMemberID == nil && host.timers.isEmpty, "参考适应期间文档身份变化拒绝启动跟随")
    }

    let counterBox = (local: Recorder(), callback: Recorder())
    do {
      let (host, vf, overlay) = startReadyFollow()
      vf.sendLocalView = { counterBox.local.payloads.append($0) }
      try check(vf.followingMemberID == "m1" && host.timers.count == 1, "显式点击后才进入跟随")
      let activeTimer = host.timers.last!.body

      vf.receiveRemoteView(
        ["spread": 0, "zoom": 180, "cx": 800, "cy": 600], from: "m2", overlay: overlay)
      host.resetCounters()
      activeTimer()
      try check(host.eventCount == 0, "非被跟随成员视角被忽略")

      vf.receiveRemoteView(
        ["spread": 0, "zoom": 150, "cx": 600, "cy": 400], from: "m1", overlay: overlay)
      activeTimer()
      try check(host.eventCount > 0 && host.zoomCalls.allSatisfy { $0.pid == 4242 }
        && host.panCalls.allSatisfy { $0.pid == 4242 }, "跟随事件仅投递给目标 Affinity pid")
      for _ in 0..<120 { activeTimer() }
      host.resetCounters()
      activeTimer()
      activeTimer()
      try check(host.eventCount == 0, "视角收敛后相同目标重复 tick 零事件")

      vf.receiveRemoteView(
        ["spread": 0, "zoom": 150, "cx": 600, "cy": 400], from: "m1", overlay: overlay)
      activeTimer()
      try check(host.eventCount == 0, "重复同一条视口不重复执行")
      try check(counterBox.local.payloads.isEmpty && counterBox.callback.payloads.isEmpty,
        "跟随时 sendLocalView 与 onSendView 均零回调")

      vf.receiveRemoteView(
        ["spread": 0, "zoom": 190, "cx": 950, "cy": 750], from: "m1", overlay: overlay)
      host.resetCounters()
      activeTimer()
      try check(host.eventCount > 0, "撤回前未收敛旧目标确实在驱动事件")
      host.handleStateMessageForPeers(vf)
      host.resetCounters()
      for _ in 0..<5 { activeTimer() }
      try check(host.eventCount == 0 && vf.followingMemberID == "m1",
        "state 撤回 view 且无 boxes 后旧 targetView 被清除、零事件")
      vf.receiveRemoteView(
        ["spread": 0, "zoom": 190, "cx": 900, "cy": 700], from: "m1", overlay: overlay)
      host.resetCounters()
      activeTimer()
      try check(host.eventCount > 0, "空 boxes 测试前目标同样在驱动事件")
      vf.handleStateMessage(["peers": [["id": "m1", "boxes": []]]])
      host.resetCounters()
      for _ in 0..<5 { activeTimer() }
      try check(host.eventCount == 0, "空 boxes 也不会保留旧目标继续驱动")

      vf.handleStateMessage([
        "peers": [
          ["id": "m1", "view": ["spread": 0, "zoom": 190, "cx": 900, "cy": 700]],
          ["id": "m2"],
        ],
      ])
      host.front = 7777
      host.resetCounters()
      activeTimer()
      try check(host.eventCount == 0, "失焦切到其他 App 时跟随 tick 零事件")

      host.front = 4242
      host.resetCounters()
      vf.receiveRemoteView(
        ["spread": 5, "zoom": 200, "cx": 50, "cy": 50], from: "m1", overlay: overlay)
      activeTimer()
      try check(host.eventCount == 0, "成员跨页与本端 spreadIndex 不一致时零事件")

      host.resetCounters()
      vf.stopFollowing()
      try check(vf.followingMemberID == nil && host.timers.last!.task.isCancelled,
        "停止跟随立即取消 Timer")
      activeTimer()
      try check(host.eventCount == 0, "停止后旧定时器闭包零事件")

      host.front = 4242
      vf.handleStateMessage([
        "peers": [
          ["id": "m1", "view": ["spread": 0, "zoom": 190, "cx": 900, "cy": 700]],
          ["id": "m2"],
        ],
      ])
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.runAllScheduled()
      let staleTimer = host.timers.last!.body
      vf.startFollowing(memberID: "m2", overlay: overlay) { _ in }
      host.runAllScheduled()
      host.resetCounters()
      staleTimer()
      try check(host.eventCount == 0 && vf.followingMemberID == "m2", "切换跟随成员后旧 Timer 代际失效")

      vf.handleStateMessage(["peers": [["id": "m1"]]])
      try check(vf.followingMemberID == nil && host.timers.last!.task.isCancelled,
        "被跟随成员离线立即退出跟随并取消 Timer")

      vf.handleStateMessage(["peers": [["id": "m1"]]])
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.runAllScheduled()
      let identityTimer = host.timers.last!.body
      host.ctx?.documentToken = "另一份文档 - Affinity"
      host.resetCounters()
      identityTimer()
      try check(vf.followingMemberID == nil && host.eventCount == 0, "文档窗口身份变化立即停止跟随")
    }

    // 手动操作立即退出跟随（行为由「暂停」收紧为「停止并清理」）
    do {
      let (host, vf, overlay) = startReadyFollow()
      let activeTimer = host.timers.last!.body
      vf.receiveRemoteView(
        ["spread": 0, "zoom": 180, "cx": 950, "cy": 700], from: "m1", overlay: overlay)
      host.resetCounters()
      activeTimer()
      try check(host.eventCount > 0, "手动操作前跟随正在正常发事件")

      host.interacting = true
      host.resetCounters()
      activeTimer()
      try check(vf.followingMemberID == nil, "用户手动操作立即将 followingMemberID 置 nil")
      try check(vf.lastStatus == "检测到画布手动操作，已退出跟随", "手动操作退出文案明确")
      try check(host.timers.last!.task.isCancelled
        && host.scheduled.allSatisfy { $0.task.isCancelled }, "手动操作退出取消 Timer 与所有挂起 task")
      host.interacting = false
      for _ in 0..<5 { activeTimer() }
      host.runAllScheduled()
      try check(host.eventCount == 0 && vf.followingMemberID == nil, "手动操作退出后旧 Timer 闭包后续 tick 零事件")
    }

    // currentSpreadIndex 实时跨页闭包优先于 spreadIndex
    do {
      let (host, vf, overlay) = startReadyFollow()
      var liveSpread = 0
      vf.currentSpreadIndex = { liveSpread }
      let activeTimer = host.timers.last!.body
      vf.receiveRemoteView(
        ["spread": 0, "zoom": 180, "cx": 900, "cy": 700], from: "m1", overlay: overlay)
      host.resetCounters()
      activeTimer()
      try check(host.eventCount > 0, "currentSpreadIndex 与目标一致时正常驱动")

      liveSpread = 1  // vf.spreadIndex 仍为 0，但实时跨页已是 1
      host.resetCounters()
      activeTimer()
      try check(host.eventCount == 0 && vf.lastStatus.contains("另一跨页"),
        "currentSpreadIndex 优先于 spreadIndex 判定本端跨页不一致并零事件")

      liveSpread = 0
      host.resetCounters()
      activeTimer()
      try check(host.eventCount > 0, "currentSpreadIndex 恢复一致后恢复驱动")
    }

    // 选区中心降级：只平移不强改缩放
    do {
      let (host, vf, overlay, _) = makeMock()
      host.ctx = ViewFollowContext(
        pid: 4242, windowAX: sampleCtx.windowAX, canvasAX: canvas, zoom: 100,
        documentToken: "设计稿 - Affinity")
      vf.spreadBounds = CGRect(x: 0, y: 0, width: 1000, height: 800)
      vf.spreadIndex = 0
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.runAllScheduled()
      vf.handleStateMessage([
        "peers": [
          ["id": "m1", "boxes": [["x": 0.7, "y": 0.2, "w": 0.1, "h": 0.2]]],
        ],
      ])
      host.resetCounters()
      host.timers.last!.body()
      try check(!host.panCalls.isEmpty && host.zoomCalls.isEmpty, "无 view 时按选中图层中心降级且不强改缩放")
    }

    // 滚轮缩放无响应时连续 3 拍后停止发缩放事件，防无限事件风暴
    do {
      let (host, vf, overlay) = startReadyFollow()
      host.zoomResponds = false
      vf.receiveRemoteView(["spread": 0, "zoom": 200, "cx": 500, "cy": 400], from: "m1", overlay: overlay)
      host.resetCounters()
      host.tickTimers()
      try check(host.zoomCalls.count > 0 && vf.followingMemberID == "m1", "无响应前尝试有限缩放步")
      for _ in 0..<6 { host.tickTimers() }
      host.resetCounters()
      for _ in 0..<20 { host.tickTimers() }
      try check(host.zoomCalls.isEmpty && vf.followingMemberID == "m1", "连续无响应后零缩放事件且保持跟随不风暴")
    }

    // 滚轮方向反了：连续两拍方向相反/误差增大即锁存停缩放，不一路缩到边界
    do {
      let (host, vf, overlay) = startReadyFollow()
      host.reverseZoom = true
      vf.receiveRemoteView(["spread": 0, "zoom": 200, "cx": 500, "cy": 400], from: "m1", overlay: overlay)
      for _ in 0..<5 { host.tickTimers() }
      try check(host.zoomCalls.count > 0 && host.zoomCalls.count <= 10,
        "反向响应前只有少量尝试（未无限连发）")
      try check(vf.lastStatus.contains("方向不符"), "反向响应后状态提示滚轮方向不符")
      try check((host.ctx?.zoom ?? 0) > 30, "反向锁存避免了缩放一路跌到协议下限")

      host.resetCounters()
      for _ in 0..<20 { host.tickTimers() }
      try check(host.zoomCalls.isEmpty && vf.followingMemberID == "m1",
        "反向锁存后持续零缩放且保留平移跟随")

      vf.receiveRemoteView(
        ["spread": 0, "zoom": 260, "cx": 600, "cy": 500], from: "m1", overlay: overlay)
      for _ in 0..<10 { host.tickTimers() }
      try check(host.zoomCalls.isEmpty, "新远端目标也不解除本会话防反向锁存")

      vf.stopFollowing()
      host.reverseZoom = false
      host.ctx?.zoom = 100
      vf.startFollowing(memberID: "m1", overlay: overlay) { _ in }
      host.runAllScheduled()
      vf.receiveRemoteView(["spread": 0, "zoom": 150, "cx": 500, "cy": 400], from: "m1", overlay: overlay)
      host.resetCounters()
      host.timers.last!.body()
      try check(host.zoomCalls.count > 0, "重新显式开启跟随后缩放会话锁存复位")
    }

    print("PASS ViewFollowCheck all offline pure-function and mock safety checks")
  }
}

private extension MockHost {
  func handleStateMessageForTest(_ vf: ViewFollow) {
    vf.handleStateMessage([
      "selectionBoxes": [["x": 0.2, "y": 0.1, "w": 0.2, "h": 0.2]],
      "peers": [],
    ])
  }
  func handleStateMessageForPeers(_ vf: ViewFollow) {
    vf.handleStateMessage([
      "peers": [["id": "m1", "name": "对象"], ["id": "m2", "name": "另一人"]],
    ])
  }
}
