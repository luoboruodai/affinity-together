package main

import (
	"syscall"
	"unsafe"
)

// Native uispace-style emoji picker popup (insert/react modes, search and category grid).
// GDI lifecycle: shared brushes from brush() and stock objects are never destroyed.

const (
	emojiPickerCols        = 8
	emojiPickerVisibleRows = 6
	emojiSearchControlID   = 3001

	wmKeyDown      = 0x100
	wmChar         = 0x102
	wmCommand      = 0x111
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

func emojiPickerWindowSize() (int32, int32) { return dpi(336), dpi(412) }

func (ep *emojiPickerWindow) searchBoxRect() uiRect {
	w, _ := emojiPickerWindowSize()
	return uiRect{dpi(12), dpi(12), w - dpi(12), dpi(44)}
}

func (ep *emojiPickerWindow) quickBarRect() uiRect {
	w, _ := emojiPickerWindowSize()
	return uiRect{dpi(12), dpi(50), w - dpi(12), dpi(82)}
}

func (ep *emojiPickerWindow) gridRect() uiRect {
	w, _ := emojiPickerWindowSize()
	totalW := int32(emojiPickerCols) * dpi(38)
	left := (w - totalW) / 2
	top := dpi(88)
	return uiRect{left, top, left + totalW, top + int32(emojiPickerVisibleRows)*dpi(38)}
}

func (ep *emojiPickerWindow) previewRect() uiRect {
	w, _ := emojiPickerWindowSize()
	return uiRect{dpi(12), dpi(322), w - dpi(12), dpi(358)}
}

func (ep *emojiPickerWindow) tabBarRect() uiRect {
	w, _ := emojiPickerWindowSize()
	return uiRect{dpi(12), dpi(364), w - dpi(12), dpi(400)}
}

func toEmojiRect(r uiRect) emojiRect { return emojiRect{r.L, r.T, r.R, r.B} }

func (ep *emojiPickerWindow) refilter() {
	ep.items = filterEmoji(ep.cats, ep.catIndex, ep.query)
	ep.selected = 0
	ep.scroll = 0
	invalidate(ep.hwnd)
}

func (ep *emojiPickerWindow) syncScroll() {
	if len(ep.items) == 0 {
		ep.scroll = 0
		return
	}
	if ep.selected >= len(ep.items) {
		ep.selected = len(ep.items) - 1
	}
	ep.scroll = clampEmojiScroll(ep.scroll, ep.selected, emojiPickerVisibleRows, emojiPickerCols, len(ep.items))
}

func (ep *emojiPickerWindow) handleKey(vk int) bool {
	switch vk {
	case emojiVKLeft, emojiVKUp, emojiVKRight, emojiVKDown:
		if len(ep.items) > 0 {
			if ep.selected < 0 {
				ep.selected = 0
			}
			ep.selected = moveEmojiIndex(ep.selected, len(ep.items), emojiPickerCols, vk)
			ep.syncScroll()
			invalidate(ep.hwnd)
		}
		return true
	case 0x21: // VK_PRIOR page up
		if len(ep.items) > 0 {
			ep.selected = max(0, ep.selected-emojiPickerCols*emojiPickerVisibleRows/2)
			ep.syncScroll()
			invalidate(ep.hwnd)
		}
		return true
	case 0x22: // VK_NEXT page down
		if len(ep.items) > 0 {
			ep.selected = min(len(ep.items)-1, ep.selected+emojiPickerCols*emojiPickerVisibleRows/2)
			ep.syncScroll()
			invalidate(ep.hwnd)
		}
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
	ep.close(false)
	if owner == nil {
		return
	}
	if route.Action == "reaction" {
		owner.sendReaction(route.Emoji, route.Target)
		return
	}
	owner.insertIntoDraft(route.Emoji)
}

func (ep *emojiPickerWindow) close(restoreFocus bool) {
	if ep.closed {
		return
	}
	ep.closed = true
	owner := ep.owner
	hwnd := ep.hwnd
	if hwnd != 0 {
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

func (ep *emojiPickerWindow) cleanup() {
	// Fallback if child WM_NCDESTROY did not already restore the subclass.
	if ep.search != 0 && ep.origEdit != 0 {
		if v, _, _ := ui32.NewProc("IsWindow").Call(ep.search); v != 0 {
			procSetWindowLongPtrW.Call(ep.search, signed(gwlpWndProc), ep.origEdit)
		}
		ep.origEdit = 0
	}
	ep.search = 0
	if ep.emojiFont != 0 {
		gdi.NewProc("DeleteObject").Call(ep.emojiFont)
		ep.emojiFont = 0
	}
	if activeEmojiPicker == ep {
		activeEmojiPicker = nil
	}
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
	roundedBorder(memDC, full, cCanvas, cHairline, dpi(12), dpi(1))

	focus, _, _ := ui32.NewProc("GetFocus").Call()
	edge := cHairline
	if focus == ep.search {
		edge = cAccentText
	}
	roundedBorder(memDC, ep.searchBoxRect(), cSurface, edge, dpi(10), dpi(1))

	quick := ep.quickBarRect()
	if emojiQuickBarVisible(ep.mode) {
		quickEmojis := quickReactionEmojis()
		qStep := (quick.R - quick.L) / int32(len(quickEmojis))
		for i, symbol := range quickEmojis {
			cell := uiRect{quick.L + int32(i)*qStep + dpi(3), quick.T + dpi(2), quick.L + int32(i+1)*qStep - dpi(3), quick.B - dpi(2)}
			rounded(memDC, cell, cRaised, (cell.B-cell.T)/2)
			label(memDC, symbol, &cell, ep.emojiFont, cInk, 0x25)
		}
	} else if hint := emojiModeBannerText(ep.mode); hint != "" {
		label(memDC, hint, &quick, smallFont, cSecondary, 0x24)
	}

	grid := ep.gridRect()
	cellW, cellH := dpi(38), dpi(38)
	if len(ep.items) == 0 {
		badge := emojiSearchBadgeRect(toEmojiRect(grid), dpi)
		badgeR := uiRect{badge.L, badge.T, badge.R, badge.B}
		drawCircle(memDC, badgeR.L, badgeR.T, badgeR.R-badgeR.L, cRaised, 0, 0)
		iconR := uiRect{badgeR.L + dpi(10), badgeR.T + dpi(10), badgeR.R - dpi(10), badgeR.B - dpi(10)}
		drawKubaiOr(memDC, "search", "muted", iconR, func() {
			drawScopeIcon(memDC, (iconR.L+iconR.R)/2, (iconR.T+iconR.B)/2, cMuted)
		})
		title := uiRect{grid.L + dpi(8), grid.T + dpi(86), grid.R - dpi(8), grid.T + dpi(114)}
		label(memDC, emptySearchTitle(ep.query), &title, smallBoldFont, cInk, 0x25)
		if ep.query != "" {
			clearR := emojiClearSearchRect(toEmojiRect(grid), dpi)
			cr := uiRect{clearR.L, clearR.T, clearR.R, clearR.B}
			roundedBorder(memDC, cr, cSurface, cHairline, (cr.B-cr.T)/2, dpi(1))
			label(memDC, "清空搜索", &cr, smallFont, cAccentText, 0x25)
		}
	} else {
		for row := int32(0); row < emojiPickerVisibleRows; row++ {
			for col := int32(0); col < emojiPickerCols; col++ {
				idx := (ep.scroll+int(row))*emojiPickerCols + int(col)
				if idx < 0 || idx >= len(ep.items) {
					continue
				}
				x := grid.L + col*cellW
				y := grid.T + row*cellH
				cell := uiRect{x + dpi(2), y + dpi(2), x + cellW - dpi(2), y + cellH - dpi(2)}
				if idx == ep.selected {
					roundedBorder(memDC, cell, cAccentFill, cAccentText, dpi(10), dpi(1))
				} else if idx == ep.hover {
					rounded(memDC, cell, cTint, dpi(10))
				}
				label(memDC, ep.items[idx].Emoji, &cell, ep.emojiFont, ink, 0x25)
			}
		}
	}
	if hint, show := emojiPickerPreviewHint(ep.mode, ep.items, ep.selected); show {
		pv := ep.previewRect()
		fill(memDC, uiRect{pv.L, pv.T - dpi(5), pv.R, pv.T - dpi(4)}, cHairline)
		item := ep.items[ep.selected]
		emojiR := uiRect{pv.L + dpi(2), pv.T, pv.L + dpi(38), pv.B}
		label(memDC, item.Emoji, &emojiR, ep.emojiFont, ink, 0x25)
		nameR := uiRect{pv.L + dpi(42), pv.T, pv.R, pv.B}
		label(memDC, hint, &nameR, smallFont, cInk, 0x24)
	}

	// Bottom category tabs.
	bar := ep.tabBarRect()
	tabs := len(ep.cats)
	for i, cat := range ep.cats {
		tLeft := bar.L + int32(i)*((bar.R-bar.L)/int32(max(1, tabs)))
		tRight := bar.L + int32(i+1)*((bar.R-bar.L)/int32(max(1, tabs)))
		if i == tabs-1 {
			tRight = bar.R
		}
		tr := uiRect{tLeft + dpi(2), bar.T + dpi(2), tRight - dpi(2), bar.B - dpi(2)}
		if i == ep.catIndex {
			rounded(memDC, tr, cAccentFill, dpi(10))
		}
		label(memDC, cat.Icon, &tr, ep.emojiFont, ink, 0x25)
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
		Background: brush(bg),
		Name:       name,
	}
	ui32.NewProc("RegisterClassExW").Call(addr(&wc))
	emojiPickerClassRegistered = true
}

var imm32 = syscall.NewLazyDLL("imm32.dll")

func imeComposing(hwnd uintptr) bool {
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
			if msg == wmSetFocus || msg == wmKillFocus {
				invalidate(ep.hwnd)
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
		gdi.NewProc("SetBkColor").Call(w, uintptr(cSurface))
		gdi.NewProc("SetTextColor").Call(w, uintptr(cInk))
		return brush(cSurface)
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
		if !imeComposing(h) {
			if ep.handleKey(int(w)) {
				return 0
			}
		}
	case wmLButtonDown:
		x, y := int32(l&0xffff), int32(l>>16&0xffff)
		if x > 32767 {
			x -= 65536
		}
		if y > 32767 {
			y -= 65536
		}
		quickIdx := emojiQuickAtMode(ep.mode, x, y, toEmojiRect(ep.quickBarRect()), len(quickReactionEmojis()))
		if quickIdx >= 0 {
			ep.pickText(quickReactionEmojis()[quickIdx])
			return 0
		}
		g := ep.gridRect()
		if len(ep.items) == 0 {
			if ep.query != "" {
				cr := emojiClearSearchRect(toEmojiRect(g), dpi)
				if emojiRectContains(x, y, cr) {
					ep.query = ""
					setText(ep.search, "")
					ep.refilter()
					ui32.NewProc("SetFocus").Call(ep.search)
					return 0
				}
			}
			return 0
		}
		idx := emojiCellAt(x, y, toEmojiRect(g), emojiPickerCols, dpi(38), dpi(38), ep.scroll*emojiPickerCols, len(ep.items))
		if idx >= 0 {
			ep.selected = idx
			ep.choose()
			return 0
		}
		bar := ep.tabBarRect()
		tab := emojiTabAt(x, y, toEmojiRect(bar), len(ep.cats))
		if tab >= 0 {
			ep.catIndex = tab
			if ep.query != "" || getText(ep.search) != "" {
				ep.query = ""
				setText(ep.search, "")
			}
			ep.refilter()
			return 0
		}
		sb := ep.searchBoxRect()
		if x >= sb.L && x <= sb.R && y >= sb.T && y <= sb.B {
			ui32.NewProc("SetFocus").Call(ep.search)
			return 0
		}
	case wmMouseMove:
		g := ep.gridRect()
		x, y := int32(l&0xffff), int32(l>>16&0xffff)
		idx := emojiCellAt(x, y, toEmojiRect(g), emojiPickerCols, dpi(38), dpi(38), ep.scroll*emojiPickerCols, len(ep.items))
		if idx != ep.hover {
			ep.hover = idx
			invalidate(ep.hwnd)
		}
	case wmMouseWheel:
		delta := int(int16(w >> 16 & 0xffff))
		totalRows := (len(ep.items) + emojiPickerCols - 1) / emojiPickerCols
		maxScroll := max(0, totalRows-emojiPickerVisibleRows)
		ns := ep.scroll
		if delta < 0 {
			ns += emojiPickerVisibleRows / 2
		} else if delta > 0 {
			ns -= emojiPickerVisibleRows / 2
		}
		ep.scroll = clampInt(ns, 0, maxScroll)
		invalidate(ep.hwnd)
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
	winW, winH := emojiPickerWindowSize()
	workL, workT, workW, workH := int32(0), int32(0), int32(1920), int32(1040)
	var work uiRect
	if r, _, _ := ui32.NewProc("SystemParametersInfoW").Call(0x30, 0, addr(&work), 0); r != 0 {
		workL, workT = work.L, work.T
		workW, workH = work.R-work.L, work.B-work.T
	}
	x, y := emojiPickerPlacement(box.L, box.T, box.R, box.B, winW, winH, workL, workT, workW, workH)
	ensureEmojiPickerClass()
	ep := &emojiPickerWindow{
		owner:    p,
		mode:     mode,
		targetID: targetID,
		cats:     cats,
		catIndex: 0,
		selected: 0,
		hover:    -1,
	}
	ep.emojiFont = makePickerFont(dpi(20), 400, "Segoe UI Emoji")
	ep.uiFont = panelFont
	ep.boldFont = smallBoldFont
	name := ptr("AffinityTogetherEmojiPicker")
	winTitle := "选择表情"
	if mode == "react" {
		winTitle = "选择回应表情"
	}
	hwnd, _, _ := createWnd.Call(
		wsExToolWindow, addr(name), addr(ptr(winTitle)), wsPopup,
		signed(x), signed(y), signed(winW), signed(winH),
		p.h, 0, appInstance, 0,
	)
	if hwnd == 0 {
		gdi.NewProc("DeleteObject").Call(ep.emojiFont)
		return
	}
	ep.hwnd = hwnd
	activeEmojiPicker = ep
	ep.refilter()

	sb := ep.searchBoxRect()
	edit, _, _ := createWnd.Call(
		0, addr(ptr("EDIT")), addr(ptr("")), wsChild|wsVisible|esAutoHScroll,
		signed(sb.L+dpi(10)), signed(sb.T+dpi(5)), signed(sb.R-sb.L-dpi(20)), signed(dpi(22)),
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
	// Dark title/immersive attribute best-effort (popup has no caption).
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
	invalidate(hwnd)
}
