import AppKit

struct CanvasParticipant: Equatable {
  let id: String, name: String, color: String
}

struct CanvasComment: Equatable, Identifiable {
  let id: Int, name: String, color: String, body: String, time: Double, replies: Int
  let point: CGPoint
  let participants: [CanvasParticipant]
  init?(_ value: JSONObject) {
    guard value["kind"] as? String == "comment", let id = value["id"] as? Int,
      let x = value["x"] as? Double, let y = value["y"] as? Double
    else { return nil }
    self.id = id
    point = CGPoint(x: x, y: y)
    name = value["name"] as? String ?? ""
    color = value["color"] as? String ?? ""
    body = value["body"] as? String ?? ""
    time = value["time"] as? Double ?? 0
    replies = value["replyCount"] as? Int ?? 0
    let people = (value["participants"] as? [JSONObject] ?? []).compactMap { person -> CanvasParticipant? in
      guard let id = person["id"] as? String, let name = person["name"] as? String else { return nil }
      return CanvasParticipant(id: id, name: name, color: person["color"] as? String ?? (value["color"] as? String ?? ""))
    }
    participants = people.isEmpty ? [.init(id: value["authorId"] as? String ?? name, name: name, color: color)] : people
  }
}

func messageTime(_ ms: Double) -> String {
  guard ms > 0 else { return "" }
  let date = Date(timeIntervalSince1970: ms / 1000)
  if Calendar.current.isDateInToday(date) { return date.formatted(.dateTime.hour().minute()) }
  return date.formatted(.dateTime.month().day())
}

private func commentSurface(_ rect: CGRect) -> CGPath {
  let radius = rect.height / 2
  let rounded = CGPath(roundedRect: rect, cornerWidth: radius, cornerHeight: radius, transform: nil)
  let anchor = CGPath(rect: CGRect(x: rect.minX, y: rect.minY, width: radius, height: radius), transform: nil)
  return rounded.union(anchor)
}

private final class CommentPreviewSurface: NSView {
  var activate: (() -> Void)?
  override func hitTest(_ point: NSPoint) -> NSView? { bounds.contains(point) ? self : nil }
  override func mouseDown(with event: NSEvent) { activate?() }
  var active = false
  override var isFlipped: Bool { false }
  override func draw(_ dirtyRect: NSRect) {
    guard let context = NSGraphicsContext.current?.cgContext else { return }
    context.setFillColor((active ? PanelPalette.accentFill : PanelPalette.surface).cgColor)
    // Visual corner polish only; anchor/positioning geometry is unchanged.
    let rounded = CGPath(roundedRect: bounds, cornerWidth: 16, cornerHeight: 16, transform: nil)
    let anchor = CGPath(rect: CGRect(x: 0, y: 0, width: 16, height: 16), transform: nil)
    let shape = rounded.union(anchor)
    context.addPath(shape)
    context.fillPath()
    context.setStrokeColor(PanelPalette.hairline.cgColor)
    context.setLineWidth(1)
    context.addPath(shape)
    context.strokePath()
  }
}

