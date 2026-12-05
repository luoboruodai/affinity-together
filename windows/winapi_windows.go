// Win32 window and drawing primitives used by the collaboration panel.
package main

import (
	"math"
	"strings"
	"syscall"
	"unsafe"
)

var ui32 = syscall.NewLazyDLL("user32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var createWnd = ui32.NewProc("CreateWindowExW")
var sendWnd = ui32.NewProc("SendMessageW")
var postWnd = ui32.NewProc("PostMessageW")
var drawTextW = ui32.NewProc("DrawTextW")
var selectGDI = gdi.NewProc("SelectObject")
var fillRect = ui32.NewProc("FillRect")
var brushes = map[uint32]uintptr{}
var panelFont, panelBoldFont, smallFont, smallBoldFont, microFont, headingFont, titleFont uintptr
var appInstance uintptr
var unitScale int32 = 96

type uiPoint struct{ X, Y int32 }
type uiRect struct{ L, T, R, B int32 }
type uiMsg struct {
	Wnd     uintptr
	ID      uint32
	W, L    uintptr
	Time    uint32
	Pt      uiPoint
	Private uint32
}
type uiClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}
type uiDraw struct {
	Type, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Box                           uiRect
	Data                          uintptr
}
type uiMeasure struct {
	Type, ID, Item, Width, Height uint32
	Data                          uintptr
}

func ptr(s string) *uint16      { p, _ := syscall.UTF16PtrFromString(s); return p }
func addr[T any](p *T) uintptr  { return uintptr(unsafe.Pointer(p)) }
func signed(v int32) uintptr    { return uintptr(v) }
func dpi(v int32) int32         { return (v*unitScale + 48) / 96 }
func rgb(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

var bg = rgb(29, 31, 33)
var fieldBg = rgb(44, 47, 49)
var inputBg = rgb(36, 41, 43)
var fieldEdge = rgb(40, 40, 42)
var dividerBg = rgb(52, 55, 57)
var cardBorder = rgb(70, 73, 76)
var chipBg = rgb(51, 53, 55)
var chipMineBg = rgb(42, 54, 52)
var ink = rgb(239, 240, 239)
var muted = rgb(176, 181, 181)
var accent = rgb(133, 212, 186)

func drawWaitArc(dc uintptr, x, y int32, angle float64, color uint32) {
	radius := dpi(6)
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, uintptr(dpi(2)), uintptr(color))
	old, _, _ := selectGDI.Call(dc, pen)
	defer func() {
		selectGDI.Call(dc, old)
		gdi.NewProc("DeleteObject").Call(pen)
	}()
	point := func(a float64) (int32, int32) {
		return x + int32(math.Round(float64(radius)*math.Cos(a))), y + int32(math.Round(float64(radius)*math.Sin(a)))
	}
	startX, startY := point(angle)
	endX, endY := point(angle + math.Pi/2)
	gdi.NewProc("Arc").Call(dc, signed(x-radius), signed(y-radius), signed(x+radius+1), signed(y+radius+1),
		signed(startX), signed(startY), signed(endX), signed(endY))
}

