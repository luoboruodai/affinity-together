import AppKit
import SwiftUI

@main
struct TypographyCheck {
  static func main() throws {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let output = URL(fileURLWithPath: CommandLine.arguments.dropFirst().first ?? NSTemporaryDirectory())
    try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
    let font = NSFont.systemFont(ofSize: 13)
    let color = NSColor.labelColor
    let chinese = "「一起创作」让每次交流更清楚。请把Affinity中的标题向上移动12px，再检查评论、正文和协作者的光标位置，确保大家看到相同的跨页与最新修改。"
    func check(_ condition: @autoclosure () -> Bool, _ message: String) {
      precondition(condition(), message)
    }
    func style(_ value: NSAttributedString, at: Int = 0) -> NSParagraphStyle {
      value.attribute(.paragraphStyle, at: at, effectiveRange: nil) as! NSParagraphStyle
    }
    let wide = NativeTypography.layout(chinese, font: font, color: color, width: 284)
    check(wide.attributedString.string == chinese, "Spacing must not change source")
    check(style(wide.attributedString).alignment == .justified, "Long Chinese paragraph should justify")
    check(wide.textWidth == 273, "Chinese width must use whole em columns")
    let narrow = NativeTypography.layout(chinese, font: font, color: color, width: 180)
    check(style(narrow.attributedString).alignment == .natural, "Under 15em must not justify")
    check(narrow.textWidth == 180, "Narrow paragraph keeps available width")
    let short = NativeTypography.attributed("标题往上移一点？", font: font, color: color, width: 284)
    check(style(short).alignment == .natural, "Short Chinese text must not justify")
    let english = "Make collaboration clear. Keep the current document open and review every comment before moving the shared title. 中文提示。"
    let englishValue = NativeTypography.attributed(english, font: font, color: color, width: 284)
    check(style(englishValue).alignment == .natural, "English should use native natural alignment")
    let mixed = NativeTypography.attributed("汉A12字👩🏽‍💻中文", font: font, color: color, width: 284)
    check(mixed.attribute(.kern, at: 0, effectiveRange: nil) as? CGFloat == 1.625, "Han/Latin spacing missing")
    check(mixed.attribute(.kern, at: 3, effectiveRange: nil) as? CGFloat == 1.625, "Digit/Han spacing missing")
    for foreign in ["This is primarily English with one 汉A expression in the shared document.",
                    "日本語の漢字Affinityとタイトルを確認します。", "한국어와 漢A 표기를 확인합니다."] {
      let value = NativeTypography.attributed(foreign, font: font, color: color, width: 284)
      var kerned = false
      value.enumerateAttribute(.kern, in: NSRange(location: 0, length: value.length)) { attr, _, _ in
        if attr != nil { kerned = true }
      }
      check(!kerned, "Non-Chinese paragraphs must retain native character spacing")
    }
    for opening in ["「中文段落」检查标题与正文", "“中文段落”检查标题与正文", "（中文段落）检查标题与正文"] {
      let value = NativeTypography.attributed(opening, font: font, color: color, width: 180)
      check(style(value).firstLineHeadIndent < 0, "Chinese opening punctuation must trim leading ink gap")
      check(value.string == opening, "Punctuation trim must preserve source")
    }
    for opening in ["  「中文段落」保留缩进", "“An English quotation” retains its native edge."] {
      let value = NativeTypography.attributed(opening, font: font, color: color, width: 180)
      check(style(value).firstLineHeadIndent == 0, "English/explicit indentation must retain native edge")
    }
    let digitFont = NativeTypography.digitFont(font)
    check((wide.attributedString.attribute(.font, at: 0, effectiveRange: nil) as? NSFont)?.isEqual(font) == true,
          "Body must preserve supplied proportional font")
    let one = ("1" as NSString).size(withAttributes: [.font: digitFont]).width
    let eight = ("8" as NSString).size(withAttributes: [.font: digitFont]).width
    check(abs(one - eight) < 0.01, "Numbers must have native tabular advances")
    check(digitFont.pointSize == font.pointSize, "Point size must remain unchanged")

    let title = "让每次协作都有清晰的方向与及时的反馈"
    check(!ChinesePhraseBreaks.utf16Offsets(in: title).isEmpty, "Bundled BudouX model must load")
    for text in [title, "A clearer direction for every shared creative decision", "「中文标题」与Affinity 12的共同创作👩🏽‍💻", "工作协作与数字1234567890", "\"A quoted title\" for shared work"] {
      for width in [CGFloat(40), 180, 284, 360] {
        let value = NativeTypography.layout(text, font: .systemFont(ofSize: 15, weight: .semibold),
                                            color: color, width: width, role: .heading)
        check(value.attributedString.string == text, "Heading must preserve original")
        check(!value.isTruncated, "Unlimited heading must wrap at narrow widths")
        check(value.size.width <= width + 1, "Heading must not overflow available width")
        print("HEADING width=\(width) measure=\(value.textWidth) lines=\(value.lineRanges.map { (text as NSString).substring(with: $0) })")
      }
    }
    let englishTitle = NativeTypography.layout("A clearer direction for every shared creative decision", font: .systemFont(ofSize: 15, weight: .semibold), color: color, width: 284, role: .heading)
    check(englishTitle.textWidth < 284 && englishTitle.lineRanges.count > 1, "Heading balancing must tighten measure")
    let finalTitleLine = (englishTitle.attributedString.string as NSString).substring(with: englishTitle.lineRanges.last!)
    check(finalTitleLine.split(whereSeparator: { $0.isWhitespace }).count >= 2, "Heading fixture must avoid a lone final word")
    let nonbreaking = "欢迎使用 Affinity\u{00A0}Together 完成当前跨页的共同创作。"
    let nonbreakingLayout = NativeTypography.layout(nonbreaking, font: font, color: color, width: 180)
    for range in nonbreakingLayout.lineRanges {
      let line = (nonbreaking as NSString).substring(with: range)
      check(!line.hasSuffix("Affinity") && !line.hasPrefix("Together"), "Native NBSP should keep fitting words together")
    }
    let bannedStart = CharacterSet(charactersIn: "，。！？、；：）》」』】")
    let bannedEnd = CharacterSet(charactersIn: "（《「『【")
    for range in narrow.lineRanges {
      let line = (chinese as NSString).substring(with: range).trimmingCharacters(in: .whitespacesAndNewlines)
      if let first = line.unicodeScalars.first { check(!bannedStart.contains(first), "Native punctuation must not start a line") }
      if let last = line.unicodeScalars.last { check(!bannedEnd.contains(last), "Opening punctuation must not end a line") }
    }
    let glued = "请把标题向上移动 24 px，检查完成后告诉我们。—— Lin"
    for width in [CGFloat(90), 110, 140, 180, 220] {
      let value = NativeTypography.layout(glued, font: font, color: color, width: width)
      let fragments = value.lineRanges.map { (glued as NSString).substring(with: $0) }
      check(fragments.contains(where: { $0.contains("24 px") }), "Fitting number/unit must share one line")
      check(fragments.contains(where: { $0.contains("—— Lin") }), "Fitting signature must share one line")
      print("GROUP width=\(width) lines=\(fragments)")
    }
    func rawLines(_ attributed: NSAttributedString, width: CGFloat) -> [String] {
      let storage = NSTextStorage(attributedString: attributed)
      let manager = NSLayoutManager()
      let container = NSTextContainer(containerSize: CGSize(width: width, height: 10_000))
      container.lineFragmentPadding = 0
      storage.addLayoutManager(manager)
      manager.addTextContainer(container)
      manager.ensureLayout(for: container)
      var lines: [String] = []
      manager.enumerateLineFragments(forGlyphRange: manager.glyphRange(for: container)) { _, _, _, range, _ in
        let chars = manager.characterRange(forGlyphRange: range, actualGlyphRange: nil)
        lines.append((attributed.string as NSString).substring(with: chars).trimmingCharacters(in: .whitespacesAndNewlines))
      }
      return lines
    }
    let orphanText = "请先保存当前跨页，再与协作者一起确认标题的位置。"
    var orphanVectorFound = false
    for width in stride(from: CGFloat(90), through: 310, by: 1) {
      let improved = NativeTypography.attributed(orphanText, font: font, color: color, width: width)
      let baseline = NSMutableAttributedString(attributedString: improved)
      let originalStyle = (style(improved).mutableCopy() as! NSMutableParagraphStyle)
      originalStyle.lineBreakStrategy = []
      baseline.addAttribute(.paragraphStyle, value: originalStyle, range: NSRange(location: 0, length: baseline.length))
      let before = rawLines(baseline, width: width)
      let afterLayout = NativeTypography.layout(orphanText, font: font, color: color, width: width)
      let after = afterLayout.lineRanges.map { (orphanText as NSString).substring(with: $0) }
      let beforeSignificant = before.last!.filter { !$0.isWhitespace && !$0.isPunctuation }
      let afterSignificant = after.last!.filter { !$0.isWhitespace && !$0.isPunctuation }
      if beforeSignificant.count == 1 && afterSignificant.count > 1 {
        print("ORPHAN width=\(width) before=\(before) after=\(after)")
        orphanVectorFound = true
        break
      }
    }
    check(orphanVectorFound, "Need a measured TextKit orphan improvement vector")
    let orphanEnglish = "Please review the shared document before moving the title together."
    var englishVectorFound = false
    for width in stride(from: CGFloat(100), through: 340, by: 1) {
      let value = NativeTypography.attributed(orphanEnglish, font: font, color: color, width: width)
      let before = rawLines(value, width: width)
      let afterLayout = NativeTypography.layout(orphanEnglish, font: font, color: color, width: width)
      let after = afterLayout.lineRanges.map { (orphanEnglish as NSString).substring(with: $0).trimmingCharacters(in: .whitespacesAndNewlines) }
      if before.count > 1, before.last!.split(whereSeparator: { $0.isWhitespace }).count == 1,
         after.last!.split(whereSeparator: { $0.isWhitespace }).count >= 2,
         before.count == after.count {
        print("ORPHAN EN width=\(width) before=\(before) after=\(after)")
        englishVectorFound = true
        break
      }
    }
    check(englishVectorFound, "Need a measured English orphan improvement vector")

    let label = NativeTextView()
    label.frame = CGRect(x: 0, y: 0, width: 80, height: 22)
    label.configure("很长的文档标题 Affinity Together 123", font: font, color: color, role: .label, lines: 1)
    check(label.string == "很长的文档标题 Affinity Together 123", "NSTextView storage must retain source")
    check(label.isTextTruncated && label.toolTip == label.string, "Truncated label needs full text tooltip")
    label.setFrameSize(CGSize(width: 600, height: 22))
    check(!label.isTextTruncated && label.toolTip == nil, "Fitting label must have no tooltip after resize")
    label.configure("短标题", font: font, color: color, role: .label, lines: 1)
    check(label.toolTip == nil, "Updated fitting text must clear tooltip")
    label.setFrameSize(CGSize(width: 180, height: 70))
    label.configure("「中文段落」检查标题与正文", font: font, color: color)
    label.layoutManager!.ensureLayout(for: label.textContainer!)
    let glyphOrigin = label.layoutManager!.location(forGlyphAt: 0).x +
      label.layoutManager!.lineFragmentRect(forGlyphAt: 0, effectiveRange: nil).minX
    check(glyphOrigin < 0,
          "Ink trim must move actual native glyph position, not only paragraph metadata")
    let softOpening = "请先保存当前跨页，再检查「中文标题」的位置。"
    var softOpeningFound = false
    for width in stride(from: CGFloat(90), through: 180, by: 1) {
      label.setFrameSize(CGSize(width: width, height: 160))
      label.configure(softOpening, font: font, color: color)
      let manager = label.layoutManager!, container = label.textContainer!
      manager.ensureLayout(for: container)
      manager.enumerateLineFragments(forGlyphRange: manager.glyphRange(for: container)) { rect, _, _, glyphs, _ in
        let chars = manager.characterRange(forGlyphRange: glyphs, actualGlyphRange: nil)
        if chars.location > 0, (softOpening as NSString).substring(with: chars).hasPrefix("「") {
          check(manager.location(forGlyphAt: glyphs.location).x + rect.minX < 0,
                "Soft-wrapped opening punctuation must trim actual glyph origin")
          print("SOFT OPENING width=\(width) offset=\(chars.location)")
          softOpeningFound = true
        }
      }
      if softOpeningFound { break }
    }
    check(softOpeningFound, "Need a real soft-wrapped opening punctuation fixture")
    label.setFrameSize(CGSize(width: 180, height: 70))
    label.configure(chinese, font: font, color: color, lines: 2)
    check(label.isTextTruncated && label.toolTip == chinese, "Capped paragraphs need conditional tooltip")
    label.configure(chinese, font: font, color: color, selectable: true)
    check(!label.isTextTruncated && label.toolTip == nil, "Expanded body must show all original text")
    label.setSelectedRange(NSRange(location: 0, length: (chinese as NSString).length))
    let pasteboard = NSPasteboard.withUniqueName()
    check(label.writeSelection(to: pasteboard, types: label.writablePasteboardTypes), "Native selection should write clipboard")
    check(pasteboard.string(forType: .string) == chinese, "Native copy must preserve source exactly")
    pasteboard.releaseGlobally()
    check(label.selectedRange().length == (chinese as NSString).length, "Selection must survive layout")
    label.setFrameSize(CGSize(width: 284, height: 140))
    check(label.selectedRange().length == (chinese as NSString).length, "Resize must retain valid selection")
    let storage = label.textStorage
    label.configure(chinese, font: font, color: color, selectable: true)
    check(label.textStorage === storage && label.selectedRange().length == (chinese as NSString).length,
          "Identical published updates must retain storage and selection")

    struct Fixture: View {
      let width: CGFloat
      let text: String
      var body: some View {
        VStack(alignment: .leading, spacing: 16) {
          SharedHeading("让每次协作都有清晰的方向与及时的反馈", font: .systemFont(ofSize: 15, weight: .semibold), color: .labelColor)
          SharedHeading("A clearer direction for every shared creative decision", font: .systemFont(ofSize: 15, weight: .semibold), color: .labelColor)
          SharedBody(text, font: .systemFont(ofSize: 13), color: .labelColor, selectable: true)
          SharedBody(text, font: .systemFont(ofSize: 13), color: .secondaryLabelColor, lines: 2)
          HStack {
            Button {} label: { FitLabel("打开当前评论", font: .systemFont(ofSize: 13), color: .labelColor) }
            FitLabel("很长的文档标题 Affinity Together 123", font: .systemFont(ofSize: 13), color: .labelColor)
          }
          Spacer(minLength: 0)
        }.padding(16).frame(width: width, height: 520, alignment: .topLeading)
          .background(Color(nsColor: .windowBackgroundColor))
      }
    }
    for width in [CGFloat(220), 334] {
      let host = NSHostingView(rootView: Fixture(width: width, text: chinese))
      let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: width, height: 520),
                            styleMask: [.borderless], backing: .buffered, defer: false)
      window.contentView = host
      window.appearance = NSAppearance(named: .aqua)
      host.layoutSubtreeIfNeeded()
      window.display()
      RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.1))
      host.layoutSubtreeIfNeeded()
      guard let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) else { fatalError("No snapshot") }
      host.cacheDisplay(in: host.bounds, to: bitmap)
      let png = bitmap.representation(using: .png, properties: [:])!
      try png.write(to: output.appendingPathComponent("typography-\(Int(width)).png"))
      check(png.count > 5000, "Native fixture should render nonempty")
    }
    let drawing = NSImage(size: CGSize(width: 300, height: 180))
    drawing.lockFocus()
    NSColor.white.setFill()
    NSBezierPath(rect: CGRect(x: 0, y: 0, width: 300, height: 180)).fill()
    let drawn = NativeTypography.draw(chinese, in: CGRect(x: 16, y: 16, width: 268, height: 148),
                                      font: font, color: .black, lines: 3)
    drawing.unlockFocus()
    check(drawn.isTruncated && drawn.lineRanges.count == 3, "AppKit drawing must share capped layout")
    let drawingBitmap = NSBitmapImageRep(data: drawing.tiffRepresentation!)!
    try drawingBitmap.representation(using: .png, properties: [:])!.write(to: output.appendingPathComponent("typography-appkit.png"))
    print("PASS native typography: CJK policies, spacing, digits, phrase titles, punctuation, resize truncation, tooltip, selection/copy, SwiftUI snapshots")
  }
}
