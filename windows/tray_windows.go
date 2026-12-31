// Windows tray integration & window-close semantics (Mac menu-bar close/hide parity).
//
// Close semantics (complete, not half-way):
//   - Window X / WM_CLOSE (user) hides the panel into a notification-area icon
//     (left-click / double-click restores; right-click opens a menu with restore,
//     stop-follow and real quit). The room menu "退出 Together" triggers a real
//     quit (with confirm while in a room).
//   - Session shutdown / installer Restart Manager (WM_QUERYENDSESSION, incl.
//     ENDSESSION_CLOSEAPP; WM_ENDSESSION) never prompts and quits for real.
//   - TOGETHER_NO_TRAY=1 disables hiding (WM_CLOSE quits) for headless/CI use.
//   - If adding the tray icon fails, WM_CLOSE asks before quitting (direct quit
//     when TOGETHER_NO_TRAY=1) so the app can never become unreachable.
package main

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmAppTray          = 0x8041
	wmQueryEnd         = 0x0011
	wmEndSession       = 0x0016
	wmLButtonUp        = 0x0202
	wmLButtonDbl       = 0x0203
	wmRButtonUp        = 0x0205
	endsessionCloseApp = 0x00000001

	nimAdd    = 0x0
	nimModify = 0x1
	nimDelete = 0x2

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10

	niifInfo = 0x1

	trayID       = 1
	trayItemShow = 950
	trayItemStop = 951
	trayItemQuit = 952

	// Layout check for NOTIFYICONDATAW on Windows amd64 (struct is compiled on amd64).
	trayNotifyExpectedSize = 976
)

var (
	shell32       = syscall.NewLazyDLL("shell32.dll")
	shellNotify   = shell32.NewProc("Shell_NotifyIconW")
	trayLoadIcon  = ui32.NewProc("LoadIconW")
	trayLoadImage = ui32.NewProc("LoadImageW")
	trayTrack     = ui32.NewProc("TrackPopupMenuEx")
	trayMenuP     = ui32.NewProc("CreatePopupMenu")
	trayMenuApp   = ui32.NewProc("AppendMenuW")
	trayDestroyMn = ui32.NewProc("DestroyMenu")
)

type trayNotifyData struct {
	cbSize        uint32
	hWnd          uintptr // Go aligns to 8 (pad 4 after cbSize)
	uID           uint32
	uFlags        uint32
	uCallbackMsg  uint32
	hIcon         uintptr
	szTip         [128]uint16
	dwState       uint32
	dwStateMask   uint32
	szInfo        [256]uint16
	uTimeoutOrVer uint32
	szInfoTitle   [64]uint16
	dwInfoFlags   uint32
	guid          [16]byte
	hBalloonIcon  uintptr
}

func trayDisabledByEnv() bool { return os.Getenv("TOGETHER_NO_TRAY") == "1" }

func trayCopy(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(dst)-1] = 0
	}
	for i := range dst {
		dst[i] = 0
	}
	copy(dst, u)
}

func trayAppIcon(px int32) uintptr {
	if appInstance != 0 {
		if h, _, _ := trayLoadImage.Call(appInstance, 1, 1, uintptr(uint32(px)), uintptr(uint32(px)), 0); h != 0 {
			return h
		}
		if h, _, _ := trayLoadIcon.Call(appInstance, 1); h != 0 {
			return h
		}
	}
	h, _, _ := trayLoadIcon.Call(0, 32512)
	return h
}

// ensureTray registers the notification-area icon (idempotent). Returns false if unavailable.
func (p *panel) ensureTray() bool {
	if p.trayAdded {
		return true
	}
	if trayDisabledByEnv() || p.h == 0 || unsafe.Sizeof(trayNotifyData{}) != trayNotifyExpectedSize {
		return false
	}
	var d trayNotifyData
	d.cbSize = uint32(unsafe.Sizeof(d))
	d.hWnd = p.h
	d.uID = trayID
	d.uFlags = nifMessage | nifIcon | nifTip
	d.uCallbackMsg = wmAppTray
	d.hIcon = trayAppIcon(16)
	trayCopy(d.szTip[:], "Affinity Together")
	if r, _, _ := shellNotify.Call(nimAdd, addr(&d)); r == 0 {
		return false
	}
	p.trayIcon = d.hIcon
	p.trayAdded = true
	return true
}

func (p *panel) removeTray() {
	if !p.trayAdded {
		return
	}
	var d trayNotifyData
	d.cbSize = uint32(unsafe.Sizeof(d))
	d.hWnd = p.h
	d.uID = trayID
	shellNotify.Call(nimDelete, addr(&d))
	p.trayAdded = false
}

func (p *panel) trayNotifyOnce(title, body string) {
	if !p.trayAdded {
		return
	}
	var d trayNotifyData
	d.cbSize = uint32(unsafe.Sizeof(d))
	d.hWnd = p.h
	d.uID = trayID
	d.uFlags = nifInfo
	d.dwInfoFlags = niifInfo
	d.uTimeoutOrVer = 4000
	trayCopy(d.szInfoTitle[:], title)
	trayCopy(d.szInfo[:], body)
	shellNotify.Call(nimModify, addr(&d))
}

