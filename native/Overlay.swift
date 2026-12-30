import AppKit
import CoreGraphics
import CoreText
import Combine

let affinityID = "com.canva.affinity"
typealias JSONObject = [String: Any]

func memberColor(_ value: String?) -> NSColor {
  var rgb: UInt64 = 0
  Scanner(string: (value ?? "#7163DB").replacingOccurrences(of: "#", with: "")).scanHexInt64(&rgb)
  return NSColor(
    srgbRed: CGFloat((rgb >> 16) & 255) / 255, green: CGFloat((rgb >> 8) & 255) / 255,
    blue: CGFloat(rgb & 255) / 255, alpha: 1)
}

final class Ink: NSView {
  override var isFlipped: Bool { true }
  private struct Activity { var text: String; var editTime: Double?; var life: FeedbackLife; var expires: TimeInterval? }
  private struct Mark { var data: JSONObject; var life: FeedbackLife }
  private var cursorActions: [String: Activity] = [:]
  private var liveMarks: [Int: Mark] = [:]
  private var animationTimer: Timer?
  private var now: TimeInterval { ProcessInfo.processInfo.systemUptime }
  var peers: [JSONObject] = [] {
    didSet {
      let time = now
      let ids = Set(peers.compactMap { $0["id"] as? String })
      cursorActions = cursorActions.filter { ids.contains($0.key) }
      for p in peers {
        guard let id = p["id"] as? String, let text = p["action"] as? String else { continue }
        let edit = (p["edits"] as? [JSONObject])?.last { $0["text"] as? String == text }?["time"] as? Double
        if p["actionActive"] as? Bool == false {
          if cursorActions[id]?.life.end == nil {
            cursorActions[id]?.life.withdraw(at: time, kind: .activity)
            animateFrames()
          }
          continue
        }
        let persistent = p["actionActive"] as? Bool == true
        if var previous = cursorActions[id], previous.text == text {
          if persistent {
            previous.expires = nil
            if previous.life.end != nil { previous.life = .init(start: time); animateFrames() }
            cursorActions[id] = previous
            continue
          }
          guard let edit, edit != previous.editTime else { continue }
          previous.editTime = edit
          previous.expires = time + 2.4
          if previous.life.end != nil { previous.life = .init(start: time); animateFrames() }
          cursorActions[id] = previous
          continue
        }
        cursorActions[id] = Activity(text: text, editTime: edit, life: .init(start: time), expires: persistent ? nil : time + 2.4)
        animateFrames()
      }
    }
  }
  func replay(_ kind: MotionKind) {
    let time = now
    if kind == .activity {
      for id in cursorActions.keys {
        cursorActions[id]?.life = .init(start: time)
        if cursorActions[id]?.expires != nil { cursorActions[id]?.expires = time + 2.4 }
      }
    } else if kind == .mark {
      for id in liveMarks.keys where liveMarks[id]?.life.end == nil { liveMarks[id]?.life = .init(start: time) }
    }
    animateFrames()
  }
  private func animateFrames() {
    needsDisplay = true
    guard animationTimer == nil else { return }
    let t = Timer(timeInterval: 1.0/60, repeats: true) { [weak self] timer in
      guard let self else { timer.invalidate(); return }
      let at = self.now
      let moving = self.cursorActions.values.contains { let a = $0.life.alpha(at: at, kind: .activity); return a > 0 && a < 1 }
        || self.liveMarks.values.contains { let a = $0.life.alpha(at: at, kind: .mark); return a > 0 && a < 1 }
      self.needsDisplay = true
      if !moving { timer.invalidate(); self.animationTimer = nil }
    }
    animationTimer = t; RunLoop.main.add(t, forMode: .common)
  }
  func expireCursorActions() {
    let at = now
    for (id, item) in cursorActions where item.life.end == nil && item.expires.map({ $0 <= at }) == true {
      cursorActions[id]?.life.withdraw(at: at, kind: .activity); animateFrames()
    }
    liveMarks = liveMarks.filter { $0.value.life.end == nil || $0.value.life.alpha(at: at, kind: .mark) > 0 }
  }
  struct ClippedTag: Equatable {
    let frame: CGRect
    let text: String
    let id: String
  }
  private(set) var clippedTags: [ClippedTag] = []
  private(set) var activityFrames: [String: CGRect] = [:]
  var marks: [JSONObject] = [] {
    didSet {
      let at = now
      var active = Set<Int>()
      for mark in marks where mark["kind"] as? String == "reaction" {
        guard let id = mark["id"] as? Int else { continue }
        active.insert(id)
        if liveMarks[id] == nil || liveMarks[id]?.life.end != nil {
          liveMarks[id] = Mark(data: mark, life: .init(start: at)); animateFrames()
        } else { liveMarks[id]?.data = mark }
      }
      for id in liveMarks.keys where !active.contains(id) && liveMarks[id]?.life.end == nil {
        liveMarks[id]?.life.withdraw(at: at, kind: .mark); animateFrames()
      }
    }
  }
  func resetFeedback() { peers = []; marks = []; liveMarks = [:]; clippedTags = []; needsDisplay = true }
  private struct Badge {
    let text: String, line: CTLine, font: NSFont, fill: NSColor
    let width: CGFloat, clipped: Bool
    static let height: CGFloat = 20
    static let inset: CGFloat = 8

