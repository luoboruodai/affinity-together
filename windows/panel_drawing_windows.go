package main

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

var macFontHandles = struct {
	sync.Mutex
	items map[uint64]uintptr
}{items: map[uint64]uintptr{}}

// macCachedFont returns cached logical-size Microsoft YaHei UI fonts (DPI aware).
// Bounded key space (fixed typography roles); cached HFONTs live for process lifetime.
func macCachedFont(logicalPx, weight int32) uintptr {
	logicalPx = max(int32(8), logicalPx)
	scale := uint32(max(int32(1), unitScale))
	// Key includes unitScale so WM_DPICHANGED yields freshly sized HFONTs (K3.1 P1-2).
	key := uint64(logicalPx)<<40 | uint64(scale&0xFFFF)<<24 | uint64(uint32(weight)&0xFFFFFF)
	macFontHandles.Lock()
	defer macFontHandles.Unlock()
	if h := macFontHandles.items[key]; h != 0 {
		return h
	}
	h, _, _ := gdi.NewProc("CreateFontW").Call(signed(-dpi(logicalPx)), 0, 0, 0, signed(weight), 0, 0, 0, 1, 0, 0, 5, 0, addr(ptr("Microsoft YaHei UI")))
	if h != 0 {
		macFontHandles.items[key] = h
		return h
	}
	if panelFont != 0 {
		return panelFont
	}
	return smallFont
}

func parityToUIRect(r parityRect) uiRect { return uiRect{r.L, r.T, r.R, r.B} }

func macRichKernPx() int32 {
	scale := 96
	if unitScale > 0 {
		scale = int(unitScale)
	}
	return max(int32(1), int32(math.Round(float64(scale)/96*13*0.125)))
}

func entryClockText(e map[string]any) string {
	if t, ok := e["time"].(float64); ok {
		return formatClock(t)
	}
	return formatClock(float64(num(e, "time")))
}

func reactionTargetInPackets(packets map[string]map[string]any, target int) bool {
	for _, pkt := range packets {
		if num(pkt, "target") == target {
			return true
		}
	}
	return false
}

var reactionSentAt = map[string]time.Time{}

// reactionTargetPending is read-only for drawing: spinner lifecycle is advanced by the
// UI timer (advanceReactions), so scrolled-out rows still dwell & expire (K3.1 P2-6).
func (p *panel) reactionTargetPending(target int) (active bool, spinner bool) {
	if target <= 0 {
		return false, false
	}
	for _, pkt := range p.reactions {
		if num(pkt, "target") == target {
			active = true
			break
		}
	}
	if f := p.reactionFlags[target]; f != nil && f.visible {
		return active, true
	}
	return active, false
}

// advanceReactions advances/evicts every per-target spinner flag centrally (UI timer)
// and returns whether to keep animating and whether visibility changed.
func (p *panel) advanceReactions(now time.Time) (animating, changed bool) {
	for req := range reactionSentAt {
		if _, live := p.reactions[req]; !live {
			delete(reactionSentAt, req)
		}
	}
	pendingSent := map[int]time.Time{}
	for req, pkt := range p.reactions {
		t := num(pkt, "target")
		if t <= 0 {
			continue
		}
		since := reactionSentAt[req] // zero when unknown (never back-dates)
		if cur, ok := pendingSent[t]; !ok || (!since.IsZero() && (cur.IsZero() || since.Before(cur))) {
			pendingSent[t] = since
		}
	}
	if p.reactionFlags == nil {
		p.reactionFlags = map[int]*delayedFlag{}
	}
	animating, changed = advanceReactionSpinners(p.reactionFlags, pendingSent, len(p.reactions) > 0, now)
	if !p.reduceMotion {
		for _, f := range p.reactionFlags {
			if f != nil && f.visible {
				animating = true // spinner glyph rotates while visible
				break
			}
		}
	}
	return animating, changed
}

func (p *panel) reactionTargetFailed(target int) bool {
	if target <= 0 {
		return false
	}
	return reactionTargetInPackets(p.failedReactions, target) ||
		(p.reactionFail != nil && num(p.reactionFail, "target") == target)
}

func blend(a, b uint32, t float64) uint32 {
	t = math.Max(0, math.Min(1, t))
	var color uint32
	for shift := uint(0); shift < 24; shift += 8 {
		av, bv := float64(a>>shift&255), float64(b>>shift&255)
		color |= uint32(math.Round(av+(bv-av)*t)) << shift
	}
	return color
}
func chatColor(y float64) uint32 {
	stops := []struct {
		at    float64
		color uint32
	}{{0, colorFromSRGB(0xDCEAB8)}, {.28, colorFromSRGB(0xD4E4A6)}, {.60, cAccentFill}, {1, colorFromSRGB(0xC7DC8F)}}
	y = math.Max(0, math.Min(1, y))
	for i := 1; i < len(stops); i++ {
		if y <= stops[i].at {
			return blend(stops[i-1].color, stops[i].color, (y-stops[i-1].at)/(stops[i].at-stops[i-1].at))
		}
	}
	return stops[len(stops)-1].color
}
func paintChat(dc uintptr, r uiRect, mine bool, alpha float64, viewport int32) {
	_ = viewport // Flat warm tokens in current Mac GradientChatPaint (no legacy gradient).
	fillCol := blend(bg, macBubbleFillColor(mine, cSurface), alpha)
	borderCol := blend(bg, cHairline, alpha)
	roundedBorder(dc, r, fillCol, borderCol, dpi(macBubbleRadiusLogical), dpi(1))
}
func drawBell(dc uintptr, r uiRect, unread bool) {
	cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
	iconSide := dpi(15)
	box := uiRect{cx - iconSide/2, cy - iconSide/2, cx - iconSide/2 + iconSide, cy - iconSide/2 + iconSide}
	drawKubaiIconColorOr(dc, "bell", cSecondary, box, func() {
		pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), dpi(1))), uintptr(cSecondary))
		oldPen, _, _ := selectGDI.Call(dc, pen)
		hollow, _, _ := gdi.NewProc("GetStockObject").Call(5)
		oldBrush, _, _ := selectGDI.Call(dc, hollow)
		gdi.NewProc("RoundRect").Call(dc, signed(cx-dpi(5)), signed(cy-dpi(6)), signed(cx+dpi(5)), signed(cy+dpi(4)), signed(dpi(8)), signed(dpi(8)))
		gdi.NewProc("MoveToEx").Call(dc, signed(cx-dpi(6)), signed(cy+dpi(4)), 0)
		gdi.NewProc("LineTo").Call(dc, signed(cx+dpi(6)), signed(cy+dpi(4)))
		selectGDI.Call(dc, oldBrush)
		selectGDI.Call(dc, oldPen)
		gdi.NewProc("DeleteObject").Call(pen)
		rounded(dc, uiRect{cx - dpi(1), cy + dpi(6), cx + dpi(1), cy + dpi(7)}, cSecondary, dpi(1))
	})
	if unread {
		// ReplyHistoryButton badge: 6pt accentText circle offset topTrailing of 15pt icon.
		drawCircle(dc, box.R-dpi(3), box.T-dpi(2), dpi(6), cAccentText, 0, 0)
	}
}