// restoreFromTray shows the panel and brings it to front.
func (p *panel) restoreFromTray() {
	if p.h == 0 {
		return
	}
	if iconic, _, _ := canIsIconic.Call(p.h); iconic != 0 {
		canShow.Call(p.h, 9)
	}
	canShow.Call(p.h, 5)
	vfSetFore.Call(p.h)
}

func (p *panel) showTrayMenu() {
	menu, _, _ := trayMenuP.Call()
	if menu == 0 {
		return
	}
	defer trayDestroyMn.Call(menu)
	trayMenuApp.Call(menu, 0, trayItemShow, addr(ptr("打开面板")))
	var stopFlags uintptr = 0x1
	if p.vf != nil {
		if _, ok := p.vf.following(); ok {
			stopFlags = 0
		}
	}
	trayMenuApp.Call(menu, stopFlags, trayItemStop, addr(ptr("退出跟随")))
	trayMenuApp.Call(menu, 0x800, 0, 0) // MF_SEPARATOR
	trayMenuApp.Call(menu, 0, trayItemQuit, addr(ptr("退出 Together")))
	var pt canPoint
	canGetCursor.Call(addr(&pt))
	vfSetFore.Call(p.h)
	cmd, _, _ := trayTrack.Call(menu, 0x100|0x2, canI(pt.X), canI(pt.Y), 0, p.h, 0) // TPM_RETURNCMD|TPM_RIGHTBUTTON
	postWnd.Call(p.h, 0, 0, 0)
	switch int(cmd) {
	case trayItemShow:
		p.restoreFromTray()
	case trayItemStop:
		p.vfDispatch(vfMenuItem{Kind: "stop-follow"})
	case trayItemQuit:
		p.requestQuit(true)
	}
}

// handleTrayCallback processes mouse events delivered to our callback message.
func (p *panel) handleTrayCallback(lParam uintptr) uintptr {
	switch uint32(lParam) {
	case wmLButtonUp, wmLButtonDbl:
		p.restoreFromTray()
	case wmRButtonUp:
		p.showTrayMenu()
	}
	return 0
}

// handleCloseRequest handles WM_CLOSE: hide to tray (user close) or quit directly
// during shutdown/tray-unavailable/TOGETHER_NO_TRAY.
func (p *panel) handleCloseRequest() uintptr {
	if p.ending || p.systemEnding {
		p.quitForReal()
		return 0
	}
	if !p.ensureTray() {
		// Tray unavailable: never hide into an unreachable background process. Confirm
		// before quitting (unless TOGETHER_NO_TRAY=1 explicitly disables the tray).
		p.requestQuit(!trayDisabledByEnv())
		return 0
	}
	if p.vf != nil {
		if p.vf.shareActive {
			p.vf.StopSharing() // Mac hides panel but revokes shared view when window closes
		}
	}
	canShow.Call(p.h, 0) // SW_HIDE
	if !p.trayHideNoted {
		p.trayHideNoted = true
		p.trayNotifyOnce("Affinity Together", "面板已收起到系统托盘；左键打开面板，右键可退出。")
	}
	return 0
}

// handleQueryEndSession replies TRUE (never blocks shutdown/installer) and quits for real.
func (p *panel) handleQueryEndSession(lParam uintptr) uintptr {
	p.systemEnding = true
	// Inno Setup CloseApplications (Restart Manager) passes ENDSESSION_CLOSEAPP here.
	if uint32(lParam)&endsessionCloseApp != 0 {
		p.quitForReal()
	}
	return 1
}

func (p *panel) handleEndSession(wParam uintptr) uintptr {
	if wParam != 0 {
		p.systemEnding = true
		p.quitForReal()
		return 0
	}
	// Shutdown was cancelled by another app: clear the ending state so normal
	// close-to-tray and confirm-exit keep working (K3.1 P2-2).
	p.systemEnding = false
	return 0
}

// requestQuit performs a real exit, asking confirmExit first when requested and joined.
func (p *panel) requestQuit(confirm bool) {
	if confirm && p.joined && !p.systemEnding && !p.confirmExit() {
		return
	}
	p.quitForReal()
}

// bridgeGraceForQuit bounds the post-loop wait for core to exit before killing it.
func (p *panel) bridgeGraceForQuit() time.Duration {
	if p.systemEnding {
		return 500 * time.Millisecond
	}
	return 1500 * time.Millisecond
}

func (p *panel) quitForReal() {
	if p.ending {
		return
	}
	p.ending = true
	if p.vf != nil {
		p.vf.haltSilent("正在退出…")
	}
	// Best-effort, never blocks inside WM_ENDSESSION/WM_CLOSE (K3.1 P1-6); stdin EOF
	// after the loop exits triggers core's graceful close, bounded by bridgeGraceForQuit.
	if p.joined && !p.systemEnding {
		p.bridge.sendBestEffort(map[string]any{"op": "leave"})
		p.bridge.sendBestEffort(map[string]any{"op": "unsubscribe"})
	}
	p.removeTray()
	if p.h != 0 {
		ui32.NewProc("DestroyWindow").Call(p.h)
	}
}
