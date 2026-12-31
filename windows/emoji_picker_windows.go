package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Native emoji picker popup aligned with EmojiPicker.swift (surface background,
// raised search/preview fields, recent + category sections, quick reaction bar in
// react mode only, 8-column 28pt cells, sage selection + deep accent focus ring).
// GDI lifecycle: shared brushes from brush() and stock objects are never destroyed.

const (
	emojiPickerCols        = 8
	emojiPickerVisibleRows = 6 // legacy pure scroll tests; viewport height is Mac gridMaxHeight
	emojiSearchControlID   = 3001
	emojiScrollTimerID     = 2

	wmKeyDown      = 0x100
	wmChar         = 0x102
	wmCommand      = 0x111
	wmTimer        = 0x113
	wmPaint        = 0xf
	wmEraseBkGnd   = 0x14
	wmClose        = 0x10
	wmDestroy      = 2
	wmNcDestroy    = 0x82
	wmLButtonDown  = 0x201
	wmMouseMove    = 0x200
	wmMouseWheel   = 0x20a
	wmActivate     = 0x6
	wmCtlColorEdit = 0x133
	wmSetFocus     = 0x7
	wmKillFocus    = 0x8
	wmImeKeyDown   = 0x010d

	gwlpWndProc    = -4
	wsPopup        = 0x80000000
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	esAutoHScroll  = 0x80
	wsExToolWindow = 0x80
	csDropShadow   = 0x00020000
	enChange       = 0x300
	srcCopy        = 0x00CC0020
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
)

var (
	procCallWindowProcW   = ui32.NewProc("CallWindowProcW")
	procSetWindowLongPtrW = ui32.NewProc("SetWindowLongPtrW")
	procBeginPaint        = ui32.NewProc("BeginPaint")
	procEndPaint          = ui32.NewProc("EndPaint")
)

type pickerPaintStruct struct {
	DC              uintptr
	Erase           int32
	Box             uiRect
	Restore, Update int32
	Reserved        [32]byte
}

type monitorInfoWin struct {
	Size    uint32
	Monitor uiRect
	Work    uiRect
	Flags   uint32
}

type emojiPickerWindow struct {
	hwnd            uintptr
	search          uintptr
	origEdit        uintptr
	owner           *panel
	mode            string
	targetID        int
	cats            []emojiCategory
	catIndex        int
	query           string
	items           []emojiEntry
	selected        int
	hover           int
	scroll          int
	emojiFont       uintptr
	uiFont          uintptr
	boldFont        uintptr
	closed          bool
	deactivateClose bool

	// Mac-parity picker state.
	sections        []emojiCategory
	layout          emojiListLayout
	recent          []string
	activeTab       string
	scrollY         int32
	widthLogical    int32
	maxGridLogical  int32
	gridFocus       bool
	reduceMotion    bool
	quickHover      int
	anchorBox       uiRect
	workArea        uiRect
	preferAbove     bool
	tabEmojiFont    uintptr
	headerFont      uintptr
	scrollAnimFrom  int32
	scrollAnimTo    int32
	scrollAnimStart int64
	scrollAnimating bool
}

var (
	activeEmojiPicker          *emojiPickerWindow
	emojiPickerClassRegistered bool
	emojiSearchCallback        uintptr
	emojiPickerCallback        uintptr
)

func makePickerFont(heightPx, weight int32, family string) uintptr {
	f, _, _ := gdi.NewProc("CreateFontW").Call(
		signed(-heightPx), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, addr(ptr(family)),
	)
	return f
}

func emojiPickerWindowSize() (int32, int32) { return dpi(300), dpi(340) }

func toUIRectFromEmoji(r emojiRect) uiRect { return uiRect{r.L, r.T, r.R, r.B} }

func pointFromLParam(l uintptr) (int32, int32) {
	x, y := int32(l&0xffff), int32(l>>16&0xffff)
	if x > 32767 {
		x -= 65536
	}
	if y > 32767 {
		y -= 65536
	}
	return x, y
}

func unscalePickerLogical(v int32) int32 {
	if unitScale <= 0 {
		return v
	}
	return int32((int64(v)*96 + int64(unitScale)/2) / int64(unitScale))
}

func (ep *emojiPickerWindow) pickerWidthLogical() int32 {
	if ep.widthLogical > 0 {
		return ep.widthLogical
	}
	return 300
}

func (ep *emojiPickerWindow) pickerMaxGridLogical() int32 {
	if ep.maxGridLogical > 0 {
		return ep.maxGridLogical
	}
	return 200
}

func (ep *emojiPickerWindow) currentChrome() emojiChrome {
	maxGrid := ep.pickerMaxGridLogical()
	// Keep viewport inside work area when work area is known and short (min 112).
	workH := ep.workArea.B - ep.workArea.T
	if workH > 0 {
		maxVP := workH - 2*dpi(8) - ep.estimatedNonViewportH()
		if maxGridLogical := max(int32(112), unscalePickerLogical(maxVP)); maxVP < dpi(maxGrid) && maxGridLogical < maxGrid {
			maxGrid = maxGridLogical
		}
	}
	vpH := emojiPickerViewportH(ep.layout.TotalH, maxGrid, dpi)
	return computeEmojiPickerChrome(ep.mode, ep.pickerWidthLogical(), vpH, len(ep.items) > 0, ep.query != "", dpi)
}

func (ep *emojiPickerWindow) estimatedNonViewportH() int32 {
	// Measure chrome with a zero viewport to get exact non-viewport chrome height.
	c0 := computeEmojiPickerChrome(ep.mode, ep.pickerWidthLogical(), 0, len(ep.items) > 0, ep.query != "", dpi)
	return c0.WindowH - (c0.Viewport.B - c0.Viewport.T)
}

func (ep *emojiPickerWindow) searchBoxRect() uiRect {
	return toUIRectFromEmoji(ep.currentChrome().Search)
}
func (ep *emojiPickerWindow) quickBarRect() uiRect {
	return toUIRectFromEmoji(ep.currentChrome().Quick)
}
func (ep *emojiPickerWindow) gridRect() uiRect { return toUIRectFromEmoji(ep.currentChrome().Viewport) }
func (ep *emojiPickerWindow) previewRect() uiRect {
	return toUIRectFromEmoji(ep.currentChrome().Preview)
}
func (ep *emojiPickerWindow) tabBarRect() uiRect {
	return toUIRectFromEmoji(ep.currentChrome().CategoryBar)
}

func (ep *emojiPickerWindow) viewportH() int32 {
	ch := ep.currentChrome()
	return ch.Viewport.B - ch.Viewport.T
}

func (ep *emojiPickerWindow) redraw() {
	if ep.hwnd != 0 {
		invalidate(ep.hwnd)
	}
}

func (ep *emojiPickerWindow) rebuildModel(resetSelection bool) {
	ep.sections = emojiPickerSections(ep.cats, ep.query, ep.recent)
	vpW := max(dpi(80), dpi(ep.pickerWidthLogical())-2*dpi(10))
	ep.layout = buildEmojiListLayout(ep.sections, ep.query, vpW, dpi)
	ep.items = ep.layout.Items
	if resetSelection || ep.selected < 0 || ep.selected >= len(ep.items) {
		if len(ep.items) == 0 {
			ep.selected, ep.hover = -1, -1
		} else {
			ep.selected, ep.hover = 0, 0
		}
	} else if ep.hover >= len(ep.items) {
		ep.hover = ep.selected
	}
	ep.catIndex = emojiCategoryIndexByID(ep.cats, ep.activeTab)
	ep.scrollY = clampEmojiListScrollY(ep.scrollY, ep.layout.TotalH, ep.viewportH())
}

func (ep *emojiPickerWindow) refilter() {
	ep.activeTab, ep.catIndex = emojiPickerActiveTabForQuery(ep.query, ep.cats)
	ep.scrollY = 0
	ep.scroll = 0
	ep.stopScrollAnim()
	ep.rebuildModel(true)
	ep.resizeWindowToFit()
	ep.redraw()
}

func (ep *emojiPickerWindow) resizeWindowToFit() {
	ch := ep.currentChrome()
	if ep.hwnd != 0 {
		w := ep.workArea
		workW, workH := w.R-w.L, w.B-w.T
		if workW <= 0 {
			workW = 1920
		}
		if workH <= 0 {
			workH = 1040
		}
		cur := client(ep.hwnd)
		if cur.R-cur.L != ch.WindowW || cur.B-cur.T != ch.WindowH {
			x, y := emojiPickerAnchoredPlacement(
				ep.anchorBox.L, ep.anchorBox.T, ep.anchorBox.R, ep.anchorBox.B,
				ch.WindowW, ch.WindowH, ep.workArea.L, ep.workArea.T, workW, workH, ep.preferAbove,
			)
			ui32.NewProc("SetWindowPos").Call(ep.hwnd, 0, signed(x), signed(y), signed(ch.WindowW), signed(ch.WindowH), swpNoZOrder|swpNoActivate)
		}
	}
	if ep.search != 0 {
		se := ch.SearchEdit
		ui32.NewProc("SetWindowPos").Call(ep.search, 0, signed(se.L), signed(se.T), signed(max(int32(8), se.R-se.L)), signed(max(int32(8), se.B-se.T)), swpNoZOrder|swpNoActivate)
	}
}

func (ep *emojiPickerWindow) syncScroll() {
	if len(ep.items) == 0 {
		ep.scroll, ep.scrollY = 0, 0
		return
	}
	if ep.selected >= len(ep.items) {
		ep.selected = len(ep.items) - 1
	}
	if len(ep.layout.Rows) > 0 {
		vpH := ep.viewportH()
		ep.scrollY = ensureEmojiListSelectionVisible(ep.layout, ep.selected, vpH, ep.scrollY)
		pitch := max(dpi(30), 1)
		ep.scroll = int(ep.scrollY / pitch)
		return
	}
	// Fallback for synthetic structs without section layout (native subclass tests).
	ep.scroll = clampEmojiScroll(ep.scroll, ep.selected, emojiPickerVisibleRows, emojiPickerCols, len(ep.items))
}

func (ep *emojiPickerWindow) handleKey(vk int) bool {
	switch vk {
	case emojiVKLeft, emojiVKUp, emojiVKRight, emojiVKDown, emojiVKHome, emojiVKEnd, emojiVKPrior, emojiVKNext:
		if len(ep.items) == 0 {
			return true
		}
		// Mac search field Down arrow transfers focus to the grid (lines 249-254).
		if vk == emojiVKDown && ep.search != 0 && !ep.gridFocus {
			f, _, _ := ui32.NewProc("GetFocus").Call()
			if f == ep.search {
				ep.gridFocus = true
				if ep.hwnd != 0 {
					ui32.NewProc("SetFocus").Call(ep.hwnd)
				}
				ep.selected = min(max(ep.selected, 0), len(ep.items)-1)
				ep.syncScroll()
				ep.redraw()
				return true
			}
		}
		visibleRows := max(1, int(ep.viewportH()/max(dpi(30), 1)))
		ep.selected = emojiMoveIndexKey(ep.selected, len(ep.items), emojiPickerCols, visibleRows, vk)
		ep.hover = ep.selected // Mac moveHighlight updates hovered = flatItems[highlighted] (line 315).
		ep.gridFocus = true
		ep.syncScroll()
		ep.redraw()
		return true
	case emojiVKTab:
		ep.gridFocus = !ep.gridFocus
		if ep.gridFocus {
			if ep.hwnd != 0 {
				ui32.NewProc("SetFocus").Call(ep.hwnd)
			}
		} else if ep.search != 0 {
			ui32.NewProc("SetFocus").Call(ep.search)
		}
		ep.redraw()
		return true
	case emojiVKReturn:
		ep.choose()
		return true
	case emojiVKEsc:
		ep.close(true)
		return true
	}
	return false
}

func (ep *emojiPickerWindow) choose() {
	if ep.closed || ep.selected < 0 || ep.selected >= len(ep.items) {
		return
	}
	ep.pickText(ep.items[ep.selected].Emoji)
}

func (ep *emojiPickerWindow) pickText(text string) {
	route := routeEmojiPick(ep.mode, text, ep.targetID)
	if route.Action == "" {
		return
	}
	owner := ep.owner
	if owner == nil {
		return
	}
	// Record recent for both insert & react picks (Mac choose() line 326), only
	// after the route validated its target (invalid react targets touch nothing).
	ep.recent = recordRecentEmoji(ep.recent, text)
	saveRecentEmojiFile(ep.recent)
	ep.close(false)
	if route.Action == "reaction" {
		owner.sendReaction(route.Emoji, route.Target)
		return
	}
	owner.insertIntoDraft(route.Emoji)
}

func (ep *emojiPickerWindow) clearSearch() {
	ep.query = ""
	if ep.search != 0 {
		setText(ep.search, "")
		ui32.NewProc("SetFocus").Call(ep.search)
	}
	ep.gridFocus = false
	ep.refilter()
}

func (ep *emojiPickerWindow) selectCategoryTab(tab int) {
	if tab < 0 || tab >= len(ep.cats) {
		return
	}
	hadQuery := strings.TrimSpace(ep.query) != ""
	if ep.query != "" || (ep.search != 0 && getText(ep.search) != "") {
		ep.query = ""
		if ep.search != 0 {
			setText(ep.search, "")
		}
	}
	ep.activeTab = ep.cats[tab].ID
	ep.catIndex = tab
	ep.rebuildModel(hadQuery)
	ep.resizeWindowToFit()
	if target, ok := emojiScrollYForSection(ep.layout, ep.activeTab, ep.viewportH()); ok {
		ep.animateScrollTo(target)
	}
	ep.redraw()
}

func (ep *emojiPickerWindow) stopScrollAnim() {
	if ep.hwnd != 0 {
		ui32.NewProc("KillTimer").Call(ep.hwnd, emojiScrollTimerID)
	}
	ep.scrollAnimating = false
}

func (ep *emojiPickerWindow) animateScrollTo(target int32) {
	target = clampEmojiListScrollY(target, ep.layout.TotalH, ep.viewportH())
	from := ep.scrollY
	duration := emojiTabScrollDurationMs(ep.reduceMotion)
	if duration <= 0 || from == target {
		ep.stopScrollAnim()
		ep.scrollY = target
		return
	}
	ep.scrollAnimFrom, ep.scrollAnimTo = from, target
	ep.scrollAnimStart = pickerTickNow()
	ep.scrollAnimating = true
	if ep.hwnd != 0 {
		ui32.NewProc("SetTimer").Call(ep.hwnd, emojiScrollTimerID, 16, 0)
	}
}

func (ep *emojiPickerWindow) tickScrollAnim() {
	if !ep.scrollAnimating {
		return
	}
	elapsed := pickerTickNow() - ep.scrollAnimStart
	pos, done := emojiScrollAnimFrame(ep.scrollAnimFrom, ep.scrollAnimTo, elapsed, emojiTabScrollDurationMs(ep.reduceMotion), ep.reduceMotion)
	ep.scrollY = pos
	if done {
		ep.stopScrollAnim()
	}
	ep.redraw()
}

func (ep *emojiPickerWindow) close(restoreFocus bool) {
	if ep.closed {
		return
	}
	ep.closed = true
	owner := ep.owner
	hwnd := ep.hwnd
	if hwnd != 0 {
		ui32.NewProc("KillTimer").Call(hwnd, emojiScrollTimerID)
		ui32.NewProc("DestroyWindow").Call(hwnd)
	}
	if restoreFocus && owner != nil && !owner.closed {
		focusTarget := owner.controls[draftID]
		if normalizeEmojiPickerMode(ep.mode) == "react" {
			focusTarget = owner.controls[listID]
		}
		if focusTarget != 0 {
			ui32.NewProc("SetFocus").Call(focusTarget)
		}
	}
}

func (ep *emojiPickerWindow) destroyFonts() {
	for _, f := range []*uintptr{&ep.emojiFont, &ep.tabEmojiFont, &ep.headerFont} {
		if *f != 0 {
			gdi.NewProc("DeleteObject").Call(*f)
			*f = 0
		}
	}
}

func (ep *emojiPickerWindow) cleanup() {
	// Fallback if child WM_NCDESTROY did not already restore the subclass.
	if ep.search != 0 && ep.origEdit != 0 {
		if v, _, _ := ui32.NewProc("IsWindow").Call(ep.search); v != 0 {
			procSetWindowLongPtrW.Call(ep.search, signed(gwlpWndProc), ep.origEdit)
		}
		ep.origEdit = 0
	}
	ep.search = 0
	ep.stopScrollAnim()
	ep.destroyFonts()
	if activeEmojiPicker == ep {
		activeEmojiPicker = nil
	}
}

func (ep *emojiPickerWindow) headerFontOr() uintptr {
	if ep.headerFont != 0 {
		return ep.headerFont
	}
	if smallBoldFont != 0 {
		return smallBoldFont
	}
	return panelBoldFont
}

func (ep *emojiPickerWindow) smallFontOr() uintptr {
	if smallFont != 0 {
		return smallFont
	}
	if ep.uiFont != 0 {
		return ep.uiFont
	}
	return panelFont
}

func (ep *emojiPickerWindow) paint() {
	hwnd := ep.hwnd
	var ps pickerPaintStruct
	dc, _, _ := procBeginPaint.Call(hwnd, addr(&ps))
	defer procEndPaint.Call(hwnd, addr(&ps))
	c := client(hwnd)
	w, h := c.R, c.B
	if w <= 0 || h <= 0 {
		return
	}
	memDC, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, signed(w), signed(h))
	oldBmp, _, _ := selectGDI.Call(memDC, bmp)
	defer func() {
		selectGDI.Call(memDC, oldBmp)
		gdi.NewProc("DeleteObject").Call(bmp)
		gdi.NewProc("DeleteDC").Call(memDC)
	}()

	full := uiRect{0, 0, w, h}
	fill(memDC, full, cSurface)
	roundedBorder(memDC, full, cSurface, cHairline, dpi(12), dpi(1))

	ch := ep.currentChrome()
	focus, _, _ := ui32.NewProc("GetFocus").Call()
	edge := uint32(cHairline)
	bw := max(dpi(1), int32(1))
	if focus == ep.search {
		edge = cAccentText
		bw = max(dpi(1), (dpi(3)+1)/2)
	}
	roundedBorder(memDC, toUIRectFromEmoji(ch.Search), cRaised, edge, dpi(8), bw)

	// Search icon + clear X button.
	drawKubaiOr(memDC, "search", "muted", toUIRectFromEmoji(ch.SearchIcon), func() {
		ir := ch.SearchIcon
		drawScopeIcon(memDC, (ir.L+ir.R)/2, (ir.T+ir.B)/2, cSecondary)
	})
	if ch.HasSearchClear {
		cr := toUIRectFromEmoji(ch.SearchClear)
		iconBox := uiRect{cr.L + (cr.R-cr.L-dpi(12))/2, cr.T + (cr.B-cr.T-dpi(12))/2, 0, 0}
		iconBox.R, iconBox.B = iconBox.L+dpi(12), iconBox.T+dpi(12)
		drawKubaiOr(memDC, "x", "muted", iconBox, func() {
			label(memDC, "×", &cr, ep.smallFontOr(), cSecondary, 0x25)
		})
	}

	// Quick reaction bar: only in react mode, inside raised rounded-10 container.
	if ch.HasQuick {
		rounded(memDC, toUIRectFromEmoji(ch.Quick), cRaised, dpi(10))
		qRects := emojiQuickButtonRects(ch.Quick, len(quickReactionEmojis()), dpi(3), dpi(4))
		for i, qr := range qRects {
			ur := toUIRectFromEmoji(qr)
			if i == ep.quickHover {
				rounded(memDC, ur, cTint, dpi(8))
			}
			label(memDC, quickReactionEmojis()[i], &ur, ep.emojiFont, cInk, 0x25)
		}
	}

	// Scroll viewport with GDI clip so partial rows never paint over divider/bar.
	vp := ch.Viewport
	vpR := toUIRectFromEmoji(vp)
	fill(memDC, vpR, cSurface)
	savedDC, _, _ := gdi.NewProc("SaveDC").Call(memDC)
	gdi.NewProc("IntersectClipRect").Call(memDC, signed(vp.L), signed(vp.T), signed(vp.R), signed(vp.B))
	if len(ep.items) == 0 {
		badge := emojiSearchBadgeRect(vp, dpi)
		badgeR := toUIRectFromEmoji(badge)
		tileFill := blendColorRef(cSurface, cAccentFill, 0.30)
		roundedBorder(memDC, badgeR, tileFill, cHairline, dpi(14), dpi(1))
		iconR := uiRect{badgeR.L + (badgeR.R-badgeR.L-dpi(20))/2, badgeR.T + (badgeR.B-badgeR.T-dpi(20))/2, 0, 0}
		iconR.R, iconR.B = iconR.L+dpi(20), iconR.T+dpi(20)
		drawKubaiOr(memDC, "search", "accent", iconR, func() {
			drawScopeIcon(memDC, (iconR.L+iconR.R)/2, (iconR.T+iconR.B)/2, cAccentText)
		})
		clearR := emojiClearSearchRect(vp, dpi)
		titleR := uiRect{vpR.L + dpi(12), badge.B + dpi(4), vpR.R - dpi(12), clearR.T - dpi(4)}
		label(memDC, emptySearchTitle(ep.query), &titleR, ep.smallFontOr(), cSecondary, 0x25|0x8000)
		pillFill := blendColorRef(cSurface, cAccentFill, 0.38)
		cr := toUIRectFromEmoji(clearR)
		roundedBorder(memDC, cr, pillFill, pillFill, (cr.B-cr.T)/2, dpi(1))
		label(memDC, "清空搜索", &cr, ep.smallFontOr(), cAccentText, 0x25)
	} else {
		for _, hdr := range emojiVisibleHeaders(ep.layout, vp, ep.scrollY) {
			hr := toUIRectFromEmoji(emojiRect{hdr.Rect.L + dpi(4), hdr.Rect.T, hdr.Rect.R, hdr.Rect.B - dpi(2)})
			label(memDC, hdr.Label, &hr, ep.headerFontOr(), cSecondary, 0x24|0x8000)
		}
		for _, vc := range emojiVisibleCells(ep.layout, vp, ep.scrollY) {
			cell := toUIRectFromEmoji(vc.Rect)
			isHover := vc.Index == ep.hover
			isHighlighted := vc.Index == ep.selected && ep.gridFocus
			if isHighlighted {
				// Mac cell: accentFill fill + accentText stroke when grid focused (lines 275-280).
				roundedBorder(memDC, cell, cAccentFill, cAccentText, dpi(6), max(dpi(1), (dpi(3)+1)/2))
			} else if isHover {
				rounded(memDC, cell, cAccentFill, dpi(6))
			}
			label(memDC, ep.items[vc.Index].Emoji, &cell, ep.emojiFont, cInk, 0x25)
		}
	}
	gdi.NewProc("RestoreDC").Call(memDC, uintptr(savedDC))

	if thumb, ok := emojiScrollbarThumb(vp, ep.layout.TotalH, ep.scrollY, dpi); ok {
		rounded(memDC, toUIRectFromEmoji(thumb), blendColorRef(cHairline, cMuted, 0.4), dpi(2))
	}

	fill(memDC, toUIRectFromEmoji(ch.Divider), cHairline)
	tabRects := emojiCategoryTabRects(ch.CategoryBar, len(ep.cats), dpi(2))
	for i, cat := range ep.cats {
		if i >= len(tabRects) {
			break
		}
		tr := toUIRectFromEmoji(tabRects[i])
		active := ep.activeTab == cat.ID
		if active {
			// Prompt: sage selected background with dark foreground (contrast >= 4.5).
			rounded(memDC, tr, cAccentFill, dpi(8))
		}
		iconR := uiRect{tr.L, tr.T + dpi(1), tr.R, tr.B - dpi(4)}
		label(memDC, cat.Icon, &iconR, ep.tabEmojiFont, cInk, 0x25)
		if active {
			cx := (tr.L + tr.R) / 2
			barR := uiRect{cx - dpi(9), tr.B - dpi(5), cx + dpi(9), tr.B - dpi(3)}
			fill(memDC, barR, cAccentText)
		}
	}

	// Preview footer card: field(raised) rounded 8, emoji + Chinese action label.
	pvIdx := emojiPreviewIndex(ep.hover, ep.selected, len(ep.items))
	if hint, show := emojiPickerPreviewHint(ep.mode, ep.items, pvIdx); show && ch.HasPreview {
		pvR := toUIRectFromEmoji(ch.Preview)
		rounded(memDC, pvR, cRaised, dpi(8))
		item := ep.items[pvIdx]
		emojiR := uiRect{pvR.L + dpi(6), pvR.T, pvR.L + dpi(36), pvR.B}
		label(memDC, item.Emoji, &emojiR, ep.emojiFont, cInk, 0x25)
		nameR := uiRect{pvR.L + dpi(38), pvR.T, pvR.R - dpi(8), pvR.B}
		label(memDC, hint, &nameR, ep.smallFontOr(), cSecondary, 0x24|0x8000)
	}

	gdi.NewProc("BitBlt").Call(dc, 0, 0, signed(w), signed(h), memDC, 0, 0, srcCopy)
}

