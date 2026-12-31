//go:build windows

package main

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// The overlay is a nonactivating, mouse-transparent Win32 window. Only comment
// pins and their previews accept clicks; the document keeps its own selection.
var (
	canUser             = syscall.NewLazyDLL("user32.dll")
	canGDI              = syscall.NewLazyDLL("gdi32.dll")
	canKernel           = syscall.NewLazyDLL("kernel32.dll")
	canRegister         = canUser.NewProc("RegisterClassExW")
	canCreate           = canUser.NewProc("CreateWindowExW")
	canDef              = canUser.NewProc("DefWindowProcW")
	canDestroy          = canUser.NewProc("DestroyWindow")
	canShow             = canUser.NewProc("ShowWindow")
	canSetPos           = canUser.NewProc("SetWindowPos")
	canGetRect          = canUser.NewProc("GetWindowRect")
	canGetClient        = canUser.NewProc("GetClientRect")
	canGetCursor        = canUser.NewProc("GetCursorPos")
	canForeground       = canUser.NewProc("GetForegroundWindow")
	canWindowPID        = canUser.NewProc("GetWindowThreadProcessId")
	canEnum             = canUser.NewProc("EnumWindows")
	canVisible          = canUser.NewProc("IsWindowVisible")
	canIsIconic         = canUser.NewProc("IsIconic")
	canAsyncKey         = canUser.NewProc("GetAsyncKeyState")
	canLayered          = canUser.NewProc("SetLayeredWindowAttributes")
	canInvalidate       = canUser.NewProc("InvalidateRect")
	canGetDC            = canUser.NewProc("GetDC")
	canReleaseDC        = canUser.NewProc("ReleaseDC")
	canBeginPaint       = canUser.NewProc("BeginPaint")
	canEndPaint         = canUser.NewProc("EndPaint")
	canFillRect         = canUser.NewProc("FillRect")
	canSetText          = canGDI.NewProc("SetTextColor")
	canSetBK            = canGDI.NewProc("SetBkMode")
	canDrawText         = canUser.NewProc("DrawTextW")
	canBrush            = canGDI.NewProc("CreateSolidBrush")
	canPen              = canGDI.NewProc("CreatePen")
	canSelect           = canGDI.NewProc("SelectObject")
	canDelete           = canGDI.NewProc("DeleteObject")
	canRoundRect        = canGDI.NewProc("RoundRect")
	canRectangle        = canGDI.NewProc("Rectangle")
	canEllipse          = canGDI.NewProc("Ellipse")
	canPolygon          = canGDI.NewProc("Polygon")
	canFont             = canGDI.NewProc("CreateFontW")
	canStock            = canGDI.NewProc("GetStockObject")
	canOpenProcess      = canKernel.NewProc("OpenProcess")
	canQueryProcess     = canKernel.NewProc("QueryFullProcessImageNameW")
	canCloseHandle      = canKernel.NewProc("CloseHandle")
	canGetModule        = canKernel.NewProc("GetModuleHandleW")
	canSystemParameters = canUser.NewProc("SystemParametersInfoW")
	canGetMessagePos    = canUser.NewProc("GetMessagePos")
	canGetMetrics       = canUser.NewProc("GetSystemMetrics")
	canGetTick          = canKernel.NewProc("GetTickCount64")
	canGetDPI           = canUser.NewProc("GetDpiForWindow")
	canWindowUnder      = canUser.NewProc("WindowFromPoint")
	canGetAncestor      = canUser.NewProc("GetAncestor")
)

type canPoint struct{ X, Y int32 }
type canRect struct{ L, T, R, B int32 }

func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
func (r canRect) width() int32             { return r.R - r.L }
func (r canRect) height() int32            { return r.B - r.T }
func (r canRect) contains(p canPoint) bool { return p.X >= r.L && p.X < r.R && p.Y >= r.T && p.Y < r.B }
func (r canRect) valid() bool              { return r.width() >= 32 && r.height() >= 32 }
func (r canRect) inset(p int32) canRect    { return canRect{r.L + p, r.T + p, r.R - p, r.B - p} }
func canInside(r, room canRect) canRect {
	w, h := min(r.width(), room.width()), min(r.height(), room.height())
	x, y := max(room.L, min(r.L, room.R-w)), max(room.T, min(r.T, room.B-h))
	return canRect{x, y, x + w, y + h}
}
func canI(v int32) uintptr          { return uintptr(int64(v)) }
func canW(s string) *uint16         { p, _ := syscall.UTF16PtrFromString(s); return p }
func canRGB(r, g, b uint32) uintptr { return uintptr(r | g<<8 | b<<16) }
func canColor(s string) uintptr {
	var r, g, b uint32
	if _, e := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); e != nil {
		return canRGB(0x71, 0x63, 0xDB)
	}
	return canRGB(r, g, b)
}

const canKeyColor = uintptr(0x00030201)
const canTransparent = 0x20
const canNoActivate = 0x08000000
const canLayeredStyle = 0x80000
const canToolWindow = 0x80
const canPopup = 0x80000000
const canWMClick = 0x0202
const canWMPaint = 0x000F
const canWMMouseActivate = 0x0021
const canWMNCHitTest = 0x0084
const canWMErase = 0x0014

type canClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}
type canPaint struct {
	DC                 uintptr
	Erase              int32
	Paint              canRect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type canWindow struct {
	owner   *canvas
	kind    string
	comment int
}

var canFontFamily = "Microsoft YaHei UI"

var canWindows = map[uintptr]canWindow{}
var canClassAtom uintptr
var canCallback = syscall.NewCallback(canProc)

func canProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	item, ok := canWindows[hwnd]
	if ok {
		switch message {
		case canWMErase:
			return 1
		case canWMMouseActivate:
			return 3 // MA_NOACTIVATE
		case canWMNCHitTest:
			if item.kind == "ink" {
				return ^uintptr(0)
			} // HTTRANSPARENT
		case canWMClick:
			if item.kind == "pin" || item.kind == "preview" {
				item.owner.selected = item.comment
				item.owner.openThread(item.comment)
				item.owner.dirty = true
			}
			return 0
		case 0x0318: // WM_PRINTCLIENT uses the same drawing path for native window capture.
			item.owner.paint(hwnd, wparam, item)
			return 0
		case canWMPaint:
			var ps canPaint
			dc, _, _ := canBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			item.owner.paint(hwnd, dc, item)
			canEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		}
	}
	out, _, _ := canDef.Call(hwnd, uintptr(message), wparam, lparam)
	return out
}

