// Windows runtime adapter for view-follow / auto-align (top-left screen coords).
//
// Honesty & boundaries (Windows):
//   - No Accessibility/AX gate exists like macOS; Win32 foreground/UIPI rules apply.
//   - Window title zoom (WM_GETTEXT) is the only reliable zoom signal here; canvas
//     rect is estimated as the window client area (toolbars/sidebars included).
//   - Fit (Ctrl+0) / pan / zoom drive via SendInput only while Affinity is
//     frontmost (verified before & after) and no mouse button is held. Pan uses
//     wheel (vertical) and Shift+wheel (horizontal); direction sign depends on
//     host behavior (unverified on real Affinity; zoom sign is verified against
//     title zoom by the controller guard).
package main

import (
	"math"
	"os"
	"sort"
	"syscall"
	"time"
	"unsafe"
)

var (
	vfSendInput   = canUser.NewProc("SendInput")
	vfSetCursor   = canUser.NewProc("SetCursorPos")
	vfClientToScr = canUser.NewProc("ClientToScreen")
	vfSetFore     = canUser.NewProc("SetForegroundWindow")
	vfIsWindow    = canUser.NewProc("IsWindow")
	vfTimeout     = canUser.NewProc("SendMessageTimeoutW")
	vfSetRgn      = canUser.NewProc("SetWindowRgn")
	vfCreateRgn   = canGDI.NewProc("CreateRectRgn")
)

const (
	vfInputKindMouse = 0
	vfInputKeyboard  = 1
	vfKeyUp          = 0x0002
	vfMouseWheel     = 0x0800
	vfVkControl      = 0x11
	vfVkShift        = 0x10
	vfVk0            = 0x30
	vfWheelNotch     = 120
	vfSmtoBlockAbort = 0x0003
	vfTitleTimeoutMs = 250
	vfExplicitWait   = 450 * time.Millisecond
)

// vfOwnInputTagForProcess is stamped into every injected INPUT.dwExtraInfo so the
// low-level mouse hook identifies our own events by identity (never a timing window).
var vfOwnInputTagForProcess = vfOwnInputTag(uint32(os.Getpid()))

type vfKeyInput struct {
	vk, scan    uint16
	flags       uint32
	time        uint32
	dwExtraInfo uintptr // Go auto-pads to 8 on amd64
}

type vfMouseInput struct {
	dx, dy      int32
	mouseData   uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr // Go auto-pads to 8 on amd64
}

type vfInputKey struct {
	kind uint32
	k    vfKeyInput
	tail [8]byte // union sized to MOUSEINPUT (total 40B on amd64)
}

type vfInputMouse struct {
	kind uint32
	m    vfMouseInput
}

func vfWindowPID(h uintptr) (uint32, bool) {
	if h == 0 {
		return 0, false
	}
	var pid uint32
	canWindowPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid, pid != 0
}

func vfForegroundPID() (uint32, bool) {
	h, _, _ := canForeground.Call()
	return vfWindowPID(h)
}

func vfWindowUsable(h uintptr) bool {
	if h == 0 {
		return false
	}
	if ok, _, _ := vfIsWindow.Call(h); ok == 0 {
		return false
	}
	vis, _, _ := canVisible.Call(h)
	iconic, _, _ := canIsIconic.Call(h)
	return vis != 0 && iconic == 0
}

// vfReadTitle reads a window title with a timeout so a hung host cannot stall the UI
// thread. WM_GETTEXT wParam is the buffer capacity in UTF-16 code units (including NUL).
// On timeout/failure we report ok=false instead of falling back to an unbounded call.
func vfReadTitle(h uintptr) (string, bool) {
	buf := make([]uint16, 512)
	var res uintptr
	ok, _, _ := vfTimeout.Call(h, 0x0D, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])), vfSmtoBlockAbort, vfTitleTimeoutMs, uintptr(unsafe.Pointer(&res)))
	if ok == 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func vfScreenClientRect(h uintptr) (vfRect, bool) {
	if !vfWindowUsable(h) {
		return vfRect{}, false
	}
	var r canRect
	canGetClient.Call(h, uintptr(unsafe.Pointer(&r)))
	if r.R-r.L <= 0 || r.B-r.T <= 0 {
		return vfRect{}, false
	}
	tl, br := canPoint{X: r.L, Y: r.T}, canPoint{X: r.R, Y: r.B}
	vfClientToScr.Call(h, uintptr(unsafe.Pointer(&tl)))
	vfClientToScr.Call(h, uintptr(unsafe.Pointer(&br)))
	w, hh := float64(br.X-tl.X), float64(br.Y-tl.Y)
	if w <= 0 || hh <= 0 {
		return vfRect{}, false
	}
	return vfRect{X: float64(tl.X), Y: float64(tl.Y), W: w, H: hh}, true
}