private final class PinButton: NSButton {
  static let side: CGFloat = 40
  static let activeColor = PanelPalette.accentFill
  override var isFlipped: Bool { false }
  var emphasized = false { didSet { needsDisplay = true } }
  var participantCount: Int { min(3, comment?.participants.count ?? 1) }
  var pinWidth: CGFloat { Self.side + CGFloat(max(0, participantCount - 1)) * 20 }
  var hover: ((Bool) -> Void)?
  override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
  override func updateTrackingAreas() {
    super.updateTrackingAreas()
    trackingAreas.forEach(removeTrackingArea)
    addTrackingArea(
      NSTrackingArea(
        rect: bounds, options: [.activeAlways, .mouseEnteredAndExited, .inVisibleRect],
        owner: self, userInfo: nil))
  }
  override func mouseEntered(with event: NSEvent) { hover?(true) }
  override func mouseExited(with event: NSEvent) { hover?(false) }
  var comment: CanvasComment? { didSet { needsDisplay = true } }
  override func draw(_ dirtyRect: NSRect) {
    guard let c = comment else { return }
    let outer = bounds.insetBy(dx: PanelGeometry.unit, dy: PanelGeometry.unit)
    NSGraphicsContext.saveGraphicsState()
    let shadow = NSShadow()
    shadow.shadowColor = NSColor.black.withAlphaComponent(0.14)
    shadow.shadowBlurRadius = 8
    shadow.shadowOffset = NSSize(width: 0, height: -2)
    shadow.set()
    if let context = NSGraphicsContext.current?.cgContext {
      let path = commentSurface(outer)
      context.addPath(path)
      context.setFillColor((emphasized ? Self.activeColor : PanelPalette.surface).cgColor)
      context.fillPath()
      context.setStrokeColor(PanelPalette.hairline.cgColor)
      context.setLineWidth(1)
      context.addPath(path)
      context.strokePath()
    }
    NSGraphicsContext.restoreGraphicsState()
    for (index, person) in c.participants.prefix(3).enumerated() {
      let avatar = CGRect(x: outer.minX + 4 + CGFloat(index) * 20, y: outer.minY + 4, width: 24, height: 24)
      PanelPalette.surface.setFill()
      NSBezierPath(ovalIn: avatar.insetBy(dx: -1, dy: -1)).fill()
      memberColor(person.color).setFill()
      NSBezierPath(ovalIn: avatar).fill()
      let text = String(person.name.prefix(1)).uppercased() as NSString
      let attrs: [NSAttributedString.Key: Any] = [
        .font: NSFont.systemFont(ofSize: 12, weight: .medium), .foregroundColor: NSColor.white,
      ]
      let size = text.size(withAttributes: attrs)
      text.draw(at: NSPoint(x: avatar.midX - size.width / 2, y: avatar.midY - size.height / 2), withAttributes: attrs)
    }
  }
}

