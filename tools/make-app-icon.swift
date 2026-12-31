#!/usr/bin/env swift
// Pure-vector App Icon generator for Affinity Together (Kubai squircle language).
// Usage:
//   swift tools/make-app-icon.swift [--variant a|b] [--out-dir DIR]
//   (default --variant is b, the deep forest-green selected icon)
//                                   [--png PATH] [--icns PATH] [--ico PATH]
//                                   [--sheet PATH]
import AppKit
import CoreGraphics
import Foundation

enum IconVariant: String {
    case a
    case b
}

enum IconError: Error, CustomStringConvertible {
    case message(String)
    var description: String {
        switch self {
        case .message(let text): return text
        }
    }
}

let canvasSide: CGFloat = 1024
let tileOrigin: CGFloat = 100
let tileSide: CGFloat = 824
let tileCenter: CGFloat = 512
let tileHalf: CGFloat = tileSide / 2
let squirclePower: CGFloat = 4.8

func rgb(_ hex: UInt32, _ alpha: CGFloat = 1.0) -> CGColor {
    let r = CGFloat((hex >> 16) & 0xFF) / 255.0
    let g = CGFloat((hex >> 8) & 0xFF) / 255.0
    let b = CGFloat(hex & 0xFF) / 255.0
    return CGColor(colorSpace: CGColorSpace(name: CGColorSpace.sRGB)!, components: [r, g, b, alpha])!
}

func makeSquirclePath() -> CGPath {
    let path = CGMutablePath()
    let steps = 1440
    let exp = 2.0 / Double(squirclePower)
    for i in 0...steps {
        let t = (Double.pi * 2.0 * Double(i)) / Double(steps)
        let c = cos(t)
        let s = sin(t)
        let x = Double(tileCenter) + Double(tileHalf) * copysign(pow(abs(c), exp), c)
        let y = Double(tileCenter) + Double(tileHalf) * copysign(pow(abs(s), exp), s)
        let pt = CGPoint(x: CGFloat(x), y: CGFloat(y))
        if i == 0 { path.move(to: pt) } else { path.addLine(to: pt) }
    }
    path.closeSubpath()
    return path
}

// Points ordered top -> right -> bottom -> left in a top-left y-down coordinate system.
func roundedRectPoints(x: CGFloat, y: CGFloat, w: CGFloat, h: CGFloat, r: CGFloat, reverse: Bool) -> [CGPoint] {
    let clampedR = min(r, min(w, h) / 2)
    let corners: [(CGFloat, CGFloat, Double)] = [
        (x + w - clampedR, y + clampedR, -Double.pi / 2),
        (x + w - clampedR, y + h - clampedR, 0),
        (x + clampedR, y + h - clampedR, Double.pi / 2),
        (x + clampedR, y + clampedR, Double.pi),
    ]
    let steps = 32
    var pts: [CGPoint] = []
    for (cx, cy, startAngle) in corners {
        for i in 0...steps {
            let angle = startAngle + (Double.pi / 2) * Double(i) / Double(steps)
            pts.append(CGPoint(x: cx + clampedR * CGFloat(Foundation.cos(angle)), y: cy + clampedR * CGFloat(Foundation.sin(angle))))
        }
    }
    return reverse ? pts.reversed() : pts
}

func addPolygon(_ pts: [CGPoint], to path: CGMutablePath) {
    guard let first = pts.first else { return }
    path.move(to: first)
    for p in pts.dropFirst() { path.addLine(to: p) }
    path.closeSubpath()
}

// Two linked rounded-window frames: outer span 452 (54.9% of the 824pt tile), stroke 84.
// Silhouette is (Outer1 union Outer2) minus (Hole1 union Hole2) for clean square apertures.
let symbolOuterSide: CGFloat = 304
let symbolHoleSide: CGFloat = 136
let symbolOuterR: CGFloat = 88
let symbolHoleR: CGFloat = 26
let symbolOffset: CGFloat = 74
let symbolCenters = [
    CGPoint(x: tileCenter - symbolOffset, y: tileCenter - symbolOffset),
    CGPoint(x: tileCenter + symbolOffset, y: tileCenter + symbolOffset),
]

func makeSymbolOuterPath() -> CGPath {
    let path = CGMutablePath()
    for c in symbolCenters {
        addPolygon(roundedRectPoints(x: c.x - symbolOuterSide / 2, y: c.y - symbolOuterSide / 2, w: symbolOuterSide, h: symbolOuterSide, r: symbolOuterR, reverse: false), to: path)
    }
    return path
}