func ensureEmojiPickerClass() {
	if emojiPickerClassRegistered {
		return
	}
	emojiPickerCallback = syscall.NewCallback(emojiPickerWndProc)
	cursor, _, _ := ui32.NewProc("LoadCursorW").Call(0, 32512)
	name := ptr("AffinityTogetherEmojiPicker")
	wc := uiClass{
		Size:       uint32(unsafe.Sizeof(uiClass{})),
		Style:      csDropShadow,
		Proc:       emojiPickerCallback,
		Instance:   appInstance,
		Cursor:     cursor,
		Background: brush(cSurface),
		Name:       name,
	}
	ui32.NewProc("RegisterClassExW").Call(addr(&wc))
	emojiPickerClassRegistered = true
}

var imm32 = syscall.NewLazyDLL("imm32.dll")

func imeComposing(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	imm := imm32.NewProc("ImmGetContext")
	himc, _, _ := imm.Call(hwnd)
	if himc == 0 {
		return false
	}
	defer imm32.NewProc("ImmReleaseContext").Call(hwnd, himc)
	// GCS_COMPSTR (0x0008): non-zero byte length means an active composition string.
	n, _, _ := imm32.NewProc("ImmGetCompositionStringW").Call(himc, 0x8, 0, 0)
	return n != 0 && int32(n) > 0
}