func canRegisterClass() bool {
	if canClassAtom != 0 {
		return true
	}
	instance, _, _ := canGetModule.Call(0)
	wc := canClass{Proc: canCallback, Instance: instance, Name: canW("TogetherCanvasOverlay")}
	wc.Size = uint32(unsafe.Sizeof(wc))
	canClassAtom, _, _ = canRegister.Call(uintptr(unsafe.Pointer(&wc)))
	return canClassAtom != 0
}

type canClippedTag struct {
	id, text string
	frame    canRect
}
type canActivity struct {
	text           string
	active         bool
	changed, ended time.Time
	exitAlpha      float64
}
type canvas struct {
	send                  func(map[string]any)
	openThread            func(int)
	pointSelected         func(float64, float64)
	room                  bool
	available             bool
	aligned               bool
	hint                  string
	host                  uintptr
	hostFrame             canRect
	rect                  canRect
	ink                   uintptr
	pins                  map[int]uintptr
	marks                 []map[string]any
	peers                 []map[string]any
	activities            map[string]canActivity
	preview               uintptr
	me                    string
	activityWindows       map[string]uintptr
	hovered, selected     int
	hoverSince, warmUntil time.Time
	hoverLeft             time.Time
	lastPreviewID         int
	previewFrame          canRect
	pointer               bool
	lastPointer           canPoint
	down                  bool
	picking               int
	pickStart             *canPoint
	pickDown              bool
	place                 bool
	placeDown             bool
	dirty                 bool
	viewChanged           bool
	frames                uint64
	clippedTags           []canClippedTag
	tipWindow             uintptr
	tipText               string
	tipID                 string
	tipHoverSince         time.Time
	tipWarmUntil          time.Time
	tipLeft, tipAbove     bool
	// A synthetic QA host is allowed only by explicit setup in a test executable.
	panel        uintptr
	qaHost       uintptr
	qaNow        time.Time
	reduceMotion bool
	previewBodyH int32
	// View-follow bookkeeping: real (non-injected) wheel over canvas sets this (checked via dwExtraInfo tag).
	userWheelNotOwn bool
}

func canvasSystemReduceMotion() bool {
	var animations uint32
	ok, _, _ := canSystemParameters.Call(0x1042, 0, uintptr(unsafe.Pointer(&animations)), 0)
	return ok != 0 && animations == 0
}

