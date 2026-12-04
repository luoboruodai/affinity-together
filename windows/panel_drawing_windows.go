package main

import (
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
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, signed(dpi(1)), uintptr(muted))
	oldPen, _, _ := selectGDI.Call(dc, pen)
	hollow, _, _ := gdi.NewProc("GetStockObject").Call(5)
	oldBrush, _, _ := selectGDI.Call(dc, hollow)
	gdi.NewProc("RoundRect").Call(dc, signed(cx-dpi(5)), signed(cy-dpi(7)), signed(cx+dpi(5)), signed(cy+dpi(4)), signed(dpi(8)), signed(dpi(8)))
	gdi.NewProc("MoveToEx").Call(dc, signed(cx-dpi(7)), signed(cy+dpi(5)), 0)
	gdi.NewProc("LineTo").Call(dc, signed(cx+dpi(7)), signed(cy+dpi(5)))
	selectGDI.Call(dc, oldBrush)
	selectGDI.Call(dc, oldPen)
	gdi.NewProc("DeleteObject").Call(pen)
	rounded(dc, uiRect{cx - dpi(1), cy + dpi(7), cx + dpi(2), cy + dpi(9)}, muted, dpi(2))
	if unread {
		rounded(dc, uiRect{r.R - dpi(7), r.T + dpi(3), r.R - dpi(1), r.T + dpi(9)}, accent, dpi(3))
	}
}
func (p *panel) drawFeedback(d *uiDraw) bool {
	id, dc, r := int(d.ID), d.DC, d.Box
	if id == statusID {
		fill(dc, r, bg)
		color := muted
		if p.issue != "" || p.errors[p.key()] != "" || p.reactionFail != nil {
			color = rgb(230, 155, 76)
		}
		label(dc, getText(d.Window), &r, smallFont, color, 0x10|0x8000)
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
			rounded(dc, uiRect{x - dpi(1), cy - dpi(1), x + dpi(1), cy + dpi(1)}, accent, dpi(1))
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
		rounded(dc, r, fieldBg, dpi(12))
		label(dc, "✓  已复制房间令牌", &r, panelFont, ink, 0x25)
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
		rounded(dc, r, fieldBg, dpi(12))
		canAvatar(dc, map[string]any{"name": n.author, "color": n.color}, dpi(12), dpi(12), dpi(24))
		title := uiRect{dpi(44), dpi(10), r.R - dpi(36), dpi(32)}
		label(dc, n.author, &title, panelFont, ink, 0x8024)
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
		canAvatar(dc, map[string]any{"name": n.author, "color": n.color}, r.L+dpi(4), r.T+dpi(8), dpi(24))
		title := uiRect{r.L + dpi(36), r.T + dpi(6), r.R - dpi(16), r.T + dpi(28)}
		label(dc, n.author, &title, panelFont, ink, 0x24)
		body := uiRect{r.L + dpi(36), r.T + dpi(28), r.R - dpi(12), r.B - dpi(4)}
		label(dc, n.body, &body, smallFont, muted, 0x10|0x8000)
		if !n.read {
			rounded(dc, uiRect{r.R - dpi(10), r.T + dpi(14), r.R - dpi(4), r.T + dpi(20)}, accent, dpi(3))
		}
		return true
	}
	return false
}

type messageBylineFrames struct{ avatar, name, clock uiRect }

func captionWidth(dc uintptr, text string) int32 {
	measured := uiRect{R: dpi(10000), B: dpi(20)}
	label(dc, text, &measured, smallFont, muted, 0x420)
	return measured.R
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
	nameWidth := min(captionWidth(dc, name), max(0, right-left-dpi(26)-clockGap-clockWidth))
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

func (p *panel) drawDiscussion(d *uiDraw) {
	r, dc := d.Box, d.DC
	fill(dc, r, bg)
	if int(d.Item) >= len(p.display) {
		return
	}
	e := p.display[d.Item]
	if p.tab == "activity" {
		name := uiRect{r.L + dpi(8), r.T + dpi(8), r.R - dpi(8), r.T + dpi(28)}
		label(dc, str(e, "name"), &name, panelFont, ink, 0x24)
		text := uiRect{r.L + dpi(8), r.T + dpi(30), r.R - dpi(8), r.B - dpi(8)}
		label(dc, str(e, "body"), &text, panelFont, muted, 0x10)
		return
	}
	own := str(e, "authorId") == p.me && p.tab == "chat"
	bw, bh := p.rowSize(dc, r.R-r.L, e)
	x := r.L + dpi(8)
	if own {
		x = r.R - bw - dpi(8)
	}
	alpha := 1.0
	if at, ok := p.arrivals[num(e, "id")]; ok {
		alpha = math.Min(1, time.Since(at).Seconds()/.44)
	}
	if p.reduceMotion {
		alpha = 1
	}
	offset := int32(math.Round(-8 * (1 - alpha)))
	y := r.T + dpi(4) + offset
	clock := ""
	if timestamp, ok := e["time"].(float64); ok {
		clock = time.UnixMilli(int64(timestamp)).Local().Format("15:04")
	}
	byline := layoutMessageByline(dc, uiRect{r.L, y, r.R, y + dpi(20)}, str(e, "name"), clock, own)
	canAvatar(dc, e, byline.avatar.L, byline.avatar.T, dpi(20))
	nameRect, clockRect := byline.name, byline.clock
	label(dc, str(e, "name"), &nameRect, smallFont, blend(bg, muted, alpha), 0x8024)
	if clock != "" {
		label(dc, clock, &clockRect, smallFont, blend(bg, muted, alpha), 0x24)
	}
	if !own {
		smile := uiRect{r.R - dpi(28), y, r.R - dpi(4), y + dpi(24)}
		label(dc, "☺", &smile, panelFont, accent, 0x25)
	}
	bubble := uiRect{x, y + dpi(28), x + bw, y + dpi(28) + bh}
	body := bubble
	if p.tab == "chat" {
		paintChat(dc, bubble, own, alpha, client(d.Window).B)
		body.L += dpi(12)
		body.R -= dpi(12)
		body.T += dpi(8)
	} else {
		body.L += dpi(28)
		body.R = r.R - dpi(12)
		body.T += dpi(4)
	}
	label(dc, str(e, "body"), &body, panelFont, blend(bg, ink, alpha), 0x10)
	if p.thread == 0 && p.unread(num(e, "id")) {
		dotX := bubble.R - dpi(3)
		if p.tab != "chat" {
			dotX = r.R - dpi(12)
		}
		rounded(dc, uiRect{dotX, bubble.T - dpi(3), dotX + dpi(6), bubble.T + dpi(3)}, accent, dpi(3))
	}
	if summary := p.entrySummary(e); summary != "" {
		footer := uiRect{x + dpi(4), bubble.B + dpi(4), r.R - dpi(8), r.B}
		flags := uint32(0x24)
		if own {
			footer.L = r.L
			flags = 0x26
		} else {
			flags = 0x24
		}
		label(dc, summary, &footer, smallFont, muted, flags)
	}
	if p.tab == "comments" {
		fill(dc, uiRect{r.L + dpi(32), r.B - dpi(1), r.R, r.B}, fieldBg)
	}
}
func discussionListProc(h uintptr, msg uint32, w, l uintptr) uintptr {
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
		if ui.thread == 0 && ui.tab != "activity" {
			ui.openThread(num(e, "id"))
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
		pt = uiPoint{triggerBox.R, triggerBox.T}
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
	p.reactionFail = p.firstReactionFailure()
	p.reactions[req] = packet
	p.bridge.send(packet)
}
