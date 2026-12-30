import AppKit
import CoreText
import NaturalLanguage
import SwiftUI

/// TextKit owns punctuation prohibition, shaping and emergency wrapping. Strings stay untouched.
enum NativeTypography {
  enum Role { case body, heading, label }

  final class Layout {
    let attributedString: NSAttributedString
    let size: CGSize
    let textWidth: CGFloat
    let lineRanges: [NSRange]
    let lineWidths: [CGFloat]
    let isTruncated: Bool
    fileprivate let storage: NSTextStorage
    fileprivate let manager: NSLayoutManager
    fileprivate let container: NSTextContainer
    fileprivate let breaks: LineBreaks

    fileprivate init(_ text: NSAttributedString, width: CGFloat, lines: Int,
                     truncation: NSLineBreakMode, breaks: LineBreaks) {
      attributedString = text
      textWidth = width
      self.breaks = breaks
      storage = NSTextStorage(attributedString: text)
      manager = NSLayoutManager()
      container = NSTextContainer(containerSize: CGSize(width: width, height: 10_000_000))
      container.lineFragmentPadding = 0
      container.maximumNumberOfLines = max(0, lines)
      container.lineBreakMode = lines > 0 ? truncation : .byWordWrapping
      manager.delegate = breaks
      storage.addLayoutManager(manager)
      manager.addTextContainer(container)
      manager.ensureLayout(for: container)
      let glyphs = manager.glyphRange(for: container)
      var ranges: [NSRange] = []
      var widths: [CGFloat] = []
      var truncated = NSMaxRange(glyphs) < manager.numberOfGlyphs
      let layoutManager = manager
      manager.enumerateLineFragments(forGlyphRange: glyphs) { _, used, _, range, _ in
        ranges.append(layoutManager.characterRange(forGlyphRange: range, actualGlyphRange: nil))
        widths.append(used.width)
        if range.length > 0,
           layoutManager.truncatedGlyphRange(inLineFragmentForGlyphAt: range.location).location != NSNotFound {
          truncated = true
        }
      }
      lineRanges = ranges
      lineWidths = widths
      isTruncated = truncated
      let used = manager.usedRect(for: container)
      let extra = manager.extraLineFragmentTextContainer === container ? manager.extraLineFragmentUsedRect : .zero
      size = text.length == 0 ? .zero : CGSize(width: ceil(max(used.maxX, extra.maxX)),
                                               height: ceil(max(used.maxY, extra.maxY)))
    }

    /// The destination uses a flipped coordinate system, as NSView/SwiftUI text views do.
    func draw(at origin: CGPoint) {
      let glyphs = manager.glyphRange(for: container)
      manager.drawBackground(forGlyphRange: glyphs, at: origin)
      manager.drawGlyphs(forGlyphRange: glyphs, at: origin)
    }

    /// Reuse the final shaped lines when revealing individual words.
    func rects(forCharacterRange range: NSRange) -> [CGRect] {
      let characters = NSIntersectionRange(range, NSRange(location: 0, length: storage.length))
      guard characters.length > 0 else { return [] }
      let glyphs = manager.glyphRange(forCharacterRange: characters, actualCharacterRange: nil)
      var result: [CGRect] = []
      manager.enumerateEnclosingRects(forGlyphRange: glyphs,
        withinSelectedGlyphRange: NSRange(location: NSNotFound, length: 0), in: container) { rect, _ in
        result.append(rect)
      }
      return result
    }
  }