func makeSymbolHolesPath() -> CGPath {
    let path = CGMutablePath()
    for c in symbolCenters {
        addPolygon(roundedRectPoints(x: c.x - symbolHoleSide / 2, y: c.y - symbolHoleSide / 2, w: symbolHoleSide, h: symbolHoleSide, r: symbolHoleR, reverse: false), to: path)
    }
    return path
}

func drawSymbol(_ ctx: CGContext, outer: CGPath, holes: CGPath, color: CGColor, shadowColor: CGColor) {
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: 5), blur: 12, color: shadowColor)
    ctx.beginTransparencyLayer(auxiliaryInfo: nil)
    ctx.addPath(outer)
    ctx.setFillColor(color)
    ctx.fillPath(using: .winding)
    ctx.setBlendMode(.clear)
    ctx.addPath(holes)
    ctx.fillPath(using: .winding)
    ctx.setBlendMode(.normal)
    ctx.endTransparencyLayer()
    ctx.restoreGState()
}

func drawRadialGlow(_ ctx: CGContext, center: CGPoint, endRadius: CGFloat, colors: [CGColor], locations: [CGFloat]) {
    let space = CGColorSpace(name: CGColorSpace.sRGB)!
    guard let gradient = CGGradient(colorsSpace: space, colors: colors as CFArray, locations: locations) else { return }
    ctx.drawRadialGradient(gradient, startCenter: center, startRadius: 0, endCenter: center, endRadius: endRadius, options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
}

func renderIcon(pixelSize: Int, variant: IconVariant) throws -> CGImage {
    let side = pixelSize
    guard side > 0, let ctx = CGContext(
        data: nil,
        width: side,
        height: side,
        bitsPerComponent: 8,
        bytesPerRow: 0,
        space: CGColorSpace(name: CGColorSpace.sRGB)!,
        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    ) else {
        throw IconError.message("无法创建 \(side)×\(side) 位图上下文")
    }

    ctx.interpolationQuality = .high
    ctx.setShouldAntialias(true)
    ctx.setAllowsAntialiasing(true)
    ctx.translateBy(x: 0, y: CGFloat(side))
    ctx.scaleBy(x: 1, y: -1)
    ctx.scaleBy(x: CGFloat(side) / canvasSide, y: CGFloat(side) / canvasSide)

    let squircle = makeSquirclePath()
    let symbolOuter = makeSymbolOuterPath()
    let symbolHoles = makeSymbolHolesPath()

    ctx.saveGState()
    ctx.addPath(squircle)
    ctx.clip()

    switch variant {
    case .a:
        let space = CGColorSpace(name: CGColorSpace.sRGB)!
        let baseGrad = CGGradient(
            colorsSpace: space,
            colors: [rgb(0xFBF9F3), rgb(0xF1EEE4)] as CFArray,
            locations: [0.0, 1.0]
        )!
        ctx.drawLinearGradient(baseGrad, start: CGPoint(x: tileCenter, y: tileOrigin), end: CGPoint(x: tileCenter, y: tileOrigin + tileSide), options: [])

        // Legacy fallback only: compact coral + sage corner glow (lilac stop removed, radius 280).
        drawRadialGlow(ctx, center: CGPoint(x: 132, y: 902), endRadius: 280, colors: [
            rgb(0xF7946B, 0.86),
            rgb(0xF6B08D, 0.68),
            rgb(0xB4DC90, 0.52),
            rgb(0xF5F2E9, 0.0),
        ], locations: [0.0, 0.32, 0.70, 1.0])

        // Crisp inner rim highlight like kubai-3.
        ctx.saveGState()
        ctx.addPath(squircle)
        ctx.setStrokeColor(rgb(0xFFFFFF, 0.92))
        ctx.setLineWidth(8)
        ctx.strokePath()
        ctx.restoreGState()

        drawSymbol(ctx, outer: symbolOuter, holes: symbolHoles, color: rgb(0x1D332A), shadowColor: rgb(0x1D332A, 0.10))

        ctx.addPath(squircle)
        ctx.setStrokeColor(rgb(0xCFCBC0, 0.85))
        ctx.setLineWidth(3)
        ctx.strokePath()

    case .b:
        let space = CGColorSpace(name: CGColorSpace.sRGB)!
        let baseGrad = CGGradient(
            colorsSpace: space,
            colors: [rgb(0x1E4537), rgb(0x122B22)] as CFArray,
            locations: [0.0, 1.0]
        )!
        ctx.drawLinearGradient(baseGrad, start: CGPoint(x: 180, y: tileOrigin), end: CGPoint(x: 840, y: tileOrigin + tileSide), options: [])

        drawRadialGlow(ctx, center: CGPoint(x: 330, y: 210), endRadius: 560, colors: [
            rgb(0x5E9E7E, 0.14),
            rgb(0x2A5C47, 0.0),
        ], locations: [0.0, 1.0])

        ctx.saveGState()
        ctx.addPath(squircle)
        ctx.setStrokeColor(rgb(0xCDE098, 0.42))
        ctx.setLineWidth(3.5)
        ctx.strokePath()
        ctx.restoreGState()

        drawSymbol(ctx, outer: symbolOuter, holes: symbolHoles, color: rgb(0xE8F6D4), shadowColor: rgb(0x071510, 0.32))

        ctx.addPath(squircle)
        ctx.setStrokeColor(rgb(0x2E5E4B, 0.65))
        ctx.setLineWidth(2)
        ctx.strokePath()
    }
    ctx.restoreGState()

    guard let image = ctx.makeImage() else {
        throw IconError.message("生成 CGImage 失败")
    }
    return image
}

func pngData(from image: CGImage) throws -> Data {
    let data = NSMutableData()
    guard let dest = CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil) else {
        throw IconError.message("无法创建 PNG 导出目标")
    }
    CGImageDestinationAddImage(dest, image, nil)
    guard CGImageDestinationFinalize(dest) else {
        throw IconError.message("PNG 编码失败")
    }
    return data as Data
}