func newCanvas(send func(map[string]any), openThread func(int), pointSelected func(float64, float64)) *canvas {
	c := &canvas{send: send, openThread: openThread, pointSelected: pointSelected, pins: map[int]uintptr{}, activities: map[string]canActivity{}, hint: "画布尚未对齐", activityWindows: map[string]uintptr{}, reduceMotion: canvasSystemReduceMotion()}
	if c.send == nil {
		c.send = func(map[string]any) {}
	}
	if c.openThread == nil {
		c.openThread = func(int) {}
	}
	if c.pointSelected == nil {
		c.pointSelected = func(float64, float64) {}
	}
	if !canRegisterClass() {
		c.hint = "无法创建画布覆层"
	}
	canMonitor(c)
	return c
}
func (c *canvas) setPanelWindow(hwnd uintptr)       { c.panel = hwnd }
func (c *canvas) status() (string, bool)            { return c.hint, c.aligned }
func canString(m map[string]any, key string) string { s, _ := m[key].(string); return s }
func canNumber(m map[string]any, key string) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int32:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}
func canBool(m map[string]any, key string) bool { v, _ := m[key].(bool); return v }
func canMaps(v any) []map[string]any {
	if a, ok := v.([]map[string]any); ok {
		return a
	}
	out := []map[string]any{}
	if a, ok := v.([]any); ok {
		for _, v := range a {
			if m, ok := v.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}
func canMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func (c *canvas) update(m map[string]any) {
	switch canString(m, "type") {
	case "joined":
		canMonitor(c)
		c.me = canString(m, "id")
		c.room = true
		c.dirty = true
	case "left":
		c.room = false
		c.reset("画布尚未对齐")
		c.peers = nil
		c.marks = nil
		c.activities = map[string]canActivity{}
	case "state":
		c.available = canBool(m, "calibratable") && !canBool(m, "roomClosed")
		c.peers = canMaps(m["peers"])
		c.marks = canMaps(m["marks"])
		now := time.Now()
		for _, p := range c.peers {
			id := canString(p, "id")
			text := canString(p, "action")
			old := c.activities[id]
			live, hasLife := p["actionActive"].(bool)
			if !hasLife {
				live = text != "" && (text != old.text || now.Sub(old.changed) < 2400*time.Millisecond)
			}
			if text != old.text {
				old = canActivity{text: text, changed: now}
			}
			if live {
				old.active = true
				old.ended = time.Time{}
			} else if old.active {
				old.exitAlpha = feedbackLifeAlpha(now.Sub(old.changed).Seconds(), 0, 0, false, 1, "activity", c.reduceMotion)
				old.active = false
				old.ended = now
			}
			c.activities[id] = old
		}
		c.dirty = true
	}
}
func canProcess(hwnd uintptr) string {
	var pid uint32
	canWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	h, _, _ := canOpenProcess.Call(0x1000, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer canCloseHandle.Call(h)
	text := make([]uint16, 32768)
	size := uint32(len(text))
	ok, _, _ := canQueryProcess.Call(h, 0, uintptr(unsafe.Pointer(&text[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return ""
	}
	return strings.ToLower(filepath.Base(string(utf16.Decode(text[:size]))))
}
func canAffinity(hwnd uintptr) bool {
	visible, _, _ := canVisible.Call(hwnd)
	if visible == 0 {
		return false
	}
	switch canProcess(hwnd) {
	case "affinity.exe", "designer.exe", "photo.exe", "publisher.exe", "affinity designer 2.exe", "affinity photo 2.exe", "affinity publisher 2.exe":
		return true
	}
	return false
}
func (c *canvas) findHost() uintptr {
	if c.qaHost != 0 {
		return c.qaHost
	}
	front, _, _ := canForeground.Call(0)
	if canAffinity(front) {
		return front
	}
	if c.host != 0 && canAffinity(c.host) {
		return c.host
	}
	var found uintptr
	callback := syscall.NewCallback(func(hwnd, lparam uintptr) uintptr {
		if canAffinity(hwnd) {
			found = hwnd
			return 0
		}
		return 1
	})
	canEnum.Call(callback, 0)
	return found
}
func canWindowRect(hwnd uintptr) canRect {
	var r canRect
	canGetRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}
func (c *canvas) makeWindow(kind string, id int, transparent bool) uintptr {
	if !canRegisterClass() {
		return 0
	}
	ex := uintptr(canNoActivate | canLayeredStyle | canToolWindow)
	if transparent {
		ex |= canTransparent
	}
	instance, _, _ := canGetModule.Call(0)
	h, _, _ := canCreate.Call(ex, uintptr(unsafe.Pointer(canW("TogetherCanvasOverlay"))), uintptr(unsafe.Pointer(canW("Together "+kind))), canPopup, 0, 0, 1, 1, 0, 0, instance, 0)
	if h != 0 {
		canWindows[h] = canWindow{c, kind, id}
		canLayered.Call(h, canKeyColor, 255, 1)
	}
	return h
}
func canFrame(hwnd uintptr, r canRect) {
	canSetPos.Call(hwnd, ^uintptr(0), canI(r.L), canI(r.T), canI(r.width()), canI(r.height()), 0x10|0x40)
}
func canHide(hwnd uintptr) {
	if hwnd != 0 {
		canShow.Call(hwnd, 0)
	}
}
func canDrop(hwnd uintptr) {
	if hwnd != 0 {
		delete(canWindows, hwnd)
		canDestroy.Call(hwnd)
	}
}
func (c *canvas) clearPointer() {
	if c.down {
		c.send(map[string]any{"op": "interaction", "active": false})
		c.down = false
	}
	if c.pointer {
		c.send(map[string]any{"op": "cursor", "at": nil, "reset": true})
		c.pointer = false
	}
}
func (c *canvas) hide() {
	c.hovered = 0
	c.hoverLeft = time.Time{}
	c.warmUntil = time.Time{}
	c.previewFrame = canRect{}
	for _, h := range c.activityWindows {
		canHide(h)
	}
	canHide(c.ink)
	for _, h := range c.pins {
		canHide(h)
	}
	canHide(c.preview)
	canHide(c.tipWindow)
	c.tipID = ""
	c.clearPointer()
}
func (c *canvas) reset(hint string) {
	c.hide()
	canDrop(c.tipWindow)
	c.tipWindow = 0
	c.clippedTags = nil
	for _, h := range c.activityWindows {
		canDrop(h)
	}
	c.activityWindows = map[string]uintptr{}
	canDrop(c.ink)
	c.ink = 0
	for _, h := range c.pins {
		canDrop(h)
	}
	c.pins = map[int]uintptr{}
	canDrop(c.preview)
	c.preview = 0
	c.hovered = 0
	c.aligned = false
	c.picking = 0
	c.pickStart = nil
	c.place = false
	c.hint = hint
}
func (c *canvas) close() { canStopMonitor(c); c.room = false; c.reset("画布尚未对齐") }
func (c *canvas) calibrate() {
	c.reset("请在 Affinity 跨页上依次点两个对角，Esc 取消")
	if !c.room || !c.available {
		c.hint = "请先连接可编辑的 Affinity 文档"
		return
	}
	h := c.findHost()
	if h == 0 {
		c.hint = "请打开 Windows 版 Affinity 并切到文档"
		return
	}
	c.host = h
	c.hostFrame = canWindowRect(h)
	c.picking = 1
	c.pickDown = canPressed(1)
}
func (c *canvas) placeComment() {
	if !c.aligned {
		c.hint = "先对齐画布，再标记评论位置"
		return
	}
	c.place = true
	c.placeDown = canPressed(1)
	c.hint = "请在画布点评论位置，Esc 取消"
}
func (c *canvas) activeThread(id int) { c.selected = id; c.dirty = true }
func canPressed(vk uintptr) bool      { v, _, _ := canAsyncKey.Call(vk); return v&0x8000 != 0 }
func (c *canvas) isHostForeground() bool {
	front, _, _ := canForeground.Call(0)
	if front == c.host {
		return true
	}
	if item, ok := canWindows[front]; ok && item.owner == c {
		return true
	}
	return false
}
func (c *canvas) ownForeground() bool {
	front, _, _ := canForeground.Call(0)
	var a, b uint32
	canWindowPID.Call(front, uintptr(unsafe.Pointer(&a)))
	canWindowPID.Call(c.ink, uintptr(unsafe.Pointer(&b)))
	return a != 0 && a == b
}
func (c *canvas) tick() {
	c.frames++
	if c.viewChanged {
		c.viewChanged = false
		reason := "视图已缩放或平移，请重新对齐画布"
		if ui.vf != nil {
			if _, following := ui.vf.following(); following {
				ui.vf.stopFollowing("已退出跟随：你手动缩放或平移了视图")
				ui.vfDirty = true
				ui.tell("已退出跟随：检测到你手动缩放/平移了 Affinity 视图")
				reason = "已退出跟随：手动缩放或平移了视图"
			}
		}
		c.reset(reason)
		return
	}
	var p canPoint
	canGetCursor.Call(uintptr(unsafe.Pointer(&p)))
	if c.picking != 0 {
		if canPressed(27) {
			c.picking = 0
			c.pickStart = nil
			c.hint = "画布尚未对齐"
			return
		}
		if !c.isHostForeground() {
			return
		}
		pressed := canPressed(1)
		if pressed && !c.pickDown {
			if c.pickStart == nil {
				q := p
				c.pickStart = &q
				c.hint = "请点跨页的另一对角"
			} else {
				a := *c.pickStart
				r := canRect{min(a.X, p.X), min(a.Y, p.Y), max(a.X, p.X), max(a.Y, p.Y)}
				c.picking = 0
				c.pickStart = nil
				if !r.valid() {
					c.hint = "选择范围过小，请重新对齐"
					return
				}
				host := canWindowRect(c.host)
				if !host.contains(canPoint{r.L, r.T}) || !host.contains(canPoint{r.R - 1, r.B - 1}) {
					c.hint = "两个对角需要在同一 Affinity 窗口内"
					return
				}
				c.rect = r
				c.hostFrame = host
				c.aligned = true
				c.ink = c.makeWindow("ink", 0, true)
				if c.ink == 0 {
					c.aligned = false
					c.hint = "无法创建画布覆层"
					return
				}
				canFrame(c.ink, r)
				c.dirty = true
				c.hint = "已对齐"
			}
		}
		c.pickDown = pressed
		return
	}
	if !c.aligned {
		return
	}
	if canWindowRect(c.host) != c.hostFrame {
		c.reset("Affinity 窗口位置已改变，请重新对齐")
		return
	}
	iconic, _, _ := canIsIconic.Call(c.host)
	if !c.room || !c.available || iconic != 0 || (!c.isHostForeground() && !c.ownForeground()) {
		c.hide()
		return
	}
	if canPressed(27) && c.place {
		c.place = false
		c.hint = "已对齐"
	}
	hostFront := c.isHostForeground()
	pressed := canPressed(1)
	if c.place {
		if pressed && !c.placeDown && hostFront && c.rect.contains(p) {
			c.place = false
			c.hint = "已对齐"
			c.pointSelected(float64(p.X-c.rect.L)/float64(c.rect.width()), float64(p.Y-c.rect.T)/float64(c.rect.height()))
		}
		c.placeDown = pressed
	}
	active := pressed && hostFront && c.rect.contains(p) && !c.overComment(p)
	if active != c.down {
		c.down = active
		c.send(map[string]any{"op": "interaction", "active": active})
	}
	if hostFront && c.rect.contains(p) && !c.overComment(p) {
		if !c.pointer || p != c.lastPointer {
			c.send(map[string]any{"op": "cursor", "at": map[string]any{"x": float64(p.X-c.rect.L) / float64(c.rect.width()), "y": float64(p.Y-c.rect.T) / float64(c.rect.height())}})
			c.pointer = true
			c.lastPointer = p
		}
	} else if c.pointer {
		c.send(map[string]any{"op": "cursor", "at": nil})
		c.pointer = false
	}
	canShow.Call(c.ink, 8)
	c.layoutPins(p)
	c.layoutActivities()
	c.updateTagTooltip(p)
	// Polling the host's client geometry detects window changes. Zooming/panning
	// changes the coordinate mapping without changing HWND bounds; detect gestures.
	if hostFront && c.rect.contains(p) && (canPressed(4) || canPressed(32)) {
		c.reset("视图已平移，请重新对齐画布")
		return
	}
	if c.dirty || c.frames%2 == 0 {
		canInvalidate.Call(c.ink, 0, 0)
		c.dirty = false
	}
}
func (c *canvas) overComment(p canPoint) bool {
	if c.panel != 0 && canWindowRect(c.panel).contains(p) {
		return true
	}
	if c.hovered != 0 && c.previewOpen() && c.previewFrame.inset(-4).contains(p) {
		return true
	}
	for _, h := range c.pins {
		if canWindowRect(h).contains(p) {
			return true
		}
	}
	return false
}
func (c *canvas) roomRect() canRect {
	return c.safeRoom(canPoint{c.rect.L + c.rect.width()/2, c.rect.T + c.rect.height()/2})
}
func (c *canvas) safeRoom(anchor canPoint, minimum ...int32) canRect {
	screen := c.rect
	if c.host != 0 {
		screen = canWorkArea(anchor)
	}
	var panel *canRect
	if c.panel != 0 {
		visible, _, _ := canVisible.Call(c.panel)
		if visible != 0 {
			r := canWindowRect(c.panel)
			panel = &r
		}
	}
	width, height := int32(0), int32(0)
	if len(minimum) == 2 {
		width, height = minimum[0], minimum[1]
	}
	return canSafeRoom(c.rect, screen, panel, anchor, width, height)
}
func canWorkArea(anchor canPoint) canRect {
	packed := uintptr(uint64(uint32(anchor.X)) | uint64(uint32(anchor.Y))<<32)
	monitor, _, _ := canUser.NewProc("MonitorFromPoint").Call(packed, 2)
	info := struct {
		Size         uint32
		Screen, Work canRect
		Flags        uint32
	}{Size: 40}
	ok, _, _ := canUser.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return canRect{anchor.X - 16384, anchor.Y - 16384, anchor.X + 16384, anchor.Y + 16384}
	}
	return info.Work
}
func canSafeRoom(canvas, screen canRect, panel *canRect, anchor canPoint, minWidth, minHeight int32) canRect {
	area := canRect{max(canvas.L, screen.L), max(canvas.T, screen.T), min(canvas.R, screen.R), min(canvas.B, screen.B)}
	room := area.inset(16)
	fits := func(r canRect) bool { return r.valid() && r.width() >= minWidth && r.height() >= minHeight }
	if !fits(room) {
		return canRect{}
	}
	if panel == nil || panel.L >= area.R || panel.R <= area.L || panel.T >= area.B || panel.B <= area.T {
		return room
	}
	cut := canRect{max(area.L, panel.L), max(area.T, panel.T), min(area.R, panel.R), min(area.B, panel.B)}
	candidates := []canRect{{area.L, area.T, cut.L, area.B}, {cut.R, area.T, area.R, area.B}, {area.L, area.T, area.R, cut.T}, {area.L, cut.B, area.R, area.B}}
	best := canRect{}
	bestDistance := int64(math.MaxInt64)
	bestArea := int64(0)
	for _, candidate := range candidates {
		r := candidate.inset(16)
		if !fits(r) {
			continue
		}
		x := int64(max(r.L-anchor.X, anchor.X-r.R, 0))
		y := int64(max(r.T-anchor.Y, anchor.Y-r.B, 0))
		distance := x*x + y*y
		size := int64(r.width()) * int64(r.height())
		if distance < bestDistance || distance == bestDistance && size > bestArea {
			best = r
			bestDistance = distance
			bestArea = size
		}
	}
	return best
}

// Find the nearest free position on a small grid centred on the original pin.
// The first root keeps the exact anchor. Further roots move only when needed.
func canPlacePin(base, room canRect, used []canRect) canRect {
	const gap int32 = 16 // Two eight-pixel proximity areas meet without overlapping.
	free := func(candidate canRect) bool {
		for _, occupied := range used {
			if candidate.L < occupied.R+gap && candidate.R+gap > occupied.L && candidate.T < occupied.B+gap && candidate.B+gap > occupied.T {
				return false
			}
		}
		return true
	}
	if free(base) {
		return base
	}
	stepX, stepY := base.width()+gap, base.height()+gap
	columns, rows := room.width()/stepX+1, room.height()/stepY+1
	for radius := int32(1); radius <= max(columns, rows); radius++ {
		best := canRect{}
		bestDistance := int64(math.MaxInt64)
		for dy := -radius; dy <= radius; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				if dx != -radius && dx != radius && dy != -radius && dy != radius {
					continue
				}
				candidate := canInside(canRect{base.L + dx*stepX, base.T + dy*stepY, base.R + dx*stepX, base.B + dy*stepY}, room)
				if !free(candidate) {
					continue
				}
				x, y := int64(candidate.L-base.L), int64(candidate.T-base.T)
				distance := x*x + y*y
				if distance < bestDistance {
					best = candidate
					bestDistance = distance
				}
			}
		}
		if bestDistance != math.MaxInt64 {
			return best
		}
	}
	// When the whole calibrated area is occupied, preserve an accessible panel
	// entry and the bounded pin, as the existing Mac layout does.
	return base
}
func (c *canvas) feedbackTime() time.Time {
	if !c.qaNow.IsZero() {
		return c.qaNow
	}
	return time.Now()
}
func (c *canvas) previewOpen() bool {
	if c.preview == 0 {
		return false
	}
	visible, _, _ := canVisible.Call(c.preview)
	return visible != 0
}
func (c *canvas) layoutPins(p canPoint) {
	now := c.feedbackTime()
	live := map[int]bool{}
	hover := 0
	nearest := int64(math.MaxInt64)
	used := []canRect{}
	comments := make([]map[string]any, 0, len(c.marks))
	for _, m := range c.marks {
		if canString(m, "kind") == "comment" {
			comments = append(comments, m)
		}
	}
	sort.SliceStable(comments, func(i, j int) bool { return canNumber(comments[i], "id") < canNumber(comments[j], "id") })
	for _, m := range comments {
		id := int(canNumber(m, "id"))
		live[id] = true
		people := canPeople(m)
		w := int32(40 + 20*max(0, len(people)-1))
		x := c.rect.L + int32(canNumber(m, "x")*float64(c.rect.width()))
		y := c.rect.T + int32(canNumber(m, "y")*float64(c.rect.height()))
		rect := canInside(canRect{x - 4, y - 36, x - 4 + w, y + 4}, c.rect)
		rect = canPlacePin(rect, c.rect, used)
		used = append(used, rect)
		h := c.pins[id]
		if h == 0 {
			h = c.makeWindow("pin", id, false)
			c.pins[id] = h
		}
		canFrame(h, rect)
		canInvalidate.Call(h, 0, 0)
		if rect.inset(-8).contains(p) {
			x, y := int64(rect.L+rect.width()/2-p.X), int64(rect.T+rect.height()/2-p.Y)
			distance := x*x + y*y
			if distance < nearest {
				hover = id
				nearest = distance
			}
		}
	}
	for id, h := range c.pins {
		if !live[id] {
			canDrop(h)
			delete(c.pins, id)
		}
	}
	open := c.previewOpen()
	if c.hovered != 0 && open && c.previewFrame.inset(-4).contains(p) {
		hover = c.hovered
	}
	if hover == 0 {
		if open && c.hovered != 0 {
			if c.hoverLeft.IsZero() {
				c.hoverLeft = now
			}
			if now.Sub(c.hoverLeft) < 250*time.Millisecond {
				return
			}
			c.lastPreviewID = c.hovered
			c.warmUntil = now.Add(400 * time.Millisecond)
		}
		canHide(c.preview)
		c.hovered = 0
		c.hoverLeft = time.Time{}
		c.previewFrame = canRect{}
		return
	}
	c.hoverLeft = time.Time{}
	if hover != c.hovered {
		warm := open || hover != c.lastPreviewID && now.Before(c.warmUntil)
		c.hovered = hover
		c.hoverSince = now
		if warm {
			c.hoverSince = now.Add(-400 * time.Millisecond)
		}
	}
	if now.Sub(c.hoverSince) < 220*time.Millisecond {
		return
	}
	var comment map[string]any
	for _, m := range c.marks {
		if int(canNumber(m, "id")) == hover && canString(m, "kind") == "comment" {
			comment = m
			break
		}
	}
	if comment == nil {
		return
	}
	if c.preview == 0 {
		c.preview = c.makeWindow("preview", hover, false)
	}
	canWindows[c.preview] = canWindow{c, "preview", hover}
	pin := canWindowRect(c.pins[hover])
	replyCount := int32(canNumber(comment, "replyCount"))
	minimumHeight := int32(104)
	if replyCount > 0 {
		minimumHeight = 128
	}
	room := c.safeRoom(canPoint{pin.L + 4, pin.B - 4}, 96, minimumHeight)
	if !room.valid() || room.width() < 96 {
		canHide(c.preview)
		return
	}
	width := min(int32(320), room.width())
	measuredBodyH := int32(20)
	if dc, _, _ := canGetDC.Call(c.preview); dc != 0 {
		measuredBodyH = canMeasure(dc, canString(comment, "body"), max(int32(1), width-24), 13)
		canReleaseDC.Call(c.preview, dc)
	}
	_, height, bodyH := previewCardSize(measuredBodyH, replyCount, room.width(), room.height())
	if height < 60 {
		canHide(c.preview)
		return
	}
	c.previewBodyH = bodyH
	// Choose among 8 placements around the pin inside room while avoiding overlapping the pin.
	canPlaceNear := func(source canRect, w, h int32, room canRect, gap int32) canRect {
		w, h = min(w, room.width()), min(h, room.height())
		anchored := canRect{source.L + 4, source.B - 4 - h, source.L + 4 + w, source.B - 4}
		if anchored.L >= room.L && anchored.T >= room.T && anchored.R <= room.R && anchored.B <= room.B {
			return anchored
		}
		candidates := []canPoint{
			{source.L, source.T - h - gap},
			{source.R - w, source.T - h - gap},
			{source.L, source.B + gap},
			{source.R - w, source.B + gap},
			{source.R + gap, (source.T + source.B - h) / 2},
			{source.L - w - gap, (source.T + source.B - h) / 2},
			{source.R + gap, source.T - h - gap},
			{source.L - w - gap, source.B + gap},
		}
		best := canInside(canRect{candidates[0].X, candidates[0].Y, candidates[0].X + w, candidates[0].Y + h}, room)
		bestScore := int64(math.MaxInt64)
		for _, pt := range candidates {
			rect := canInside(canRect{pt.X, pt.Y, pt.X + w, pt.Y + h}, room)
			ox := max(int32(0), min(rect.R, source.R)-max(rect.L, source.L))
			oy := max(int32(0), min(rect.B, source.B)-max(rect.T, source.T))
			overlap := int64(ox) * int64(oy)
			shift := int64(absInt32(rect.L-pt.X) + absInt32(rect.T-pt.Y))
			dist := int64(absInt32((rect.L+rect.R)/2-(source.L+source.R)/2) + absInt32((rect.T+rect.B)/2-(source.T+source.B)/2))
			score := overlap*1000 + shift*8 + dist
			if score < bestScore {
				bestScore = score
				best = rect
			}
		}
		return best
	}
	target := canPlaceNear(pin, width, height, room, 8)
	elapsedSec := now.Sub(c.hoverSince.Add(220 * time.Millisecond)).Seconds()
	alpha, dy, _ := previewEntranceSample(elapsedSec, c.reduceMotion)
	actual := target
	actual.T += int32(math.Round(dy))
	c.previewFrame = target
	canFrame(c.preview, actual)
	alphaByte := uintptr(math.Max(0, math.Min(255, math.Round(255*alpha))))
	canLayered.Call(c.preview, canKeyColor, alphaByte, 3)
	canInvalidate.Call(c.preview, 0, 0)
}
func canPeople(m map[string]any) []map[string]any {
	p := canMaps(m["participants"])
	if len(p) == 0 {
		p = []map[string]any{{"name": canString(m, "name"), "color": canString(m, "color")}}
	}
	if len(p) > 3 {
		p = p[:3]
	}
	return p
}

func canFill(dc uintptr, r canRect, color uintptr) {
	brush, _, _ := canBrush.Call(color)
	canFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	canDelete.Call(brush)
}
func canShape(dc uintptr, r canRect, color uintptr, radius int32, oval bool) {
	brush, _, _ := canBrush.Call(color)
	pen, _, _ := canPen.Call(0, 1, color)
	oldB, _, _ := canSelect.Call(dc, brush)
	oldP, _, _ := canSelect.Call(dc, pen)
	if oval {
		canEllipse.Call(dc, canI(r.L), canI(r.T), canI(r.R), canI(r.B))
	} else {
		canRoundRect.Call(dc, canI(r.L), canI(r.T), canI(r.R), canI(r.B), canI(radius*2), canI(radius*2))
	}
	canSelect.Call(dc, oldB)
	canSelect.Call(dc, oldP)
	canDelete.Call(brush)
	canDelete.Call(pen)
}
func canTextWeight(dc uintptr, text string, r canRect, size, weight int32, color uintptr, flags uint32) int32 {
	if text == "" {
		return 0
	}
	font, _, _ := canFont.Call(canI(-size), 0, 0, 0, canI(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(canW(canFontFamily))))
	old, _, _ := canSelect.Call(dc, font)
	canSetText.Call(dc, color)
	canSetBK.Call(dc, 1)
	chars := utf16.Encode([]rune(text))
	chars = append(chars, 0)
	result, _, _ := canDrawText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&r)), uintptr(flags|0x800))
	canSelect.Call(dc, old)
	canDelete.Call(font)
	return int32(result)
}
func canText(dc uintptr, text string, r canRect, size int32, color uintptr, flags uint32) int32 {
	return canTextWeight(dc, text, r, size, 400, color, flags)
}
func canMeasureWidth(dc uintptr, text string, size, weight int32) int32 {
	if text == "" {
		return 0
	}
	font, _, _ := canFont.Call(canI(-size), 0, 0, 0, canI(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(canW(canFontFamily))))
	old, _, _ := canSelect.Call(dc, font)
	r := canRect{0, 0, 10000, size + 12}
	chars := utf16.Encode([]rune(text))
	chars = append(chars, 0)
	canDrawText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&r)), uintptr(0x420|0x800))
	canSelect.Call(dc, old)
	canDelete.Call(font)
	return r.R
}
func canMeasure(dc uintptr, text string, width, size int32) int32 {
	r := canRect{0, 0, width, 10000}
	return canText(dc, text, r, size, 0, 0x400|0x10|0x2000)
}
func canTag(dc uintptr, text string, x, y int32, color uintptr, room canRect) canRect {
	measured := canMeasureWidth(dc, text, 11, 600)
	width := min(min(room.width(), int32(176)), max(int32(28), measured+16))
	r := canInside(canRect{x, y, x + width, y + 20}, room)
	canShape(dc, r, color, 4, false)
	ink := uintptr(macAvatarInkColor(uint32(color)))
	canTextWeight(dc, text, canRect{r.L + 8, r.T, r.R - 8, r.B}, 11, 600, ink, 0x24|0x8000)
	return r
}
func canAvatar(dc uintptr, p map[string]any, x, y, side int32) {
	r := canRect{x, y, x + side, y + side}
	memberColor := canColor(canString(p, "color"))
	canShape(dc, canRect{x - 1, y - 1, x + side + 1, y + side + 1}, uintptr(cSurface), 0, true)
	canShape(dc, r, memberColor, 0, true)
	name := []rune(canString(p, "name"))
	initial := "?"
	if len(name) > 0 {
		initial = strings.ToUpper(string(name[0]))
	}
	inkColor := uintptr(macAvatarInkColor(uint32(memberColor)))
	fontPx := max(int32(8), int32(float64(side)*0.45))
	canTextWeight(dc, initial, r, fontPx, 600, inkColor, 0x20|0x4|0x1)
}
func canSurface(dc uintptr, r canRect, color uintptr, radius int32) {
	canShape(dc, r, color, radius, false)
	canFill(dc, canRect{r.L, r.B - radius, r.L + radius, r.B}, color)
}
func canSurfaceFramed(dc uintptr, r canRect, fillColor, borderColor uintptr, radius int32) {
	canSurface(dc, r, borderColor, radius)
	inner := r.inset(1)
	canSurface(dc, inner, fillColor, max(int32(2), radius-1))
}
func canMessageTime(ms float64) string {
	if ms <= 0 {
		return ""
	}
	t := time.UnixMilli(int64(ms)).Local()
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return fmt.Sprintf("%d月%d日", int(t.Month()), t.Day())
}
func (c *canvas) paint(hwnd, dc uintptr, item canWindow) {
	var room canRect
	canGetClient.Call(hwnd, uintptr(unsafe.Pointer(&room)))
	canFill(dc, room, canKeyColor)
	if item.kind == "ink" {
		c.paintInk(dc, room)
		return
	}
	if item.kind == "activity" {
		c.paintActivity(dc, room, fmt.Sprint(item.comment))
		return
	}
	if item.kind == "tooltip" {
		// Mac Overlay toolTip: light surface bubble, hairline border, ink text.
		canShape(dc, room, uintptr(cHairline), 16, false)
		canShape(dc, room.inset(1), uintptr(cSurface), 15, false)
		canText(dc, c.tipText, canRect{room.L + 8, room.T + 4, room.R - 8, room.B - 4}, 11, uintptr(cInk), 0x10|0x2000)
		return
	}
	var m map[string]any
	for _, mark := range c.marks {
		if int(canNumber(mark, "id")) == item.comment && canString(mark, "kind") == "comment" {
			m = mark
			break
		}
	}
	if m == nil {
		return
	}
	selected := item.comment == c.selected
	emphasized := selected || (item.kind == "pin" && item.comment == c.hovered)
	surfaceCol, borderCol := pinSurfaceTokens(emphasized)
	_, _, fgCol, detailCol := previewSurfaceTokens(selected)
	surface := uintptr(surfaceCol)
	border := uintptr(borderCol)
	fg := uintptr(fgCol)
	secondary := uintptr(detailCol)
	if item.kind == "pin" {
		r := room.inset(4)
		// Mac commentSurface: capsule with bottom-left square anchor + hairline stroke.
		canSurfaceFramed(dc, r, surface, border, r.height()/2)
		for i, p := range canPeople(m) {
			canAvatar(dc, p, r.L+4+int32(i)*20, r.T+4, 24)
		}
		return
	}
	// CommentPreviewSurface: 16pt continuous rounded rect, 1pt hairline border.
	canShape(dc, room, border, 16, false)
	canShape(dc, room.inset(1), surface, 15, false)
	for i, p := range canPeople(m) {
		canAvatar(dc, p, 12+int32(i)*28, 12, 24)
	}
	clock := canMessageTime(canNumber(m, "time"))
	timeWidth := int32(0)
	if room.width() >= 192 && clock != "" {
		timeWidth = 76
	}
	bodyH := c.previewBodyH
	if bodyH <= 0 {
		bodyH = 20
	}
	slots := previewTextSlotsFor(int32(room.width()), int32(room.height()), bodyH, canNumber(m, "replyCount") > 0, timeWidth)
	if timeWidth > 0 {
		cr := canRect(slots.Clock)
		canText(dc, clock, cr, 11, secondary, 0x24|0x2)
	}
	canTextWeight(dc, canString(m, "name"), canRect(slots.Name), 12, 600, fg, 0x24|0x8000)
	canText(dc, canString(m, "body"), canRect(slots.Body), 13, fg, 0x10|0x8000|0x2000)
	if canNumber(m, "replyCount") > 0 {
		n := int(canNumber(m, "replyCount"))
		canText(dc, fmt.Sprintf("%d 条回复", n), canRect(slots.Replies), 11, secondary, 0x24)
	}
}
func (c *canvas) paintInk(dc uintptr, room canRect) {
	c.clippedTags = c.clippedTags[:0]
	seen := map[canRect]int{}
	for _, p := range c.peers {
		if !peerOverlayVisible(p, c.me) {
			continue
		}
		name := canString(p, "name")
		color := canColor(canString(p, "color"))
		groups := [][]map[string]any{canMaps(p["boxes"]), canMaps(p["editBoxes"])}
		for group, boxes := range groups {
			for _, b := range boxes {
				r := canRect{int32(canNumber(b, "x") * float64(room.width())), int32(canNumber(b, "y") * float64(room.height())), 0, 0}
				r.R = r.L + int32(canNumber(b, "w")*float64(room.width()))
				r.B = r.T + int32(canNumber(b, "h")*float64(room.height()))
				n := seen[r]
				seen[r]++
				pad := int32(n * 4)
				r = canRect{r.L - pad, r.T - pad, r.R + pad, r.B + pad}
				style := uintptr(0)
				width := uintptr(2)
				if group == 1 {
					style = 1
					width = 1
				}
				pen, _, _ := canPen.Call(style, width, color)
				oldP, _, _ := canSelect.Call(dc, pen)
				empty, _, _ := canStock.Call(5)
				oldB, _, _ := canSelect.Call(dc, empty)
				canRectangle.Call(dc, canI(r.L), canI(r.T), canI(r.R), canI(r.B))
				canSelect.Call(dc, oldP)
				canSelect.Call(dc, oldB)
				canDelete.Call(pen)
				canTag(dc, editBoxTagLabel(name, group == 1), r.L, r.T-20-int32(n*20), color, room)
			}
		}
	}
	for _, p := range c.peers {
		if !peerOverlayVisible(p, c.me) {
			continue
		}
		cursor := canMap(p["cursor"])
		if cursor == nil {
			continue
		}
		x := int32(canNumber(cursor, "x") * float64(room.width()))
		y := int32(canNumber(cursor, "y") * float64(room.height()))
		color := canColor(canString(p, "color"))
		arrow := []canPoint{{x, y}, {x + 23, y + 9}, {x + 13, y + 14}, {x + 9, y + 23}}
		// Two-pass draw matching Mac: white outer stroke first, then solid member fill on top.
		wBrush, _, _ := canBrush.Call(canRGB(255, 255, 255))
		wPen, _, _ := canPen.Call(0, 4, canRGB(255, 255, 255))
		oldB, _, _ := canSelect.Call(dc, wBrush)
		oldP, _, _ := canSelect.Call(dc, wPen)
		canPolygon.Call(dc, uintptr(unsafe.Pointer(&arrow[0])), uintptr(len(arrow)))
		brush, _, _ := canBrush.Call(color)
		pen, _, _ := canPen.Call(0, 1, color)
		canSelect.Call(dc, brush)
		canSelect.Call(dc, pen)
		canPolygon.Call(dc, uintptr(unsafe.Pointer(&arrow[0])), uintptr(len(arrow)))
		canSelect.Call(dc, oldP)
		canSelect.Call(dc, oldB)
		canDelete.Call(wBrush)
		canDelete.Call(wPen)
		canDelete.Call(brush)
		canDelete.Call(pen)
		name := canString(p, "name")
		tagRect := canTag(dc, name, x+20, y+24, color, room)
		if canMeasureWidth(dc, name, 11, 600)+16 > tagRect.width() {
			c.clippedTags = append(c.clippedTags, canClippedTag{
				id:    canString(p, "id") + "/name",
				text:  name,
				frame: canRect{c.rect.L + tagRect.L, c.rect.T + tagRect.T, c.rect.L + tagRect.R, c.rect.T + tagRect.B},
			})
		}
	}
	for _, m := range c.marks {
		if canString(m, "kind") == "reaction" {
			x := int32(canNumber(m, "x") * float64(room.width()))
			y := int32(canNumber(m, "y") * float64(room.height()))
			canTag(dc, canString(m, "text"), x+8, y+8, canColor(canString(m, "color")), room)
		}
	}
}
func (c *canvas) paintActivity(dc uintptr, room canRect, key string) {
	// The lookup uses the member index stored on this dedicated window. Each
	// activity has independent alpha so its exit never fades the selection box.
	index := 0
	fmt.Sscan(key, &index)
	if index < 0 || index >= len(c.peers) {
		return
	}
	activity := c.activities[canString(c.peers[index], "id")]
	// Mac Overlay drawCursorLabels: surface bubble, hairline border, radius badge(4), ink text.
	canShape(dc, room, uintptr(cHairline), 4, false)
	canShape(dc, room.inset(1), uintptr(cSurface), 3, false)
	canText(dc, activity.text, canRect{room.L + 8, room.T + 4, room.R - 8, room.B - 4}, 11, uintptr(cInk), 0x10|0x2000|0x8000)
}