  fileprivate final class LineBreaks: NSObject, NSLayoutManagerDelegate {
    let text: NSString
    let allowed: Set<Int>?
    let protected: Set<Int>
    var orphanOffsets: Set<Int> = []
    init(_ value: String, heading: Bool) {
      text = value as NSString
      allowed = heading ? ChinesePhraseBreaks.utf16Offsets(in: value) : nil
      var offsets: Set<Int> = []
      for expression in NativeTypography.connectedGroups {
        for match in expression.matches(in: value, range: NSRange(location: 0, length: text.length)) {
          offsets.formUnion((match.range.location + 1)..<NSMaxRange(match.range))
        }
      }
      protected = offsets
    }
    init(copying other: LineBreaks) {
      text = other.text
      allowed = other.allowed
      protected = other.protected
    }
    func layoutManager(_ layoutManager: NSLayoutManager,
                       shouldBreakLineByWordBeforeCharacterAt charIndex: Int) -> Bool {
      guard charIndex > 0, charIndex < text.length else { return true }
      if protected.contains(charIndex) || orphanOffsets.contains(charIndex) { return false }
      guard let allowed else { return true }
      let before = text.character(at: charIndex - 1), after = text.character(at: charIndex)
      // Keep Latin word and whitespace behavior native, including mixed-language titles.
      if !NativeTypography.isHan(before) && !NativeTypography.isHan(after) { return true }
      if UnicodeScalar(before).map({ CharacterSet.whitespacesAndNewlines.contains($0) }) == true ||
         UnicodeScalar(after).map({ CharacterSet.whitespacesAndNewlines.contains($0) }) == true { return true }
      return allowed.contains(charIndex)
    }
    func layoutManager(_ manager: NSLayoutManager, didCompleteLayoutFor container: NSTextContainer?,
                       atEnd layoutFinishedFlag: Bool) {
      guard let container, let storage = manager.textStorage else { return }
      let glyphs = manager.glyphRange(for: container)
      var shifts: [(NSRange, CGFloat)] = []
      manager.enumerateLineFragments(forGlyphRange: glyphs) { _, _, _, range, _ in
        guard range.length > 0 else { return }
        let chars = manager.characterRange(forGlyphRange: range, actualGlyphRange: nil)
        guard chars.location < storage.length else { return }
        let source = storage.string as NSString
        let paragraph = source.substring(with: source.paragraphRange(for: chars))
        guard paragraph.first?.isWhitespace != true, NativeTypography.isChineseContext(paragraph),
              let first = source.substring(with: NSRange(location: chars.location, length: 1)).first,
              "「“（".contains(first),
              let font = storage.attribute(.font, at: chars.location, effectiveRange: nil) as? NSFont else { return }
        let trim = NativeTypography.glyphInkTrim(first, font: font)
        guard trim > 0 else { return }
        let current = manager.location(forGlyphAt: range.location).x
        let delta = -trim - current
        if abs(delta) > 0.01 { shifts.append((range, delta)) }
      }
      // TextKit 1 clamps negative paragraph indents. Shift its real glyph positions so native
      // selection and display share the trimmed geometry; the attributed source stays intact.
      for (range, delta) in shifts {
        let positions = (range.location..<NSMaxRange(range)).map { manager.location(forGlyphAt: $0) }
        for (offset, position) in positions.enumerated() {
          let index = range.location + offset
          manager.setLocation(CGPoint(x: position.x + delta, y: position.y),
                              forStartOfGlyphRange: NSRange(location: index, length: 1))
          manager.setDrawsOutsideLineFragment(true, forGlyphAt: index)
        }
      }
    }
  }

  private static let connectedGroups: [NSRegularExpression] = [
    #"(?<![0-9.])\d+(?:[.,]\d+)?[ \t\u00A0\u202F]+(?:px|pt|rem|em|mm|cm|km|ms|kg|s|%|°C)(?![A-Za-z])"#,
    #"[—–]{1,2}[ \t\u00A0\u202F]+[\p{L}\p{N}_-]+"#,
  ].map { try! NSRegularExpression(pattern: $0) }

  private static func openingInkTrim(_ paragraph: String, font: NSFont) -> CGFloat {
    guard let first = paragraph.first, "「“（".contains(first) else { return 0 }
    // English quotations and explicitly indented paragraphs retain the caller's original edge.
    guard isChineseContext(paragraph) else { return 0 }
    return glyphInkTrim(first, font: font)
  }
  private static func glyphInkTrim(_ first: Character, font: NSFont) -> CGFloat {
    let line = CTLineCreateWithAttributedString(NSAttributedString(string: String(first), attributes: [.font: font]))
    let ink = CTLineGetBoundsWithOptions(line, .useGlyphPathBounds)
    return min(font.pointSize / 2, max(0, ink.minX))
  }