func writePNG(image: CGImage, to url: URL) throws {
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    try pngData(from: image).write(to: url, options: .atomic)
}

func writeICNS(variant: IconVariant, to url: URL, workDir: URL) throws {
    let fm = FileManager.default
    try fm.createDirectory(at: workDir, withIntermediateDirectories: true)
    let iconsetURL = workDir.appendingPathComponent("AppIcon-\(variant.rawValue).iconset", isDirectory: true)
    if fm.fileExists(atPath: iconsetURL.path) { try fm.removeItem(at: iconsetURL) }
    try fm.createDirectory(at: iconsetURL, withIntermediateDirectories: true)
    defer { try? fm.removeItem(at: iconsetURL) }

    let entries: [(String, Int)] = [
        ("icon_16x16.png", 16),
        ("icon_16x16@2x.png", 32),
        ("icon_32x32.png", 32),
        ("icon_32x32@2x.png", 64),
        ("icon_128x128.png", 128),
        ("icon_128x128@2x.png", 256),
        ("icon_256x256.png", 256),
        ("icon_256x256@2x.png", 512),
        ("icon_512x512.png", 512),
        ("icon_512x512@2x.png", 1024),
    ]
    for (name, px) in entries {
        let data = try pngData(from: renderIcon(pixelSize: px, variant: variant))
        try data.write(to: iconsetURL.appendingPathComponent(name), options: .atomic)
    }

    try fm.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    if fm.fileExists(atPath: url.path) { try fm.removeItem(at: url) }

    let proc = Process()
    proc.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
    proc.arguments = ["-c", "icns", iconsetURL.path, "-o", url.path]
    let errPipe = Pipe()
    proc.standardError = errPipe
    try proc.run()
    proc.waitUntilExit()
    guard proc.terminationStatus == 0 else {
        let err = String(data: errPipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
        throw IconError.message("iconutil 失败 (\(proc.terminationStatus)): \(err)")
    }
}

func appendLE16(_ value: UInt16, to data: inout Data) {
    data.append(UInt8(value & 0xFF))
    data.append(UInt8((value >> 8) & 0xFF))
}

func appendLE32(_ value: UInt32, to data: inout Data) {
    data.append(UInt8(value & 0xFF))
    data.append(UInt8((value >> 8) & 0xFF))
    data.append(UInt8((value >> 16) & 0xFF))
    data.append(UInt8((value >> 24) & 0xFF))
}

func writeICO(variant: IconVariant, to url: URL) throws {
    let sizes = [16, 24, 32, 48, 64, 128, 256]
    let payloads = try sizes.map { try pngData(from: renderIcon(pixelSize: $0, variant: variant)) }
    var out = Data()
    appendLE16(0, to: &out)
    appendLE16(1, to: &out)
    appendLE16(UInt16(sizes.count), to: &out)

    var offset = UInt32(6 + 16 * sizes.count)
    for (i, px) in sizes.enumerated() {
        let dimByte: UInt8 = px >= 256 ? 0 : UInt8(px)
        out.append(dimByte)
        out.append(dimByte)
        out.append(0) // color palette count
        out.append(0) // reserved
        appendLE16(1, to: &out) // color planes
        appendLE16(32, to: &out) // bits per pixel
        appendLE32(UInt32(payloads[i].count), to: &out)
        appendLE32(offset, to: &out)
        offset += UInt32(payloads[i].count)
    }
    for payload in payloads {
        out.append(payload)
    }
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    try out.write(to: url, options: .atomic)
}

func drawCenteredText(_ text: String, rect: CGRect, font: NSFont, color: NSColor) {
    let attrs: [NSAttributedString.Key: Any] = [
        .font: font,
        .foregroundColor: color,
    ]
    let str = NSAttributedString(string: text, attributes: attrs)
    let size = str.size()
    str.draw(in: CGRect(x: rect.midX - size.width / 2, y: rect.midY - size.height / 2, width: size.width, height: size.height))
}

func writeCandidateSheet(to url: URL) throws {
    let W = 1840
    let H = 1180
    guard let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: W,
        pixelsHigh: H,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    ) else {
        throw IconError.message("无法创建对比图画布")
    }

    NSGraphicsContext.saveGraphicsState()
    guard let nsctx = NSGraphicsContext(bitmapImageRep: rep) else {
        throw IconError.message("无法创建 NSGraphicsContext")
    }
    NSGraphicsContext.current = nsctx

    NSColor(calibratedRed: 0xE3 / 255, green: 0xE0 / 255, blue: 0xD6 / 255, alpha: 1).setFill()
    NSBezierPath(rect: NSRect(x: 0, y: 0, width: W, height: H)).fill()

    let titleFont = NSFont(name: "PingFangSC-Semibold", size: 38) ?? NSFont.systemFont(ofSize: 38, weight: .semibold)
    let headFont = NSFont(name: "PingFangSC-Semibold", size: 28) ?? NSFont.systemFont(ofSize: 28, weight: .semibold)
    let subFont = NSFont(name: "PingFangSC-Regular", size: 21) ?? NSFont.systemFont(ofSize: 21)
    let labelFont = NSFont(name: "Menlo-Regular", size: 18) ?? NSFont.monospacedSystemFont(ofSize: 18, weight: .regular)
    let inkColor = NSColor(calibratedRed: 0x1D / 255, green: 0x33 / 255, blue: 0x2A / 255, alpha: 1)
    let mutedColor = NSColor(calibratedRed: 0x55 / 255, green: 0x66 / 255, blue: 0x5C / 255, alpha: 1)

    drawCenteredText("Affinity Together · Kubai App Icon 候选", rect: CGRect(x: 0, y: CGFloat(H - 92), width: CGFloat(W), height: 44), font: titleFont, color: inkColor)

    let columns: [(IconVariant, String, String, CGFloat)] = [
        (.b, "候选 B · 深林绿撞色款（选定默认）", "深墨绿 Squircle + 细亮边 + 浅鼠尾草白互扣双窗", 70),
        (.a, "候选 A · 暖奶油品牌款（备选）", "暖白 Squircle + 收敛珊瑚/鼠尾草角光 + 深林绿互扣双窗", 940),
    ]

    for (variant, heading, sub, colX) in columns {
        let cardRect = NSRect(x: colX, y: 110, width: 830, height: 940)
        NSColor(calibratedRed: 0xE9 / 255, green: 0xE7 / 255, blue: 0xDF / 255, alpha: 1).setFill()
        NSBezierPath(roundedRect: cardRect, xRadius: 28, yRadius: 28).fill()
        NSColor(calibratedRed: 0xDD / 255, green: 0xD9 / 255, blue: 0xCE / 255, alpha: 1).setStroke()
        let border = NSBezierPath(roundedRect: cardRect.insetBy(dx: 0.5, dy: 0.5), xRadius: 28, yRadius: 28)
        border.lineWidth = 1.5
        border.stroke()

        (heading as NSString).draw(at: NSPoint(x: colX + 40, y: 960), withAttributes: [.font: headFont, .foregroundColor: inkColor])
        (sub as NSString).draw(at: NSPoint(x: colX + 40, y: 918), withAttributes: [.font: subFont, .foregroundColor: mutedColor])

        // Main 512x512 preview (1024 design canvas incl. transparent margin scaled to 512).
        let mainImg = NSImage(cgImage: try renderIcon(pixelSize: 512, variant: variant), size: NSSize(width: 512, height: 512))
        mainImg.draw(in: NSRect(x: colX + 159, y: 376, width: 512, height: 512))

        // Small-size previews rendered natively from vector at exact target pixel size.
        let previewSizes = [128, 64, 32, 16]
        let labels = ["128px", "64px", "32px", "16px"]
        let slots: [CGFloat] = [colX + 96, colX + 286, colX + 456, colX + 616]
        let baselineY: CGFloat = 244
        for (idx, px) in previewSizes.enumerated() {
            let cg = try renderIcon(pixelSize: px, variant: variant)
            let im = NSImage(cgImage: cg, size: NSSize(width: px, height: px))
            im.draw(in: NSRect(x: slots[idx] - CGFloat(px) / 2, y: baselineY - CGFloat(px) / 2, width: CGFloat(px), height: CGFloat(px)))
            drawCenteredText(labels[idx], rect: CGRect(x: slots[idx] - 50, y: 170, width: 100, height: 24), font: labelFont, color: mutedColor)
        }
    }

    NSGraphicsContext.restoreGraphicsState()
    guard let data = rep.representation(using: .png, properties: [:]) else {
        throw IconError.message("对比图 PNG 编码失败")
    }
    try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    try data.write(to: url, options: .atomic)
}

