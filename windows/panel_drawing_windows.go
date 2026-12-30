package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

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
	if !mine {
		rounded(dc, r, blend(bg, cSurface, alpha), dpi(20))
		return
	}
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	region, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(signed(r.L), signed(r.T), signed(r.R+1), signed(r.B+1), signed(dpi(40)), signed(dpi(40)))
	gdi.NewProc("ExtSelectClipRgn").Call(dc, region, 1)
	for y := r.T; y < r.B; y += dpi(2) {
		fill(dc, uiRect{r.L, y, r.R, min(r.B, y+dpi(2))}, blend(bg, chatColor(float64(y)/float64(max(1, viewport))), alpha))
	}
	gdi.NewProc("RestoreDC").Call(dc, saved)
	gdi.NewProc("DeleteObject").Call(region)
}
func drawBell(dc uintptr, r uiRect, unread bool) {
	cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(max(int32(1), dpi(1))), uintptr(ink))
	oldPen, _, _ := selectGDI.Call(dc, pen)
	hollow, _, _ := gdi.NewProc("GetStockObject").Call(5)
	oldBrush, _, _ := selectGDI.Call(dc, hollow)
	gdi.NewProc("RoundRect").Call(dc, signed(cx-dpi(5)), signed(cy-dpi(7)), signed(cx+dpi(5)), signed(cy+dpi(4)), signed(dpi(8)), signed(dpi(8)))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx-dpi(7)), signed(cy+dpi(4)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx+dpi(7)), signed(cy+dpi(4)))
	selectGDI.Call(dc, oldBrush)
	selectGDI.Call(dc, oldPen)
	gdi.NewProc("DeleteObject").Call(pen)
	rounded(dc, uiRect{cx - dpi(1), cy + dpi(6), cx + dpi(2), cy + dpi(8)}, ink, dpi(2))
	if unread {
		drawCircle(dc, r.R-dpi(8), r.T+dpi(4), dpi(6), accent, 0, 0)
	}
}
func (p *panel) drawFeedback(d *uiDraw) bool {
	id, dc, r := int(d.ID), d.DC, d.Box
	if id == statusID {
		fill(dc, r, bg)
		text := getText(d.Window)
		if text == "" {
			return true
		}
		isErr := p.issue != "" || p.errors[p.key()] != "" || p.reactionFail != nil
		if p.spectator && !isErr {
			pillW := min(r.R-r.L, captionWidthWithFont(dc, text, smallFont)+dpi(18))
			pillH := min(r.B-r.T, dpi(22))
			pill := uiRect{r.L, (r.T + r.B - pillH) / 2, r.L + pillW, (r.T + r.B + pillH) / 2}
			rounded(dc, pill, cAccentFill, pillH/2)
			ti := pill
			ti.L += dpi(9)
			ti.R -= dpi(9)
			label(dc, text, &ti, smallFont, cInk, 0x24|0x8000)
			return true
		}
		color := cSecondary
		if isErr {
			color = cCoralInk
		}
		tr := r
		if isErr {
			drawWarnIcon(dc, r.L+dpi(7), (r.T+r.B)/2, color)
			tr.L += dpi(18)
		} else if p.joined && p.tab == "comments" && p.thread == 0 && p.status == "" && !p.closed && !p.recovering {
			drawLayersIcon(dc, r.L+dpi(7), (r.T+r.B)/2, cSecondary)
			tr.L += dpi(20)
		}
		if !p.joined && p.busy && p.transferTotal > 0 {
			barTop := r.B - dpi(8)
			bar := uiRect{r.L, barTop, r.R, barTop + dpi(4)}
			rounded(dc, bar, cRaised, dpi(2))
			frac := math.Min(1, math.Max(0, float64(p.transferLoaded)/float64(max(1, p.transferTotal))))
			fillW := max(dpi(4), int32(math.Round(float64(bar.R-bar.L)*frac)))
			rounded(dc, uiRect{bar.L, bar.T, min(bar.R, bar.L+fillW), bar.B}, cAccentFill, dpi(2))
			tr.B = barTop - dpi(4)
		}
		flags := uint32(0x10 | 0x8000)
		if p.joined && !isErr {
			flags = 0x24 | 0x8000
		}
		label(dc, text, &tr, smallFont, color, flags)
		return true
	}
	if id == infoCloseID {
		fill(dc, r, cSurface)
		label(dc, "×", &r, panelFont, cSecondary, 0x25)
		return true
	}
	if id == replyCancelID {
		fill(dc, r, chipMineBg)
		rounded(dc, r, chipMineBg, dpi(9))
		label(dc, "取消", &r, smallFont, accent, 0x25)
		return true
	}
	if id == infoActionID {
		fill(dc, r, fieldBg)
		fg := cInk
		bgc := cAccentFill
		if d.State&4 != 0 && !p.recovering {
			bgc = cRaised
			fg = cSecondary
			roundedBorder(dc, r, bgc, cHairline, dpi(10), dpi(1))
		} else {
			rounded(dc, r, bgc, dpi(10))
		}
		if p.resumeWait.update(p.recovering, time.Now()) {
			angle := -math.Pi / 2
			if !p.reduceMotion {
				angle += float64(time.Now().UnixMilli()%900) * (2 * math.Pi / 900)
			}
			drawWaitArc(dc, (r.L+r.R)/2, (r.T+r.B)/2, angle, fg)
		} else {
			label(dc, getText(d.Window), &r, panelBoldFont, fg, 0x25)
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
		for _, x := range []int32{cx - dpi(5), cx, cx + dpi(5)} {
			drawCircle(dc, x-dpi(1), cy-dpi(1), dpi(3), accent, 0, 0)
		}
		return true
	}
	if id == historyCloseID || id >= noticeCloseFirstID && id < noticeCloseFirstID+3 {
		fill(dc, r, cSurface)
		label(dc, "×", &r, panelFont, cSecondary, 0x25)
		return true
	}
	if id == toastID {
		fill(dc, r, bg)
		roundedBorder(dc, r, cSurface, cHairline, dpi(14), dpi(1))
		text := "已复制房间令牌"
		tw := captionWidthWithFont(dc, text, panelFont)
		iconW := dpi(14)
		totalW := iconW + dpi(6) + tw
		startX := r.L + (r.R-r.L-totalW)/2
		checkRect := uiRect{startX, r.T, startX + iconW, r.B}
		label(dc, "✓", &checkRect, panelBoldFont, accent, 0x25)
		textRect := uiRect{startX + iconW + dpi(6), r.T, r.R - dpi(12), r.B}
		label(dc, text, &textRect, panelFont, ink, 0x24)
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
		roundedBorder(dc, r, cSurface, cHairline, dpi(14), dpi(1))
		drawAvatar(dc, map[string]any{"name": n.author, "color": n.color}, dpi(12), dpi(12), dpi(24), 0, 0)
		clock := formatClock(n.timestamp)
		clockW := int32(0)
		if clock != "" {
			clockW = captionWidth(dc, clock)
			cr := uiRect{r.R - dpi(36) - clockW, dpi(12), r.R - dpi(36), dpi(36)}
			label(dc, clock, &cr, smallFont, muted, 0x24)
		}
		titleRight := r.R - dpi(40) - clockW
		title := uiRect{dpi(44), dpi(12), max(dpi(44), titleRight), dpi(36)}
		label(dc, n.author, &title, panelBoldFont, ink, 0x8024)
		body := uiRect{dpi(12), dpi(42), r.R - dpi(12), dpi(68)}
		label(dc, n.body, &body, panelFont, ink, 0x8020)
		action := uiRect{dpi(12), dpi(70), r.R - dpi(12), r.B - dpi(8)}
		label(dc, "打开讨论", &action, smallFont, accent, 0x24)
		return true
	}
	if id == historyListID {
		fill(dc, r, fieldBg)
		if int(d.Item) >= len(p.inbox.history) {
			return true
		}
		n := p.inbox.history[d.Item]
		drawAvatar(dc, map[string]any{"name": n.author, "color": n.color}, r.L+dpi(8), r.T+dpi(10), dpi(24), 0, 0)
		clock := formatClock(n.timestamp)
		clockW := int32(0)
		if clock != "" {
			clockW = captionWidth(dc, clock)
			cr := uiRect{r.R - dpi(18) - clockW, r.T + dpi(8), r.R - dpi(18), r.T + dpi(26)}
			label(dc, clock, &cr, smallFont, muted, 0x24)
		}
		title := uiRect{r.L + dpi(40), r.T + dpi(8), max(r.L+dpi(40), r.R-dpi(24)-clockW), r.T + dpi(26)}
		label(dc, n.author, &title, panelBoldFont, ink, 0x8024)
		body := uiRect{r.L + dpi(40), r.T + dpi(28), r.R - dpi(16), r.B - dpi(6)}
		label(dc, n.body, &body, smallFont, muted, 0x10|0x8000)
		if !n.read {
			drawCircle(dc, r.R-dpi(12), r.T+dpi(14), dpi(6), accent, 0, 0)
		}
		fill(dc, uiRect{r.L + dpi(8), r.B - dpi(1), r.R - dpi(8), r.B}, dividerBg)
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
		widths = append(widths, max(dpi(32), captionWidth(dc, txt)+dpi(16)))
	}
	texts = append(texts, "+")
	widths = append(widths, dpi(24))
	return texts, widths
}

func (p *panel) reactionChipRows(dc uintptr, e map[string]any, maxWidth int32) int32 {
	_, widths := p.reactionChipTextsAndWidths(dc, e)
	return wrapChipRows(widths, maxWidth, dpi(6))
}

func (p *panel) drawReactionChips(dc uintptr, e map[string]any, x, y, maxRight int32, mineAlign bool) int32 {
	texts, widths := p.reactionChipTextsAndWidths(dc, e)
	avail := chatChipAvailWidth(x, maxRight)
	if len(texts) == 0 || avail <= 0 {
		return y
	}
	chipH := dpi(22)
	xs, rows := chipLayoutPositions(widths, avail, dpi(6))
	maxRow := int32(0)
	reactions := p.effectiveReactions(e)
	for i, txt := range texts {
		if rows[i] > maxRow {
			maxRow = rows[i]
		}
		box := uiRect{x + xs[i], y + rows[i]*(chipH+dpi(4)), min(maxRight, x+xs[i]+widths[i]), y + rows[i]*(chipH+dpi(4)) + chipH}
		if i < len(reactions) {
			if yes(reactions[i], "mine") {
				roundedBorder(dc, box, cMineChip, cAccentText, chipH/2, dpi(1))
			} else {
				roundedBorder(dc, box, cSurface, cHairline, chipH/2, dpi(1))
			}
			label(dc, txt, &box, smallFont, cInk, 0x25)
		} else {
			roundedBorder(dc, box, bg, cHairline, chipH/2, dpi(1))
			label(dc, txt, &box, smallFont, cSecondary, 0x25)
		}
	}
	return y + chipRowsHeightPx(maxRow+1, chipH, dpi(4))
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
	measure := func(s string) int32 { return captionWidthWithFont(dc, s, panelFont) }
	return layoutRichLines(tokenizeMentions(text, mentionHighlightRanges(text, p.mentionNames())), width, measure)
}

func (p *panel) bodyTextHeight(dc uintptr, width int32, text string) int32 {
	lines := p.measureMentionLines(dc, width, text)
	h := int32(len(lines)) * dpi(19)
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
	if lineH < dpi(16) {
		lineH = dpi(19)
	}
	y := box.T
	for _, line := range lines {
		if y >= box.B {
			break
		}
		x := box.L
		for _, tok := range line {
			tw := captionWidthWithFont(dc, tok.Text, panelFont)
			r := uiRect{x, y, min(box.R, x+tw), min(box.B, y+lineH)}
			col := baseColor
			if tok.Mention {
				col = mentionColor
			}
			if r.R > r.L {
				label(dc, tok.Text, &r, panelFont, col, 0x824)
			}
			x += tw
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

// drawSoftAvatar renders a pastel halo ring + member-color avatar + optional online dot.
// bgFill is the surface behind the avatar so the online dot's outer ring blends in.
// Online dot never replaces the F15 unread dot.
func drawSoftAvatar(dc uintptr, person map[string]any, x, y, side, haloPad int32, online bool, bgFill uint32) {
	ring := pastelRingFor(str(person, "name"))
	if haloPad > 0 {
		drawCircle(dc, x-haloPad, y-haloPad, side+2*haloPad, ring, ring, 0)
	}
	drawAvatar(dc, person, x, y, side, bgFill, 0)
	if online {
		r := max(int32(2), dpi(3))
		pad := dpi(1)
		cx := x + side - dpi(2)
		cy := y + side - dpi(2)
		drawCircle(dc, cx-r-pad, cy-r-pad, 2*(r+pad), bgFill, bgFill, 0)
		drawCircle(dc, cx-r, cy-r, 2*r, cOnline, cOnline, 0)
	}
}

func (p *panel) commentRootLayout(dc uintptr, rowL, rowT, rowW int32, e map[string]any) commentRootFrames {
	textW := max(dpi(60), rowW-dpi(50)-dpi(16))
	bodyH := p.bodyTextHeight(dc, textW, str(e, "body"))
	chipRows := p.reactionChipRows(dc, e, textW)
	return computeCommentRootFrames(rowL, rowT, rowW, bodyH, chipRows, dpi)
}

type chatRowFrames struct {
	byline     messageBylineFrames
	lines      [][]richToken
	grouped    bool
	bubble     uiRect
	body       uiRect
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
	own := str(e, "authorId") == p.me
	grouped := p.thread == 0 && index > 0 && index-1 < int32(len(p.display)) && sameAuthorGroup(p.display[index-1], e)
	available := max(dpi(72), rowW-dpi(48))
	available = min(dpi(316), available)
	maxTextW := max(dpi(32), available-dpi(24))
	lines := p.measureMentionLines(dc, maxTextW, str(e, "body"))
	measure := func(s string) int32 { return captionWidthWithFont(dc, s, panelFont) }
	maxLineW := int32(0)
	for _, line := range lines {
		w := int32(0)
		for _, t := range line {
			w += measure(t.Text)
		}
		if w > maxLineW {
			maxLineW = w
		}
	}
	bw := min(available, max(dpi(48), maxLineW+dpi(24)))
	bh := max(dpi(32), int32(max(1, len(lines)))*dpi(19)+dpi(16))
	sideInset := dpi(16)
	bx := rL + sideInset
	if own {
		bx = rL + rowW - bw - sideInset
	}
	topOff := dpi(26)
	bylineRow := uiRect{rL + dpi(8), rT + dpi(2), rL + rowW - dpi(8), rT + dpi(22)}
	if grouped {
		topOff = 0
	}
	bubble := uiRect{bx, rT + topOff, bx + bw, rT + topOff + bh}
	chipsTop := bubble.B + dpi(5)
	chipAvail := chatChipAvailWidth(bubble.L, bubble.R)
	chipRows := int32(0)
	if index >= 0 && index < int32(len(p.display)) {
		chipRows = p.reactionChipRows(dc, e, chipAvail)
	}
	contentBottom := bubble.B
	if chipRows > 0 {
		contentBottom = chipBlockBottom(chipsTop, chipRows, dpi(22), dpi(4))
	}
	nextGrouped := p.thread == 0 && index+1 < int32(len(p.display)) && sameAuthorGroup(e, p.display[index+1])
	gapAfter := dpi(chatRowGapLogical(nextGrouped))
	fillCol := peerBubbleFill(0)
	if str(e, "color") != "" {
		fillCol = peerBubbleFill(uint32(canColor(str(e, "color"))))
	}
	if own {
		fillCol = sageBubbleFill()
	}
	mcol := mentionAccentOn(fillCol)
	return chatRowFrames{
		byline:     layoutMessageByline(dc, bylineRow, str(e, "name"), "", own),
		grouped:    grouped,
		bubble:     bubble,
		body:       uiRect{bubble.L + dpi(12), bubble.T + dpi(8), bubble.R - dpi(12), bubble.B - dpi(8)},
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
		return p.bodyTextHeight(dc, max(dpi(60), width-dpi(64)), str(e, "body")) + dpi(38)
	}
	if p.tab == "comments" && p.thread == 0 {
		return p.commentRootLayout(dc, 0, 0, width, e).Height
	}
	if p.tab == "comments" && p.thread > 0 {
		textW := max(dpi(60), width-dpi(48)-dpi(16))
		bh := p.bodyTextHeight(dc, textW, str(e, "body"))
		chipRows := p.reactionChipRows(dc, e, textW)
		// Draw places body at r.T+32, chips at body.B+4 (chipH 22 / gap 4), bottom pad 8.
		bodyBottom := dpi(32) + bh
		h := bodyBottom + dpi(8)
		if chipRows > 0 {
			h = bodyBottom + dpi(4) + chipRowsHeightPx(chipRows, dpi(22), dpi(4)) + dpi(8)
		}
		return h
	}
	return p.chatRowLayout(dc, 0, 0, width, int32(index), e).height
}

func (p *panel) drawDiscussion(d *uiDraw) {
	r, dc := d.Box, d.DC
	fill(dc, r, bg)
	if int(d.Item) >= len(p.display) {
		return
	}
	e := p.display[d.Item]
	clock := ""
	if timestamp, ok := e["time"].(float64); ok {
		clock = formatClock(timestamp)
	}
	// Activity tab: matches Mac message(e, interactions: false)
	if p.tab == "activity" {
		drawSoftAvatar(dc, e, r.L+dpi(16), r.T+dpi(8), dpi(24), dpi(2), p.isOnlineAuthor(e), bg)
		contentL := r.L + dpi(48)
		nameW := captionWidthWithFont(dc, str(e, "name"), smallBoldFont)
		nameBox := uiRect{contentL, r.T + dpi(8), min(r.R-dpi(16), contentL+nameW), r.T + dpi(26)}
		label(dc, str(e, "name"), &nameBox, smallBoldFont, ink, 0x8024)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), r.T + dpi(8), r.R - dpi(16), r.T + dpi(26)}
			label(dc, clock, &clockBox, smallFont, muted, 0x24)
		}
		body := uiRect{contentL, r.T + dpi(28), r.R - dpi(16), r.B - dpi(6)}
		p.drawMentionText(dc, str(e, "body"), body, cInk, mentionAccentOn(bg), dpi(19))
		return
	}
	// Comment root card: warm surface, 14pt radius, hairline border, inline reply row.
	if p.tab == "comments" && p.thread == 0 {
		id := num(e, "id")
		f := p.commentRootLayout(dc, r.L, r.T, r.R-r.L, e)
		cardFill, cardEdge := cSurface, cHairline
		if p.replyTarget == id {
			cardFill, cardEdge = cMineChip, cAccentText
		}
		cardRect := uiRect{r.L + dpi(8), r.T + dpi(2), r.R - dpi(8), f.ReplyHit.B + dpi(2)}
		roundedBorder(dc, cardRect, cardFill, cardEdge, dpi(14), dpi(1))
		drawSoftAvatar(dc, e, r.L+dpi(15), f.Header.T+dpi(1), dpi(26), dpi(2), p.isOnlineAuthor(e), cardFill)
		contentR := r.R - dpi(16)
		layer := str(e, "layer")
		if layer == "" {
			layer = "画布"
		}
		metaText := fmt.Sprintf("#%d · %s", id, layer)
		metaW := captionWidthWithFont(dc, metaText, microFont)
		metaRight := contentR
		if p.unread(id) {
			metaRight -= dpi(16)
			drawCircle(dc, r.R-dpi(20), f.Header.T+dpi(9), dpi(6), cAccentText, 0, 0)
		}
		metaMinL := f.Header.L + (metaRight-f.Header.L)/2
		metaBox := uiRect{max(metaMinL, metaRight-metaW), f.Header.T, metaRight, f.Header.B}
		label(dc, metaText, &metaBox, microFont, muted, 0x8026)
		nameR := f.Header.L
		clockW := int32(0)
		if clock != "" {
			clockW = captionWidth(dc, clock)
		}
		maxNameW := max(dpi(20), metaBox.L-f.Header.L-dpi(4))
		if clock != "" {
			maxNameW = max(dpi(20), metaBox.L-f.Header.L-clockW-dpi(16))
		}
		nameW := min(captionWidthWithFont(dc, str(e, "name"), smallBoldFont), maxNameW)
		nameBox := uiRect{nameR, f.Header.T, nameR + nameW, f.Header.B}
		label(dc, str(e, "name"), &nameBox, smallBoldFont, ink, 0x8024)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), f.Header.T, min(metaBox.L-dpi(4), nameBox.R+dpi(8)+clockW), f.Header.B}
			if clockBox.R > clockBox.L {
				label(dc, clock, &clockBox, smallFont, muted, 0x24)
			}
		}
		p.drawMentionText(dc, str(e, "body"), tasteToUIRect(f.Body), cInk, mentionAccentOn(cardFill), dpi(19))
		if f.Chips.B > f.Chips.T {
			p.drawReactionChips(dc, e, f.Chips.L, f.Chips.T, f.Chips.R, false)
		}
		fill(dc, uiRect{cardRect.L + dpi(10), f.ReplyHit.T, cardRect.R - dpi(10), f.ReplyHit.T + dpi(1)}, cHairline)
		av := f.ReplyAvatar
		drawSoftAvatar(dc, p.selfPersonMap(), av.L, av.T, av.R-av.L, dpi(1), false, cardFill)
		rt := tasteToUIRect(f.ReplyText)
		if p.replyTarget == id {
			label(dc, replyBoundChipText(id, str(e, "name")), &rt, smallFont, cAccentText, 0x24)
		} else {
			label(dc, "回复 "+str(e, "name")+"…", &rt, smallFont, cSecondary, 0x24)
		}
		return
	}
	// Comment thread detail (explicit subpage from canvas pin / notification).
	if p.tab == "comments" && p.thread > 0 {
		drawSoftAvatar(dc, e, r.L+dpi(14), r.T+dpi(10), dpi(24), dpi(2), p.isOnlineAuthor(e), bg)
		contentL := r.L + dpi(48)
		contentR := r.R - dpi(44)
		y := r.T + dpi(10)
		nameW := captionWidthWithFont(dc, str(e, "name"), smallBoldFont)
		nameBox := uiRect{contentL, y, min(contentR, contentL+nameW), y + dpi(18)}
		label(dc, str(e, "name"), &nameBox, smallBoldFont, ink, 0x8024)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), y, contentR, y + dpi(18)}
			label(dc, clock, &clockBox, smallFont, muted, 0x24)
		}
		drawSmileIcon(dc, r.R-dpi(26), y+dpi(9), accent)
		bh := p.bodyTextHeight(dc, max(dpi(60), r.R-contentL-dpi(16)), str(e, "body"))
		body := uiRect{contentL, r.T + dpi(32), r.R - dpi(16), r.T + dpi(32) + bh}
		p.drawMentionText(dc, str(e, "body"), body, cInk, mentionAccentOn(bg), dpi(19))
		cy := body.B + dpi(4)
		if len(p.effectiveReactions(e)) > 0 {
			p.drawReactionChips(dc, e, contentL, cy, r.R-dpi(16), false)
		}
		if num(e, "id") == p.thread {
			fill(dc, uiRect{r.L, r.B - dpi(1), r.R, r.B}, dividerBg)
		}
		return
	}
	// Chat bubbles: soft sage for mine, 10% member wash for peers, grouped spacing.
	own := str(e, "authorId") == p.me
	alpha := 1.0
	if at, ok := p.arrivals[num(e, "id")]; ok {
		alpha = math.Min(1, time.Since(at).Seconds()/.44)
	}
	if p.reduceMotion {
		alpha = 1
	}
	cf := p.chatRowLayout(dc, r.L, r.T, r.R-r.L, int32(d.Item), e)
	offset := int32(math.Round(-6 * (1 - alpha)))
	rOffset := func(rc uiRect) uiRect { return uiRect{rc.L, rc.T + offset, rc.R, rc.B + offset} }
	bubble := rOffset(cf.bubble)
	if !cf.grouped {
		by := cf.byline
		by.avatar.T += offset
		by.avatar.B += offset
		by.name.T += offset
		by.name.B += offset
		by.clock.T += offset
		by.clock.B += offset
		drawSoftAvatar(dc, e, by.avatar.L, by.avatar.T, dpi(20), dpi(2), p.isOnlineAuthor(e), bg)
		label(dc, str(e, "name"), &by.name, smallBoldFont, blend(bg, ink, alpha), 0x8024)
		if clock != "" {
			clockBox := by.clock
			label(dc, clock, &clockBox, smallFont, blend(bg, muted, alpha), 0x24)
		}
	}
	if own {
		paintBubbleSoft(dc, bubble, blend(bg, cf.fillColor, alpha), blend(bg, cf.fillColor, alpha), dpi(18))
	} else {
		paintBubbleSoft(dc, bubble, blend(bg, cf.fillColor, alpha), blend(bg, cHairline, alpha), dpi(18))
	}
	p.drawRichLines(dc, cf.lines, rOffset(cf.body), blend(bg, cf.textColor, alpha), blend(bg, cf.mentionCol, alpha), dpi(19))
	if p.thread == 0 && p.unread(num(e, "id")) {
		drawCircle(dc, bubble.R-dpi(4), bubble.T-dpi(2), dpi(6), cAccentText, 0, 0)
	}
	if cf.hasChips {
		p.drawReactionChips(dc, e, bubble.L, cf.chipsY+offset, bubble.R, own)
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
			r.L += dpi(8)
			r.R -= dpi(8)
			label(dc, hint, &r, panelFont, muted, 0x24|0x8000)
		}
	}
	if msg == 0x7 || msg == 0x8 {
		invalidate(h)
	}
	return result
}

func discussionListProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if msg == 0x14 && len(ui.display) == 0 && !ui.stateLoaded && ui.joined && time.Since(ui.joinedAt) >= 300*time.Millisecond {
		r := client(h)
		fill(w, r, bg)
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
	result, _, _ := ui32.NewProc("CallWindowProcW").Call(ui.listOriginal, h, uintptr(msg), w, l)
	if msg == 0x202 || msg == 0x205 {
		hit := send(h, 0x1a9, 0, l)
		index := int(hit & 0xffff)
		if hit>>16 != 0 || index >= len(ui.display) {
			return result
		}
		e := ui.display[index]
		x := int32(int16(l & 0xffff))
		if ui.thread == 0 && ui.tab == "comments" && msg == 0x202 {
			var itemBox uiRect
			if int32(send(h, 0x198, uintptr(index), addr(&itemBox))) == -1 {
				return result
			}
			y := int32(int16(l >> 16 & 0xffff))
			dc, _, _ := ui32.NewProc("GetDC").Call(h)
			f := ui.commentRootLayout(dc, itemBox.L, itemBox.T, itemBox.R-itemBox.L, e)
			ui32.NewProc("ReleaseDC").Call(h, dc)
			switch classifyCommentRootClick(x, y, f) {
			case "reply":
				ui.bindInlineReply(num(e, "id"))
			case "react":
				ui.emojiMenuFor(num(e, "id"), h)
			default:
				if x > client(h).R-dpi(32) {
					ui.emojiMenuFor(num(e, "id"), h)
				} else {
					ui.openThread(num(e, "id"))
				}
			}
			return result
		}
		if msg == 0x205 || x > client(h).R-dpi(32) {
			ui.emojiMenuFor(num(e, "id"), h)
			return result
		}
		if ui.thread == 0 && ui.tab == "comments" {
			ui.bindInlineReply(num(e, "id"))
		} else if ui.thread == 0 && ui.tab == "chat" {
			ui.markThreadRead(num(e, "id"))
			invalidate(h)
		}
	}
	return result
}
func (p *panel) emojiMenuFor(target int, trigger uintptr) {
	if p.closed || p.leaving {
		return
	}
	menu, _, _ := ui32.NewProc("CreatePopupMenu").Call()
	defer ui32.NewProc("DestroyMenu").Call(menu)
	symbols := []string{"👍", "❤️", "🎉", "👀", "✅"}
	for i, e := range symbols {
		ui32.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), addr(ptr(e)))
	}
	var pt uiPoint
	ui32.NewProc("GetCursorPos").Call(addr(&pt))
	var triggerBox uiRect
	ui32.NewProc("GetWindowRect").Call(trigger, addr(&triggerBox))
	if pt.X < triggerBox.L || pt.X > triggerBox.R || pt.Y < triggerBox.T || pt.Y > triggerBox.B {
		pt = uiPoint{triggerBox.R, triggerBox.T - dpi(8)}
	} else {
		pt.Y += dpi(8)
	}
	choice, _, _ := ui32.NewProc("TrackPopupMenu").Call(menu, 0x120, signed(pt.X), signed(pt.Y), 0, p.h, 0)
	if choice == 0 || int(choice) > len(symbols) {
		return
	}
	for _, outgoing := range p.reactions {
		if num(outgoing, "target") == target && str(outgoing, "text") == symbols[choice-1] {
			return
		}
	}
	req := newID()
	packet := map[string]any{"op": "say", "kind": "reaction", "text": symbols[choice-1], "requestId": req}
	if target > 0 {
		packet["target"] = target
	}
	for id, previous := range p.failedReactions {
		if num(previous, "target") == target && str(previous, "text") == symbols[choice-1] {
			packet = previous
			req = id
			delete(p.failedReactions, id)
			break
		}
	}
	if target > 0 {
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
					if str(r, "emoji") == symbols[choice-1] {
						currentMine = yes(r, "mine")
					}
				}
				break
			}
		}
		p.optimisticReactions[target][symbols[choice-1]] = !currentMine
		invalidate(p.controls[listID])
	}
	p.reactionFail = p.firstReactionFailure()
	p.reactions[req] = packet
	p.bridge.send(packet)
}
