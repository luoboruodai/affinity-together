import AppKit
import ApplicationServices
import SwiftUI

// Builds with native/*.swift except main.swift. The helper inspects only its parent
// test process, keeping SwiftUI's accessibility query off the main run loop.
@main struct RoomHeaderCheck {
  private struct Element: Codable {
    let role: String, title: String, label: String, value: String, placeholder: String
    let frame: [Double]
    var rect: CGRect { CGRect(x: frame[0], y: frame[1], width: frame[2], height: frame[3]) }
    func contains(_ text: String) -> Bool { [title, label, value, placeholder].contains(text) }
  }

  private static func accessibilityHelper() throws {
    let args = CommandLine.arguments
    guard args.count >= 3, let pid = Int32(args[2]), pid == getppid() else {
      throw NSError(domain: "RoomHeaderCheck", code: 1,
                    userInfo: [NSLocalizedDescriptionKey: "Helper may inspect only its parent test process"])
    }
    func attribute(_ element: AXUIElement, _ name: String) -> CFTypeRef? {
      var value: CFTypeRef?
      AXUIElementCopyAttributeValue(element, name as CFString, &value)
      return value
    }
    func string(_ element: AXUIElement, _ name: String) -> String {
      attribute(element, name) as? String ?? ""
    }
    func rect(_ element: AXUIElement) -> CGRect {
      var origin = CGPoint.zero, size = CGSize.zero
      if let value = attribute(element, kAXPositionAttribute), CFGetTypeID(value) == AXValueGetTypeID() {
        AXValueGetValue(value as! AXValue, .cgPoint, &origin)
      }
      if let value = attribute(element, kAXSizeAttribute), CFGetTypeID(value) == AXValueGetTypeID() {
        AXValueGetValue(value as! AXValue, .cgSize, &size)
      }
      return CGRect(origin: origin, size: size)
    }
    var elements: [AXUIElement] = [], rows: [Element] = []
    func scan(_ element: AXUIElement, _ depth: Int) {
      guard depth < 24, elements.count < 400,
            !elements.contains(where: { CFEqual($0, element) }) else { return }
      elements.append(element)
      let box = rect(element)
      rows.append(Element(role: string(element, kAXRoleAttribute),
                          title: string(element, kAXTitleAttribute),
                          label: string(element, kAXDescriptionAttribute),
                          value: string(element, kAXValueAttribute),
                          placeholder: string(element, kAXPlaceholderValueAttribute),
                          frame: [Double(box.minX), Double(box.minY), Double(box.width), Double(box.height)]
                            .map { $0.isFinite ? $0 : 0 }))
      for child in attribute(element, kAXChildrenAttribute) as? [AXUIElement] ?? [] {
        scan(child, depth + 1)
      }
    }
    let app = AXUIElementCreateApplication(pid)
    var roleValue: CFTypeRef?
    let roleResult = AXUIElementCopyAttributeValue(app, kAXRoleAttribute as CFString, &roleValue)
    guard roleResult == .success else {
      throw NSError(domain: "RoomHeaderCheck", code: 2,
                    userInfo: [NSLocalizedDescriptionKey: "Could not inspect the test process (AX \(roleResult.rawValue))"])
    }
    scan(app, 0)
    for window in attribute(app, kAXWindowsAttribute) as? [AXUIElement] ?? [] { scan(window, 1) }
    FileHandle.standardOutput.write(try JSONEncoder().encode(rows))
  }

  @MainActor static func main() {
    do {
      if CommandLine.arguments.dropFirst().first == "--inspect-parent" { try accessibilityHelper() }
      else { try runChecks() }
    } catch {
      FileHandle.standardError.write(Data("FAIL \(error.localizedDescription)\n".utf8))
      exit(1)
    }
  }