func (c *canvas) layoutActivities() {
	now := time.Now()
	seen := map[string]bool{}
	for index, p := range c.peers {
		id := canString(p, "id")
		if id == c.me {
			continue
		}
		activity := c.activities[id]
		cursor := canMap(p["cursor"])
		alpha := 1.0
		if !activity.active {
			if activity.ended.IsZero() {
				continue
			}
			ea := activity.exitAlpha
			if ea <= 0 {
				ea = 1
			}
			alpha = feedbackLifeAlpha(now.Sub(activity.ended).Seconds(), 0, 0, true, ea, "activity", c.reduceMotion)
		} else {
			alpha = feedbackLifeAlpha(now.Sub(activity.changed).Seconds(), 0, 0, false, 1, "activity", c.reduceMotion)
		}
		if alpha <= 0 || cursor == nil || activity.text == "" || activity.text == "已加入" {
			continue
		}
		seen[id] = true
		h := c.activityWindows[id]
		if h == 0 {
			h = c.makeWindow("activity", index, true)
			c.activityWindows[id] = h
		}
		canWindows[h] = canWindow{c, "activity", index}
		safe := c.safeRoom(canPoint{c.rect.L + int32(canNumber(cursor, "x")*float64(c.rect.width())), c.rect.T + int32(canNumber(cursor, "y")*float64(c.rect.height()))})
		if !safe.valid() {
			continue
		}
		maxWidth := min(int32(280), safe.width())
		dc, _, _ := canGetDC.Call(h)
		textW := canMeasureWidth(dc, activity.text, 11, 400)
		width := min(maxWidth, max(int32(36), textW+16))
		height := min(safe.height(), max(int32(22), canMeasure(dc, activity.text, max(int32(16), width-16), 11)+8))
		canReleaseDC.Call(h, dc)
		x := c.rect.L + int32(canNumber(cursor, "x")*float64(c.rect.width())) + 20
		y := c.rect.T + int32(canNumber(cursor, "y")*float64(c.rect.height())) + 48
		r := canInside(canRect{x, y, x + width, y + height}, safe)
		offsetY := int32(0)
		if !c.reduceMotion {
			offsetY = int32(math.Round(-motionOffsetPx("activity", false) * (1 - alpha)))
		}
		r.T += offsetY
		r.B += offsetY
		canFrame(h, r)
		canLayered.Call(h, canKeyColor, uintptr(alpha*255), 3)
		canInvalidate.Call(h, 0, 0)
	}
	for id, h := range c.activityWindows {
		if !seen[id] {
			stillHere := false
			for _, p := range c.peers {
				if canString(p, "id") == id {
					stillHere = true
					break
				}
			}
			if stillHere {
				canHide(h)
			} else {
				canDrop(h)
				delete(c.activityWindows, id)
				delete(c.activities, id)
			}
		}
	}
}