func brush(c uint32) uintptr {
	if v := brushes[c]; v != 0 {
		return v
	}
	v, _, _ := gdi.NewProc("CreateSolidBrush").Call(uintptr(c))
	brushes[c] = v
	return v
}
func fill(dc uintptr, r uiRect, c uint32) { fillRect.Call(dc, addr(&r), brush(c)) }
func rounded(dc uintptr, r uiRect, c uint32, radius int32) {
	old, _, _ := selectGDI.Call(dc, brush(c))
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, 1, uintptr(c))
	op, _, _ := selectGDI.Call(dc, pen)
	gdi.NewProc("RoundRect").Call(dc, signed(r.L), signed(r.T), signed(r.R), signed(r.B), signed(radius*2), signed(radius*2))
	selectGDI.Call(dc, op)
	selectGDI.Call(dc, old)
	gdi.NewProc("DeleteObject").Call(pen)
}
func roundedBorder(dc uintptr, r uiRect, fillColor, borderColor uint32, radius, borderWidth int32) {
	old, _, _ := selectGDI.Call(dc, brush(fillColor))
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), borderWidth)), uintptr(borderColor))
	op, _, _ := selectGDI.Call(dc, pen)
	gdi.NewProc("RoundRect").Call(dc, signed(r.L), signed(r.T), signed(r.R), signed(r.B), signed(radius*2), signed(radius*2))
	selectGDI.Call(dc, op)
	selectGDI.Call(dc, old)
	gdi.NewProc("DeleteObject").Call(pen)
}
func drawCircle(dc uintptr, x, y, side int32, fillColor, ringColor uint32, ringWidth int32) {
	if ringWidth > 0 {
		pen, _, _ := gdi.NewProc("CreatePen").Call(0, 1, uintptr(ringColor))
		op, _, _ := selectGDI.Call(dc, pen)
		ob, _, _ := selectGDI.Call(dc, brush(ringColor))
		gdi.NewProc("Ellipse").Call(dc, signed(x-ringWidth), signed(y-ringWidth), signed(x+side+ringWidth), signed(y+side+ringWidth))
		selectGDI.Call(dc, ob)
		selectGDI.Call(dc, op)
		gdi.NewProc("DeleteObject").Call(pen)
	}
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, 1, uintptr(fillColor))
	op, _, _ := selectGDI.Call(dc, pen)
	ob, _, _ := selectGDI.Call(dc, brush(fillColor))
	gdi.NewProc("Ellipse").Call(dc, signed(x), signed(y), signed(x+side), signed(y+side))
	selectGDI.Call(dc, ob)
	selectGDI.Call(dc, op)
	gdi.NewProc("DeleteObject").Call(pen)
}
func drawAvatar(dc uintptr, p map[string]any, x, y, side int32, ringColor uint32, ringWidth int32) {
	color := uint32(canColor(canString(p, "color")))
	drawCircle(dc, x, y, side, color, ringColor, ringWidth)
	name := []rune(canString(p, "name"))
	initial := "?"
	if len(name) > 0 {
		initial = strings.ToUpper(string(name[0]))
	}
	r := uiRect{x, y, x + side, y + side}
	font := smallBoldFont
	if side >= dpi(24) {
		font = panelBoldFont
	}
	if font == 0 {
		font = panelFont
	}
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	gdi.NewProc("IntersectClipRect").Call(dc, signed(r.L), signed(r.T), signed(r.R), signed(r.B))
	label(dc, initial, &r, font, rgb(255, 255, 255), 0x25)
	gdi.NewProc("RestoreDC").Call(dc, saved)
}
func drawScopeIcon(dc uintptr, cx, cy int32, color uint32) {
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), dpi(1))), uintptr(color))
	op, _, _ := selectGDI.Call(dc, pen)
	hollow, _, _ := gdi.NewProc("GetStockObject").Call(5)
	ob, _, _ := selectGDI.Call(dc, hollow)
	rad := dpi(5)
	gdi.NewProc("Ellipse").Call(dc, signed(cx-rad), signed(cy-rad), signed(cx+rad+1), signed(cy+rad+1))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx), signed(cy-rad-dpi(2)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx), signed(cy-rad+dpi(2)))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx), signed(cy+rad-dpi(1)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx), signed(cy+rad+dpi(3)))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx-rad-dpi(2)), signed(cy), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx-rad+dpi(2)), signed(cy))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx+rad-dpi(1)), signed(cy), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx+rad+dpi(3)), signed(cy))
	selectGDI.Call(dc, ob)
	selectGDI.Call(dc, op)
	gdi.NewProc("DeleteObject").Call(pen)
}
func drawLayersIcon(dc uintptr, cx, cy int32, color uint32) {
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), dpi(1))), uintptr(color))
	op, _, _ := selectGDI.Call(dc, pen)
	w, h := dpi(6), dpi(3)
	// Top diamond
	gdi.NewProc("MoveToEx").Call(dc, signed(cx), signed(cy-h-dpi(2)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx+w), signed(cy-dpi(2)))
	gdi.NewProc("LineTo").Call(dc, signed(cx), signed(cy+h-dpi(2)))
	gdi.NewProc("LineTo").Call(dc, signed(cx-w), signed(cy-dpi(2)))
	gdi.NewProc("LineTo").Call(dc, signed(cx), signed(cy-h-dpi(2)))
	// Lower chevron
	gdi.NewProc("MoveToEx").Call(dc, signed(cx-w), signed(cy+dpi(2)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx), signed(cy+h+dpi(2)))
	gdi.NewProc("LineTo").Call(dc, signed(cx+w), signed(cy+dpi(2)))
	selectGDI.Call(dc, op)
	gdi.NewProc("DeleteObject").Call(pen)
}
func drawSmileIcon(dc uintptr, cx, cy int32, color uint32) {
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), dpi(1))), uintptr(color))
	op, _, _ := selectGDI.Call(dc, pen)
	hollow, _, _ := gdi.NewProc("GetStockObject").Call(5)
	ob, _, _ := selectGDI.Call(dc, hollow)
	rad := dpi(6)
	gdi.NewProc("Ellipse").Call(dc, signed(cx-rad), signed(cy-rad), signed(cx+rad+1), signed(cy+rad+1))
	// Eyes
	fill(dc, uiRect{cx - dpi(3), cy - dpi(2), cx - dpi(1), cy}, color)
	fill(dc, uiRect{cx + dpi(2), cy - dpi(2), cx + dpi(4), cy}, color)
	// Smile arc
	gdi.NewProc("Arc").Call(dc, signed(cx-dpi(3)), signed(cy-dpi(2)), signed(cx+dpi(4)), signed(cy+dpi(4)),
		signed(cx-dpi(3)), signed(cy+dpi(1)), signed(cx+dpi(3)), signed(cy+dpi(1)))
	selectGDI.Call(dc, ob)
	selectGDI.Call(dc, op)
	gdi.NewProc("DeleteObject").Call(pen)
}
func drawWarnIcon(dc uintptr, cx, cy int32, color uint32) {
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), dpi(1))), uintptr(color))
	op, _, _ := selectGDI.Call(dc, pen)
	hollow, _, _ := gdi.NewProc("GetStockObject").Call(5)
	ob, _, _ := selectGDI.Call(dc, hollow)
	rad := dpi(5)
	gdi.NewProc("Ellipse").Call(dc, signed(cx-rad), signed(cy-rad), signed(cx+rad+1), signed(cy+rad+1))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx), signed(cy-dpi(3)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx), signed(cy+dpi(1)))
	fill(dc, uiRect{cx, cy + dpi(2), cx + dpi(1), cy + dpi(3)}, color)
	selectGDI.Call(dc, ob)
	selectGDI.Call(dc, op)
	gdi.NewProc("DeleteObject").Call(pen)
}
func label(dc uintptr, text string, r *uiRect, font uintptr, color uint32, flags uint32) int32 {
	old, _, _ := selectGDI.Call(dc, font)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	gdi.NewProc("SetTextColor").Call(dc, uintptr(color))
	h, _, _ := drawTextW.Call(dc, addr(ptr(text)), ^uintptr(0), addr(r), uintptr(flags|0x800))
	selectGDI.Call(dc, old)
	return int32(h)
}
func makeFont(h, weight int32) uintptr {
	v, _, _ := gdi.NewProc("CreateFontW").Call(signed(-dpi(h)), 0, 0, 0, signed(weight), 0, 0, 0, 1, 0, 0, 5, 0, addr(ptr("Microsoft YaHei UI")))
	return v
}
func send(h uintptr, id uint32, w, l uintptr) uintptr {
	v, _, _ := sendWnd.Call(h, uintptr(id), w, l)
	return v
}
func setText(h uintptr, t string) { ui32.NewProc("SetWindowTextW").Call(h, addr(ptr(t))) }
func getText(h uintptr) string {
	n, _, _ := ui32.NewProc("GetWindowTextLengthW").Call(h)
	b := make([]uint16, n+1)
	ui32.NewProc("GetWindowTextW").Call(h, addr(&b[0]), uintptr(len(b)))
	return syscall.UTF16ToString(b)
}
func client(h uintptr) uiRect {
	var r uiRect
	ui32.NewProc("GetClientRect").Call(h, addr(&r))
	return r
}
func move(h uintptr, x, y, w, hg int32) {
	if w < 1 {
		w = 1
	}
	if hg < 1 {
		hg = 1
	}
	ui32.NewProc("MoveWindow").Call(h, signed(x), signed(y), signed(w), signed(hg), 1)
}
func show(h uintptr, on bool) {
	n := uintptr(0)
	if on {
		n = 5
	}
	ui32.NewProc("ShowWindow").Call(h, n)
}
func invalidate(h uintptr) { ui32.NewProc("InvalidateRect").Call(h, 0, 0) }
func enabled(h uintptr, on bool) {
	n := uintptr(0)
	if on {
		n = 1
	}
	ui32.NewProc("EnableWindow").Call(h, n)
}
func stripNul(text string) string {
	r := []rune(text)
	for i, c := range r {
		if c == 0 {
			r[i] = '�'
		}
	}
	return string(r)
}
func clipboard(owner uintptr, s string) bool {
	if s == "" {
		return false
	}
	u, _ := syscall.UTF16FromString(s)
	h, _, _ := kernel.NewProc("GlobalAlloc").Call(2, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	free := true
	defer func() {
		if free {
			kernel.NewProc("GlobalFree").Call(h)
		}
	}()
	p, _, _ := kernel.NewProc("GlobalLock").Call(h)
	if p == 0 {
		return false
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
	kernel.NewProc("GlobalUnlock").Call(h)
	v, _, _ := ui32.NewProc("OpenClipboard").Call(owner)
	if v == 0 {
		return false
	}
	defer ui32.NewProc("CloseClipboard").Call()
	ui32.NewProc("EmptyClipboard").Call()
	v, _, _ = ui32.NewProc("SetClipboardData").Call(13, h)
	free = v == 0
	return !free
}