struct Options {
    var variant: IconVariant = .b
    var outDir: URL? = nil
    var pngPath: String? = nil
    var icnsPath: String? = nil
    var icoPath: String? = nil
    var sheetPath: String? = nil
    var skipDefaultOutputs = false
}

func parseOptions(_ args: [String]) throws -> Options {
    var opts = Options()
    var i = 0
    func needValue(_ flag: String) throws -> String {
        i += 1
        guard i < args.count else { throw IconError.message("\(flag) 缺少参数") }
        return args[i]
    }
    while i < args.count {
        let arg = args[i]
        switch arg {
        case "--variant":
            let raw = try needValue(arg).lowercased()
            guard let v = IconVariant(rawValue: raw) else { throw IconError.message("--variant 只支持 a 或 b") }
            opts.variant = v
        case "--out-dir":
            opts.outDir = URL(fileURLWithPath: try needValue(arg), isDirectory: true)
        case "--png":
            opts.pngPath = try needValue(arg)
        case "--icns":
            opts.icnsPath = try needValue(arg)
        case "--ico":
            opts.icoPath = try needValue(arg)
        case "--sheet":
            opts.sheetPath = try needValue(arg)
        case "--sheet-only":
            opts.skipDefaultOutputs = true
        default:
            throw IconError.message("未知参数: \(arg)")
        }
        i += 1
    }
    return opts
}