  private static func isHan(_ unit: unichar) -> Bool {
    (0x3400...0x9FFF).contains(unit) || (0xF900...0xFAFF).contains(unit)
  }
  private static func isHan(_ character: Character) -> Bool {
    character.unicodeScalars.contains {
      (0x3400...0x9FFF).contains($0.value) || (0x20000...0x323AF).contains($0.value) ||
      (0xF900...0xFAFF).contains($0.value)
    }
  }
  private static func isLatinOrDigit(_ character: Character) -> Bool {
    character.unicodeScalars.allSatisfy {
      CharacterSet.decimalDigits.contains($0) ||
      ((0x0041...0x024F).contains($0.value) && CharacterSet.letters.contains($0))
    }
  }
  private static func isChineseContext(_ paragraph: String) -> Bool {
    let scalars = paragraph.unicodeScalars
    if scalars.contains(where: { (0x3040...0x30FF).contains($0.value) ||
      (0x1100...0x11FF).contains($0.value) || (0xAC00...0xD7AF).contains($0.value) }) { return false }
    let language = NLLanguageRecognizer.dominantLanguage(for: paragraph)
    if language == .japanese || language == .korean { return false }
    let letters = paragraph.filter { $0.isLetter }
    let han = letters.filter { isHan($0) }.count
    guard han > 0 else { return false }
    return language == .simplifiedChinese || language == .traditionalChinese || han * 2 >= letters.count
  }
  private static func justifies(_ paragraph: String, width: CGFloat, font: NSFont) -> Bool {
    let significant = paragraph.filter { !$0.isWhitespace && !$0.isPunctuation }
    let han = significant.filter { isHan($0) }.count
    return isChineseContext(paragraph) && width >= font.pointSize * 15 && han >= 30 &&
      Double(han) / Double(max(1, significant.count)) >= 0.6
  }

  static func digitFont(_ font: NSFont) -> NSFont {
    let descriptor = font.fontDescriptor.addingAttributes([
      .featureSettings: [[NSFontDescriptor.FeatureKey.typeIdentifier: kNumberSpacingType,
                          NSFontDescriptor.FeatureKey.selectorIdentifier: kMonospacedNumbersSelector]]
    ])
    return NSFont(descriptor: descriptor, size: font.pointSize) ?? font
  }