// Follow-pointer tooltip for clipped canvas tags: 12px cursor clearance, flips
// at safe-room edges with 24px hysteresis back, matching Mac Overlay.updateTagHelp.
func (c *canvas) updateTagTooltip(p canPoint) {
	now := c.feedbackTime()
	var hit *canClippedTag
	for i := len(c.clippedTags) - 1; i >= 0; i-- {
		if c.clippedTags[i].frame.contains(p) {
			hit = &c.clippedTags[i]
			break
		}
	}
	if hit == nil {
		if c.tipID != "" {
			c.tipWarmUntil = now.Add(400 * time.Millisecond)
			c.tipID = ""
		}
		canHide(c.tipWindow)
		return
	}
	if hit.id != c.tipID {
		c.tipID = hit.id
		c.tipHoverSince = now
		c.tipLeft = false
		c.tipAbove = false
	}
	if now.Sub(c.tipHoverSince) < 500*time.Millisecond && now.After(c.tipWarmUntil) {
		return
	}
	room := c.safeRoom(p)
	if !room.valid() || room.width() <= 40 || room.height() <= 20 {
		canHide(c.tipWindow)
		return
	}
	if c.tipWindow == 0 {
		c.tipWindow = c.makeWindow("tooltip", 0, true)
	}
	if c.tipWindow == 0 {
		return
	}
	c.tipText = hit.text
	dc, _, _ := canGetDC.Call(c.tipWindow)
	maxW := min(int32(350), room.width()-16)
	tw := min(maxW, max(int32(32), canMeasureWidth(dc, hit.text, 11, 400)))
	th := min(room.height()-8, max(int32(18), canMeasure(dc, hit.text, max(int32(16), tw), 11)))
	canReleaseDC.Call(c.tipWindow, dc)
	w, h := min(room.width(), tw+16), min(room.height(), th+8)
	rightRoom := room.R - p.X - 12
	if rightRoom < w {
		c.tipLeft = true
	} else if rightRoom >= w+24 {
		c.tipLeft = false
	}
	bottomRoom := room.B - p.Y - 12
	if bottomRoom < h {
		c.tipAbove = true
	} else if bottomRoom >= h+24 {
		c.tipAbove = false
	}
	x := p.X + 12
	if c.tipLeft {
		x = p.X - w - 12
	}
	y := p.Y + 12
	if c.tipAbove {
		y = p.Y - h - 12
	}
	rect := canInside(canRect{x, y, x + w, y + h}, room)
	canFrame(c.tipWindow, rect)
	canLayered.Call(c.tipWindow, canKeyColor, 255, 3)
	canInvalidate.Call(c.tipWindow, 0, 0)
}