let scriptURL = URL(fileURLWithPath: #filePath).resolvingSymlinksInPath()
let repoRoot = scriptURL.deletingLastPathComponent().deletingLastPathComponent()

do {
    let opts = try parseOptions(Array(CommandLine.arguments.dropFirst()))
    let workDir = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("together-icon-\(UUID().uuidString)", isDirectory: true)
    try FileManager.default.createDirectory(at: workDir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: workDir) }

    if !opts.skipDefaultOutputs {
        let baseDir = opts.outDir ?? repoRoot
        let pngURL: URL
        let icnsURL: URL
        let icoURL: URL
        if let outDir = opts.outDir {
            pngURL = outDir.appendingPathComponent("AppIcon-1024.png")
            icnsURL = outDir.appendingPathComponent("AppIcon.icns")
            icoURL = outDir.appendingPathComponent("icon.ico")
        } else {
            pngURL = repoRoot.appendingPathComponent("native/AppIcon-1024.png")
            icnsURL = repoRoot.appendingPathComponent("native/AppIcon.icns")
            icoURL = repoRoot.appendingPathComponent("windows/assets/icon.ico")
        }
        _ = baseDir
        let finalPNG = opts.pngPath.map { URL(fileURLWithPath: $0) } ?? pngURL
        let finalICNS = opts.icnsPath.map { URL(fileURLWithPath: $0) } ?? icnsURL
        let finalICO = opts.icoPath.map { URL(fileURLWithPath: $0) } ?? icoURL

        try writePNG(image: renderIcon(pixelSize: 1024, variant: opts.variant), to: finalPNG)
        print("Wrote PNG: \(finalPNG.path)")
        try writeICNS(variant: opts.variant, to: finalICNS, workDir: workDir)
        print("Wrote ICNS: \(finalICNS.path)")
        try writeICO(variant: opts.variant, to: finalICO)
        print("Wrote ICO: \(finalICO.path)")
    }

    if let sheetPath = opts.sheetPath {
        let sheetURL = URL(fileURLWithPath: sheetPath)
        try writeCandidateSheet(to: sheetURL)
        print("Wrote sheet: \(sheetURL.path)")
    }
} catch {
    FileHandle.standardError.write("make-app-icon error: \(error)\n".data(using: .utf8)!)
    exit(1)
}
