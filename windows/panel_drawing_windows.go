package main

import (
	"fmt"
	"math"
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
	}{{0, rgb(11, 127, 134)}, {.28, rgb(13, 148, 136)}, {.60, rgb(16, 163, 127)}, {1, rgb(31, 191, 143)}}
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
		rounded(dc, r, blend(bg, rgb(38, 38, 42), alpha), dpi(20))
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
		color := muted
		if isErr {
			color = rgb(230, 155, 76)
		}
		tr := r
		if isErr {
			drawWarnIcon(dc, r.L+dpi(7), r.T+dpi(9), color)
			tr.L += dpi(18)
		} else if p.joined && p.tab == "comments" && p.thread == 0 && p.status == "" && !p.closed && !p.recovering {
			drawLayersIcon(dc, r.L+dpi(7), (r.T+r.B)/2, muted)
			tr.L += dpi(20)
		}
		if !p.joined && p.busy && p.transferTotal > 0 {
			barTop := r.B - dpi(8)
			bar := uiRect{r.L, barTop, r.R, barTop + dpi(4)}
			rounded(dc, bar, chipMineBg, dpi(2))
			frac := math.Min(1, math.Max(0, float64(p.transferLoaded)/float64(max(1, p.transferTotal))))
			fillW := max(dpi(4), int32(math.Round(float64(bar.R-bar.L)*frac)))
			rounded(dc, uiRect{bar.L, bar.T, min(bar.R, bar.L+fillW), bar.B}, accent, dpi(2))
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
		fill(dc, r, fieldBg)
		label(dc, "×", &r, panelFont, muted, 0x25)
		return true
	}
	if id == infoActionID {
		fill(dc, r, fieldBg)
		fg := bg
		bgc := accent
		if d.State&4 != 0 && !p.recovering {
			bgc = chipBg
			fg = muted
		}
		rounded(dc, r, bgc, dpi(8))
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
		fill(dc, r, fieldBg)
		label(dc, "×", &r, panelFont, muted, 0x25)
		return true
	}
	if id == toastID {
		fill(dc, r, bg)
		roundedBorder(dc, r, fieldBg, cardBorder, dpi(12), dpi(1))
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
		roundedBorder(dc, r, fieldBg, cardBorder, dpi(12), dpi(1))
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

func (p *panel) drawReactionChips(dc uintptr, e map[string]any, x, y, maxRight int32, mineAlign bool) int32 {
	reactions := p.effectiveReactions(e)
	if len(reactions) == 0 {
		return y
	}
	curX := x
	rowY := y
	chipH := dpi(22)
	for _, r := range reactions {
		txt := fmt.Sprintf("%s %d", str(r, "emoji"), num(r, "count"))
		tw := captionWidth(dc, txt)
		cw := tw + dpi(16)
		if curX > x && curX+cw > maxRight {
			curX = x
			rowY += chipH + dpi(4)
		}
		bgColor := chipBg
		if yes(r, "mine") {
			bgColor = chipMineBg
		}
		box := uiRect{curX, rowY, min(maxRight, curX+cw), rowY + chipH}
		rounded(dc, box, bgColor, dpi(4))
		label(dc, txt, &box, smallFont, ink, 0x25)
		curX = box.R + dpi(4)
	}
	return rowY + chipH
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
		drawAvatar(dc, e, r.L+dpi(16), r.T+dpi(8), dpi(24), 0, 0)
		contentL := r.L + dpi(48)
		nameW := captionWidthWithFont(dc, str(e, "name"), smallBoldFont)
		nameBox := uiRect{contentL, r.T + dpi(8), min(r.R-dpi(16), contentL+nameW), r.T + dpi(26)}
		label(dc, str(e, "name"), &nameBox, smallBoldFont, ink, 0x8024)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), r.T + dpi(8), r.R - dpi(16), r.T + dpi(26)}
			label(dc, clock, &clockBox, smallFont, muted, 0x24)
		}
		body := uiRect{contentL, r.T + dpi(28), r.R - dpi(16), r.B - dpi(8)}
		label(dc, str(e, "body"), &body, panelFont, ink, 0x10)
		return
	}
	// Comment root list: matches Mac rootRow(e)
	if p.tab == "comments" && p.thread == 0 {
		drawAvatar(dc, e, r.L+dpi(16), r.T+dpi(12), dpi(27), 0, 0)
		contentL := r.L + dpi(55)
		contentR := r.R - dpi(28)
		y := r.T + dpi(12)
		layer := str(e, "layer")
		if layer == "" {
			layer = "画布"
		}
		meta := uiRect{contentL, y, contentR, y + dpi(15)}
		label(dc, fmt.Sprintf("#%d  %s", num(e, "id"), layer), &meta, microFont, muted, 0x8024)
		y += dpi(18)
		nameW := captionWidthWithFont(dc, str(e, "name"), smallBoldFont)
		nameBox := uiRect{contentL, y, min(contentR, contentL+nameW), y + dpi(18)}
		label(dc, str(e, "name"), &nameBox, smallBoldFont, ink, 0x8024)
		if clock != "" {
			clockBox := uiRect{nameBox.R + dpi(8), y, contentR, y + dpi(18)}
			label(dc, clock, &clockBox, smallFont, muted, 0x24)
		}
		if p.unread(num(e, "id")) {
			drawCircle(dc, r.R-dpi(22), r.T+dpi(16), dpi(6), accent, 0, 0)
		}
		y += dpi(22)
		_, bh := p.rowSize(dc, r.R-r.L, e)
		body := uiRect{contentL, y, r.R - dpi(16), min(r.B-dpi(8), y+bh)}
		label(dc, str(e, "body"), &body, panelFont, ink, 0x10|0x8000)
		y = body.B + dpi(4)
		if summary := p.entrySummary(e); summary != "" {
			footer := uiRect{contentL, y, r.R - dpi(16), r.B - dpi(8)}
			label(dc, summary, &footer, smallFont, muted, 0x24)
		}
		fill(dc, uiRect{r.L + dpi(52), r.B - dpi(1), r.R, r.B}, dividerBg)
		return
	}
	// Comment thread detail: matches Mac conversation(root) + message(e, interactions: true)
	if p.tab == "comments" && p.thread > 0 {
		drawAvatar(dc, e, r.L+dpi(16), r.T+dpi(10), dpi(24), 0, 0)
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
		y += dpi(22)
		_, bh := p.rowSize(dc, r.R-r.L, e)
		body := uiRect{contentL, y, r.R - dpi(16), min(r.B-dpi(8), y+bh)}
		label(dc, str(e, "body"), &body, panelFont, ink, 0x10)
		y = body.B + dpi(6)
		if len(p.effectiveReactions(e)) > 0 {
			p.drawReactionChips(dc, e, contentL, y, r.R-dpi(16), false)
		}
		if num(e, "id") == p.thread {
			fill(dc, uiRect{r.L, r.B - dpi(1), r.R, r.B}, dividerBg)
		}
		return
	}
	// Chat room & chat thread: matches Mac GradientChatThread
	own := str(e, "authorId") == p.me
	bw, bh := p.rowSize(dc, r.R-r.L, e)
	sideInset := dpi(16)
	x := r.L + sideInset
	if own {
		x = r.R - bw - sideInset
	}
	alpha := 1.0
	if at, ok := p.arrivals[num(e, "id")]; ok {
		alpha = math.Min(1, time.Since(at).Seconds()/.44)
	}
	if p.reduceMotion {
		alpha = 1
	}
	offset := int32(math.Round(-8 * (1 - alpha)))
	y := r.T + dpi(6) + offset
	bylineRow := uiRect{r.L + dpi(8), y, r.R - dpi(8), y + dpi(20)}
	byline := layoutMessageByline(dc, bylineRow, str(e, "name"), clock, own)
	drawAvatar(dc, e, byline.avatar.L, byline.avatar.T, dpi(20), 0, 0)
	nameRect, clockRect := byline.name, byline.clock
	label(dc, str(e, "name"), &nameRect, smallBoldFont, blend(bg, ink, alpha), 0x8024)
	if clock != "" {
		label(dc, clock, &clockRect, smallFont, blend(bg, muted, alpha), 0x24)
	}
	if p.thread > 0 {
		drawSmileIcon(dc, r.R-dpi(26), y+dpi(10), accent)
	}
	bubble := uiRect{x, y + dpi(24), x + bw, y + dpi(24) + bh}
	body := bubble
	paintChat(dc, bubble, own, alpha, client(d.Window).B)
	body.L += dpi(12)
	body.R -= dpi(12)
	body.T += dpi(8)
	textColor := rgb(244, 244, 245)
	if own {
		textColor = rgb(255, 255, 255)
	}
	label(dc, str(e, "body"), &body, panelFont, blend(bg, textColor, alpha), 0x10)
	if p.thread == 0 && p.unread(num(e, "id")) {
		drawCircle(dc, bubble.R-dpi(4), bubble.T-dpi(2), dpi(6), accent, 0, 0)
	}
	if p.thread > 0 && len(p.effectiveReactions(e)) > 0 {
		p.drawReactionChips(dc, e, x, bubble.B+dpi(6), r.R-sideInset, own)
	} else if summary := p.entrySummary(e); summary != "" {
		footer := uiRect{x + dpi(4), bubble.B + dpi(4), r.R - sideInset, r.B}
		flags := uint32(0x24)
		if own {
			footer.L = r.L + sideInset
			flags = 0x26
		}
		label(dc, summary, &footer, smallFont, muted, flags)
	}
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
			label(dc, hint, &r, panelFont, rgb(120, 125, 126), 0x24|0x8000)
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
		skel := rgb(45, 47, 49)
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
		if msg == 0x205 || x > client(h).R-dpi(32) {
			ui.emojiMenuFor(num(e, "id"), h)
			return result
		}
		if ui.thread == 0 && ui.tab == "comments" {
			ui.openThread(num(e, "id"))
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