  @MainActor private static func runChecks() throws {
    setbuf(stdout, nil)
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    let ownPID = ProcessInfo.processInfo.processIdentifier
    var becameForeground = false
    app.finishLaunching()
    let pasteboard = NSPasteboard.withUniqueName()
    let model = Bridge(pasteboard: pasteboard)
    model.ready = true
    let view = NSHostingView(rootView: PanelView(model: model))
    let panel = NSPanel(contentRect: CGRect(x: 20, y: 20, width: 310, height: 550),
                        styleMask: [.titled, .nonactivatingPanel], backing: .buffered, defer: false)
    panel.title = "Together native layout regression"
    panel.appearance = NSAppearance(named: .darkAqua)
    panel.hidesOnDeactivate = false
    panel.contentView = view
    panel.orderBack(nil)
    defer {
      model.stop()
      panel.orderOut(nil)
      panel.close()
      pasteboard.releaseGlobally()
    }
    var failures: [String] = []
    func check(_ condition: Bool, _ message: String) {
      if !condition { failures.append(message); print("FAIL \(message)") }
    }
    func settle() {
      becameForeground = becameForeground || NSWorkspace.shared.frontmostApplication?.processIdentifier == ownPID
      view.layoutSubtreeIfNeeded()
      RunLoop.current.run(until: Date().addingTimeInterval(0.25))
      view.layoutSubtreeIfNeeded()
      view.displayIfNeeded()
      becameForeground = becameForeground || NSWorkspace.shared.frontmostApplication?.processIdentifier == ownPID
    }
    func inspect() throws -> [Element] {
      let process = Process(), output = Pipe(), errors = Pipe()
      process.executableURL = URL(fileURLWithPath: CommandLine.arguments[0])
      process.arguments = ["--inspect-parent", String(ProcessInfo.processInfo.processIdentifier)]
      process.standardOutput = output
      process.standardError = errors
      try process.run()
      let deadline = Date().addingTimeInterval(12)
      while process.isRunning && Date() < deadline {
        RunLoop.current.run(until: Date().addingTimeInterval(0.02))
      }
      if process.isRunning { process.terminate() }
      process.waitUntilExit()
      guard process.terminationStatus == 0 else {
        throw NSError(domain: "RoomHeaderCheck", code: 3,
                      userInfo: [NSLocalizedDescriptionKey: String(data: errors.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? "Accessibility helper failed"])
      }
      return try JSONDecoder().decode([Element].self, from: output.fileHandleForReading.readDataToEndOfFile())
    }
    func element(_ rows: [Element], _ text: String, role: String? = nil) -> Element? {
      rows.first { $0.contains(text) && (role == nil || $0.role == role) }
    }
    func pressTab(_ title: String) throws {
      let rows = try inspect()
      guard let tab = rows.filter({ $0.role == kAXButtonRole && $0.contains(title) })
        .min(by: { $0.rect.minY < $1.rect.minY }), let screen = NSScreen.screens.first else {
        throw NSError(domain: "RoomHeaderCheck", code: 4,
                      userInfo: [NSLocalizedDescriptionKey: "Missing test tab \(title)"])
      }
      let screenPoint = CGPoint(x: tab.rect.midX, y: screen.frame.height - tab.rect.midY)
      let point = panel.convertPoint(fromScreen: screenPoint)
      for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
        let event = NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
                                      timestamp: ProcessInfo.processInfo.systemUptime,
                                      windowNumber: panel.windowNumber, context: nil,
                                      eventNumber: 1, clickCount: 1, pressure: 1)!
        panel.sendEvent(event)
      }
      settle()
    }
    func image() throws -> NSBitmapImageRep {
      guard let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) else {
        throw NSError(domain: "RoomHeaderCheck", code: 5)
      }
      view.cacheDisplay(in: view.bounds, to: bitmap)
      return bitmap
    }
    func hasFieldPixels(_ field: Element, matching reference: Element, rows: [Element]) throws -> Bool {
      guard let root = rows.first(where: { $0.role == kAXWindowRole }) else { return false }
      let bitmap = try image()
      let scaleX = CGFloat(bitmap.pixelsWide) / view.bounds.width
      let scaleY = CGFloat(bitmap.pixelsHigh) / view.bounds.height
      let contentTop = root.rect.maxY - view.bounds.height
      func color(at point: CGPoint) -> NSColor? {
        let x = Int((point.x - root.rect.minX) * scaleX)
        let y = Int((point.y - contentTop) * scaleY)
        guard x >= 0, y >= 0, x < bitmap.pixelsWide, y < bitmap.pixelsHigh else { return nil }
        return bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB)
      }
      func difference(_ a: NSColor, _ b: NSColor) -> CGFloat {
        abs(a.redComponent - b.redComponent) + abs(a.greenComponent - b.greenComponent)
          + abs(a.blueComponent - b.blueComponent)
      }
      guard let actual = color(at: CGPoint(x: field.rect.maxX - 8, y: field.rect.midY)),
            let visible = color(at: CGPoint(x: reference.rect.maxX - 8, y: reference.rect.midY)),
            let outside = color(at: CGPoint(x: root.rect.maxX - 4, y: field.rect.midY)) else { return false }
      if let destination = CommandLine.arguments.dropFirst().first {
        try bitmap.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: destination))
      }
      // Compare two rendered field surfaces in one bitmap. This tolerates the
      // display profile while detecting a token field clipped onto the page fill.
      return difference(actual, visible) < 0.025 && difference(actual, outside) > 0.025
    }

    model.update(["type": "joined", "id": "p0", "title": "房间布局回归", "token": "test-only"])
    var invitationOffsets: [CGFloat] = []
    for width in [CGFloat(310), 350, 424] {
      panel.setContentSize(CGSize(width: width, height: 550))
      for count in [1, 4, 5] {
        let peers = (0..<count).map { index in
          ["id": "p\(index)", "name": "成员\(index + 1)", "color": "#7862F4", "action": "已加入"]
        }
        model.update(["type": "state", "peers": peers, "entries": [], "feed": [],
                      "selection": [], "calibratable": false])
        settle()
        let rows = try inspect()
        guard let online = element(rows, "\(count) 人在线"),
              let invitation = element(rows, "邀请，复制房间令牌", role: kAXButtonRole),
              let members = element(rows, "在线成员：\(count) 人", role: kAXButtonRole),
              let canvas = element(rows, "对齐画布", role: kAXButtonRole),
              let window = rows.first(where: { $0.role == kAXWindowRole }) else {
          failures.append("Header elements missing at \(width) pt / \(count) members")
          continue
        }
        let prefix = "\(Int(width))pt/\(count) members"
        check(abs(members.rect.minX - (window.rect.minX + 16)) <= 1,
              "\(prefix): member group must retain the 16pt leading inset")
        check(online.rect.width > 20 && online.rect.height > 8, "\(prefix): count must have visible size")
        check(abs(canvas.rect.maxX - (window.rect.minX + width - 16)) <= 1,
              "\(prefix): canvas control must retain the 16pt trailing inset")
        check(online.rect.maxX + 8 <= canvas.rect.minX + 1,
              "\(prefix): member group must clear the canvas control by at least 8pt")
        check(members.rect.maxX <= invitation.rect.minX + 1 && invitation.rect.maxX <= online.rect.minX + 1,
              "\(prefix): members, invitation and count must keep their hit areas in order")
        check(abs(invitation.rect.midY - members.rect.midY) <= 1 &&
              abs(invitation.rect.midY - online.rect.midY) <= 1,
              "\(prefix): member controls and count must share a row center")
        invitationOffsets.append(invitation.rect.minX - members.rect.maxX)
        print("HEADER \(prefix) online=\(online.rect) invite=\(invitation.rect) canvas=\(canvas.rect)")
      }
    }
    if let first = invitationOffsets.first {
      check(invitationOffsets.allSatisfy { abs($0 - first) <= 1 },
            "Invitation position must stay attached to the last avatar at all widths and member counts")
    }

    model.update(["type": "left"])
    panel.setContentSize(CGSize(width: 350, height: 550))
    settle()
    let firstLaunch = try inspect()
    check(element(firstLaunch, "粘贴 10 位房间令牌", role: kAXTextFieldRole) != nil,
          "The first lobby screen must accept a remote invitation")
    try pressTab("创建房间")
    let create = try inspect()
    check(element(create, "HTTPS 服务地址", role: kAXTextFieldRole) == nil &&
          element(create, "粘贴 10 位房间令牌", role: kAXTextFieldRole) == nil,
          "Owners create a public room with no service or token field")
    try pressTab("加入房间")
    let joining = try inspect()
    guard let nickname = element(joining, "昵称", role: kAXTextFieldRole),
          let token = element(joining, "粘贴 10 位房间令牌", role: kAXTextFieldRole),
          let submit = joining.filter({ $0.role == kAXButtonRole && $0.contains("加入房间") })
            .max(by: { $0.rect.minY < $1.rect.minY }) else {
      throw NSError(domain: "RoomHeaderCheck", code: 6,
                    userInfo: [NSLocalizedDescriptionKey: "Join form must expose nickname, invitation and submit controls"])
    }
    check(token.rect.width >= 200 && token.rect.height >= 16,
          "Invitation field must retain nonzero intrinsic size in the actual hosting view")
    check(nickname.rect.maxY + 8 <= token.rect.minY && token.rect.maxY + 8 <= submit.rect.minY,
          "Invitation field must occupy space after nickname and before submit")
    check(try hasFieldPixels(token, matching: nickname, rows: joining), "Invitation field background must be visible, not clipped to zero height")
    model.inviteError = "令牌无效，请检查后重试"
    settle()
    let invalid = try inspect()
    guard let issue = element(invalid, model.inviteError, role: kAXButtonRole) else {
      throw NSError(domain: "RoomHeaderCheck", code: 7,
                    userInfo: [NSLocalizedDescriptionKey: "Invalid invitation must expose its inline feedback"])
    }
    check(issue.rect.width > 40 && issue.rect.height >= 12,
          "Invalid-token inline feedback must have visible dimensions")
    check(token.rect.maxY <= issue.rect.minY && issue.rect.maxY + 8 <= submit.rect.minY,
          "Invalid-token feedback must occupy space below invitation and before submit")
    print("JOIN nickname=\(nickname.rect) token=\(token.rect) inline=\(issue.rect) submit=\(submit.rect)")
    try pressTab("创建房间")
    let restored = try inspect()
    check(element(restored, "粘贴 10 位房间令牌", role: kAXTextFieldRole) == nil &&
          element(restored, "令牌无效，请检查后重试") == nil,
          "Returning to create must remove invitation and inline feedback")
    check(!becameForeground && NSWorkspace.shared.frontmostApplication?.processIdentifier != ownPID,
          "Nonactivating regression window must never become the foreground application")
    if !failures.isEmpty {
      throw NSError(domain: "RoomHeaderCheck", code: 8,
                    userInfo: [NSLocalizedDescriptionKey: failures.joined(separator: "\n")])
    }
    print("PASS native room geometry at 310/350/424pt with 1/4/5 members, fixed trailing inset and invitation anchor, visible join field and inline feedback, create form space reclaimed")
  }
}