func drawMacCloseIcon(dc uintptr, r uiRect) {
	fill(dc, r, cSurface)
	cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
	box := uiRect{cx - dpi(6), cy - dpi(6), cx + dpi(6), cy + dpi(6)}
	drawKubaiIconColorOr(dc, "x", cSecondary, box, func() {
		label(dc, "×", &r, macCachedFont(12, 400), cSecondary, 0x25)
	})
}

func (p *panel) drawFeedback(d *uiDraw) bool {
	id, dc, r := int(d.ID), d.DC, d.Box
	if id == statusID {
		p.drawStatusBar(dc, r)
		return true
	}
	if id == retryID {
		fill(dc, r, bg)
		showRecover := p.statusRowActions().ShowRecover
		fg, bgCol, edge := cAccentText, cSurface, cHairline
		if showRecover {
			fg = cInk // StatusBarView warning recover button uses ink on surface capsule.
		}
		if d.State&4 != 0 {
			bgCol, fg = cRaised, cSecondary
		} else if d.State&1 != 0 {
			bgCol = cRaised
		}
		roundedBorder(dc, r, bgCol, edge, (r.B-r.T)/2, dpi(1))
		label(dc, getText(d.Window), &r, macCachedFont(11, 600), fg, 0x25)
		return true
	}
	if id == infoCloseID {
		drawMacCloseIcon(dc, r)
		return true
	}
	if id == replyCancelID {
		bgCol := cMineChip
		if d.State&1 != 0 {
			bgCol = cTint
		}
		roundedBorder(dc, r, bgCol, cHairline, dpi(macControlRadiusLogical), dpi(1))
		label(dc, "取消", &r, macCachedFont(11, 500), cAccentText, 0x25)
		return true
	}
	if id == infoActionID {
		fill(dc, r, fieldBg)
		fg := cInk
		bgc := cAccentFill
		radius := (r.B - r.T) / 2
		if d.State&4 != 0 && !p.recovering {
			bgc, fg = cRaised, cSecondary
			roundedBorder(dc, r, bgc, cHairline, radius, dpi(1))
		} else {
			rounded(dc, r, bgc, radius)
		}
		if p.resumeWait.update(p.recovering, time.Now()) {
			angle := -math.Pi / 2
			if !p.reduceMotion {
				angle += float64(time.Now().UnixMilli()%900) * (2 * math.Pi / 900)
			}
			drawWaitArc(dc, (r.L+r.R)/2, (r.T+r.B)/2, angle, fg)
		} else {
			label(dc, getText(d.Window), &r, macCachedFont(12, 600), fg, 0x25)
		}
		return true
	}
	if id == historyID {
		fill(dc, r, bg)
		drawBell(dc, r, p.inbox.unread() > 0)
		return true
	}
	if id == roomMenuID {
		fill(dc, r, bg)
		cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
		box := uiRect{cx - dpi(8), cy - dpi(8), cx + dpi(8), cy + dpi(8)}
		drawKubaiIconColorOr(dc, "more-horizontal", cSecondary, box, func() {
			for _, x := range []int32{cx - dpi(5), cx, cx + dpi(5)} {
				drawCircle(dc, x-dpi(1), cy-dpi(1), dpi(2), cSecondary, 0, 0)
			}
		})
		return true
	}
	if id == historyCloseID || id >= noticeCloseFirstID && id < noticeCloseFirstID+3 {
		drawMacCloseIcon(dc, r)
		return true
	}
	if id == toastID {
		// InviteToast: surface card, 12pt continuous radius, hairline, check 13 accentText, callout text.
		fill(dc, r, bg)
		roundedBorder(dc, r, cSurface, cHairline, dpi(macSurfaceRadiusLogical), dpi(1))
		text := "已复制房间令牌"
		font := macCachedFont(12, 400)
		tw := captionWidthWithFont(dc, text, font)
		iconW := dpi(13)
		totalW := iconW + dpi(8) + tw
		startX := max(r.L+dpi(8), r.L+(r.R-r.L-totalW)/2)
		cy := (r.T + r.B) / 2
		iconBox := uiRect{startX, cy - iconW/2, startX + iconW, cy + iconW/2}
		drawKubaiIconColorOr(dc, "check", cAccentText, iconBox, func() {
			ir := uiRect{startX, r.T, startX + iconW, r.B}
			label(dc, "✓", &ir, macCachedFont(12, 600), cAccentText, 0x25)
		})
		textRect := uiRect{startX + iconW + dpi(8), r.T, r.R - dpi(8), r.B}
		label(dc, text, &textRect, font, cInk, 0x24)
		return true
	}
	if id >= noticeFirstID && id < noticeFirstID+3 {
		cards := p.inbox.cards()
		i := id - noticeFirstID
		if i >= len(cards) {
			return true
		}
		n := cards[i]
		fill(dc, r, bg)
		roundedBorder(dc, r, cSurface, cHairline, dpi(macSurfaceRadiusLogical), dpi(1))
		drawSoftAvatar(dc, map[string]any{"name": n.author, "color": n.color}, r.L+dpi(12), r.T+dpi(12), dpi(24), 0, false, cSurface)
		clockFont := macCachedFont(11, 400)
		nameFont := macCachedFont(12, 600)
		clock := formatClock(n.timestamp)
		titleRight := r.R - dpi(40) // leave 24x24 close slot at trailing edge
		if clock != "" {
			clockW := captionWidthWithFont(dc, clock, clockFont)
			cr := uiRect{max(titleRight-clockW, r.L+dpi(80)), r.T + dpi(12), titleRight, r.T + dpi(32)}
			label(dc, clock, &cr, clockFont, cSecondary, 0x26)
			titleRight = cr.L - dpi(4)
		}
		title := uiRect{r.L + dpi(44), r.T + dpi(12), max(r.L+dpi(44), titleRight), r.T + dpi(32)}
		label(dc, n.author, &title, nameFont, cInk, 0x24)
		actionTop := max(r.T+dpi(42), r.B-dpi(28))
		body := uiRect{r.L + dpi(12), r.T + dpi(40), r.R - dpi(12), actionTop - dpi(4)}
		if body.B > body.T {
			label(dc, n.body, &body, macCachedFont(12, 400), cInk, 0x10|0x2000)
		}
		action := uiRect{r.L + dpi(12), actionTop, r.R - dpi(12), min(r.B-dpi(6), actionTop+dpi(20))}
		label(dc, "打开讨论", &action, clockFont, cAccentText, 0x24)
		return true
	}
	if id == historyListID {
		fill(dc, r, cSurface)
		if int(d.Item) >= len(p.inbox.history) {
			return true
		}
		n := p.inbox.history[d.Item]
		drawSoftAvatar(dc, map[string]any{"name": n.author, "color": n.color}, r.L+dpi(8), r.T+dpi(8), dpi(24), 0, false, cSurface)
		clockFont := macCachedFont(11, 400)
		clock := formatClock(n.timestamp)
		titleRight := r.R - dpi(24)
		if clock != "" {
			clockW := captionWidthWithFont(dc, clock, clockFont)
			cr := uiRect{r.R - dpi(24) - clockW, r.T + dpi(8), r.R - dpi(24), r.T + dpi(28)}
			label(dc, clock, &cr, clockFont, cSecondary, 0x24)
			titleRight = cr.L - dpi(4)
		}
		title := uiRect{r.L + dpi(40), r.T + dpi(8), max(r.L+dpi(40), titleRight), r.T + dpi(28)}
		label(dc, n.author, &title, macCachedFont(12, 600), cInk, 0x24)
		body := uiRect{r.L + dpi(40), r.T + dpi(28), r.R - dpi(16), r.B - dpi(6)}
		label(dc, n.body, &body, macCachedFont(12, 400), cSecondary, 0x10|0x2000)
		if !n.read {
			drawCircle(dc, r.R-dpi(13), r.T+dpi(14), dpi(6), cAccentText, 0, 0)
		}
		fill(dc, uiRect{r.L, r.B - dpi(1), r.R, r.B}, cHairline)
		return true
	}
	return false
}

