import AppKit
import SwiftUI

final class Delegate: NSObject, NSApplicationDelegate, NSWindowDelegate, NSMenuDelegate {
  let bridge = Bridge()
  var window: NSPanel!, menuItem: NSStatusItem!, observer: NSObjectProtocol?
  #if TOGETHER_TUNING
  var tuner: NSPanel?
  @objc func tuneMotion() {
    if tuner == nil {
      let p = NSPanel(contentRect: .init(x: 0, y: 0, width: 380, height: 300), styleMask: [.titled, .closable, .utilityWindow], backing: .buffered, defer: false)
      p.title = "Together 动效调试"; p.isReleasedWhenClosed = false
      p.contentView = NSHostingView(rootView: MotionEditor()); p.center()
      tuner = p
    }
    tuner?.makeKeyAndOrderFront(nil)
  }
  #endif
  var follow = true, userHidden = false, hideOnOtherApp = false
  var anchor: CGRect?, alignmentTimer: Timer?
  func applicationDidFinishLaunching(_ n: Notification) {
    NSApp.setActivationPolicy(.accessory)
    window = NSPanel(
      contentRect: NSRect(x: 0, y: 0, width: 350, height: 570),
      styleMask: [.titled, .closable, .resizable, .utilityWindow, .nonactivatingPanel],
      backing: .buffered, defer: false)
    bridge.overlay.panelExclusion = { [weak self] in guard let w = self?.window, w.isVisible else { return nil }; return w.frame }
    let displayName =
      (Bundle.main.object(forInfoDictionaryKey: "CFBundleDisplayName") as? String)
      ?? "Affinity Together"
    window.title = displayName
    window.appearance = NSAppearance(named: .aqua)
    bridge.revealPanel = { [weak self] in self?.show() }
    bridge.confirmRoomExit = { [weak self] action, reply in
      guard let self else { reply(false); return }
      self.askToEndRoom(action, reply: reply)
    }
    window.delegate = self
    window.isReleasedWhenClosed = false
    window.isFloatingPanel = true
    window.hidesOnDeactivate = false
    window.becomesKeyOnlyIfNeeded = true
    window.level = NSWindow.Level(rawValue: NSWindow.Level.floating.rawValue + 1)
    window.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
    let panelContent = NSHostingView(rootView: PanelView(model: bridge))
    panelContent.sizingOptions = []
    window.contentView = panelContent
    window.setContentSize(NSSize(width: 350, height: 570))
    bridge.discussionIsVisible = { [weak self] in self?.window.isVisible == true }
    window.minSize = NSSize(width: 310, height: 450)
    if let f = NSScreen.main?.visibleFrame {
      window.setFrameTopLeftPoint(NSPoint(x: f.maxX - 355, y: f.maxY - 95))
    }
    let autosaveKey =
      (Bundle.main.bundleIdentifier ?? "studio.together.affinity-companion")
      .split(separator: ".").last.map(String.init) ?? "stable"
    window.setFrameAutosaveName("AffinityTogetherPanel-\(autosaveKey)")
    menuItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    menuItem.button?.image = NSImage(
      systemSymbolName: "cursorarrow.motionlines", accessibilityDescription: displayName)
    menuItem.button?.toolTip = displayName
    let menu = NSMenu()
    menu.addItem(withTitle: "显示协作面板", action: #selector(show), keyEquivalent: "")
    let pin = menu.addItem(
      withTitle: "贴靠 Affinity 窗口", action: #selector(toggleFollow(_:)), keyEquivalent: "")
    pin.state = .on
    let hideOther = menu.addItem(
      withTitle: "仅随 Affinity 显示（切走时收起）", action: #selector(toggleHideOnOtherApp(_:)),
      keyEquivalent: "")
    hideOther.state = .off
    let chatOnly = menu.addItem(
      withTitle: "加入时不下载工程（仅聊天）", action: #selector(toggleChatOnlyJoin(_:)),
      keyEquivalent: "")
    chatOnly.state = bridge.chatOnlyJoin ? .on : .off
    menu.addItem(.separator())
    let alignItem = menu.addItem(
      withTitle: "自动识别对齐", action: #selector(autoAlignFromMenu), keyEquivalent: "")
    alignItem.tag = 7301
    let followMenuItem = menu.addItem(
      withTitle: "跟随成员", action: nil, keyEquivalent: "")
    followMenuItem.tag = 7302
    followMenuItem.submenu = NSMenu()
    #if TOGETHER_TUNING
    menu.addItem(withTitle: "动效调试", action: #selector(tuneMotion), keyEquivalent: "")
    #endif
    menu.addItem(withTitle: "退出 Together", action: #selector(quit), keyEquivalent: "q")
    for item in menu.items { item.target = self }
    menu.delegate = self
    menuItem.menu = menu
    observer = NSWorkspace.shared.notificationCenter.addObserver(
      forName: NSWorkspace.didActivateApplicationNotification, object: nil, queue: .main
    ) { [weak self] n in
      guard let self,
        let app = n.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication
      else { return }
      if app.bundleIdentifier == affinityID {
        if !self.userHidden && !self.window.isMiniaturized {
          self.window.orderFrontRegardless()
          self.bridge.noteRead()
        }
      } else if self.hideOnOtherApp,
        app.processIdentifier != ProcessInfo.processInfo.processIdentifier
      {
        self.window.orderOut(nil)
      } else if !self.userHidden && !self.window.isMiniaturized {
        // Keep the collaboration panel visible above other companion tools/plugins.
        self.window.orderFrontRegardless()
      }
    }
    show()
    bridge.launch()
    alignmentTimer = Timer.scheduledTimer(withTimeInterval: 0.55, repeats: true) { [weak self] _ in
      self?.followHost()
    }
  }
  func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool
  {
    show()
    return true
  }
  func applicationDidBecomeActive(_ notification: Notification) {
    if window != nil && !userHidden { window.orderFrontRegardless(); bridge.noteRead() }
  }
  @objc func show() {
    userHidden = false
    NSApp.activate(ignoringOtherApps: true)
    window.makeKeyAndOrderFront(nil)
    bridge.noteRead()
  }
  func windowWillClose(_ notification: Notification) { userHidden = true }
  @objc func toggleChatOnlyJoin(_ item: NSMenuItem) {
    bridge.chatOnlyJoin.toggle()
    item.state = bridge.chatOnlyJoin ? .on : .off
  }
  @objc func toggleHideOnOtherApp(_ item: NSMenuItem) {
    hideOnOtherApp.toggle()
    item.state = hideOnOtherApp ? .on : .off
    if !hideOnOtherApp && !userHidden { window.orderFrontRegardless() }
  }
  @objc func toggleFollow(_ item: NSMenuItem) {
    follow.toggle()
    item.state = follow ? .on : .off
    anchor = nil
    followHost()
  }
  func followHost() {
    guard follow, window.isVisible, !userHidden,
      NSWorkspace.shared.frontmostApplication?.bundleIdentifier == affinityID,
      let cg = bridge.overlay.nativeFrame, cg != anchor, let primary = NSScreen.screens.first
    else { return }
    anchor = cg
    let host = CGRect(
      x: cg.minX, y: primary.frame.height - cg.maxY, width: cg.width, height: cg.height)
    let screen =
      NSScreen.screens.first(where: { $0.frame.contains(CGPoint(x: host.midX, y: host.midY)) })
      ?? primary
    let safe = screen.visibleFrame
    window.setFrameTopLeftPoint(
      CGPoint(
        x: max(safe.minX, min(safe.maxX - window.frame.width, host.maxX - window.frame.width - 12)),
        y: min(safe.maxY, max(safe.minY + window.frame.height, host.maxY - 62))))
  }
  func menuNeedsUpdate(_ menu: NSMenu) {
    guard menu === menuItem.menu else { return }
    guard let followItem = menu.items.first(where: { $0.tag == 7302 }),
      let submenu = followItem.submenu
    else { return }
    let followingID = bridge.viewFollow.followingMemberID
    followItem.title = followingID != nil ? "跟随成员（退出跟随）" : "跟随成员"
    submenu.removeAllItems()
    let stopItem = submenu.addItem(
      withTitle: "退出跟随", action: #selector(stopFollowFromMenu), keyEquivalent: "")
    stopItem.target = self
    stopItem.isEnabled = followingID != nil
    submenu.addItem(.separator())
    let candidates = bridge.followCandidates.filter { !$0.id.isEmpty }
    if candidates.isEmpty {
      let empty = submenu.addItem(
        withTitle: "暂无在线成员", action: nil, keyEquivalent: "")
      empty.isEnabled = false
    }
    for person in candidates {
      let item = submenu.addItem(
        withTitle: "跟随 \(person.name)", action: #selector(followMemberFromMenu(_:)),
        keyEquivalent: "")
      item.target = self
      item.representedObject = person.id
      item.state = followingID == person.id ? .on : .off
    }
  }
  @objc func autoAlignFromMenu() { bridge.autoAlignCanvas() }
  @objc func followMemberFromMenu(_ sender: NSMenuItem) {
    guard let id = sender.representedObject as? String, !id.isEmpty else { return }
    bridge.followMember(id)
  }
  @objc func stopFollowFromMenu() { bridge.stopFollowing() }
  @objc func quit() {
    bridge.stopFollowing()
    NSApp.terminate(nil)
  }
  private func askToEndRoom(_ action: RoomExit, reply: @escaping (Bool) -> Void) {
    guard window.attachedSheet == nil else { reply(false); return }
    show()
    let session = bridge.me
    let alert = action.alert(title: bridge.title, otherMembers: bridge.otherMemberCount)
    alert.beginSheetModal(for: window) { [weak self] response in
      reply(response == .alertSecondButtonReturn && self?.bridge.me == session)
    }
  }
  func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
    guard bridge.needsRoomExitConfirmation else { return .terminateNow }
    guard window.attachedSheet == nil else { return .terminateCancel }
    askToEndRoom(.quit) { approved in sender.reply(toApplicationShouldTerminate: approved) }
    return .terminateLater
  }
  func applicationWillTerminate(_ n: Notification) {
    bridge.stopFollowing()
    bridge.stop()
  }
}
let app = NSApplication.shared
let delegate = Delegate()
app.delegate = delegate
app.run()