// isEmojiPickerWindow reports whether hwnd is the picker popup or its search EDIT
// (or any window rooted at the picker popup).
func isEmojiPickerWindow(hwnd uintptr) bool {
	ep := activeEmojiPicker
	if ep == nil || ep.hwnd == 0 || hwnd == 0 {
		return false
	}
	if hwnd == ep.hwnd || (ep.search != 0 && hwnd == ep.search) {
		return true
	}
	root, _, _ := ui32.NewProc("GetAncestor").Call(hwnd, 2) // GA_ROOT = 2
	return root != 0 && root == ep.hwnd
}

var (
	lastEmojiDeactivateTick   int64
	lastEmojiDeactivateMode   string
	lastEmojiDeactivateTarget int
)

func pickerTickNow() int64 {
	v, _, _ := kernel.NewProc("GetTickCount64").Call()
	return int64(v)
}

func emojiRecentFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "AffinityTogether", emojiRecentFileName)
}

func loadRecentEmojiFile() []string {
	p := emojiRecentFilePath()
	if p == "" {
		return []string{}
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return []string{}
	}
	return parseRecentEmojiJSON(data)
}

func saveRecentEmojiFile(recent []string) {
	p := emojiRecentFilePath()
	if p == "" {
		return
	}
	data, err := marshalRecentEmojiJSON(recent)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	_ = os.WriteFile(p, data, 0o600)
}

func emojiSearchEditProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	ep := activeEmojiPicker
	if ep != nil && ep.search == h {
		// WM_NCDESTROY must restore the subclass even when ep.closed is already true.
		if msg == wmNcDestroy {
			orig := ep.origEdit
			ep.origEdit = 0
			ep.search = 0
			if orig != 0 {
				procSetWindowLongPtrW.Call(h, signed(gwlpWndProc), orig)
				v, _, _ := procCallWindowProcW.Call(orig, h, uintptr(msg), w, l)
				return v
			}
			v, _, _ := ui32.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
			return v
		}
		if !ep.closed {
			if msg == wmKeyDown {
				// Let IME consume arrows/Enter/Esc while a Chinese composition string is active.
				if !imeComposing(h) {
					if ep.handleKey(int(w)) {
						return 0
					}
				}
			}
			if msg == wmSetFocus {
				ep.gridFocus = false
				ep.redraw()
			} else if msg == wmKillFocus {
				ep.redraw()
			}
		}
		if ep.closed {
			v, _, _ := ui32.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
			return v
		}
		if ep.origEdit != 0 {
			v, _, _ := procCallWindowProcW.Call(ep.origEdit, h, uintptr(msg), w, l)
			return v
		}
	}
	v, _, _ := ui32.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}

func emojiPickerWndProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	ep := activeEmojiPicker
	if ep == nil || ep.hwnd != h {
		v, _, _ := ui32.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	switch msg {
	case wmEraseBkGnd:
		return 1
	case wmPaint:
		ep.paint()
		return 0
	case wmCtlColorEdit:
		// Mac search field background is PanelPalette.raised (field token).
		gdi.NewProc("SetBkColor").Call(w, uintptr(cRaised))
		gdi.NewProc("SetTextColor").Call(w, uintptr(cInk))
		return brush(cRaised)
	case wmCommand:
		id, code := int(w&0xffff), int(w>>16&0xffff)
		if id == emojiSearchControlID && code == enChange {
			q := getText(ep.search)
			if q != ep.query {
				ep.query = q
				ep.refilter()
			}
			return 0
		}
	case wmKeyDown:
		if !imeComposing(h) && emojiKeyAllowed(imeComposing(h), int(w)) {
			if ep.handleKey(int(w)) {
				return 0
			}
		}
	case wmTimer:
		if w == emojiScrollTimerID {
			ep.tickScrollAnim()
			return 0
		}
	case wmLButtonDown:
		x, y := pointFromLParam(l)
		ch := ep.currentChrome()
		if ch.HasQuick {
			qRects := emojiQuickButtonRects(ch.Quick, len(quickReactionEmojis()), dpi(3), dpi(4))
			if quickIdx := emojiQuickButtonAt(x, y, qRects); quickIdx >= 0 {
				ep.pickText(quickReactionEmojis()[quickIdx])
				return 0
			}
		}
		if ch.HasSearchClear && emojiRectContains(x, y, ch.SearchClear) {
			ep.clearSearch()
			return 0
		}
		if len(ep.items) == 0 {
			cr := emojiClearSearchRect(ch.Viewport, dpi)
			if ep.query != "" && emojiRectContains(x, y, cr) {
				ep.clearSearch()
				return 0
			}
		} else if idx := emojiHitCellAt(ep.layout, ch.Viewport, ep.scrollY, x, y); idx >= 0 {
			ep.selected = idx
			ep.hover = idx
			ep.choose()
			return 0
		}
		tabRects := emojiCategoryTabRects(ch.CategoryBar, len(ep.cats), dpi(2))
		if tab := emojiCategoryTabAt(x, y, tabRects); tab >= 0 {
			ep.selectCategoryTab(tab)
			return 0
		}
		if emojiRectContains(x, y, ch.Search) {
			if ep.search != 0 {
				ui32.NewProc("SetFocus").Call(ep.search)
			}
			ep.gridFocus = false
			ep.redraw()
			return 0
		}
	case wmMouseMove:
		x, y := pointFromLParam(l)
		ch := ep.currentChrome()
		quickHover := -1
		if ch.HasQuick {
			qRects := emojiQuickButtonRects(ch.Quick, len(quickReactionEmojis()), dpi(3), dpi(4))
			quickHover = emojiQuickButtonAt(x, y, qRects)
		}
		idx := -1
		if len(ep.items) > 0 {
			idx = emojiHitCellAt(ep.layout, ch.Viewport, ep.scrollY, x, y)
		}
		if quickHover != ep.quickHover || (idx >= 0 && idx != ep.hover) {
			ep.quickHover = quickHover
			if idx >= 0 {
				// Mac cell onHover sets hovered = item and highlighted = index (line 285-286).
				ep.hover = idx
				ep.selected = idx
			}
			ep.redraw()
		}
	case wmMouseWheel:
		ep.stopScrollAnim()
		delta := int(int16(w >> 16 & 0xffff))
		ns := ep.scrollY
		step := max(dpi(30), 1)
		if delta < 0 {
			ns += step
		} else if delta > 0 {
			ns -= step
		}
		ep.scrollY = clampEmojiListScrollY(ns, ep.layout.TotalH, ep.viewportH())
		ep.redraw()
		return 0
	case wmActivate:
		// Deactivating to any other window dismisses without stealing focus back.
		if w&0xffff == 0 {
			ep.deactivateClose = true
			ui32.NewProc("PostMessageW").Call(h, wmClose, 0, 0)
		}
	case wmClose:
		if ep.deactivateClose {
			lastEmojiDeactivateTick = pickerTickNow()
			lastEmojiDeactivateMode = normalizeEmojiPickerMode(ep.mode)
			lastEmojiDeactivateTarget = ep.targetID
			ep.deactivateClose = false
		}
		ep.close(false)
		return 0
	case wmDestroy:
		ui32.NewProc("KillTimer").Call(h, emojiScrollTimerID)
		return 0
	case wmNcDestroy:
		ep.cleanup()
	}
	v, _, _ := ui32.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}