type messageBylineFrames struct{ avatar, name, clock uiRect }

func formatClock(ms float64) string {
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

func captionWidthWithFont(dc uintptr, text string, font uintptr) int32 {
	if text == "" {
		return 0
	}
	if font == 0 {
		font = smallFont
	}
	measured := uiRect{R: dpi(10000), B: dpi(24)}
	label(dc, text, &measured, font, muted, 0x420)
	return measured.R
}

func captionWidth(dc uintptr, text string) int32 {
	return captionWidthWithFont(dc, text, smallFont)
}

func layoutMessageByline(dc uintptr, row uiRect, name, clock string, mine bool) messageBylineFrames {
	left, right := row.L+dpi(8), row.R-dpi(8)
	if !mine {
		right -= dpi(24)
	}
	clockWidth, clockGap := int32(0), int32(0)
	if clock != "" {
		clockWidth = captionWidth(dc, clock)
		clockGap = dpi(8)
	}
	nameFont := smallBoldFont
	if nameFont == 0 {
		nameFont = smallFont
	}
	nameWidth := min(captionWidthWithFont(dc, name, nameFont), max(0, right-left-dpi(26)-clockGap-clockWidth))
	width := dpi(26) + nameWidth + clockGap + clockWidth
	start := left
	if mine {
		start = right - width
	}
	avatar := uiRect{start, row.T, start + dpi(20), row.B}
	nameBox := uiRect{avatar.R + dpi(6), row.T, avatar.R + dpi(6) + nameWidth, row.B}
	clockBox := uiRect{nameBox.R + clockGap, row.T, nameBox.R + clockGap + clockWidth, row.B}
	return messageBylineFrames{avatar, nameBox, clockBox}
}

func (p *panel) effectiveReactions(e map[string]any) []map[string]any {
	base := objs(e["reactions"])
	pending := p.optimisticReactions[num(e, "id")]
	if len(pending) == 0 {
		return base
	}
	out := make([]map[string]any, 0, len(base)+len(pending))
	seen := map[string]bool{}
	for _, r := range base {
		emoji := str(r, "emoji")
		seen[emoji] = true
		count := num(r, "count")
		mine := yes(r, "mine")
		if wanted, ok := pending[emoji]; ok && wanted != mine {
			if wanted {
				count++
			} else {
				count--
			}
			mine = wanted
		}
		if count > 0 {
			out = append(out, map[string]any{"emoji": emoji, "count": count, "mine": mine})
		}
	}
	for emoji, wanted := range pending {
		if !seen[emoji] && wanted {
			out = append(out, map[string]any{"emoji": emoji, "count": 1, "mine": true})
		}
	}
	return out
}

// reactionChipTextsAndWidths returns chips only for existing reactions; the ghost
// "+" chip is appended at the end of a non-empty chip row (never its own blank row).
func (p *panel) reactionChipTextsAndWidths(dc uintptr, e map[string]any) ([]string, []int32) {
	reactions := p.effectiveReactions(e)
	if len(reactions) == 0 {
		return nil, nil
	}
	texts := make([]string, 0, len(reactions)+1)
	widths := make([]int32, 0, len(reactions)+1)
	for _, r := range reactions {
		txt := fmt.Sprintf("%s %d", str(r, "emoji"), num(r, "count"))
		texts = append(texts, txt)
		widths = append(widths, max(dpi(32), captionWidthWithFont(dc, txt, macCachedFont(11, 400))+dpi(14)))
	}
	texts = append(texts, "+")
	widths = append(widths, dpi(24))
	return texts, widths
}

func (p *panel) reactionChipRows(dc uintptr, e map[string]any, maxWidth int32, includeGhost bool) int32 {
	_, widths := p.reactionChipTextsAndWidths(dc, e)
	if !includeGhost && len(widths) > 0 {
		widths = widths[:len(widths)-1] // drop trailing ghost width
	}
	return wrapChipRows(widths, maxWidth, dpi(4)) // Panel.swift chip rows spacing: 4
}

func (p *panel) listCursorClientPos() (int32, int32, bool) {
	if p == nil || p.controls == nil {
		return 0, 0, false
	}
	h := p.controls[listID]
	if h == 0 {
		return 0, 0, false
	}
	var pt uiPoint
	if r, _, _ := ui32.NewProc("GetCursorPos").Call(addr(&pt)); r == 0 {
		return 0, 0, false
	}
	ui32.NewProc("ScreenToClient").Call(h, addr(&pt))
	return pt.X, pt.Y, true
}

func (p *panel) drawChipStrip(dc uintptr, e map[string]any, texts []string, strip chipStripLayout) {
	reactions := p.effectiveReactions(e)
	hoverX, hoverY, hasHover := p.listCursorClientPos()
	pending, spinner := p.reactionTargetPending(num(e, "id"))
	chipFont := macCachedFont(11, 400)
	for i, rect := range strip.Chips {
		if i >= len(texts) {
			break
		}
		box := tasteToUIRect(rect)
		mine := i < len(reactions) && yes(reactions[i], "mine")
		hover := hasHover && pointInTasteRect(hoverX, hoverY, rect)
		st := macChipVisual(mine, false, hover, false)
		roundedBorder(dc, box, st.Fill, st.Border, (box.B-box.T)/2, max(dpi(1), st.BorderWidth))
		label(dc, texts[i], &box, chipFont, st.Text, 0x25)
	}
	if strip.HasGhost {
		rect := strip.Ghost
		box := tasteToUIRect(rect)
		hover := hasHover && pointInTasteRect(hoverX, hoverY, rect)
		st := macChipVisual(false, true, hover, pending)
		roundedBorder(dc, box, st.Fill, st.Border, (box.B-box.T)/2, max(dpi(1), st.BorderWidth))
		icx, icy := (box.L+box.R)/2, (box.T+box.B)/2
		if spinner {
			drawWaitArc(dc, icx, icy, p.reactionSpinnerAngle(), cAccentText)
		} else {
			drawMacSmileIcon(dc, icx, icy, cSecondary, 1)
		}
	}
}

func (p *panel) reactionSpinnerAngle() float64 {
	angle := -math.Pi / 2
	if !p.reduceMotion {
		angle += float64(time.Now().UnixMilli()%900) * (2 * math.Pi / 900)
	}
	return angle
}

func drawMacSmileIcon(dc uintptr, icx, icy int32, color uint32, alpha float64) {
	if alpha < 0.98 {
		drawSmileIcon(dc, icx, icy, blend(bg, color, alpha))
		return
	}
	box := uiRect{icx - dpi(7), icy - dpi(7), icx + dpi(7), icy + dpi(7)}
	drawKubaiIconColorOr(dc, "smile", color, box, func() {
		drawSmileIcon(dc, icx, icy, color)
	})
}

// drawReactionEntry renders Mac ReactionPickerButton: quiet 14pt smile (secondary),
// delayed PendingGlyph spinner, coralInk alert icon on failure; grouped overlay has
// the 20pt surface circle with 0.75 hairline border from GradientChatRow.swift.
func (p *panel) drawReactionEntry(dc uintptr, box uiRect, alpha float64, grouped, pending, spinner, failed bool) {
	if box.R <= box.L || box.B <= box.T {
		return
	}
	cx, cy := (box.L+box.R)/2, (box.T+box.B)/2
	if grouped {
		rad := dpi(10)
		ring := blend(bg, cHairline, alpha)
		roundedBorder(dc, uiRect{cx - rad, cy - rad, cx + rad, cy + rad}, blend(bg, cSurface, alpha), ring, rad, max(int32(1), dpi(1)))
	}
	if spinner && !failed {
		drawWaitArc(dc, cx, cy, p.reactionSpinnerAngle(), blend(bg, cAccentText, alpha))
		return
	}
	if failed {
		fg := blend(bg, cCoralInk, alpha)
		if alpha < 0.98 {
			label(dc, "!", &box, macCachedFont(12, 600), fg, 0x25)
		} else {
			iconBox := uiRect{cx - dpi(7), cy - dpi(7), cx + dpi(7), cy + dpi(7)}
			drawKubaiIconColorOr(dc, "circle-alert", cCoralInk, iconBox, func() {
				label(dc, "!", &box, macCachedFont(12, 600), fg, 0x25)
			})
		}
		return
	}
	drawMacSmileIcon(dc, cx, cy, cSecondary, alpha)
}

func (p *panel) drawReactionAddPill(dc uintptr, r tasteRect, alpha float64) {
	p.drawReactionEntry(dc, tasteToUIRect(r), alpha, false, false, false, false)
}

func (p *panel) reactionStripInputs(dc uintptr, e map[string]any, includeGhost bool) (int, []string, []int32) {
	rawTexts, rawWidths := p.reactionChipTextsAndWidths(dc, e)
	chipCount := len(p.effectiveReactions(e))
	return splitReactionStripLayout(rawTexts, rawWidths, chipCount, includeGhost)
}

func (p *panel) commentRootReactionTargets(dc uintptr, e map[string]any, f commentRootFrames) (reactionTargets, []string) {
	_, texts, widths := p.reactionStripInputs(dc, e, false)
	t := commentRootTargetsForWidths(widths, f, dpi(22), dpi(4), dpi(4))
	add := macRootActionRect(f.Header.R, f.Header.T, f.Header.B, p.unread(num(e, "id")), dpi)
	t.Add = tasteRect{add.L, add.T, add.R, add.B}
	t.HasAdd = true // rootRow header reactionMenu; never a second picker alongside ghost.
	return t, texts
}

func (p *panel) chatRowOffset(e map[string]any) (float64, int32) {
	at, ok := p.arrivals[num(e, "id")]
	if !ok {
		return 1, 0
	}
	alpha, offsetLogical := macChatArrival(time.Since(at).Seconds(), p.reduceMotion)
	return alpha, dpi(int32(math.Round(offsetLogical)))
}

func (p *panel) chatReactionTargets(dc uintptr, e map[string]any, cf chatRowFrames, r uiRect, offset int32) (reactionTargets, []string) {
	chipCount, texts, widths := p.reactionStripInputs(dc, e, true)
	g := chatReactionGeom{
		RowL: r.L, RowTVisual: r.T + offset, RowR: r.R,
		BubbleTVisual: cf.bubble.T + offset, ChipsTopVisual: cf.chipsY + offset,
		BubbleL: cf.bubble.L, BubbleR: cf.bubble.R,
		Own: str(e, "authorId") == p.me && p.me != "", Grouped: cf.grouped,
	}
	t := chatReactionTargetsForWidths(widths, chipCount, g, dpi(22), dpi(4), dpi(4), dpi)
	if t.HasAdd {
		ar := cf.addRect
		ar.T += offset
		ar.B += offset
		t.Add = ar
	}
	return t, texts
}

func (p *panel) commentDetailReactionTargets(dc uintptr, e map[string]any, r uiRect) (reactionTargets, []string) {
	chipCount, texts, widths := p.reactionStripInputs(dc, e, false)
	contentL := r.L + dpi(48)
	bh := p.bodyTextHeight(dc, max(dpi(60), r.R-contentL-dpi(16)), str(e, "body"))
	cy := r.T + dpi(32) + bh + dpi(4)
	strip := chipStripBoxes(widths, chipCount, contentL, cy, r.R-dpi(16), dpi(22), dpi(4), dpi(4), false)
	add := tasteRect{r.R - dpi(40), r.T + dpi(6), r.R - dpi(16), r.T + dpi(30)}
	return reactionTargets{Strip: strip, Add: add, HasAdd: true}, texts
}

func (p *panel) mentionNames() []string {
	names := make([]string, 0, len(p.peers))
	for _, m := range p.peers {
		if n := strings.TrimSpace(str(m, "name")); n != "" {
			names = append(names, n)
		}
	}
	return names
}

func tasteToUIRect(r tasteRect) uiRect { return uiRect{r.L, r.T, r.R, r.B} }

func (p *panel) measureMentionLines(dc uintptr, width int32, text string) [][]richToken {
	return p.measureMentionLinesWithFont(dc, width, text, panelFont)
}

func (p *panel) measureMentionLinesWithFont(dc uintptr, width int32, text string, font uintptr) [][]richToken {
	if font == 0 {
		font = panelFont
	}
	measure := func(s string) int32 { return captionWidthWithFont(dc, s, font) }
	return macLayoutMentionParagraphs(text, p.mentionNames(), width, macRichKernPx(), measure)
}

func (p *panel) bodyTextHeight(dc uintptr, width int32, text string) int32 {
	lines := p.measureMentionLines(dc, width, text)
	h := int32(max(1, len(lines))) * dpi(macBodyLineHeightLogical)
	if h < dpi(20) {
		h = dpi(20)
	}
	return h
}

// drawMentionText renders styled tokens without ever modifying the original text.
func (p *panel) drawMentionText(dc uintptr, text string, box uiRect, baseColor, mentionColor uint32, lineH int32) int32 {
	return p.drawRichLines(dc, p.measureMentionLines(dc, box.R-box.L, text), box, baseColor, mentionColor, lineH)
}

func (p *panel) drawRichLines(dc uintptr, lines [][]richToken, box uiRect, baseColor, mentionColor uint32, lineH int32) int32 {
	return p.drawRichLinesFont(dc, lines, box, baseColor, mentionColor, lineH, panelFont)
}

func (p *panel) drawRichLinesFont(dc uintptr, lines [][]richToken, box uiRect, baseColor, mentionColor uint32, lineH int32, font uintptr) int32 {
	if lineH < dpi(16) {
		lineH = dpi(macBodyLineHeightLogical)
	}
	if font == 0 {
		font = panelFont
	}
	kern := macRichKernPx()
	y := box.T
	for _, line := range lines {
		if y >= box.B {
			break
		}
		x := box.L
		prevText := ""
		for _, tok := range line {
			clean := strings.ReplaceAll(strings.ReplaceAll(tok.Text, "\n", ""), "\r", "")
			if clean == "" {
				continue
			}
			if prevText != "" && macNeedsScriptKern(prevText, clean) {
				x += kern
			}
			tw := captionWidthWithFont(dc, clean, font)
			r := uiRect{x, y, min(box.R, x+tw+dpi(2)), min(box.B, y+lineH)}
			col := baseColor
			if tok.Mention {
				col = mentionColor
			}
			if r.R > r.L && x < box.R {
				label(dc, clean, &r, font, col, 0x824)
			}
			x += tw
			prevText = clean
		}
		y += lineH
	}
	return y
}

func (p *panel) selfPersonMap() map[string]any {
	for _, m := range p.peers {
		if str(m, "id") == p.me {
			return m
		}
	}
	return map[string]any{"name": "我", "color": "#85d4ba"}
}

func avatarRingColor(e map[string]any) uint32 {
	if c := str(e, "color"); c != "" {
		return uint32(canColor(c))
	}
	return cardBorder
}

func (p *panel) isOnlineAuthor(e map[string]any) bool {
	id := str(e, "authorId")
	if id == "" {
		id = str(e, "id")
	}
	if id == "" {
		return false
	}
	for _, m := range p.peers {
		if str(m, "id") == id {
			return true
		}
	}
	return false
}

func avatarInitialFont(side int32) uintptr {
	unit := unitScale
	if unit <= 0 {
		unit = 96
	}
	logicalSide := float64(side) * 96 / float64(unit)
	pt := max(int32(8), int32(math.Round(logicalSide*0.45)))
	return macCachedFont(pt, 600)
}

func drawMacAvatarFace(dc uintptr, person map[string]any, x, y, side int32) {
	member := macMemberColor(str(person, "color"))
	drawCircle(dc, x, y, side, member, 0, 0)
	name := strings.TrimSpace(str(person, "name"))
	initial := "?"
	if runes := []rune(name); len(runes) > 0 {
		initial = strings.ToUpper(string(runes[0]))
	}
	r := uiRect{x, y, x + side, y + side}
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	gdi.NewProc("IntersectClipRect").Call(dc, signed(r.L), signed(r.T), signed(r.R), signed(r.B))
	label(dc, initial, &r, avatarInitialFont(side), macAvatarInkColor(member), 0x25)
	gdi.NewProc("RestoreDC").Call(dc, saved)
}

// drawSoftAvatar renders Mac Avatar: optional 24%-member-color halo (side+8 when haloPad=4),
// member-color disc with contrast-safe initial, and bottomTrailing 8pt online dot with
// surface ring. Online dot never replaces the F15 unread dot.
func drawSoftAvatar(dc uintptr, person map[string]any, x, y, side, haloPad int32, online bool, bgFill uint32) {
	_ = bgFill
	member := macMemberColor(str(person, "color"))
	if haloPad > 0 {
		drawCircle(dc, x-haloPad, y-haloPad, side+2*haloPad, macAvatarHaloColor(member), 0, 0)
	}
	drawMacAvatarFace(dc, person, x, y, side)
	if online {
		outerSide, innerSide := dpi(8), dpi(5)
		ox, oy := x+side-dpi(5), y+side-dpi(5)
		drawCircle(dc, ox, oy, outerSide, cSurface, 0, 0)
		drawCircle(dc, ox+(outerSide-innerSide)/2, oy+(outerSide-innerSide)/2, innerSide, cOnline, 0, 0)
	}
}

func (p *panel) commentRootLayout(dc uintptr, rowL, rowT, rowW int32, e map[string]any) commentRootFrames {
	textW := max(dpi(60), rowW-dpi(55)-dpi(16))
	bodyH := p.bodyTextHeight(dc, textW, str(e, "body"))
	chipRows := p.reactionChipRows(dc, e, textW, false)
	base := computeCommentRootFrames(rowL, rowT, rowW, bodyH, chipRows, dpi)
	return macCommentRootFrames(base, rowL, rowT, dpi(20), dpi)
}

type chatRowFrames struct {
	byline     messageBylineFrames
	lines      [][]richToken
	grouped    bool
	showsMeta  bool
	bubble     uiRect
	body       uiRect
	metaFrame  uiRect
	addRect    tasteRect
	font       uintptr
	fillColor  uint32
	textColor  uint32
	mentionCol uint32
	chipsY     int32
	hasChips   bool
	chipsRight int32
	x          int32
	height     int32
}

func (p *panel) chatRowLayout(dc uintptr, rL, rT, rowW, index int32, e map[string]any) chatRowFrames {
	own := str(e, "authorId") == p.me && p.me != ""
	grouped := index > 0 && int(index-1) >= 0 && int(index-1) < len(p.display) && macSameChatAuthor(p.display[index-1], e)
	available := macBubbleColumnWidth(rowW, dpi(macBubbleSideInsetLogical), dpi(316), dpi(100), dpi(4))
	maxTextW := max(dpi(32), available-dpi(24))
	font := macCachedFont(13, 500) // GradientChatStyle.font: 13pt medium
	lines := p.measureMentionLinesWithFont(dc, maxTextW, str(e, "body"), font)
	measure := func(s string) int32 { return captionWidthWithFont(dc, s, font) }
	maxLineW := macRichLinesMaxWidth(lines, macRichKernPx(), measure)
	bw := macBubbleWidth(maxLineW, available, dpi(macBubblePadXLogical), dpi(32), dpi(4))
	bh := max(dpi(32), int32(max(1, len(lines)))*dpi(macBodyLineHeightLogical)+2*dpi(macBubblePadYLogical))
	sideInset := dpi(macBubbleSideInsetLogical)
	bx := rL + sideInset
	colW := max(dpi(168), bw)
	metaL := bx
	if own {
		bx = rL + rowW - sideInset - bw
		metaL = rL + rowW - sideInset - colW
	}
	metaFrame := uiRect{metaL, rT, metaL + colW, rT + dpi(24)}
	topOff := dpi(28) // 24pt metadata slot + 4pt VStack spacing
	if grouped {
		topOff = 0
	}
	bubble := uiRect{bx, rT + topOff, bx + bw, rT + topOff + bh}
	addP := macChatAddRect(bubble.L, bubble.T, bubble.R, metaFrame.R, metaFrame.T, own, grouped, dpi)
	addRect := tasteRect{addP.L, addP.T, addP.R, addP.B}
	clock := entryClockText(e)
	var byline messageBylineFrames
	if !grouped {
		byTop := metaFrame.T + dpi(2)
		byBottom := byTop + dpi(20)
		var byRow uiRect
		if own {
			// Right-aligned metadata ends 4pt before the 24pt action slot at metaFrame.R.
			byRow = uiRect{L: metaFrame.L - dpi(8), R: (metaFrame.R - dpi(28)) + dpi(8), T: byTop, B: byBottom}
		} else {
			// layoutMessageByline reserves row.R-8-24 for non-mine right bound.
			byRow = uiRect{L: metaFrame.L - dpi(8), R: (metaFrame.R - dpi(28)) + dpi(32), T: byTop, B: byBottom}
		}
		byline = layoutMessageByline(dc, byRow, str(e, "name"), clock, own)
	}
	chipsTop := bubble.B + dpi(4)
	chipAvail := chatChipAvailWidth(bubble.L, bubble.R)
	chipRows := int32(0)
	if index >= 0 && index < int32(len(p.display)) {
		chipRows = p.reactionChipRows(dc, e, chipAvail, true)
	}
	contentBottom := bubble.B
	if chipRows > 0 {
		contentBottom = chipBlockBottom(chipsTop, chipRows, dpi(22), dpi(4))
	}
	nextGrouped := int(index+1) >= 0 && int(index+1) < len(p.display) && macSameChatAuthor(e, p.display[index+1])
	gapAfter := dpi(chatRowGapLogical(nextGrouped)) // inside 4pt, cross-author 12pt
	fillCol := cSurface
	if own {
		fillCol = sageBubbleFill()
	} else if str(e, "color") != "" {
		fillCol = macBubbleFillColor(false, macMemberColor(str(e, "color"))) // 6% wash on surface
	}
	mcol := mentionAccentOn(fillCol)
	return chatRowFrames{
		byline:     byline,
		lines:      lines,
		grouped:    grouped,
		showsMeta:  !grouped,
		bubble:     bubble,
		body:       uiRect{bubble.L + dpi(macBubblePadXLogical), bubble.T + dpi(macBubblePadYLogical), bubble.R - dpi(macBubblePadXLogical), bubble.B - dpi(macBubblePadYLogical)},
		metaFrame:  metaFrame,
		addRect:    addRect,
		font:       font,
		fillColor:  fillCol,
		textColor:  cInk,
		mentionCol: mcol,
		chipsY:     chipsTop,
		hasChips:   chipRows > 0,
		chipsRight: bubble.R,
		x:          bx,
		height:     contentBottom - rT + gapAfter,
	}
}

func (p *panel) measureListItemHeight(dc uintptr, width int32, index int) int32 {
	if index < 0 || index >= len(p.display) {
		return dpi(40)
	}
	e := p.display[index]
	if p.tab == "activity" {
		return p.bodyTextHeight(dc, max(dpi(60), width-dpi(64)), str(e, "body")) + dpi(36)
	}
	if p.tab == "comments" && p.thread == 0 {
		return p.commentRootLayout(dc, 0, 0, width, e).Height
	}
	if p.tab == "comments" && p.thread > 0 {
		textW := max(dpi(60), width-dpi(48)-dpi(16))
		bh := p.bodyTextHeight(dc, textW, str(e, "body"))
		chipRows := p.reactionChipRows(dc, e, textW, false)
		// Must match vertical slots used in drawDiscussion / commentDetailReactionTargets.
		bodyBottom := dpi(32) + bh
		h := bodyBottom + dpi(8)
		if chipRows > 0 {
			h = bodyBottom + dpi(4) + chipRowsHeightPx(chipRows, dpi(22), dpi(4)) + dpi(8)
		}
		return h
	}
	return p.chatRowLayout(dc, 0, 0, width, int32(index), e).height
}

func (p *panel) replyCountForRoot(id int) int {
	count := 0
	for _, entry := range p.entries {
		if num(entry, "rootId") == id && str(entry, "kind") == "reply" {
			count++
		}
	}
	return count
}

func (p *panel) reactionTargetPendingState(target int) bool {
	active, _ := p.reactionTargetPending(target)
	return active
}

func (p *panel) reactionTargetSpinnerState(target int) bool {
	_, spinner := p.reactionTargetPending(target)
	return spinner
}

func (p *panel) drawDiscussion(d *uiDraw) {
	r, dc := d.Box, d.DC
	fill(dc, r, bg)
	if int(d.Item) < 0 || int(d.Item) >= len(p.display) {
		return
	}
	e := p.display[d.Item]
	clock := entryClockText(e)
	nameFont := macCachedFont(12, 600)
	clockFont := macCachedFont(11, 400)
	if p.tab == "activity" {
		// Panel.swift message(e, interactions:false): Avatar 24 halo true, byline + 13pt ink body.
		drawSoftAvatar(dc, e, r.L+dpi(16), r.T+dpi(8), dpi(24), dpi(4), false, bg)
		contentL := r.L + dpi(48)
		nameW := captionWidthWithFont(dc, str(e, "name"), nameFont)
		nameBox := uiRect{contentL, r.T + dpi(8), min(r.R-dpi(16), contentL+nameW), r.T + dpi(26)}
		label(dc, str(e, "name"), &nameBox, nameFont, cInk, 0x24)
		if clock != "" {
			clockW := captionWidthWithFont(dc, clock, clockFont)
			clockBox := uiRect{nameBox.R + dpi(8), r.T + dpi(8), min(r.R-dpi(16), nameBox.R+dpi(8)+clockW), r.T + dpi(26)}
			if clockBox.R > clockBox.L {
				label(dc, clock, &clockBox, clockFont, cSecondary, 0x24)
			}
		}
		body := uiRect{contentL, r.T + dpi(28), r.R - dpi(16), r.B - dpi(6)}
		p.drawMentionText(dc, str(e, "body"), body, cInk, mentionAccentOn(bg), dpi(macBodyLineHeightLogical))
		return
	}
	// Comment root: Mac rootRow is a flat padded row (16/12), layer meta above byline,
	// hairline divider below the inline reply band (not a 14pt boxed card).
	if p.tab == "comments" && p.thread == 0 {
		id := num(e, "id")
		f := p.commentRootLayout(dc, r.L, r.T, r.R-r.L, e)
		if p.replyTarget == id {
			fill(dc, uiRect{r.L + dpi(4), r.T + dpi(2), r.L + dpi(6), r.B - dpi(2)}, cAccentText)
		}
		drawSoftAvatar(dc, e, r.L+dpi(16), r.T+dpi(12), dpi(27), dpi(4), false, bg)
		layer := str(e, "layer")
		if layer == "" {
			layer = "画布"
		}
		metaText := fmt.Sprintf("#%d  %s", id, layer) // Panel.swift line 667 exact two-space separator
		metaRect := macCommentMetaRect(f, r.T, dpi)
		metaBox := uiRect{metaRect.L, metaRect.T, metaRect.R, min(metaRect.B, f.Header.T)}
		label(dc, metaText, &metaBox, microFont, cSecondary, 0x24)

		targets, texts := p.commentRootReactionTargets(dc, e, f)
		headerRightLimit := max(f.Header.L+dpi(20), targets.Add.L-dpi(8))
		clockW := int32(0)
		if clock != "" {
			clockW = captionWidthWithFont(dc, clock, clockFont)
		}
		maxNameW := max(dpi(12), headerRightLimit-f.Header.L-clockW-dpi(12))
		nameW := min(captionWidthWithFont(dc, str(e, "name"), nameFont), maxNameW)
		nameBox := uiRect{f.Header.L, f.Header.T, f.Header.L + nameW, f.Header.B}
		label(dc, str(e, "name"), &nameBox, nameFont, cInk, 0x24)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), f.Header.T, min(headerRightLimit, nameBox.R+dpi(8)+clockW), f.Header.B}
			if clockBox.R > clockBox.L {
				label(dc, clock, &clockBox, clockFont, cSecondary, 0x24)
			}
		}
		p.drawMentionText(dc, str(e, "body"), tasteToUIRect(f.Body), cInk, mentionAccentOn(bg), dpi(macBodyLineHeightLogical))
		if len(targets.Strip.Chips) > 0 {
			p.drawChipStrip(dc, e, texts, targets.Strip)
		}
		// Inline reply button: Avatar 16 on #CDE098 (ink initial), label "回复…" in quiet secondary.
		av := f.ReplyAvatar
		selfName := str(p.selfPersonMap(), "name")
		drawSoftAvatar(dc, map[string]any{"name": selfName, "color": "#CDE098"}, av.L, av.T, av.R-av.L, 0, false, bg)
		inlineFont := macCachedFont(11, 400)
		inlineW := captionWidthWithFont(dc, "回复…", inlineFont)
		replyLabelW := min(inlineW, max(int32(0), f.ReplyText.R-f.ReplyText.L))
		replyLabel := uiRect{f.ReplyText.L, f.ReplyHit.T, f.ReplyText.L + replyLabelW + dpi(4), f.ReplyHit.B}
		label(dc, "回复…", &replyLabel, inlineFont, cSecondary, 0x24)
		if n := p.replyCountForRoot(id); n > 0 {
			linkText := fmt.Sprintf("查看 %d 条回复", n)
			lw := captionWidthWithFont(dc, linkText, inlineFont)
			vr := macViewRepliesRect(f, inlineW, lw, dpi)
			if vr.R > vr.L {
				linkBox := uiRect{vr.L, vr.T, vr.R, vr.B}
				label(dc, linkText, &linkBox, inlineFont, cAccentText, 0x24)
			}
		}
		p.drawReactionEntry(dc, tasteToUIRect(targets.Add), 1, false, p.reactionTargetPendingState(id), p.reactionTargetSpinnerState(id), p.reactionTargetFailed(id))
		if unread := p.unread(id); unread {
			ux := targets.Add.R + dpi(3)
			drawCircle(dc, ux, (f.Header.T+f.Header.B)/2-dpi(3), dpi(6), cAccentText, 0, 0)
		}
		fill(dc, uiRect{r.L + dpi(52), r.B - dpi(1), r.R, r.B}, cHairline)
		return
	}
	// Comment thread detail (Panel.swift message(e, interactions:true)).
	if p.tab == "comments" && p.thread > 0 {
		drawSoftAvatar(dc, e, r.L+dpi(16), r.T+dpi(8), dpi(24), dpi(4), false, bg)
		contentL := r.L + dpi(48)
		contentR := r.R - dpi(44)
		y := r.T + dpi(8)
		nameW := min(captionWidthWithFont(dc, str(e, "name"), nameFont), max(dpi(12), contentR-contentL))
		nameBox := uiRect{contentL, y, contentL + nameW, y + dpi(18)}
		label(dc, str(e, "name"), &nameBox, nameFont, cInk, 0x24)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), y, max(nameBox.R+dpi(8), contentR), y + dpi(18)}
			if clockBox.R > clockBox.L {
				label(dc, clock, &clockBox, clockFont, cSecondary, 0x24)
			}
		}
		targets, texts := p.commentDetailReactionTargets(dc, e, r)
		id := num(e, "id")
		p.drawReactionEntry(dc, tasteToUIRect(targets.Add), 1, false, p.reactionTargetPendingState(id), p.reactionTargetSpinnerState(id), p.reactionTargetFailed(id))
		bh := p.bodyTextHeight(dc, max(dpi(60), r.R-contentL-dpi(16)), str(e, "body"))
		body := uiRect{contentL, r.T + dpi(32), r.R - dpi(16), r.T + dpi(32) + bh}
		p.drawMentionText(dc, str(e, "body"), body, cInk, mentionAccentOn(bg), dpi(macBodyLineHeightLogical))
		if len(targets.Strip.Chips) > 0 {
			p.drawChipStrip(dc, e, texts, targets.Strip)
		}
		if num(e, "id") == p.thread {
			fill(dc, uiRect{r.L, r.B - dpi(1), r.R, r.B}, cHairline)
		}
		return
	}
	alpha, offset := p.chatRowOffset(e)
	cf := p.chatRowLayout(dc, r.L, r.T, r.R-r.L, int32(d.Item), e)
	rOffset := func(rc uiRect) uiRect { return uiRect{rc.L, rc.T + offset, rc.R, rc.B + offset} }
	bubble := rOffset(cf.bubble)
	if cf.showsMeta {
		by := cf.byline
		by.avatar.T += offset
		by.avatar.B += offset
		by.name.T += offset
		by.name.B += offset
		by.clock.T += offset
		by.clock.B += offset
		drawSoftAvatar(dc, e, by.avatar.L, by.avatar.T, dpi(20), dpi(4), false, bg)
		label(dc, str(e, "name"), &by.name, nameFont, blend(bg, cInk, alpha), 0x24)
		if clock != "" && by.clock.R > by.clock.L {
			clockBox := by.clock
			label(dc, clock, &clockBox, clockFont, blend(bg, cSecondary, alpha), 0x24)
		}
	}
	// GradientChatPaint: hairline outer 15pt border on BOTH mine and theirs.
	paintBubbleSoft(dc, bubble, blend(bg, cf.fillColor, alpha), blend(bg, cHairline, alpha), dpi(macBubbleRadiusLogical))
	p.drawRichLinesFont(dc, cf.lines, rOffset(cf.body), blend(bg, cf.textColor, alpha), blend(bg, cf.mentionCol, alpha), dpi(macBodyLineHeightLogical), cf.font)
	if p.thread == 0 && (str(e, "kind") == "chat" || str(e, "kind") == "") && p.unread(num(e, "id")) {
		// GradientChatRow unread dot: 6pt accentText, offset(1,-1) from topTrailing.
		drawCircle(dc, bubble.R-dpi(5), bubble.T-dpi(1), dpi(6), cAccentText, 0, 0)
	}
	targets, texts := p.chatReactionTargets(dc, e, cf, r, offset)
	if len(targets.Strip.Chips) > 0 {
		p.drawChipStrip(dc, e, texts, targets.Strip)
	} else if targets.HasAdd {
		id := num(e, "id")
		p.drawReactionEntry(dc, tasteToUIRect(targets.Add), alpha, cf.grouped, p.reactionTargetPendingState(id), p.reactionTargetSpinnerState(id), p.reactionTargetFailed(id))
	}
}
func paintBubbleSoft(dc uintptr, r uiRect, fillColor, borderColor uint32, radius int32) {
	roundedBorder(dc, r, fillColor, borderColor, radius, dpi(1))
}
func editPlaceholderProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	orig := ui.editOriginals[h]
	result, _, _ := ui32.NewProc("CallWindowProcW").Call(orig, h, uintptr(msg), w, l)
	if (msg == 0xf || msg == 0x318) && send(h, 0xe, 0, 0) == 0 {
		if hint := ui.editHints[h]; hint != "" {
			var dc uintptr
			if msg == 0x318 {
				dc = w
			} else {
				dc, _, _ = ui32.NewProc("GetDC").Call(h)
				defer ui32.NewProc("ReleaseDC").Call(h, dc)
			}
			r := client(h)
			r.L += dpi(4)
			r.R -= dpi(4)
			label(dc, hint, &r, panelFont, muted, 0x24|0x8000)
		}
	}
	if msg == 0x7 || msg == 0x8 {
		invalidate(h)
	}
	return result
}

func discussionListProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if msg == 0x14 && len(ui.display) == 0 {
		r := client(h)
		fill(w, r, bg)
		if ui.joined && !ui.stateLoaded && time.Since(ui.joinedAt) >= 300*time.Millisecond {
			skel := cRaised
			for i := int32(0); i < 3; i++ {
				y := dpi(12) + i*dpi(82)
				drawCircle(w, dpi(16), y, dpi(27), skel, 0, 0)
				rounded(w, uiRect{dpi(55), y + dpi(2), dpi(155), y + dpi(12)}, skel, dpi(5))
				rounded(w, uiRect{dpi(55), y + dpi(20), min(r.R-dpi(16), dpi(240-i*18)), y + dpi(32)}, skel, dpi(6))
				rounded(w, uiRect{dpi(55), y + dpi(40), min(r.R-dpi(16), dpi(190)), y + dpi(52)}, skel, dpi(6))
				fill(w, uiRect{dpi(52), y + dpi(72), r.R, y + dpi(73)}, dividerBg)
			}
			return 1
		}
		if ui.joined && ui.stateLoaded {
			ui.drawEmptyState(w, r)
		}
		return 1
	}
	result, _, _ := ui32.NewProc("CallWindowProcW").Call(ui.listOriginal, h, uintptr(msg), w, l)
	if msg == 0x200 { // WM_MOUSEMOVE: repaint chip hover immediately
		invalidate(h)
	}
	if msg == 0x202 || msg == 0x205 {
		x := int32(int16(l & 0xffff))
		y := int32(int16(l >> 16 & 0xffff))
		if msg == 0x202 && len(ui.display) == 0 && ui.joined && ui.stateLoaded {
			spec, layout := ui.currentEmptySpecAndLayout(client(h))
			if action := emptyStateActionAt(x, y, layout, spec); action != "" {
				ui.handleEmptyAction(action)
			}
			return result
		}
		hit := send(h, 0x1a9, 0, l)
		index := int(hit & 0xffff)
		if hit>>16 != 0 || index >= len(ui.display) {
			return result
		}
		e := ui.display[index]
		if ui.tab == "activity" {
			return result
		}
		if msg == 0x205 {
			ui.emojiMenuFor(num(e, "id"), h)
			return result
		}
		var itemBox uiRect
		if int32(send(h, 0x198, uintptr(index), addr(&itemBox))) == -1 {
			return result
		}
		targetID := num(e, "id")
		emojis := reactionEmojisOf(ui.effectiveReactions(e))
		var rootFrames commentRootFrames
		var viewRepliesRect tasteRect
		var targets reactionTargets
		dc, _, _ := ui32.NewProc("GetDC").Call(h)
		switch {
		case ui.thread == 0 && ui.tab == "comments":
			rootFrames = ui.commentRootLayout(dc, itemBox.L, itemBox.T, itemBox.R-itemBox.L, e)
			targets, _ = ui.commentRootReactionTargets(dc, e, rootFrames)
			if n := ui.replyCountForRoot(targetID); n > 0 {
				font := macCachedFont(11, 400)
				rw := captionWidthWithFont(dc, "回复…", font)
				lw := captionWidthWithFont(dc, fmt.Sprintf("查看 %d 条回复", n), font)
				viewRepliesRect = macViewRepliesRect(rootFrames, rw, lw, dpi)
			}
		case ui.tab == "comments" && ui.thread > 0:
			targets, _ = ui.commentDetailReactionTargets(dc, e, itemBox)
		default:
			cf := ui.chatRowLayout(dc, itemBox.L, itemBox.T, itemBox.R-itemBox.L, int32(index), e)
			_, offset := ui.chatRowOffset(e)
			targets, _ = ui.chatReactionTargets(dc, e, cf, itemBox, offset)
		}
		ui32.NewProc("ReleaseDC").Call(h, dc)

		action, emoji := reactionHitAction(hitReactionTargets(x, y, targets), emojis)
		switch action {
		case "toggle":
			// Existing chip toggles via sendReaction (keeps optimistic/requestId/retry).
			ui.sendReaction(emoji, targetID)
			return result
		case "picker":
			ui.emojiMenuFor(targetID, h)
			return result
		}
		if ui.thread == 0 && ui.tab == "comments" {
			if viewRepliesRect.R > viewRepliesRect.L && pointInTasteRect(x, y, viewRepliesRect) {
				ui.openThread(targetID)
			} else if pointInTasteRect(x, y, rootFrames.ReplyHit) {
				ui.bindInlineReply(targetID)
			} else {
				ui.openThread(targetID)
			}
			return result
		}
		ui.markThreadRead(targetID)
		invalidate(h)
	}
	return result
}