    init(_ text: String, fill: NSColor, maxWidth: CGFloat, weight: NSFont.Weight = .semibold) {
      self.text = text
      self.fill = fill
      font = .systemFont(ofSize: 11, weight: weight)
      let attrs: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: NSColor.white]
      let full = CTLineCreateWithAttributedString(NSAttributedString(string: text, attributes: attrs))
      let room = max(1, maxWidth - 2 * Self.inset)
      clipped = CGFloat(CTLineGetTypographicBounds(full, nil, nil, nil)) > room
      if clipped {
        let dots = CTLineCreateWithAttributedString(NSAttributedString(string: "…", attributes: attrs))
        line = CTLineCreateTruncatedLine(full, room, .end, dots) ?? dots
      } else {
        line = full
      }
      width = min(maxWidth, ceil(CGFloat(CTLineGetTypographicBounds(line, nil, nil, nil))) + 2 * Self.inset)
    }
  }

  @discardableResult private func drawBadge(_ badge: Badge, id: String, x: CGFloat, y: CGFloat) -> CGRect {
    let r = CGRect(x: min(max(0, x), max(0, bounds.width - badge.width)),
                   y: min(max(0, y), max(0, bounds.height - Badge.height)),
                   width: badge.width, height: Badge.height)
    if badge.clipped { clippedTags.append(ClippedTag(frame: r, text: badge.text, id: id)) }
    guard let context = NSGraphicsContext.current?.cgContext else { return r }
    context.setFillColor(badge.fill.cgColor)
    context.addPath(PanelGeometry.path(r, radius: PanelGeometry.badge))
    context.fillPath()
    context.saveGState()
    context.clip(to: r)
    context.translateBy(x: r.minX + Badge.inset, y: r.midY + (badge.font.ascender + badge.font.descender) / 2)
    context.scaleBy(x: 1, y: -1)
    context.textMatrix = .identity
    context.textPosition = .zero
    CTLineDraw(badge.line, context)
    context.restoreGState()
    return r
  }

  private func tag(_ text: String, id: String, at point: CGPoint, color: NSColor) {
    drawBadge(Badge(text, fill: color, maxWidth: bounds.width), id: id, x: point.x, y: point.y)
  }

  private func drawCursorLabels(name: String, action: Activity?, id: String, color: NSColor, at point: CGPoint) {
    let identity = Badge(name, fill: color, maxWidth: min(bounds.width, 176))
    let right = point.x + 20 + identity.width <= bounds.maxX
    let nameX = right ? point.x + 20 : point.x - identity.width - 4
    let nameBelow = point.y + 24 + Badge.height <= bounds.maxY
    let nameY = nameBelow ? point.y + 24 : point.y - Badge.height - 4
    let nameFrame = drawBadge(identity, id: id + "/name", x: nameX, y: nameY)

    guard let action, !action.text.isEmpty, action.text != "已加入" else { return }
    let alpha = action.life.alpha(at: now, kind: .activity)
    guard alpha > 0, let ctx = NSGraphicsContext.current?.cgContext else { return }
    let limit = max(1, min(bounds.width - 16, 280) - 16)
    let text = NSAttributedString(string: action.text, attributes: [
      .font: NSFont.systemFont(ofSize: 11), .foregroundColor: PanelPalette.ink])
    let options: NSString.DrawingOptions = [.usesLineFragmentOrigin, .usesFontLeading]
    let measured = text.boundingRect(with: .init(width: limit, height: .greatestFiniteMagnitude), options: options)
    let width = min(limit, ceil(measured.width)) + 16
    let above = max(0, nameFrame.minY - 8), below = max(0, bounds.maxY - nameFrame.maxY - 8)
    let wanted = max(20, ceil(measured.height) + 8)
    let down = below >= wanted || below >= above
    let height = min(wanted, down ? below : above)
    guard height >= 16 else { return }
    let x = max(0, min(right ? nameFrame.minX : nameFrame.maxX - width, bounds.width - width))
    let y = down ? nameFrame.maxY + 4 : nameFrame.minY - 4 - height
    let rect = CGRect(x: x, y: y, width: width, height: height)
    activityFrames[id] = rect
    if height + 0.5 < wanted { clippedTags.append(.init(frame: rect, text: action.text, id: id + "/action")) }
    ctx.saveGState()
    ctx.setAlpha(alpha)
    if !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
      let scale = 0.97 + 0.03 * alpha
      ctx.translateBy(x: rect.minX, y: rect.minY + (down ? -1 : 1) * TogetherMotion.shared.offset(.activity) * (1 - alpha))
      ctx.scaleBy(x: scale, y: scale)
      ctx.translateBy(x: -rect.minX, y: -rect.minY)
    }
    ctx.setShadow(offset: CGSize(width: 0, height: -2), blur: 8, color: NSColor.black.withAlphaComponent(0.12).cgColor)
    ctx.setFillColor(PanelPalette.surface.cgColor)
    let bubblePath = PanelGeometry.path(rect, radius: PanelGeometry.badge)
    ctx.addPath(bubblePath); ctx.fillPath()
    ctx.setShadow(offset: .zero, blur: 0, color: nil)
    ctx.setStrokeColor(PanelPalette.hairline.cgColor); ctx.setLineWidth(1)
    ctx.addPath(PanelGeometry.path(rect.insetBy(dx: 0.5, dy: 0.5), radius: PanelGeometry.badge)); ctx.strokePath()
    ctx.clip(to: rect)
    text.draw(with: rect.insetBy(dx: 8, dy: 4), options: options)
    ctx.restoreGState()
  }

  private func drawPointer(at p: CGPoint, color: NSColor) {
    func point(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: p.x + x, y: p.y + y) }
    let arrow = NSBezierPath()
    arrow.move(to: point(0, 0))
    arrow.curve(to: point(2.4, 0.1), controlPoint1: point(0.4, -0.6), controlPoint2: point(1.4, -0.4))
    arrow.line(to: point(23.1, 7.6))
    arrow.curve(to: point(23.2, 10.6), controlPoint1: point(25.0, 8.3), controlPoint2: point(25.0, 10.0))
    arrow.line(to: point(13.9, 13.5))
    arrow.curve(to: point(13.0, 14.4), controlPoint1: point(13.4, 13.6), controlPoint2: point(13.1, 14.0))
    arrow.line(to: point(10.1, 23.4))
    arrow.curve(to: point(7.3, 23.5), controlPoint1: point(9.6, 25.1), controlPoint2: point(7.9, 25.2))
    arrow.line(to: point(0.1, 2.2))
    arrow.curve(to: point(0, 0), controlPoint1: point(-0.2, 1.2), controlPoint2: point(-0.3, 0.5))
    arrow.close()
    NSGraphicsContext.saveGraphicsState()
    let shadow = NSShadow()
    shadow.shadowColor = NSColor.black.withAlphaComponent(0.26)
    shadow.shadowBlurRadius = 2.3
    shadow.shadowOffset = NSSize(width: 0, height: -1)
    shadow.set()
    arrow.lineWidth = 4.2
    arrow.lineJoinStyle = .round
    NSColor.white.setStroke()
    arrow.stroke()
    NSGraphicsContext.restoreGraphicsState()
    color.setFill()
    arrow.fill()
  }
  override func draw(_ dirtyRect: NSRect) {
    super.draw(dirtyRect)
    clippedTags.removeAll(keepingCapacity: true)
    activityFrames.removeAll(keepingCapacity: true)
    var overlaps: [String: Int] = [:]
    for peer in peers {
      let color = memberColor(peer["color"] as? String)
      let name = peer["name"] as? String ?? ""
      let selected = peer["boxes"] as? [JSONObject] ?? []
      let edits = peer["editBoxes"] as? [JSONObject] ?? []
      for (i, box) in (selected + edits).enumerated() {
        guard let x = box["x"] as? Double, let y = box["y"] as? Double, let w = box["w"] as? Double,
          let h = box["h"] as? Double
        else {
          continue
        }
        let r = CGRect(
          x: x * bounds.width, y: y * bounds.height, width: w * bounds.width,
          height: h * bounds.height)
        let key = NSStringFromRect(r)
        let n = overlaps[key, default: 0]
        overlaps[key] = n + 1
        let overlapInset = -PanelGeometry.unit * CGFloat(n)
        let outline = NSBezierPath(rect: r.insetBy(dx: overlapInset, dy: overlapInset))
        color.setStroke()
        outline.lineWidth = 1.75
        if i >= selected.count { outline.setLineDash([4, 3], count: 2, phase: 0) }
        outline.stroke()
        let label = i < selected.count ? name : name + " 编辑"
        let owner = peer["id"] as? String ?? name
        tag(label, id: owner + "/box/" + String(i), at: CGPoint(x: r.minX, y: r.minY - CGFloat(20 * (n + 1))), color: color)
      }
    }
    for (_, item) in liveMarks.sorted(by: { $0.key < $1.key }) {
      let mark = item.data
      let alpha = item.life.alpha(at: now, kind: .mark)
      guard alpha > 0, let ctx = NSGraphicsContext.current?.cgContext else { continue }
      guard let x = mark["x"] as? Double, let y = mark["y"] as? Double else { continue }
      ctx.saveGState(); ctx.setAlpha(alpha)
      if !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
        let anchor = CGPoint(x: x * bounds.width + 8, y: y * bounds.height + 8)
        let scale = 1 - 0.08 * (1-alpha)
        ctx.translateBy(x: anchor.x, y: anchor.y + TogetherMotion.shared.offset(.mark)*(1-alpha))
        ctx.scaleBy(x: scale, y: scale); ctx.translateBy(x: -anchor.x, y: -anchor.y)
      }
      tag(
        mark["text"] as? String ?? "", id: "mark/" + String(mark["id"] as? Int ?? 0),
        at: CGPoint(x: x * bounds.width + 8, y: y * bounds.height + 8),
        color: memberColor(mark["color"] as? String))
      ctx.restoreGState()
    }
    for peer in peers {
      guard let pos = peer["cursor"] as? [String: Double], let x = pos["x"], let y = pos["y"] else {
        continue
      }
      let p = CGPoint(x: x * bounds.width, y: y * bounds.height)
      let color = memberColor(peer["color"] as? String)
      drawPointer(at: p, color: color)
      let action = (peer["id"] as? String).flatMap { cursorActions[$0] }
      drawCursorLabels(name: peer["name"] as? String ?? "",
                       action: action,
                       id: peer["id"] as? String ?? "", color: color, at: p)
    }
  }
}

