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

  // Choose among 8 placements (above, below, left, right and 4 corners) inside room,
  // avoiding covering the trigger source whenever any placement has full clearance.
  static func place(_ size: CGSize, near source: CGRect, in room: CGRect, gap: CGFloat = 8) -> CGRect {
    let w = min(size.width, room.width), h = min(size.height, room.height)
    let candidates: [CGPoint] = [
      CGPoint(x: source.minX, y: source.maxY + gap),                          // above-left
      CGPoint(x: source.maxX - w, y: source.maxY + gap),                      // above-right
      CGPoint(x: source.minX, y: source.minY - h - gap),                      // below-left
      CGPoint(x: source.maxX - w, y: source.minY - h - gap),                  // below-right
      CGPoint(x: source.maxX + gap, y: source.midY - h / 2),                  // right
      CGPoint(x: source.minX - w - gap, y: source.midY - h / 2),              // left
      CGPoint(x: source.maxX + gap, y: source.maxY + gap),                    // top-right corner
      CGPoint(x: source.minX - w - gap, y: source.minY - h - gap),            // bottom-left corner
    ]
    func clamp(_ pt: CGPoint) -> CGRect {
      CGRect(x: max(room.minX, min(pt.x, room.maxX - w)),
             y: max(room.minY, min(pt.y, room.maxY - h)), width: w, height: h)
    }
    var best = clamp(candidates[0])
    var bestScore = CGFloat.greatestFiniteMagnitude
    for pt in candidates {
      let rect = clamp(pt)
      let overlap = rect.intersection(source)
      let overlapArea = overlap.isNull ? 0 : overlap.width * overlap.height
      let shift = hypot(rect.minX - pt.x, rect.minY - pt.y)
      let dist = hypot(rect.midX - source.midX, rect.midY - source.midY)
      let score = overlapArea * 1000 + shift * 8 + dist
      if score < bestScore { bestScore = score; best = rect }
    }
    return best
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
    let curve = exit ? CAMediaTimingFunction(name: .easeIn) : CAMediaTimingFunction(controlPoints: 0.22, 1, 0.36, 1)
    if let view = contentView {
      view.wantsLayer = true
      if let layer = view.layer {
        let keyY = "transform.translation.y"
        let keyS = "transform.scale"
        if reduced {
          layer.removeAnimation(forKey: keyY)
          layer.removeAnimation(forKey: keyS)
        } else {
          let distance = TogetherMotion.shared.offset(.preview)
          let startScale = TogetherMotion.shared.squash(.preview)
          let move = CABasicAnimation(keyPath: keyY)
          move.fromValue = !exit && startFromEdge ? -distance : (layer.presentation()?.value(forKeyPath: keyY) as? CGFloat ?? 0)
          move.toValue = exit ? -distance : 0
          move.duration = duration
          move.timingFunction = curve
          layer.add(move, forKey: keyY)

          let scale = CABasicAnimation(keyPath: keyS)
          scale.fromValue = !exit && startFromEdge ? startScale : (layer.presentation()?.value(forKeyPath: keyS) as? CGFloat ?? 1)
          scale.toValue = exit ? startScale : 1
          scale.duration = duration
          scale.timingFunction = curve
          layer.add(scale, forKey: keyS)
        }
      }
    }
    NSAnimationContext.runAnimationGroup { ctx in
      ctx.duration = exit ? duration : max(0.08, duration * 0.72)
      ctx.timingFunction = curve
      self.animator().alphaValue = alpha
    } completionHandler: { completion() }
  }
}