// emojiMenuFor opens the full composer emoji picker in reaction mode for target.
func (p *panel) emojiMenuFor(target int, trigger uintptr) {
	if p.closed || p.leaving || target <= 0 {
		return
	}
	var box uiRect
	found := false
	listHwnd := p.controls[listID]
	if listHwnd != 0 {
		for i, e := range p.display {
			if num(e, "id") == target {
				var itemBox uiRect
				if int32(send(listHwnd, 0x198, uintptr(i), addr(&itemBox))) != -1 {
					tl := uiPoint{itemBox.L, itemBox.T}
					br := uiPoint{itemBox.R, itemBox.B}
					ui32.NewProc("ClientToScreen").Call(listHwnd, addr(&tl))
					ui32.NewProc("ClientToScreen").Call(listHwnd, addr(&br))
					box = uiRect{tl.X, tl.Y, br.X, br.Y}
					found = true
				}
				break
			}
		}
	}
	if !found {
		if trigger != 0 {
			ui32.NewProc("GetWindowRect").Call(trigger, addr(&box))
		} else {
			var pt uiPoint
			ui32.NewProc("GetCursorPos").Call(addr(&pt))
			box = uiRect{pt.X - dpi(8), pt.Y - dpi(8), pt.X + dpi(8), pt.Y + dpi(8)}
		}
	}
	p.openEmojiPickerReact(target, box)
}