final class CommentPins: NSObject {
  var open: ((Int) -> Void)?
  var activeID: Int? {
    didSet {
      guard oldValue != activeID else { return }
      for (id, window) in windows { (window.contentView as? PinButton)?.emphasized = id == activeID }
      renderedPreview = nil
      if let hovered, preview != nil { showPreview(hovered) }
    }
  }
  private(set) var windows: [Int: NSPanel] = [:]
  private(set) var preview: NSPanel?
  private var reusablePreview: CanvasPopup?
  var exclusion: (() -> CGRect?)?
  func replayPreview() { if preview != nil { reusablePreview?.present(replay: true) } }
  private var renderedPreview: CanvasComment?
  private var hovered: Int?
  private var pendingPreview: DispatchWorkItem?
  private var pendingClose: DispatchWorkItem?
  private var previousPreview: (id: Int, closed: TimeInterval)?
  private var comments: [CanvasComment] = []
  private var canvas = CGRect.zero
  func hide() {
    windows.values.forEach { if $0.isVisible { $0.orderOut(nil) } }
    closePreview()
    reusablePreview?.dismiss(immediate: true)
  }
  func clear() {
    hide()
    reusablePreview?.dismiss(immediate: true)
    reusablePreview = nil
    renderedPreview = nil
    windows.removeAll()
    comments = []
    activeID = nil
    canvas = .zero
  }
  func display(_ list: [CanvasComment], in rect: CGRect) {
    if list != comments || rect != canvas {
      comments = list
      canvas = rect
      let ids = Set(list.map(\.id))
      for id in windows.keys.filter({ !ids.contains($0) }) {
        (windows.removeValue(forKey: id) as? CanvasPopup)?.dismiss()
      }
      if let h = hovered, !ids.contains(h) { closePreview() }
      var used: [CGRect] = []
      for item in list.sorted(by: { $0.id < $1.id }) {
        let p = windows[item.id] ?? makePin()
        let button = p.contentView as! PinButton
        button.comment = item
        button.tag = item.id
        button.emphasized = item.id == activeID || item.id == hovered
        button.setAccessibilityLabel("评论 #" + String(item.id) + "，" + item.participants.map(\.name).joined(separator: "、") + "，" + item.body)
        button.hover = { [weak self] entered in
          guard let self else { return }
          self.hover(item.id, entered: entered)
        }
        let base = CGPoint(
          x: rect.minX + item.point.x * rect.width - PanelGeometry.unit,
          y: rect.maxY - item.point.y * rect.height - PanelGeometry.unit)
        let size = PinButton.side
        let width = button.pinWidth
        let clampX = { (x: CGFloat) in min(max(x, rect.minX), max(rect.minX, rect.maxX - width)) }
        let clampY = { (y: CGFloat) in min(max(y, rect.minY), max(rect.minY, rect.maxY - size)) }
        var frame = CGRect(x: clampX(base.x), y: clampY(base.y), width: width, height: size)
        if used.contains(where: { $0.intersects(frame.insetBy(dx: 1, dy: 1)) }) {
          let cols = max(1, Int(rect.width / width))
          let rows = max(1, Int(rect.height / size))
          let start = max(0, min(cols - 1, Int((frame.minX - rect.minX) / width)))
          let row = max(0, min(rows - 1, Int((frame.minY - rect.minY) / size)))
          for offset in 0..<(cols * rows) {
            let i = (row * cols + start + offset) % (cols * rows)
            let cell = CGRect(
              x: rect.minX + CGFloat(i % cols) * width, y: rect.minY + CGFloat(i / cols) * size,
              width: width, height: size)
            if !used.contains(where: { $0.intersects(cell.insetBy(dx: 1, dy: 1)) }) {
              frame = cell
              break
            }
          }
        }
        used.append(frame)
        p.setFrame(frame, display: false)
        windows[item.id] = p
      }
    }
    if let hovered, preview != nil { showPreview(hovered) }
    for p in windows.values where !p.isVisible { (p as? CanvasPopup)?.present() }
  }
  private func makePin() -> NSPanel {
    let p = CanvasPopup(
      contentRect: CGRect(x: 0, y: 0, width: PinButton.side, height: PinButton.side),
      styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
    p.isOpaque = false
    p.backgroundColor = .clear
    p.hasShadow = false
    p.hidesOnDeactivate = false
    p.level = NSWindow.Level(rawValue: NSWindow.Level.floating.rawValue + 1)
    p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .ignoresCycle]
    let b = PinButton(frame: CGRect(x: 0, y: 0, width: PinButton.side, height: PinButton.side))
    b.title = ""
    b.isBordered = false
    b.target = self
    b.action = #selector(pressed(_:))
    p.contentView = b
    return p
  }
  @objc private func pressed(_ b: NSButton) {
    activeID = b.tag
    closePreview()
    open?(b.tag)
  }
  func closePreview() {
    pendingClose?.cancel()
    pendingClose = nil
    pendingPreview?.cancel()
    pendingPreview = nil
    (preview as? CanvasPopup)?.dismiss()
    preview = nil
    if let hovered, let button = windows[hovered]?.contentView as? PinButton { button.emphasized = hovered == activeID }
    hovered = nil
    previousPreview = nil
  }
  func approach(_ point: CGPoint) {
    if hovered != nil, let card = preview, card.isVisible, card.frame.insetBy(dx: -4, dy: -4).contains(point) {
      pendingClose?.cancel()
      pendingClose = nil
      return
    }
    let nearest = windows.filter { $0.value.isVisible && $0.value.frame.insetBy(dx: -8, dy: -8).contains(point) }
      .min { a,b in hypot(a.value.frame.midX-point.x,a.value.frame.midY-point.y) < hypot(b.value.frame.midX-point.x,b.value.frame.midY-point.y) }
    if let nearest { hover(nearest.key, entered: true) }
    else if let hovered { hover(hovered, entered: false, at: point) }
  }
  func hover(_ id: Int, entered: Bool, at point: CGPoint = NSEvent.mouseLocation) {
    let now = ProcessInfo.processInfo.systemUptime
    if !entered {
      guard hovered == id else { return }
      if windows[id]?.frame.insetBy(dx: -8, dy: -8).contains(point) == true ||
         preview?.frame.insetBy(dx: -4, dy: -4).contains(point) == true { return }
      guard preview != nil else { closePreview(); return }
      guard pendingClose == nil else { return }
      let exit = DispatchWorkItem { [weak self] in
        guard let self, self.hovered == id else { return }
        self.closePreview()
        self.previousPreview = (id, ProcessInfo.processInfo.systemUptime)
      }
      pendingClose = exit
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.25, execute: exit)
      return
    }
    pendingClose?.cancel()
    pendingClose = nil
    guard hovered != id, windows[id] != nil else { return }
    let warm = preview != nil || previousPreview.map { $0.id != id && now - $0.closed < 0.4 } == true
    pendingPreview?.cancel()
    if let old = hovered, let button = windows[old]?.contentView as? PinButton { button.emphasized = old == activeID }
    hovered = id
    (windows[id]?.contentView as? PinButton)?.emphasized = true
    if warm {
      showPreview(id)
    } else {
      let item = DispatchWorkItem { [weak self] in
        guard let self, self.hovered == id else { return }
        self.showPreview(id)
      }
      pendingPreview = item
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.22, execute: item)
    }
  }
  func showPreview(_ id: Int) {
    guard let item = comments.first(where: { $0.id == id }), let pin = windows[id] else { return }
    pendingPreview?.cancel()
    pendingPreview = nil
    hovered = id
    let p = reusablePreview ?? CanvasPopup(
      contentRect: CGRect(x: 0, y: 0, width: 245, height: 82),
      styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
    p.isOpaque = false
    p.backgroundColor = .clear
    p.hasShadow = true
    p.ignoresMouseEvents = false
    p.hidesOnDeactivate = false
    p.level = NSWindow.Level(rawValue: NSWindow.Level.floating.rawValue + 2)
    p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .ignoresCycle]
    reusablePreview = p
    let area = CanvasRoom.safe(canvas: canvas, screen: pin.screen?.visibleFrame ?? canvas,
                               avoiding: exclusion?(), anchor: .init(x: pin.frame.midX, y: pin.frame.midY),
                               minimum: CGSize(width: 96, height: item.replies > 0 ? 128 : 104))
    guard area.width >= 96, area.height >= 60 else { closePreview(); return }
    let width = min(area.width, 320)
    let body = NativeTextView()
    let selected = activeID == id
    let foreground = PanelPalette.ink
    // Ink stays ≥4.5:1 on both surface and accentFill; accentText highlight is display-only.
    body.configure(item.body, font: .systemFont(ofSize: 13), color: foreground, role: .body, lines: 3,
                   mentionColor: PanelPalette.accentText)
    let bodyHeight = min(60, max(20, body.measuredSize(width: max(1, width - 24)).height))
    let size = CGSize(width: width, height: min(area.height, bodyHeight + (item.replies > 0 ? 108 : 84)))
    if item != renderedPreview || p.contentView?.bounds.size != size {
      let content = CommentPreviewSurface(frame: CGRect(origin: .zero, size: size))
      content.active = selected
      content.activate = { [weak self] in
        self?.closePreview()
        self?.open?(id)
      }
      func label(_ text: String, _ font: NSFont, _ color: NSColor, _ frame: CGRect) {
        let view = NativeTextView()
        view.frame = frame
        view.configure(text, font: font, color: color, role: .label, lines: 1)
        content.addSubview(view)
      }
      for (index, person) in item.participants.prefix(3).enumerated() {
        let disc = NSView(frame: CGRect(x: 12 + CGFloat(index) * 28, y: size.height - 36, width: 24, height: 24))
        disc.wantsLayer = true
        disc.layer?.cornerRadius = 12
        disc.layer?.backgroundColor = memberColor(person.color).cgColor
        let initial = NSTextField(labelWithString: String(person.name.prefix(1)).uppercased())
        initial.font = .systemFont(ofSize: 13, weight: .medium)
        initial.textColor = .white
        initial.alignment = .center
        initial.frame = CGRect(x: 0, y: 4, width: 24, height: 16)
        disc.addSubview(initial)
        content.addSubview(disc)
      }
      // muted never sits on accentFill; active card detail text uses ink instead.
      let detailColor: NSColor = selected ? PanelPalette.ink : PanelPalette.muted
      let timeWidth: CGFloat = width >= 192 ? 76 : 0
      label(item.name, .systemFont(ofSize: 12, weight: .semibold), foreground,
            CGRect(x: 12, y: size.height - 60, width: width - 24 - timeWidth, height: 20))
      if timeWidth > 0 {
        label(messageTime(item.time), .monospacedDigitSystemFont(ofSize: 11, weight: .regular), detailColor,
              CGRect(x: width - timeWidth - 12, y: size.height - 60, width: timeWidth, height: 20))
      }
      body.frame = CGRect(x: 12, y: max(12, size.height - 64 - bodyHeight), width: width - 24, height: bodyHeight)
      content.addSubview(body)
      if item.replies > 0 {
        label(String(item.replies) + " 条回复", .systemFont(ofSize: 11, weight: .medium), detailColor,
              CGRect(x: 12, y: 8, width: width - 24, height: 20))
      }
      p.contentView = content
      renderedPreview = item
    }
    let anchored = CGRect(x: pin.frame.minX + 4, y: pin.frame.minY + 4, width: size.width, height: size.height)
    let frame = area.contains(anchored) ? anchored : CanvasRoom.place(size, near: pin.frame, in: area)
    if frame != p.frame { p.setFrame(frame, display: true) }
    preview = p
    p.present()
  }
}