final class PickView: NSView {
  var first: CGPoint?
  var pick: ((CGPoint) -> Void)?
  var cancel: (() -> Void)?
  var instruction: String?
  override func resetCursorRects() { addCursorRect(bounds, cursor: .crosshair) }
  override var acceptsFirstResponder: Bool { true }
  override func mouseDown(with event: NSEvent) {
    guard let window else { return }
    pick?(window.convertPoint(toScreen: event.locationInWindow))
  }
  override func keyDown(with event: NSEvent) { if event.keyCode == 53 { cancel?() } }
  override func draw(_ rect: NSRect) {
    if let first, let window {
      let pt = window.convertPoint(fromScreen: first)
      let r = NSRect(x: pt.x - 5, y: pt.y - 5, width: 10, height: 10)
      PanelPalette.accentText.setFill()
      NSBezierPath(ovalIn: r).fill()
    }
    NSColor.black.withAlphaComponent(0.12).setFill()
    bounds.fill()
    let text = instruction ?? (first == nil ? "点跨页左上角　Esc 取消" : "点跨页右下角　Esc 取消")
    let a: [NSAttributedString.Key: Any] = [
      .font: NSFont.systemFont(ofSize: 16, weight: .semibold), .foregroundColor: PanelPalette.ink,
    ]
    let s = (text as NSString).size(withAttributes: a)
    let r = NSRect(
      x: max(16, bounds.midX - s.width / 2 - 20), y: max(16, bounds.maxY - 96), width: min(max(1, bounds.width - 32), s.width + 40), height: 44)
    if let context = NSGraphicsContext.current?.cgContext {
      context.setShadow(offset: CGSize(width: 0, height: -4), blur: 14, color: NSColor.black.withAlphaComponent(0.16).cgColor)
      context.setFillColor(PanelPalette.surface.cgColor)
      context.addPath(PanelGeometry.path(r, radius: 16))
      context.fillPath()
      context.setShadow(offset: .zero, blur: 0, color: nil)
      context.setStrokeColor(PanelPalette.hairline.cgColor); context.setLineWidth(1)
      context.addPath(PanelGeometry.path(r.insetBy(dx: 0.5, dy: 0.5), radius: 16)); context.strokePath()
    }
    (text as NSString).draw(
      at: NSPoint(x: r.minX + 20, y: r.midY - s.height / 2), withAttributes: a)
  }
}
final class PickPanel: NSPanel { override var canBecomeKey: Bool { true } }