  /// Display-only @mention ranges (UTF-16); excludes email addresses and keeps source untouched.
  static func mentionRanges(in text: String) -> [NSRange] {
    guard let regex = try? NSRegularExpression(
      pattern: #"(?<![\p{L}\p{N}@])@[\p{Han}\p{L}\p{N}_·]+"#) else { return [] }
    let ns = text as NSString
    return regex.matches(in: text, range: NSRange(location: 0, length: ns.length)).map(\.range)
  }

  static func attributed(_ text: String, font: NSFont, color: NSColor,
                         width: CGFloat, role: Role = .body,
                         mentionColor: NSColor? = nil) -> NSAttributedString {
    let result = NSMutableAttributedString(string: text, attributes: [.font: font, .foregroundColor: color])
    let ns = text as NSString
    ns.enumerateSubstrings(in: NSRange(location: 0, length: ns.length), options: .byParagraphs) {
      _, _, enclosing, _ in
      let source = ns.substring(with: enclosing)
      let paragraph = NSMutableParagraphStyle()
      if role == .body && justifies(source, width: width, font: font) {
        paragraph.alignment = .justified
        let remainder = width - floor(width / font.pointSize) * font.pointSize
        if remainder > 0 { paragraph.tailIndent = -remainder }
      } else {
        paragraph.alignment = .natural
      }
      paragraph.lineBreakMode = .byWordWrapping
      paragraph.lineBreakStrategy = .standard // Includes the native pushOut orphan strategy.
      paragraph.hyphenationFactor = 0
      paragraph.allowsDefaultTighteningForTruncation = false
      paragraph.firstLineHeadIndent = -openingInkTrim(source, font: font)
      result.addAttribute(.paragraphStyle, value: paragraph, range: enclosing)
      if isChineseContext(source) {
        let characters = Array(source)
        var offset = enclosing.location
        for index in characters.indices {
          let character = characters[index]
          let count = String(character).utf16.count
          if index + 1 < characters.count {
            let next = characters[index + 1]
            if (isHan(character) && isLatinOrDigit(next)) || (isLatinOrDigit(character) && isHan(next)) {
              // Attribute-only spacing survives selection/copy without adding spaces to source text.
              result.addAttribute(.kern, value: font.pointSize * 0.125,
                                  range: NSRange(location: offset, length: count))
            }
          }
          offset += count
        }
      }
    }
    if let mentionColor {
      for range in mentionRanges(in: text) {
        result.addAttribute(.foregroundColor, value: mentionColor, range: range)
      }
    }
    return result
  }

  static func layout(_ text: String, font: NSFont, color: NSColor, width: CGFloat,
                     role: Role = .body, lines: Int = 0,
                     truncation: NSLineBreakMode = .byTruncatingTail,
                     mentionColor: NSColor? = nil) -> Layout {
    let available = max(1, width.isFinite ? width : 10_000_000)
    let paragraphs = text.components(separatedBy: .newlines).filter { !$0.isEmpty }
    let chineseBody = role == .body && !paragraphs.isEmpty && paragraphs.allSatisfy {
      justifies($0, width: available, font: font)
    }
    let column = chineseBody ? max(font.pointSize, floor(available / font.pointSize) * font.pointSize) : available
    let string = attributed(text, font: font, color: color, width: column, role: role, mentionColor: mentionColor)
    let phraseBreaks = LineBreaks(text, heading: role == .heading && isChineseContext(text))
    func measure(_ width: CGFloat) -> Layout {
      let breaks = LineBreaks(copying: phraseBreaks)
      let first = Layout(string, width: width, lines: lines, truncation: truncation, breaks: breaks)
      guard lines != 1, !first.isTruncated, width >= font.pointSize * 4 else { return first }
      // TextKit 1 may ignore pushOut for CJK. Move one preceding word/character to a lone final glyph.
      let ns = text as NSString
      for index in first.lineRanges.indices where index > 0 {
        let range = first.lineRanges[index]
        let fragment = ns.substring(with: range)
        let paragraph = ns.paragraphRange(for: range)
        let lastInParagraph = NSMaxRange(range) >= NSMaxRange(paragraph)
        let previous = first.lineRanges[index - 1]
        guard lastInParagraph, previous.location >= paragraph.location else { continue }
        let significant = fragment.filter { !$0.isWhitespace && !$0.isPunctuation }
        if significant.count == 1, significant.first.map({ isHan($0) }) == true,
           isChineseContext(ns.substring(with: paragraph)) {
          breaks.orphanOffsets.insert(range.location)
        } else {
          let paragraphText = ns.substring(with: paragraph)
          let letters = paragraphText.filter { $0.isLetter }
          let latin = letters.filter { isLatinOrDigit($0) }.count
          let words = fragment.split(whereSeparator: { $0.isWhitespace })
          let previousWords = ns.substring(with: previous).split(whereSeparator: { $0.isWhitespace })
          if latin * 2 > letters.count, words.count == 1, let preceding = previousWords.last {
            let joined = String(preceding) + " " + String(words[0])
            if (joined as NSString).size(withAttributes: [.font: font]).width <= width {
              breaks.orphanOffsets.insert(range.location)
            }
          }
        }
      }
      guard !breaks.orphanOffsets.isEmpty else { return first }
      let adjusted = Layout(string, width: width, lines: lines, truncation: truncation, breaks: breaks)
      return adjusted.lineRanges.count == first.lineRanges.count && !adjusted.isTruncated ? adjusted : first
    }
    let full = measure(column)
    // Find a tighter title measure with the same line count. No inserted breaks or font shrinking.
    guard role == .heading, !full.isTruncated, (2...6).contains(full.lineRanges.count),
          !text.contains("\n"), column >= font.pointSize * 8 else { return full }
    var lower = column * 0.5, upper = column
    var best = full
    for _ in 0..<8 {
      let candidate = measure((lower + upper) / 2)
      if candidate.lineRanges.count == full.lineRanges.count && !candidate.isTruncated {
        best = candidate
        upper = candidate.textWidth
      } else { lower = candidate.textWidth }
    }
    return best
  }

  @discardableResult
  static func draw(_ text: String, in rect: CGRect, font: NSFont, color: NSColor,
                   role: Role = .body, lines: Int = 0,
                   truncation: NSLineBreakMode = .byTruncatingTail) -> Layout {
    let value = layout(text, font: font, color: color, width: rect.width,
                       role: role, lines: lines, truncation: truncation)
    NSGraphicsContext.saveGraphicsState()
    NSBezierPath(rect: rect).addClip()
    if NSGraphicsContext.current?.isFlipped == true {
      value.draw(at: rect.origin)
    } else {
      let originalContext = NSGraphicsContext.current
      let transform = AffineTransform(translationByX: rect.minX, byY: rect.maxY)
      var flipped = transform
      flipped.scale(x: 1, y: -1)
      (flipped as NSAffineTransform).concat()
      if let context = originalContext {
        NSGraphicsContext.current = NSGraphicsContext(cgContext: context.cgContext, flipped: true)
      }
      value.draw(at: .zero)
      NSGraphicsContext.current = originalContext
    }
    NSGraphicsContext.restoreGraphicsState()
    return value
  }
}

/// Reusable AppKit summary view. Configure on content changes; relayout follows frame changes.
final class NativeTextView: NSTextView {
  private var source = ""
  private var sourceFont = NSFont.systemFont(ofSize: 13)
  private var sourceColor = PanelPalette.ink
  private var role: NativeTypography.Role = .body
  private var lineLimit = 0
  private var truncation: NSLineBreakMode = .byTruncatingTail
  private var mentionColor: NSColor?
  private var measured: NativeTypography.Layout?
  private var layouts: [CGFloat: NativeTypography.Layout] = [:]
  private var ownedStorage: NSTextStorage?
  private var applying = false

