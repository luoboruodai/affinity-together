import AppKit
import QuartzCore

struct FeedbackLife {
  var start: TimeInterval
  var end: TimeInterval?
  var exitAlpha: CGFloat = 1
  func alpha(at now: TimeInterval, kind: MotionKind) -> CGFloat {
    let reduced = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
    let span = reduced ? 0.15 : TogetherMotion.shared.duration(kind, exiting: end != nil)
    let t = min(1, max(0, (now - (end ?? start)) / span))
    return end == nil ? 1 - pow(1 - t, 3) : exitAlpha * (1 - t)
  }
  mutating func withdraw(at now: TimeInterval, kind: MotionKind) {
    guard end == nil else { return }
    exitAlpha = alpha(at: now, kind: kind)
    end = now
  }
}

enum CanvasRoom {
  // Keep a preview on the same visible piece of the canvas as its anchor.
  static func safe(canvas: CGRect, screen: CGRect, avoiding panel: CGRect?, anchor: CGPoint,
                   minimum: CGSize = .zero) -> CGRect {
    let area = canvas.intersection(screen)
    guard !area.isNull else { return .zero }
    var available = area
    if let panel, panel.intersects(area) {
      let cut = panel.intersection(area)
      let spaces = [
        CGRect(x: area.minX, y: area.minY, width: cut.minX-area.minX, height: area.height),
        CGRect(x: cut.maxX, y: area.minY, width: area.maxX-cut.maxX, height: area.height),
        CGRect(x: area.minX, y: area.minY, width: area.width, height: cut.minY-area.minY),
        CGRect(x: area.minX, y: cut.maxY, width: area.width, height: area.maxY-cut.maxY)]
      let fits = spaces.filter {
        $0.width > 32 && $0.height > 32 && $0.width - 32 >= minimum.width && $0.height - 32 >= minimum.height
      }
      func distance(_ rect: CGRect) -> CGFloat {
        let dx = max(rect.minX - anchor.x, anchor.x - rect.maxX, 0)
        let dy = max(rect.minY - anchor.y, anchor.y - rect.maxY, 0)
        return dx * dx + dy * dy
      }
      guard let best = fits.min(by: { a, b in
        let da = distance(a), db = distance(b)
        return da == db ? a.width * a.height > b.width * b.height : da < db
      }) else { return .zero }
      available = best
    }
    guard available.width > 32 && available.height > 32 else { return .zero }
    return available.insetBy(dx: 16, dy: 16)
  }

  static func place(_ size: CGSize, near source: CGRect, in room: CGRect, gap: CGFloat = 8) -> CGRect {
    let w = min(size.width, room.width), h = min(size.height, room.height)
    let above = room.maxY - source.maxY - gap, below = source.minY - gap - room.minY
    let y = above >= h || above >= below ? source.maxY + gap : source.minY - h - gap
    return CGRect(x: max(room.minX, min(source.minX, room.maxX - w)),
                  y: max(room.minY, min(y, room.maxY - h)), width: w, height: h)
  }
}

final class CanvasPopup: NSPanel {
  private var generation = 0
  private var departing = false
  private var startFromEdge = false
  func present(replay: Bool = false) {
    guard !isVisible || departing || replay else { return }
    generation += 1; departing = false
    startFromEdge = !isVisible || replay
    if startFromEdge { alphaValue = 0 }
    orderFrontRegardless()
    fade(to: 1, exit: false) {}
  }
  func dismiss(immediate: Bool = false) {
    guard isVisible, !departing || immediate else { return }
    generation += 1
    if immediate { departing = false; orderOut(nil); return }
    departing = true
    let current = generation
    fade(to: 0, exit: true) { [weak self] in
      if let self, self.generation == current { self.orderOut(nil); self.departing = false }
    }
  }
  private func fade(to alpha: CGFloat, exit: Bool, completion: @escaping () -> Void) {
    let reduced = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
    let duration = reduced ? 0.15 : TogetherMotion.shared.duration(.preview, exiting: exit)
    if let view = contentView {
      view.wantsLayer = true
      if let layer = view.layer {
        let key = "transform.translation.y"
        if reduced { layer.removeAnimation(forKey: key) }
        else {
          let move = CABasicAnimation(keyPath: key)
          let distance = TogetherMotion.shared.offset(.preview)
          move.fromValue = !exit && startFromEdge ? -distance : (layer.presentation()?.value(forKeyPath: key) as? CGFloat ?? 0)
          move.toValue = exit ? -distance : 0
          move.duration = duration
          move.timingFunction = CAMediaTimingFunction(controlPoints: 0.22, 1, 0.36, 1)
          layer.add(move, forKey: key)
        }
      }
    }
    NSAnimationContext.runAnimationGroup { ctx in
      ctx.duration = duration
      ctx.timingFunction = CAMediaTimingFunction(controlPoints: 0.22, 1, 0.36, 1)
      self.animator().alphaValue = alpha
    } completionHandler: { completion() }
  }
}