func (p *panel) sendReaction(emoji string, target int) {
	if strings.TrimSpace(emoji) == "" || target <= 0 || p.closed || p.leaving {
		return
	}
	for _, outgoing := range p.reactions {
		if num(outgoing, "target") == target && str(outgoing, "text") == emoji {
			return
		}
	}
	req := newID()
	packet := map[string]any{"op": "say", "kind": "reaction", "text": emoji, "requestId": req, "target": target}
	for id, previous := range p.failedReactions {
		if num(previous, "target") == target && str(previous, "text") == emoji {
			packet = previous
			req = id
			delete(p.failedReactions, id)
			break
		}
	}
	if p.optimisticReactions == nil {
		p.optimisticReactions = map[int]map[string]bool{}
	}
	if p.optimisticReactions[target] == nil {
		p.optimisticReactions[target] = map[string]bool{}
	}
	currentMine := false
	for _, entry := range p.entries {
		if num(entry, "id") == target {
			for _, r := range p.effectiveReactions(entry) {
				if str(r, "emoji") == emoji {
					currentMine = yes(r, "mine")
				}
			}
			break
		}
	}
	p.optimisticReactions[target][emoji] = !currentMine
	invalidate(p.controls[listID])
	p.reactionFail = p.firstReactionFailure()
	if reactionSentAt == nil {
		reactionSentAt = map[string]time.Time{}
	}
	reactionSentAt[req] = time.Now()
	p.reactions[req] = packet
	p.bridge.send(packet)
	p.refresh()
}