  convenience init() { self.init(frame: .zero, textContainer: nil) }
  override init(frame frameRect: NSRect, textContainer container: NSTextContainer?) {
    let storage = NSTextStorage()
    let manager = NSLayoutManager()
    let actual = container ?? NSTextContainer()
    if container == nil {
      storage.addLayoutManager(manager)
      manager.addTextContainer(actual)
    }
    super.init(frame: frameRect, textContainer: actual)
    ownedStorage = actual.layoutManager?.textStorage
    isEditable = false
    isSelectable = false
    isRichText = false
    drawsBackground = false
    textContainerInset = .zero
    isHorizontallyResizable = false
    isVerticallyResizable = false
    textContainer?.lineFragmentPadding = 0
    textContainer?.widthTracksTextView = false
    textContainer?.heightTracksTextView = false
    setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
  }
  required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

  func configure(_ text: String, font: NSFont, color: NSColor, role: NativeTypography.Role = .body,
                 lines: Int = 0, selectable: Bool = false,
                 truncation: NSLineBreakMode = .byTruncatingTail,
                 mentionColor: NSColor? = nil) {
    let changed = text != source || !font.isEqual(sourceFont) || !color.isEqual(sourceColor) ||
      role != self.role || lines != lineLimit || truncation != self.truncation ||
      mentionColor != self.mentionColor
    let selectionChanged = isSelectable != selectable
    if !changed && !selectionChanged && measured != nil { return }
    source = text
    sourceFont = font
    sourceColor = color
    self.role = role
    lineLimit = lines
    self.truncation = truncation
    self.mentionColor = mentionColor
    if changed { layouts.removeAll() }
    isSelectable = selectable
    setAccessibilityRole(selectable ? .textArea : .staticText)
    setAccessibilityValue(text)
    apply(width: max(1, bounds.width))
  }

  func measuredSize(width: CGFloat) -> CGSize {
    let value = layout(width: width)
    return CGSize(width: min(width, value.size.width), height: value.size.height)
  }
  var isTextTruncated: Bool { measured?.isTruncated ?? false }