func vfWindowRect(h uintptr) vfRect {
	r := canWindowRect(h)
	return vfRect{X: float64(r.L), Y: float64(r.T), W: float64(r.width()), H: float64(r.height())}
}

// vfRaiseHost brings the Affinity window to the foreground (explicit user action)
// and returns true only if it is verified frontmost afterwards.
func vfRaiseHost(h uintptr) bool {
	if h == 0 {
		return false
	}
	if iconic, _, _ := canIsIconic.Call(h); iconic != 0 {
		canShow.Call(h, 9) // SW_RESTORE
	}
	canShow.Call(h, 5) // SW_SHOW
	vfSetFore.Call(h)
	deadline := time.Now().Add(vfExplicitWait)
	for time.Now().Before(deadline) {
		if front, _, _ := canForeground.Call(); front == h {
			return true
		}
		pid, ok := vfWindowPID(h)
		if fpid, ok2 := vfForegroundPID(); ok && ok2 && pid == fpid {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

func vfSendKeys(inputs ...vfInputKey) bool {
	if len(inputs) == 0 {
		return true
	}
	sent, _, _ := vfSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(vfInputKey{}))
	return int(sent) == len(inputs)
}

func vfKey(vk uint16, up bool) vfInputKey {
	var flags uint32
	if up {
		flags = vfKeyUp
	}
	return vfInputKey{kind: vfInputKeyboard, k: vfKeyInput{vk: vk, flags: flags, dwExtraInfo: vfOwnInputTagForProcess}}
}

func vfSendMouseBatch(m []vfInputMouse) bool {
	if len(m) == 0 {
		return true
	}
	sent, _, _ := vfSendInput.Call(uintptr(len(m)), uintptr(unsafe.Pointer(&m[0])), unsafe.Sizeof(vfInputMouse{}))
	return int(sent) == len(m)
}

func vfWheelEvent(delta int32) vfInputMouse {
	return vfInputMouse{kind: vfInputKindMouse, m: vfMouseInput{mouseData: uint32(delta), flags: vfMouseWheel, dwExtraInfo: vfOwnInputTagForProcess}}
}

// vfSendWheel posts one wheel batch; with shift held it requests horizontal pan in creative hosts.
func vfSendWheel(delta int32, modifier uint16) bool {
	if modifier != 0 {
		if !vfSendKeys(vfKey(modifier, false)) {
			return false
		}
	}
	ok := vfSendMouseBatch([]vfInputMouse{vfWheelEvent(delta)})
	if modifier != 0 {
		_ = vfSendKeys(vfKey(modifier, true))
	}
	return ok
}

func vfAnyMouseButtonHeld() bool {
	for _, vk := range []uintptr{0x01, 0x02, 0x04, 0x05, 0x06} {
		if canPressed(vk) {
			return true
		}
	}
	return false
}

// vfParkCursorAtCenter moves the pointer to canvas center during explicit zoom/pan
// injection (Ctrl+wheel anchors there) and restores it afterwards when safe.
func vfParkCursorAtCenter(r vfRect) (restore func(), ok bool) {
	var prev canPoint
	canGetCursor.Call(uintptr(unsafe.Pointer(&prev)))
	cx, cy := int32(math.Round(r.midX())), int32(math.Round(r.midY()))
	if res, _, _ := vfSetCursor.Call(canI(cx), canI(cy)); res == 0 {
		return func() {}, false
	}
	return func() {
		var now canPoint
		canGetCursor.Call(uintptr(unsafe.Pointer(&now)))
		if now.X == cx && now.Y == cy {
			vfSetCursor.Call(canI(prev.X), canI(prev.Y))
		}
	}, true
}

// vfFindHostForPID returns a usable host window belonging to pid (or the panel's tracked host).
func (p *panel) vfFindHostForPID(pid uint32) uintptr {
	if p.cvs == nil {
		return 0
	}
	h := p.cvs.findHost()
	if hpid, ok := vfWindowPID(h); !ok || hpid != pid || !vfWindowUsable(h) {
		return 0
	}
	return h
}

// vfReadyDrive verifies foreground + no mouse button held for injection to host h.
func vfReadyDrive(h uintptr) bool {
	if h == 0 || !vfWindowUsable(h) || vfAnyMouseButtonHeld() {
		return false
	}
	front, _, _ := canForeground.Call()
	return front == h
}

// vfRuntimeFor builds the Windows runtime bound to a panel/canvas instance.
func (p *panel) vfRuntimeFor() vfRuntime {
	rt := vfRuntime{}
	// Windows has no Accessibility/AX prompt gate; foreground/UIPI are enforced by the OS.
	rt.IsTrusted = func() bool { return true }
	rt.Available = func() bool {
		return p != nil && p.joined && !p.spectator && !p.leaving && !p.closed && p.cvs != nil && p.cvs.available && p.cvs.room
	}
	rt.HostPID = func() (uint32, bool) {
		if p.cvs == nil {
			return 0, false
		}
		h := p.cvs.findHost()
		if !vfWindowUsable(h) {
			return 0, false
		}
		return vfWindowPID(h)
	}
	rt.FrontmostPID = vfForegroundPID
	rt.AllowExplicit = func(pid uint32) bool {
		return vfRaiseHost(p.vfFindHostForPID(pid))
	}
	rt.ReadContext = func(pid uint32) (vfContext, bool) {
		h := p.vfFindHostForPID(pid)
		if h == 0 {
			return vfContext{}, false
		}
		canvasRect, ok := vfScreenClientRect(h)
		if !ok {
			return vfContext{}, false
		}
		title, titleOK := vfReadTitle(h)
		zoom, hasZoom := float64(0), false
		token := ""
		if titleOK {
			zoom, hasZoom = vfParseZoomPercent(title)
			token = vfDocumentToken(title)
		}
		return vfContext{
			PID:              pid,
			Window:           vfWindowRect(h),
			Canvas:           canvasRect,
			Zoom:             zoom,
			HasZoom:          hasZoom,
			DocumentToken:    token,
			CanvasIsEstimate: true,
		}, true
	}
	rt.PerformFit = func(ctx vfContext) vfFitTrigger {
		h := p.vfFindHostForPID(ctx.PID)
		if h == 0 || vfAnyMouseButtonHeld() {
			return vfFitFailed
		}
		if !vfReadyDrive(h) && !vfRaiseHost(h) {
			return vfFitFailed
		}
		if !vfReadyDrive(h) {
			return vfFitFailed
		}
		if !vfSendKeys(vfKey(vfVkControl, false), vfKey(vfVk0, false), vfKey(vfVk0, true), vfKey(vfVkControl, true)) {
			return vfFitFailed
		}
		if front, _, _ := canForeground.Call(); front != h {
			return vfFitFailed
		}
		return vfFitShortcut
	}
	// PostZoomNotches injects Ctrl+wheel bounded by the model's vfMaxZoomNotchesPerTick
	// and returns the notch count actually submitted (0 on failure).
	rt.PostZoomNotches = func(notches int, ctx vfContext) int {
		h := p.vfFindHostForPID(ctx.PID)
		if notches == 0 || !vfReadyDrive(h) {
			return 0
		}
		restore, ok := vfParkCursorAtCenter(ctx.Canvas)
		if !ok {
			return 0
		}
		defer restore()
		if notches > vfMaxZoomNotchesPerTick {
			notches = vfMaxZoomNotchesPerTick
		} else if notches < -vfMaxZoomNotchesPerTick {
			notches = -vfMaxZoomNotchesPerTick
		}
		// Positive wheel delta + Ctrl = zoom in (standard); model guard verifies against live title zoom.
		delta := vfClampWheelDelta(int32(notches)*vfWheelNotch, int32(vfMaxZoomNotchesPerTick)*vfWheelNotch)
		applied := int(delta / vfWheelNotch)
		if !vfSendWheel(delta, vfVkControl) {
			return 0
		}
		return applied
	}
	// PostPanPixels injects wheel (vertical) and Shift+wheel (horizontal) per axis and
	// returns the pan actually submitted per axis (model convention; 0 for an axis that
	// was not sent or failed to send).
	rt.PostPanPixels = func(pan vfPoint, ctx vfContext) (float64, float64) {
		h := p.vfFindHostForPID(ctx.PID)
		if pan == (vfPoint{}) || !vfReadyDrive(h) {
			return 0, 0
		}
		restore, ok := vfParkCursorAtCenter(ctx.Canvas)
		if !ok {
			return 0, 0
		}
		defer restore()
		vertical, horizontal := vfWheelDelta(pan)
		vertical = vfClampWheelDelta(vertical, vfMaxWheelDeltaPerAxis)
		horizontal = vfClampWheelDelta(horizontal, vfMaxWheelDeltaPerAxis)
		var appliedY, appliedX float64
		if vertical != 0 && vfSendWheel(vertical, 0) {
			appliedY = -float64(vertical)
		}
		if horizontal != 0 && vfSendWheel(horizontal, vfVkShift) {
			appliedX = -float64(horizontal)
		}
		return appliedX, appliedY
	}
	rt.UserInteracting = func() bool {
		if vfAnyMouseButtonHeld() {
			return true
		}
		if p.cvs != nil && (p.cvs.down || p.cvs.userWheelNotOwn) {
			return true
		}
		return false
	}
	rt.SendLocalView = func(payload map[string]any) {
		if !p.joined {
			return
		}
		var view any
		if payload != nil {
			view = payload
		}
		p.bridge.send(map[string]any{"op": "view", "view": view})
	}
	rt.SetViewReporting = func(enabled bool) {
		if !p.joined {
			return
		}
		p.bridge.send(map[string]any{"op": "viewReporting", "enabled": enabled})
	}
	rt.ApplyFitMapping = func(rect vfRect, _ float64) bool {
		if p.cvs == nil {
			return false
		}
		return p.cvs.attachScreenRect(rect)
	}
	return rt
}

func (p *panel) vfEnsure() *vfController {
	if p.vf == nil {
		p.vf = newVFController(p.vfRuntimeFor())
		if p.vfHasBounds {
			p.vf.setSession(p.vfSpread, p.vfBounds, true)
		}
	}
	p.vf.setMe(p.me)
	return p.vf
}

// attachScreenRect installs/replaces the canvas overlay mapping rect (same window path as manual two-point alignment).
func (c *canvas) attachScreenRect(r vfRect) bool {
	if c == nil || r.W < 2 || r.H < 2 {
		return false
	}
	host := c.findHost()
	if !vfWindowUsable(host) {
		return false
	}
	frame := canWindowRect(host)
	rect := canRect{
		L: int32(math.Round(r.X)),
		T: int32(math.Round(r.Y)),
		R: int32(math.Round(r.X + r.W)),
		B: int32(math.Round(r.Y + r.H)),
	}
	if !rect.valid() || !frame.contains(canPoint{X: rect.L, Y: rect.T}) || !frame.contains(canPoint{X: rect.R - 1, Y: rect.B - 1}) {
		c.hint = "自动识别画布区域超出 Affinity 窗口，请改用两点手动对齐"
		return false
	}
	c.picking = 0
	c.pickStart = nil
	c.pickDown = false
	c.place = false
	c.placeDown = false
	c.host = host
	c.hostFrame = frame
	c.rect = rect
	c.viewChanged = false
	if c.ink == 0 {
		c.ink = c.makeWindow("ink", 0, true)
		if c.ink == 0 {
			c.aligned = false
			return false
		}
	}
	if !vfFrameInkClipped(c.ink, rect, host) {
		c.aligned = false
		return false
	}
	c.aligned = true
	c.dirty = true
	canMonitor(c)
	c.hint = "已自动识别对齐"
	return true
}

// vfFrameInkClipped positions the ink overlay (keeping its logical rect so paintInk
// mapping stays unchanged) and clips it with SetWindowRgn to the host client area
// (the color-key layered window honours window regions). Returns false when
// positioning failed or nothing visible remains (the window is hidden then).
func vfFrameInkClipped(ink uintptr, rect canRect, host uintptr) bool {
	if ink == 0 || !rect.valid() {
		return false
	}
	posOK, _, _ := canSetPos.Call(ink, ^uintptr(0), canI(rect.L), canI(rect.T), canI(rect.width()), canI(rect.height()), 0x10|0x40)
	if posOK == 0 {
		canHide(ink)
		return false
	}
	// Detach any earlier region; region ownership transfers to the window on SetWindowRgn.
	vfSetRgn.Call(ink, 0, 1)
	hostClient, clientOK := vfScreenClientRect(host)
	if !clientOK {
		canHide(ink)
		return false
	}
	c := vfRect{X: float64(rect.L), Y: float64(rect.T), W: float64(rect.width()), H: float64(rect.height())}
	clip, clipped := vfClipRect(c, hostClient)
	if !clipped {
		canHide(ink)
		return false
	}
	if clip != c {
		l, t, r, b := vfProjectVisibleRegion(c, clip)
		if rgn, _, _ := vfCreateRgn.Call(canI(l), canI(t), canI(r), canI(b)); rgn != 0 {
			// SetWindowRgn takes ownership of rgn on success; delete it only on failure.
			if applied, _, _ := vfSetRgn.Call(ink, rgn, 1); applied == 0 {
				canDelete.Call(rgn)
			}
		}
	}
	canShow.Call(ink, 8) // SW_SHOWNA
	return true
}

// syncViewport keeps the ink overlay projected to the live mapping when following drives pan/zoom.
func (c *canvas) syncViewport(m *vfMapping, bounds vfRect) {
	if c == nil || !c.aligned || m == nil || bounds.W <= 1 || bounds.H <= 1 {
		return
	}
	if canWindowRect(c.host) != c.hostFrame {
		return // host moved: let tick() report reset as before
	}
	r, ok := vfProjectSpreadRect(*m, bounds)
	if !ok {
		return
	}
	rect := canRect{
		L: int32(math.Round(r.X)),
		T: int32(math.Round(r.Y)),
		R: int32(math.Round(r.X + r.W)),
		B: int32(math.Round(r.Y + r.H)),
	}
	if rect.valid() && rect != c.rect {
		c.rect = rect
		if c.ink != 0 {
			vfFrameInkClipped(c.ink, rect, c.host)
		}
		c.dirty = true
	}
}

// vfDispatch runs a menu item produced by vfBuildMenu.
func (p *panel) vfDispatch(item vfMenuItem) {
	if !p.joined {
		return
	}
	ctl := p.vfEnsure()
	now := time.Now()
	switch item.Kind {
	case "manual-align":
		if p.cvs == nil || !p.cvs.available {
			p.tell("请先打开 Affinity 文档再对齐画布")
			return
		}
		ctl.halt("手动对齐中")
		if h := p.cvs.findHost(); h != 0 {
			vfRaiseHost(h)
		}
		p.cvs.calibrate()
		p.tell("按提示在 Affinity 画布拖出两个对角")
	case "auto-align", "align-share":
		if p.vfHasBounds {
			ctl.setSession(p.vfSpread, p.vfBounds, true)
		}
		shareOn := item.Kind == "align-share"
		if !ctl.AutoAlign(p.vfBounds, p.vfHasBounds, shareOn, now) {
			p.tell(ctl.Status())
		} else if shareOn {
			p.tell("已发起自动对齐，完成后自动分享视角（选中/跨页中心近似）")
		} else {
			p.tell(ctl.Status())
		}
	case "stop-share":
		ctl.StopSharing()
		p.tell("已停止分享视角")
	case "follow-member":
		if item.Member == "" {
			return
		}
		if p.cvs != nil {
			if h := p.cvs.findHost(); h != 0 {
				vfRaiseHost(h)
			}
		}
		ctl.StartFollowing(item.Member, now)
		if st := ctl.Status(); st != "" {
			p.tell(st)
		} else {
			p.tell("正在请求适应画布并开始跟随…")
		}
	case "stop-follow":
		ctl.StopFollowing()
		p.tell("已退出跟随")
	}
	p.vfDirty = true
	invalidate(p.controls[statusID])
	p.refresh()
}

// vfTick advances view-follow state on the UI thread (called from the panel timer).
func (p *panel) vfTick(now time.Time) {
	if p.vf == nil || !p.joined {
		return
	}
	p.vf.Tick(now)
	if p.vfDirty || p.vf.Status() != p.vfLastStatus {
		p.vfDirty = false
		p.vfLastStatus = p.vf.Status()
		invalidate(p.controls[statusID])
	}
	if p.cvs != nil && p.cvs.userWheelNotOwn {
		if _, ok := p.vf.following(); !ok {
			p.cvs.userWheelNotOwn = false
		}
	}
	if p.cvs != nil && p.vf.mapping != nil && p.vfHasBounds {
		p.cvs.syncViewport(p.vf.mapping, p.vfBounds)
	}
}

// vfSessionFromJoined records spread & document bounds delivered by core's joined/state payloads.
func (p *panel) vfSessionFromJoined(m map[string]any) {
	if m == nil {
		return
	}
	if v, ok := vfNumber(m["spread"]); ok {
		p.vfSpread = int(v)
	} else if v, ok := vfNumber(m["spreadIndex"]); ok {
		p.vfSpread = int(v)
	}
	if r, ok := vfSpreadRect(m["bounds"]); ok {
		p.vfBounds, p.vfHasBounds = r, true
	}
	ctl := p.vfEnsure()
	ctl.setMe(p.me)
	ctl.setSession(p.vfSpread, p.vfBounds, p.vfHasBounds)
}

func (p *panel) vfStatusText() string {
	if p.vf == nil {
		return ""
	}
	return p.vf.Status()
}

func (p *panel) vfFollowingName() string {
	if p.vf == nil {
		return ""
	}
	if _, ok := p.vf.following(); !ok {
		return ""
	}
	return p.vf.followingName()
}

// Room-menu command IDs for view-follow items start at 2300 (alt tokens at 2000,
// quit at 900); member-menu stop-follow sits just below the room-menu block.
const (
	vfMemberStopFollowID = 2299
	vfRoomMenuBase       = 2300
)

func (p *panel) vfRoomMenuItems() []vfMenuItem {
	ctl := p.vfEnsure()
	peers := make([]vfPeerBrief, 0, len(ctl.peers))
	if ctl.peerKnown {
		for _, b := range ctl.peers {
			peers = append(peers, b)
		}
		sort.Slice(peers, func(i, j int) bool {
			if peers[i].Name == peers[j].Name {
				return peers[i].ID < peers[j].ID
			}
			return peers[i].Name < peers[j].Name
		})
	} else {
		for _, m := range p.peers {
			peers = append(peers, vfPeerBrief{ID: str(m, "id"), Name: str(m, "name"), Spectator: yes(m, "spectator")})
		}
	}
	fid, following := ctl.following()
	connected := p.cvs != nil && p.cvs.available
	return vfBuildMenu(p.joined, connected, p.spectator, following, fid, ctl.ShareActive(), peers, p.me)
}

// initialAlign runs after joining once the host window shows up: when we have
// spread bounds we ask Affinity to fit (Windows can only estimate the viewport
// from the client rect) and say honestly what happened; otherwise we fall back
// to manual two-point calibration with the host raised.
func (p *panel) initialAlign() {
	p.initialAlignment = false
	if p.cvs == nil || p.closed || p.spectator || p.leaving {
		return
	}
	if h := p.cvs.findHost(); h != 0 {
		vfRaiseHost(h)
	}
	if p.vfHasBounds {
		ctl := p.vfEnsure()
		ctl.setSession(p.vfSpread, p.vfBounds, true)
		if ctl.AutoAlign(p.vfBounds, true, false, time.Now()) {
			p.tell("已发起自动适配（Windows 下按窗口客户区估算）；若覆层有偏移，可在房间菜单做两点对齐")
			return
		}
		p.tell("自动适配未发起：" + ctl.Status() + "，已切到两点对齐")
	} else {
		p.tell("本次连接未带跨页尺寸，已切到两点对齐（跟随时按选区近似）")
	}
	p.cvs.calibrate()
}