final class Overlay {
  let ink = Ink()
  let pins = CommentPins()
  var comments: [CanvasComment] = []
  var placed: ((CGPoint) -> Void)?
  private var placeAfterAlignment = false
  var panel: NSPanel?, picker: NSPanel?, rect: CGRect?, windowFrame: CGRect?, windowID: Int?
  var timer: Timer?, monitor: Any?, pointer: ((CGPoint?) -> Void)?, onChange: ((String) -> Void)?
  var interaction: ((Bool) -> Void)?
  private var interacting = false
  var available = false, previous: CGPoint?, hasPointer = false
  private var hovering: Ink.ClippedTag?
  private var hoverSince = Date.distantPast
  var panelExclusion: (() -> CGRect?)? { didSet { pins.exclusion = panelExclusion } }
  private var replayToken: AnyCancellable?
  private var tipLeft = false
  private var tipAbove = false
  private var hoverTip: CanvasPopup?
  private var tipText = ""
  private var warmUntil = Date.distantPast
  private var suppressedTag: String?

  func updateTagHelp(_ tag: Ink.ClippedTag?, screenPoint: CGPoint = .zero, at now: Date = Date()) {
    if tag?.id != hovering?.id {
      let wasVisible = hoverTip?.isVisible == true
      if wasVisible && hovering != nil { warmUntil = now.addingTimeInterval(0.4) }
      if tag == nil { hoverTip?.dismiss() }
      tipLeft = false; tipAbove = false
      suppressedTag = nil
      hovering = tag
      hoverSince = now
    }
    guard let tag, suppressedTag != tag.id,
          now.timeIntervalSince(hoverSince) >= 0.5 || warmUntil >= now || (hoverTip?.isVisible == true && hoverTip?.identifier?.rawValue == tag.id && now.timeIntervalSince(hoverSince) > 0.5),
          let screen = panel?.screen?.visibleFrame else { return }
    let room = CanvasRoom.safe(canvas: rect ?? screen, screen: screen, avoiding: panelExclusion?(), anchor: screenPoint)
    guard room.width > 40, room.height > 20 else { hoverTip?.dismiss(immediate: true); return }
    let tip = hoverTip ?? CanvasPopup(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
    let background = (tip.contentView as? NSVisualEffectView) ?? NSVisualEffectView()
    let label = (background.subviews.first as? NativeTextView) ?? NativeTextView()
    if tipText != tag.text || label.superview == nil { label.configure(tag.text, font: .systemFont(ofSize: 11), color: PanelPalette.primary, role: .body) }
    let desired = label.measuredSize(width: max(1, min(350, room.width - 16)))
    let size = NSSize(width: min(room.width, desired.width + 16), height: min(room.height, desired.height + 8))
    let rightRoom = room.maxX - screenPoint.x - 12
    if rightRoom < size.width { tipLeft = true } else if rightRoom >= size.width + 24 { tipLeft = false }
    let bottomRoom = screenPoint.y - room.minY - 12
    if bottomRoom < size.height { tipAbove = true } else if bottomRoom >= size.height + 24 { tipAbove = false }
    let x = tipLeft ? screenPoint.x - size.width - 12 : screenPoint.x + 12
    let y = tipAbove ? screenPoint.y + 12 : screenPoint.y - size.height - 12
    let r = CGRect(x: max(room.minX, min(x, room.maxX - size.width)), y: max(room.minY, min(y, room.maxY - size.height)), width: size.width, height: size.height)
    tip.isOpaque = false
    tip.backgroundColor = .clear
    tip.ignoresMouseEvents = true
    tip.hidesOnDeactivate = false
    tip.hasShadow = true
    tip.level = NSWindow.Level(rawValue: NSWindow.Level.floating.rawValue + 2)
    tip.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .ignoresCycle]
    background.frame = CGRect(origin: .zero, size: size)
    background.material = .toolTip
    background.state = .active
    background.appearance = NSAppearance(named: .aqua)
    background.wantsLayer = true
    background.layer?.borderWidth = 1
    background.layer?.borderColor = PanelPalette.hairline.cgColor
    background.layer?.cornerRadius = 16
    background.layer?.cornerCurve = .continuous
    background.layer?.masksToBounds = true
    label.frame = background.bounds.insetBy(dx: 8, dy: 4)
    if label.superview == nil { background.addSubview(label) }
    tip.contentView = background
    tip.identifier = NSUserInterfaceItemIdentifier(tag.id)
    tipText = tag.text
    if tip.frame != r { tip.setFrame(r, display: true) }
    tip.present()
    hoverTip = tip
  }
  var nativeFrame: CGRect? {
    guard
      let pid = NSRunningApplication.runningApplications(withBundleIdentifier: affinityID).first?
        .processIdentifier,
      let entries = CGWindowListCopyWindowInfo(
        [.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]]
    else { return nil }
    for w in entries
    where w[kCGWindowOwnerPID as String] as? Int32 == pid
      && w[kCGWindowLayer as String] as? Int == 0
    {
      if let d = w[kCGWindowBounds as String] as? NSDictionary,
        let frame = CGRect(dictionaryRepresentation: d), frame.width > 220, frame.height > 180
      {
        return frame
      }
    }
    return nil
  }
  init() {
    #if TOGETHER_TUNING
    replayToken = TogetherMotion.shared.$replay.dropFirst().sink { [weak self] kind in
      guard let self, let kind else { return }
      if kind == .activity || kind == .mark { self.ink.replay(kind) }
      if kind == .preview { self.pins.replayPreview(); if self.hovering != nil { self.hoverTip?.present(replay: true) } }
    }
    #endif
    timer = Timer.scheduledTimer(withTimeInterval: 0.065, repeats: true) { [weak self] _ in
      self?.tick()
    }
    monitor = NSEvent.addGlobalMonitorForEvents(matching: [
      .scrollWheel, .magnify, .otherMouseDragged, .leftMouseDown, .rightMouseDown, .leftMouseUp,
    ]) { [weak self] event in
      guard let s = self else { return }
      if event.type == .leftMouseUp {
        s.setInteraction(false)
        return
      }
      guard let r = s.rect, r.contains(NSEvent.mouseLocation),
        NSWorkspace.shared.frontmostApplication?.bundleIdentifier == affinityID
      else { return }
      if event.type == .leftMouseDown { s.setInteraction(true) }
      if event.type == .leftMouseDown || event.type == .rightMouseDown {
        if let id = s.hovering?.id { s.suppressedTag = id; s.hoverTip?.orderOut(nil) }
        return
      }
      s.clear("视图可能已移动，请重新对齐跨页")
    }
  }
  private func setInteraction(_ active: Bool) {
    guard active != interacting else { return }
    interacting = active
    interaction?(active)
  }
  func clear(_ hint: String) {
    appliedFitZoom = nil
    setInteraction(false)
    placeAfterAlignment = false
    updateTagHelp(nil)
    warmUntil = .distantPast
    suppressedTag = nil
    hoverTip?.dismiss(immediate: true)
    hoverTip = nil
    pins.clear()
    picker?.orderOut(nil)
    picker = nil
    panel?.orderOut(nil)
    panel = nil
    rect = nil
    windowFrame = nil
    if hasPointer {
      pointer?(nil)
      hasPointer = false
      previous = nil
    }
    onChange?(hint)
  }
  private(set) var appliedFitZoom: CGFloat?
  /// Applies a fitted full-spread frame in AppKit global screen coordinates.
  /// Keeps manual `calibrate()` untouched and reuses the same panel/pins display path.
  func applyFitMapping(_ r: CGRect, zoom: CGFloat) {
    guard Thread.isMainThread else {
      DispatchQueue.main.async { [weak self] in self?.applyFitMapping(r, zoom: zoom) }
      return
    }
    guard r.minX.isFinite, r.minY.isFinite, r.width.isFinite, r.height.isFinite,
      r.width > 25, r.height > 25, zoom.isFinite, zoom > 0 else {
      onChange?("自动对齐矩形无效，请改用两点手动对齐")
      return
    }
    // Always tear down the previous panel before attach() allocates a new NSPanel —
    // even when the fitted rect is unchanged, otherwise the old window leaks on WindowServer.
    updateTagHelp(nil)
    panel?.orderOut(nil)
    panel = nil
    picker?.orderOut(nil)
    picker = nil
    attach(r.standardized)
    appliedFitZoom = zoom
    onChange?("已自动识别对齐 · 缩放 \(Int(zoom.rounded()))% · \(Int(r.width.rounded())) × \(Int(r.height.rounded())) pt")
  }
  func calibrate() {
    appliedFitZoom = nil
    clear("正在对齐跨页")
    guard available,
      let app = NSRunningApplication.runningApplications(withBundleIdentifier: affinityID).first
    else {
      onChange?("请先连接 Affinity 文档")
      return
    }
    app.activate(options: [])
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { [weak self] in self?.showPicker() }
  }
  func placeComment() {
    guard available else { return }
    if rect == nil {
      calibrate()
      placeAfterAlignment = true
      return
    }
    guard let r = rect else { return }
    picker?.orderOut(nil)
    let p = PickPanel(
      contentRect: r, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered,
      defer: false)
    p.isOpaque = false
    p.backgroundColor = .clear
    p.level = .popUpMenu
    p.hidesOnDeactivate = false
    p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
    let v = PickView(frame: CGRect(origin: .zero, size: r.size))
    v.instruction = "点一下要评论的位置　Esc 取消"
    p.contentView = v
    p.setFrame(r, display: false)
    picker = p
    v.cancel = { [weak self] in
      self?.picker?.orderOut(nil)
      self?.picker = nil
    }
    v.pick = { [weak self] pt in
      guard let self, r.contains(pt) else { return }
      self.picker?.orderOut(nil)
      self.picker = nil
      self.placed?(CGPoint(x: (pt.x - r.minX) / r.width, y: (r.maxY - pt.y) / r.height))
    }
    p.makeKeyAndOrderFront(nil)
    p.makeFirstResponder(v)
  }
  func showPicker() {
    guard available else { return }
    let primaryHeight = NSScreen.screens.first?.frame.height ?? 0
    let hostFrame = nativeFrame.map {
      CGRect(x: $0.minX, y: primaryHeight - $0.maxY, width: $0.width, height: $0.height)
    }
    let screen = NSScreen.screens.max { a, b in
      func area(_ s: NSScreen) -> CGFloat {
        guard let h = hostFrame else { return s.frame.contains(NSEvent.mouseLocation) ? 1 : 0 }
        let r = s.frame.intersection(h)
        return r.isNull ? 0 : r.width * r.height
      }
      return area(a) < area(b)
    }
    guard let screen else { return }
    let p = PickPanel(
      contentRect: screen.frame, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered,
      defer: false)
    p.isOpaque = false
    p.backgroundColor = .clear
    p.level = .popUpMenu
    p.hidesOnDeactivate = false
    p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
    let v = PickView(frame: CGRect(origin: .zero, size: screen.frame.size))
    p.contentView = v
    p.setFrame(screen.frame, display: false)
    picker = p
    v.cancel = { [weak self] in self?.clear("已取消对齐") }
    v.pick = { [weak self, weak v] pt in
      guard let self, let v else { return }
      if let a = v.first {
        let r = CGRect(x: a.x, y: pt.y, width: pt.x - a.x, height: a.y - pt.y).standardized
        guard r.width > 25, r.height > 25 else {
          v.first = nil
          v.needsDisplay = true
          return
        }
        self.picker?.orderOut(nil)
        self.picker = nil
        self.attach(r)
        if self.placeAfterAlignment {
          self.placeAfterAlignment = false
          self.placeComment()
        }
      } else {
        v.first = pt
        v.needsDisplay = true
      }
    }
    p.makeKeyAndOrderFront(nil)
    p.makeFirstResponder(v)
  }
  func attach(_ r: CGRect) {
    windowFrame = nativeFrame
    let p = NSPanel(
      contentRect: r, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered,
      defer: false)
    p.isOpaque = false
    p.backgroundColor = .clear
    p.hasShadow = false
    p.ignoresMouseEvents = true
    p.level = .floating
    p.hidesOnDeactivate = false
    p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .ignoresCycle]
    ink.frame = CGRect(origin: .zero, size: r.size)
    p.contentView = ink
    p.setFrame(r, display: true)
    ink.autoresizingMask = [.width, .height]
    // WindowServer can round a half-point origin. Hit testing and comment pins
    // must use the same frame as the visible ink on this display.
    rect = p.frame
    panel = p
    onChange?("画布尺寸 \(Int(r.width.rounded())) × \(Int(r.height.rounded())) pt")
    tick()
  }
  func tick() {
    guard let r = rect, let p = panel else { return }
    let front = NSWorkspace.shared.frontmostApplication
    let active =
      front?.bundleIdentifier == affinityID
      || front?.processIdentifier == ProcessInfo.processInfo.processIdentifier
    guard active, available else {
      setInteraction(false)
      p.orderOut(nil)
      updateTagHelp(nil)
      pins.hide()
      if hasPointer {
        hasPointer = false
        previous = nil
        pointer?(nil)
      }
      return
    }
    if let f = windowFrame, let current = nativeFrame, current != f {
      clear("窗口位置已改变，请重新对齐")
      return
    }
    if interacting && (NSEvent.pressedMouseButtons & 1) == 0 { setInteraction(false) }
    if !p.isVisible { p.orderFrontRegardless() }
    ink.expireCursorActions()
    pins.display(comments, in: r)
    let mouse = NSEvent.mouseLocation
    pins.approach(mouse)
    let inkPoint = CGPoint(x: mouse.x - r.minX, y: r.maxY - mouse.y)
    updateTagHelp(ink.clippedTags.last(where: { $0.frame.contains(inkPoint) }), screenPoint: mouse)
    if r.contains(mouse) {
      let point = CGPoint(x: (mouse.x - r.minX) / r.width, y: (r.maxY - mouse.y) / r.height)
      if previous != point {
        pointer?(point)
        previous = point
        hasPointer = true
      }
    } else if hasPointer {
      pointer?(nil)
      previous = nil
      hasPointer = false
    }
  }
}