  private func layout(width: CGFloat) -> NativeTypography.Layout {
    if let cached = layouts[width] { return cached }
    let value = NativeTypography.layout(source, font: sourceFont, color: sourceColor,
                                       width: width, role: role, lines: lineLimit, truncation: truncation,
                                       mentionColor: mentionColor)
    if layouts.count >= 6 { layouts.removeAll() }
    layouts[width] = value
    return value
  }

  override func setFrameSize(_ newSize: NSSize) {
    super.setFrameSize(newSize)
    if !applying { apply(width: max(1, newSize.width)) }
  }
  private func apply(width: CGFloat) {
    applying = true
    defer { applying = false }
    let selection = selectedRanges
    let value = layout(width: width)
    if measured === value { return }
    measured = value // Retains the layout delegate.
    layoutManager?.delegate = value.breaks
    textContainer?.containerSize = CGSize(width: value.textWidth, height: 10_000_000)
    textContainer?.maximumNumberOfLines = max(0, lineLimit)
    textContainer?.lineBreakMode = lineLimit > 0 ? truncation : .byWordWrapping
    textStorage?.setAttributedString(value.attributedString)
    if isSelectable, selection.allSatisfy({ NSMaxRange($0.rangeValue) <= (source as NSString).length }) {
      selectedRanges = selection
    }
    toolTip = value.isTruncated ? source : nil
  }
  override var intrinsicContentSize: NSSize {
    CGSize(width: NSView.noIntrinsicMetric, height: measured?.size.height ?? 0)
  }
  // Nonselectable text remains a passive label inside the original SwiftUI Button.
  override func hitTest(_ point: NSPoint) -> NSView? { isSelectable ? super.hitTest(point) : nil }
}

private struct SharedNativeText: NSViewRepresentable {
  let text: String
  let font: NSFont
  let color: NSColor
  var role: NativeTypography.Role = .body
  var lines = 0
  var selectable = false
  var truncation: NSLineBreakMode = .byTruncatingTail
  var mentionColor: NSColor? = nil
  func makeNSView(context: Context) -> NativeTextView { NativeTextView() }
  func updateNSView(_ view: NativeTextView, context: Context) {
    view.configure(text, font: font, color: color, role: role, lines: lines,
                   selectable: selectable, truncation: truncation, mentionColor: mentionColor)
  }
  func sizeThatFits(_ proposal: ProposedViewSize, nsView: NativeTextView, context: Context) -> CGSize? {
    let width = max(1, proposal.width ?? 10_000_000)
    return nsView.measuredSize(width: width)
  }
}

struct SharedBody: View {
  let text: String
  let font: NSFont
  let color: NSColor
  let lines: Int
  let selectable: Bool
  let highlightMentions: Bool
  init(_ text: String, font: NSFont, color: NSColor, lines: Int = 0, selectable: Bool = false,
       highlightMentions: Bool = false) {
    self.text = text; self.font = font; self.color = color; self.lines = lines
    self.selectable = selectable; self.highlightMentions = highlightMentions
  }
  var body: some View {
    SharedNativeText(text: text, font: font, color: color, lines: lines, selectable: selectable,
                     mentionColor: highlightMentions ? PanelPalette.accentText : nil)
  }
}

struct SharedHeading: View {
  let text: String
  let font: NSFont
  let color: NSColor
  let lines: Int
  init(_ text: String, font: NSFont, color: NSColor, lines: Int = 0) {
    self.text = text; self.font = font; self.color = color; self.lines = lines
  }
  var body: some View { SharedNativeText(text: text, font: font, color: color, role: .heading, lines: lines) }
}

struct FitLabel: View {
  let text: String
  let font: NSFont
  let color: NSColor
  let truncation: NSLineBreakMode
  init(_ text: String, font: NSFont, color: NSColor, truncation: NSLineBreakMode = .byTruncatingTail) {
    self.text = text; self.font = font; self.color = color; self.truncation = truncation
  }
  var body: some View {
    SharedNativeText(text: text, font: font, color: color, role: .label, lines: 1, truncation: truncation)
  }
}