func (p *panel) openEmojiPicker() {
	trigger := p.controls[reactionID]
	var box uiRect
	if trigger != 0 {
		ui32.NewProc("GetWindowRect").Call(trigger, addr(&box))
	}
	p.openEmojiPickerFor("insert", 0, box)
}

func (p *panel) openEmojiPickerReact(targetID int, anchor uiRect) {
	p.openEmojiPickerFor("react", targetID, anchor)
}

func (p *panel) openEmojiPickerFor(mode string, targetID int, box uiRect) {
	if p.closed || p.leaving {
		return
	}
	mode = normalizeEmojiPickerMode(mode)
	if mode == "react" && targetID <= 0 {
		return
	}
	if activeEmojiPicker != nil && !activeEmojiPicker.closed {
		sameTarget := activeEmojiPicker.mode == mode && activeEmojiPicker.targetID == targetID
		lastEmojiDeactivateTick = 0
		activeEmojiPicker.close(false)
		if sameTarget {
			return
		}
	}
	if lastEmojiDeactivateMode == mode && lastEmojiDeactivateTarget == targetID &&
		!shouldReopenAfterDeactivate(lastEmojiDeactivateTick, pickerTickNow(), true) {
		lastEmojiDeactivateTick = 0
		return
	}
	cats, _, err := loadEmojiCatalog()
	if err != nil || len(cats) == 0 {
		cats = fallbackEmojiCatalog(insertEmojis)
	}

	// Work area defaults to SPI_GETWORKAREA, then refined to the monitor under the trigger.
	workL, workT, workW, workH := int32(0), int32(0), int32(1920), int32(1040)
	var work uiRect
	if r, _, _ := ui32.NewProc("SystemParametersInfoW").Call(0x30, 0, addr(&work), 0); r != 0 {
		workL, workT = work.L, work.T
		workW, workH = work.R-work.L, work.B-work.T
	}
	if box.R <= box.L || box.B <= box.T {
		var pb uiRect
		ui32.NewProc("GetWindowRect").Call(p.h, addr(&pb))
		box = uiRect{pb.L + 16, pb.B - 120, pb.L + 50, pb.B - 80}
	}
	if hm, _, _ := ui32.NewProc("MonitorFromRect").Call(addr(&box), 2); hm != 0 { // MONITOR_DEFAULTTONEAREST
		mi := monitorInfoWin{Size: uint32(unsafe.Sizeof(monitorInfoWin{}))}
		if ok, _, _ := ui32.NewProc("GetMonitorInfoW").Call(hm, addr(&mi)); ok != 0 && mi.Work.R > mi.Work.L && mi.Work.B > mi.Work.T {
			workL, workT = mi.Work.L, mi.Work.T
			workW, workH = mi.Work.R-mi.Work.L, mi.Work.B-mi.Work.T
		}
	}

	pc := client(p.h)
	widthLogical := emojiPickerWidthLogical(unscalePickerLogical(pc.R - pc.L))
	maxGridLogical := emojiPickerMaxGridLogical(unscalePickerLogical(pc.B - pc.T))
	ep := &emojiPickerWindow{
		owner:          p,
		mode:           mode,
		targetID:       targetID,
		cats:           cats,
		catIndex:       0,
		activeTab:      "smileys",
		selected:       0,
		hover:          -1,
		widthLogical:   widthLogical,
		maxGridLogical: maxGridLogical,
		recent:         loadRecentEmojiFile(),
		anchorBox:      box,
		workArea:       uiRect{workL, workT, workL + workW, workT + workH},
		quickHover:     -1,
	}
	var anims uint32
	if ok, _, _ := ui32.NewProc("SystemParametersInfoW").Call(0x1042, 0, addr(&anims), 0); ok != 0 && anims == 0 {
		ep.reduceMotion = true // SPI_GETCLIENTAREAANIMATION disabled
	}
	if p.reduceMotion {
		ep.reduceMotion = true
	}

	ep.rebuildModel(true)
	ch := ep.currentChrome()
	ep.preferAbove = emojiPickerPreferAbove(box.L, box.T, box.R, box.B, ch.WindowW, ch.WindowH, workL, workT, workW, workH)
	x, y := emojiPickerAnchoredPlacement(box.L, box.T, box.R, box.B, ch.WindowW, ch.WindowH, workL, workT, workW, workH, ep.preferAbove)

	ensureEmojiPickerClass()
	ep.emojiFont = makePickerFont(dpi(19), 400, "Segoe UI Emoji")
	ep.tabEmojiFont = makePickerFont(dpi(14), 400, "Segoe UI Emoji")
	ep.headerFont = makePickerFont(dpi(11), 600, "Microsoft YaHei UI")
	ep.uiFont = panelFont
	ep.boldFont = smallBoldFont
	name := ptr("AffinityTogetherEmojiPicker")
	winTitle := "选择表情"
	if mode == "react" {
		winTitle = "选择回应表情"
	}
	hwnd, _, _ := createWnd.Call(
		wsExToolWindow, addr(name), addr(ptr(winTitle)), wsPopup,
		signed(x), signed(y), signed(ch.WindowW), signed(ch.WindowH),
		p.h, 0, appInstance, 0,
	)
	if hwnd == 0 {
		ep.destroyFonts()
		return
	}
	ep.hwnd = hwnd
	activeEmojiPicker = ep

	se := ch.SearchEdit
	edit, _, _ := createWnd.Call(
		0, addr(ptr("EDIT")), addr(ptr("")), wsChild|wsVisible|esAutoHScroll,
		signed(se.L), signed(se.T), signed(max(int32(8), se.R-se.L)), signed(max(int32(8), se.B-se.T)),
		hwnd, emojiSearchControlID, appInstance, 0,
	)
	if edit != 0 {
		ep.search = edit
		send(edit, 0x30, panelFont, 1)
		send(edit, 0x1501, 1, addr(ptr(emojiSearchHint(mode)))) // EM_SETCUEBANNER
		if emojiSearchCallback == 0 {
			emojiSearchCallback = syscall.NewCallback(emojiSearchEditProc)
		}
		orig, _, _ := procSetWindowLongPtrW.Call(edit, signed(gwlpWndProc), emojiSearchCallback)
		ep.origEdit = orig
	}
	// Immersive dark attribute off (picker is light surface per PanelPalette).
	dark := int32(0)
	dwm := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	if dwm.Find() == nil {
		dwm.Call(hwnd, 20, addr(&dark), 4)
	}
	show(hwnd, true)
	if ep.search != 0 {
		ui32.NewProc("SetFocus").Call(ep.search)
	} else {
		ui32.NewProc("SetFocus").Call(hwnd)
	}
	ep.redraw()
}