// canMSLL matches Win32 MSLLHOOKSTRUCT on amd64 (Go pads dwExtraInfo to 8B alignment).
type canMSLL struct {
	pt        canPoint
	mouseData uint32
	flags     uint32
	time      uint32
	extraInfo uintptr
}

var canSetHook = canUser.NewProc("SetWindowsHookExW")
var canUnhook = canUser.NewProc("UnhookWindowsHookEx")
var canNextHook = canUser.NewProc("CallNextHookEx")
var canHookTargets = map[*canvas]bool{}
var canMouseHook uintptr
var canMouseCallback = syscall.NewCallback(func(code int32, message uintptr, data uintptr) uintptr {
	if code >= 0 && data != 0 && (message == 0x20A || message == 0x20E || message == 0x207) {
		ev := (*canMSLL)(unsafe.Pointer(data))
		// Exclude our own injected wheel events by identity (dwExtraInfo tag), not by
		// a time window that could swallow a real user wheel right after injection.
		if ev.extraInfo == 0 || ev.extraInfo != vfOwnInputTagForProcess {
			p := ev.pt
			for c := range canHookTargets {
				if c.aligned && c.rect.contains(p) && c.isHostForeground() {
					c.viewChanged = true
					c.userWheelNotOwn = true
				}
			}
		}
	}
	result, _, _ := canNextHook.Call(canMouseHook, uintptr(code), message, data)
	return result
})

func canMonitor(c *canvas) {
	canHookTargets[c] = true
	if canMouseHook == 0 {
		instance, _, _ := canGetModule.Call(0)
		canMouseHook, _, _ = canSetHook.Call(14, canMouseCallback, instance, 0)
	}
}
func canStopMonitor(c *canvas) {
	delete(canHookTargets, c)
	if len(canHookTargets) == 0 && canMouseHook != 0 {
		canUnhook.Call(canMouseHook)
		canMouseHook = 0
	}
}
