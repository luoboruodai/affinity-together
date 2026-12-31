package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type replyNotice struct {
	id, root            int
	author, color, body string
	timestamp           float64
	read, dismissed     bool
	arrival             time.Time
}
type replyInbox struct {
	initialized bool
	newest      int
	history     []replyNotice
}

func (in *replyInbox) receive(entries []map[string]any, me string, visibleRoot int) {
	prior := in.newest
	mine := map[int]bool{}
	for _, e := range entries {
		in.newest = max(in.newest, num(e, "id"))
		if str(e, "authorId") == me && (str(e, "kind") == "comment" || str(e, "kind") == "chat") {
			mine[num(e, "id")] = true
		}
	}
	if !in.initialized {
		in.initialized = true
		return
	}
	for _, e := range entries {
		root := num(e, "rootId")
		if root == 0 {
			root = num(e, "target")
		}
		if num(e, "id") <= prior || str(e, "kind") != "reply" || str(e, "authorId") == me || !mine[root] {
			continue
		}
		timestamp, _ := e["time"].(float64)
		n := replyNotice{num(e, "id"), root, str(e, "name"), str(e, "color"), str(e, "body"), timestamp, root == visibleRoot, false, time.Now()}
		in.history = append([]replyNotice{n}, in.history...)
	}
}
func (in *replyInbox) read(root int) {
	for i := range in.history {
		if in.history[i].root == root {
			in.history[i].read = true
		}
	}
}
func (in *replyInbox) dismiss(id int) {
	for i := range in.history {
		if in.history[i].id == id {
			in.history[i].dismissed = true
		}
	}
}
func (in *replyInbox) unread() int {
	n := 0
	for _, v := range in.history {
		if !v.read {
			n++
		}
	}
	return n
}
func (in *replyInbox) cards() []replyNotice {
	result := []replyNotice{}
	for _, v := range in.history {
		if !v.read && !v.dismissed {
			result = append(result, v)
			if len(result) == 3 {
				break
			}
		}
	}
	return result
}

type discussionViewport struct {
	anchor int
	top    int
	bottom bool
}

func (p *panel) markThreadRead(id int) {
	latest := id
	for _, e := range p.entries {
		if num(e, "rootId") == id || num(e, "id") == id {
			latest = max(latest, num(e, "id"))
		}
	}
	if p.seen == nil {
		p.seen = map[int]int{}
	}
	if p.seen[id] < latest {
		p.seen[id] = latest
	}
}

func (p *panel) noteRead() {
	visible, _, _ := ui32.NewProc("IsWindowVisible").Call(p.h)
	if visible == 0 {
		return
	}
	if p.thread == 0 {
		if p.tab == "chat" {
			for _, e := range p.entries {
				if str(e, "kind") == "chat" {
					p.markThreadRead(num(e, "id"))
				}
			}
		}
		return
	}
	p.inbox.read(p.thread)
	latest := p.thread
	for _, e := range p.entries {
		if num(e, "rootId") == p.thread || num(e, "id") == p.thread {
			latest = max(latest, num(e, "id"))
		}
	}
	if p.seen == nil {
		p.seen = map[int]int{}
	}
	p.seen[p.thread] = latest
}
func (p *panel) unread(root int) bool {
	latest := 0
	for _, e := range p.entries {
		if str(e, "authorId") != p.me && (num(e, "id") == root || str(e, "kind") == "reply" && num(e, "rootId") == root) {
			latest = max(latest, num(e, "id"))
		}
	}
	return latest > p.seen[root]
}
func (p *panel) saveViewport() {
	if len(p.display) == 0 || p.controls[listID] == 0 {
		return
	}
	top := max(0, int(send(p.controls[listID], 0x18e, 0, 0)))
	var last uiRect
	send(p.controls[listID], 0x198, uintptr(len(p.display)-1), addr(&last))
	if p.viewports == nil {
		p.viewports = map[string]discussionViewport{}
	}
	p.viewports[p.key()] = discussionViewport{num(p.display[min(top, len(p.display)-1)], "id"), top, last.B <= client(p.controls[listID]).B+dpi(4)}
}
func (p *panel) roomMenu() {
	menu, _, _ := ui32.NewProc("CreatePopupMenu").Call()
	defer ui32.NewProc("DestroyMenu").Call(menu)
	// Mac roomMenuSections: copy alternative tokens when present.
	keys := make([]string, 0, len(p.alternatives))
	for k := range p.alternatives {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	const altMenuBase = 2000
	for i, k := range keys {
		title := strings.ReplaceAll("复制 "+k+" 令牌", "&", "&&")
		ui32.NewProc("AppendMenuW").Call(menu, 0, uintptr(altMenuBase+i), addr(ptr(title)))
	}
	if len(keys) > 0 {
		ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0) // MF_SEPARATOR
	}
	// S2MenuItem enabled flags: manual align needs overlay available & !spectator; leave disabled while leaving.
	canvasOK := p.cvs != nil && p.cvs.available
	alignFlags := uintptr(0)
	if !canvasOK || p.spectator || p.leaving {
		alignFlags = 0x1 // MF_GRAYED
	}
	leaveFlags := uintptr(0)
	if p.leaving {
		leaveFlags = 0x1
	}
	leaveTitle := "离开房间"
	if p.leaving {
		leaveTitle = "正在离开房间"
	}
	ui32.NewProc("AppendMenuW").Call(menu, alignFlags, uintptr(alignID), addr(ptr("两点框选对齐画布…")))
	vfItems := p.vfRoomMenuItems()
	ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)
	vfShown := map[int]vfMenuItem{}
	// Dynamic non-overlapping command segment above all alternative-token IDs (K3.1 P2-4).
	vfStart := vfMenuBaseAbove(vfRoomMenuBase, altMenuBase, len(keys))
	for idx, it := range vfItems {
		switch it.Kind {
		case "manual-align":
			continue // the alignID entry above already covers manual two-point alignment
		case "separator":
			ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)
			continue
		case "header":
			flags := uintptr(0x1) // MF_GRAYED
			ui32.NewProc("AppendMenuW").Call(menu, flags, 0, addr(ptr(strings.ReplaceAll(it.Label, "&", "&&"))))
			continue
		}
		cmdID := vfStart + idx
		flags := uintptr(0)
		if !it.Enabled {
			flags |= 0x1
		}
		if it.Checked {
			flags |= 0x8
		}
		vfShown[cmdID] = it
		ui32.NewProc("AppendMenuW").Call(menu, flags, uintptr(cmdID), addr(ptr(strings.ReplaceAll(it.Label, "&", "&&"))))
	}
	ui32.NewProc("AppendMenuW").Call(menu, leaveFlags, uintptr(leaveID), addr(ptr(leaveTitle)))
	ui32.NewProc("AppendMenuW").Call(menu, 0x800, 0, 0)
	ui32.NewProc("AppendMenuW").Call(menu, 0, 900, addr(ptr("退出 Together")))
	var r uiRect
	ui32.NewProc("GetWindowRect").Call(p.controls[roomMenuID], addr(&r))
	action, _, _ := ui32.NewProc("TrackPopupMenu").Call(menu, 0x128, signed(r.R), signed(r.B+dpi(8)), 0, p.h, 0)
	if action >= altMenuBase && int(action-altMenuBase) < len(keys) {
		tok := p.alternatives[keys[int(action-altMenuBase)]]
		if clipboard(p.h, tok) {
			p.tell("已复制房间令牌")
		}
	} else if it, ok := vfShown[int(action)]; ok {
		p.vfDispatch(it)
	} else if action == 900 {
		// Real exit (with confirmation while in a room); closing the window hides to tray instead.
		p.requestQuit(true)
	} else if action != 0 {
		p.action(int(action))
	}
}
func (p *panel) historyRows() {
	h := p.controls[historyListID]
	top := int(send(h, 0x18e, 0, 0))
	anchor := 0
	if top >= 0 && top < len(p.historyIDs) {
		anchor = p.historyIDs[top]
	}
	p.historyIDs = nil
	send(h, 0xb, 0, 0)
	send(h, 0x184, 0, 0)
	for _, n := range p.inbox.history {
		p.historyIDs = append(p.historyIDs, n.id)
		send(h, 0x180, 0, addr(ptr(n.author+"　"+n.body)))
	}
	for i, id := range p.historyIDs {
		if id == anchor {
			send(h, 0x197, uintptr(i), 0)
			break
		}
	}
	send(h, 0xb, 1, 0)
	invalidate(h)
}
func (p *panel) layoutFeedback() {
	if !p.joined {
		return
	}
	r := client(p.h)
	gap := dpi(16)
	width := min(dpi(292), r.R-2*gap)
	composerTop := p.composerTopY(r.B)
	contentTop := dpi(134)
	safeBottom := composerTop - gap
	p.text(historyID, fmt.Sprintf("回复提醒，%d 条未读", p.inbox.unread()))
	for _, id := range []int{historyListID, historyTitleID, historyCloseID, historySurfaceID} {
		show(p.controls[id], p.historyOpen)
	}
	if p.historyOpen {
		x, y := r.R-gap-width, contentTop+dpi(8)
		height := min(dpi(280), max(dpi(96), safeBottom-y))
		move(p.controls[historySurfaceID], x, y, width, height)
		move(p.controls[historyTitleID], x+dpi(12), y+dpi(10), width-dpi(60), dpi(24))
		move(p.controls[historyCloseID], x+width-dpi(36), y+dpi(6), dpi(28), dpi(28))
		move(p.controls[historyListID], x+dpi(8), y+dpi(40), width-dpi(16), height-dpi(48))
		for _, id := range []int{historySurfaceID, historyTitleID, historyListID, historyCloseID} {
			ui32.NewProc("SetWindowPos").Call(p.controls[id], 0, 0, 0, 0, 0, 0x13)
		}
	}
	issueText := p.currentStatusBar().Detail
	if issueText == "" {
		issueText = p.status
		if issueText == "" {
			issueText = p.issue
		}
	}
	showInfo := p.infoOpen && issueText != "" && !p.historyOpen
	canResume := statusRecoverActionAllowed(p.statusBarInput())
	for _, id := range []int{infoSurfaceID, infoTextID, infoCloseID} {
		show(p.controls[id], showInfo)
	}
	show(p.controls[infoActionID], showInfo && canResume)
	if showInfo {
		iw := min(dpi(248), r.R-2*gap)
		ih := dpi(96)
		if canResume {
			ih = dpi(126)
		}
		// Place the notice below the tab bar (contentTop) so it never covers 评论/发言/动态 tabs.
		ix, iy := r.R-gap-iw, contentTop+dpi(2)
		if iy+ih > safeBottom {
			ih = max(dpi(72), safeBottom-iy)
		}
		if iy < contentTop+dpi(2) {
			iy = contentTop + dpi(2)
		}
		p.text(infoTextID, issueText)
		move(p.controls[infoSurfaceID], ix, iy, iw, ih)
		move(p.controls[infoCloseID], ix+iw-dpi(34), iy+dpi(6), dpi(26), dpi(26))
		move(p.controls[infoTextID], ix+dpi(12), iy+dpi(12), iw-dpi(52), ih-dpi(52))
		if canResume {
			move(p.controls[infoActionID], ix+dpi(12), iy+ih-dpi(38), dpi(104), dpi(28))
			enabled(p.controls[infoActionID], !p.recovering)
		}
		// Keep STATIC z-order stable and raise only buttons above the card.
		ui32.NewProc("SetWindowPos").Call(p.controls[infoSurfaceID], 0, 0, 0, 0, 0, 0x14)
		ui32.NewProc("SetWindowPos").Call(p.controls[infoTextID], 0, 0, 0, 0, 0, 0x14)
		ui32.NewProc("SetWindowPos").Call(p.controls[infoCloseID], 0, 0, 0, 0, 0, 0x13)
		invalidate(p.controls[infoCloseID])
		if canResume {
			ui32.NewProc("SetWindowPos").Call(p.controls[infoActionID], 0, 0, 0, 0, 0, 0x13)
		}
	}
	toastVisible := p.notice == "已复制房间令牌" && time.Now().Before(p.noticeUntil)
	noticeBottom := safeBottom
	if toastVisible {
		noticeBottom = composerTop - dpi(72)
	}
	cards := p.inbox.cards()
	for i := 0; i < 3; i++ {
		open, close := p.controls[noticeFirstID+i], p.controls[noticeCloseFirstID+i]
		visible := i < len(cards) && !p.historyOpen && !showInfo
		show(open, visible)
		show(close, visible)
		if !visible {
			continue
		}
		card := cards[i]
		x, y := r.R-gap-width, contentTop+dpi(14)+int32(i)*dpi(104)
		if y+dpi(96) > noticeBottom {
			show(open, false)
			show(close, false)
			continue
		}
		offset := int32(0)
		if !p.reduceMotion {
			prog := springProgress(time.Since(card.arrival).Seconds(), 30)
			offset = int32(math.Round(-12 * (1 - prog)))
		}
		move(open, x, y+offset, width, dpi(96))
		move(close, x+width-dpi(34), y+dpi(8)+offset, dpi(26), dpi(26))
		p.text(noticeFirstID+i, card.author+"　"+card.body+"　打开讨论")
		ui32.NewProc("SetWindowPos").Call(open, 0, 0, 0, 0, 0, 0x13)
		ui32.NewProc("SetWindowPos").Call(close, 0, 0, 0, 0, 0, 0x13)
		invalidate(open)
	}
	show(p.controls[toastID], toastVisible)
	if toastVisible {
		toastWidth := min(dpi(196), r.R-2*gap)
		offset := int32(0)
		if !p.reduceMotion {
			prog := springProgress(time.Since(p.noticeStarted).Seconds(), 30)
			offset = int32(math.Round(12 * (1 - prog)))
		}
		move(p.controls[toastID], (r.R-toastWidth)/2, composerTop-dpi(56)+offset, toastWidth, dpi(40))
		ui32.NewProc("SetWindowPos").Call(p.controls[toastID], 0, 0, 0, 0, 0, 0x13)
	}
}
func (p *panel) notificationAction(id int) {
	if id == historyID {
		p.historyOpen = !p.historyOpen
		if p.historyOpen {
			p.infoOpen = false
		}
		p.historyRows()
		p.layoutFeedback()
		return
	}
	if id == historyCloseID {
		p.historyOpen = false
		p.layoutFeedback()
		return
	}
	if id == historyListID {
		index := int(int32(send(p.controls[historyListID], 0x188, 0, 0)))
		if index >= 0 && index < len(p.inbox.history) {
			p.openThread(p.inbox.history[index].root)
		}
		return
	}
	cards := p.inbox.cards()
	if id >= noticeFirstID && id < noticeFirstID+3 {
		if i := id - noticeFirstID; i < len(cards) {
			p.openThread(cards[i].root)
		}
	}
	if id >= noticeCloseFirstID && id < noticeCloseFirstID+3 {
		if i := id - noticeCloseFirstID; i < len(cards) {
			p.inbox.dismiss(cards[i].id)
			p.layoutFeedback()
		}
	}
}
func (p *panel) entrySummary(e map[string]any) string {
	var parts []string
	if count := num(e, "replyCount"); count > 0 && p.thread == 0 {
		parts = append(parts, fmt.Sprintf("%d 条回复", count))
	}
	for _, r := range objs(e["reactions"]) {
		parts = append(parts, fmt.Sprintf("%s %d", str(r, "emoji"), num(r, "count")))
	}
	return strings.Join(parts, "   ")
}

func (p *panel) syncTitle() {
	if p.spectator {
		p.text(titleID, "仅聊天 · 文档不同")
		return
	}
	title := p.title
	if title == "" || title == "<未命名>" {
		title = "未命名文档"
	}
	if p.hotbox {
		title += " · Hotbox v6"
	}
	p.text(titleID, title)
}

func (p *panel) firstReactionFailure() map[string]any {
	ids := make([]string, 0, len(p.failedReactions))
	for id := range p.failedReactions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) > 0 {
		return p.failedReactions[ids[0]]
	}
	return nil
}

func (p *panel) statusBarInput() statusInput {
	aligned, alignHint := false, ""
	if p.cvs != nil {
		alignHint, aligned = p.cvs.status()
	}
	postErr := p.errors[p.key()]
	if postErr == "" && p.reactionFail != nil {
		postErr = str(p.reactionFail, "text") + " 回应未送达"
	}
	return statusInput{
		Joined: p.joined, Ready: p.ready, Busy: p.busy, Recovering: p.recovering,
		Spectator: p.spectator, Closed: p.closed, Aligned: aligned,
		Leaving: p.leaving, StateLoaded: p.stateLoaded,
		PausedStatus: p.paused, NetStatus: p.status, Issue: p.issue,
		Stage: p.stage, SyncStage: p.syncStage, AlignHint: alignHint,
		PostError: postErr, Notice: p.notice, OnlineCount: len(p.peers),
		TransferLoaded: p.transferLoaded, TransferTotal: p.transferTotal, TransferETA: p.transferETA,
		FollowName: p.vfFollowingName(), FollowStatus: p.vfStatusText(),
		LocalShareActive: p.vf != nil && p.vf.ShareActive(),
	}
}

func (p *panel) currentStatusBar() statusBarState { return computeStatusBar(p.statusBarInput()) }

func (p *panel) statusRowActions() statusRowActionFlags {
	return computeStatusRowActionFlags(p.statusBarInput(), p.tab, p.thread)
}

func (p *panel) layoutStatusRowControls(status tasteRect) {
	flags := p.statusRowActions()
	st := p.currentStatusBar()
	boundsKey := fmt.Sprintf("%d/%d/%d/%d/%v/%v/%v/%v/%s", status.L, status.T, status.R, status.B, flags.ShowMark, flags.ShowAlign, flags.ShowRecover, flags.ShowCancel, st.RecoverLabel)
	if boundsKey != p.statusLayoutSig {
		p.statusLayoutSig = boundsKey
		h := max(int32(1), status.B-status.T)
		right := status.R
		btnH := max(int32(16), min(dpi(22), h-2))
		if flags.ShowCancel {
			cw := dpi(48)
			right -= cw
			move(p.controls[cancelID], right, status.T+(h-btnH)/2, cw, btnH)
			right -= dpi(4)
		}
		if flags.ShowRecover {
			recW := dpi(48)
			right -= recW
			move(p.controls[retryID], right, status.T+(h-btnH)/2, recW, btnH)
			right -= dpi(4)
		}
		if flags.ShowAlign {
			right -= dpi(26)
			move(p.controls[statusAlignID], right, status.T+(h-btnH)/2, dpi(26), btnH)
			right -= dpi(4)
		}
		if flags.ShowMark {
			right -= dpi(26)
			move(p.controls[markID], right, status.T+(h-btnH)/2, dpi(26), btnH)
			right -= dpi(4)
		}
		move(p.controls[statusID], status.L, status.T, max(int32(1), right-status.L), h)
	}
	// render() hides all controls up front; visibility must be restored every pass,
	// not only when the layout signature changed (K3.1 P1-1).
	show(p.controls[statusID], true)
	p.text(retryID, st.RecoverLabel)
	p.text(cancelID, "取消")
	p.text(statusAlignID, "对齐画布")
	show(p.controls[retryID], flags.ShowRecover)
	show(p.controls[statusAlignID], flags.ShowAlign)
	show(p.controls[markID], flags.ShowMark)
	show(p.controls[cancelID], flags.ShowCancel)
	enabled(p.controls[cancelID], p.busy)
	enabled(p.controls[statusAlignID], !p.closed && !p.spectator && !p.leaving)
}

func (p *panel) layoutLobbyStatus(w int32) {
	ll := lobbyLayout(w, p.joining, p.busy, p.inviteIssue != "", dpi)
	stBox, cancelBox := ll.StatusBar, ll.CancelBtn
	boundsKey := fmt.Sprintf("lobby/%d/%d/%d/%d/%v/%v", stBox.L, stBox.T, stBox.R, stBox.B, p.busy, p.inviteIssue != "")
	if boundsKey != p.statusLayoutSig {
		p.statusLayoutSig = boundsKey
		move(p.controls[statusID], stBox.L, stBox.T, max(int32(1), stBox.R-stBox.L), stBox.B-stBox.T)
		move(p.controls[cancelID], cancelBox.L, cancelBox.T, cancelBox.R-cancelBox.L, cancelBox.B-cancelBox.T)
	}
	show(p.controls[statusID], true)
	show(p.controls[cancelID], p.busy)
	enabled(p.controls[cancelID], p.busy)
	p.text(cancelID, "取消")
}

var (
	statusMonoFont    uintptr
	statusMonoFontDPI int32
)

// monoFontOnce caches one Consolas handle per current DPI scale (UI thread only).
func monoFontOnce() uintptr {
	if statusMonoFont == 0 || statusMonoFontDPI != unitScale {
		old := statusMonoFont
		f, _, _ := gdi.NewProc("CreateFontW").Call(signed(-dpi(11)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, addr(ptr("Consolas")))
		statusMonoFont = f
		statusMonoFontDPI = unitScale
		if old != 0 {
			gdi.NewProc("DeleteObject").Call(old)
		}
	}
	return statusMonoFont
}

func (p *panel) drawStatusBar(dc uintptr, r uiRect) {
	fill(dc, r, bg)
	st := p.currentStatusBar()
	bar := uiRect{r.L, r.T, r.R, r.B}
	barH := max(int32(4), bar.B-bar.T)
	_, cy := (bar.L+bar.R)/2, (bar.T+bar.B)/2

	if st.Kind == "progress" {
		roundedBorder(dc, bar, cSurface, cHairline, barH/2, dpi(1))
		inner := uiRect{bar.L + dpi(1), bar.T + dpi(1), bar.R - dpi(1), bar.B - dpi(1)}
		trackW := max(int32(0), inner.R-inner.L)
		ih := max(int32(2), inner.B-inner.T)
		saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
		region, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(signed(inner.L), signed(inner.T), signed(inner.R), signed(inner.B), signed(ih), signed(ih))
		gdi.NewProc("ExtSelectClipRgn").Call(dc, region, 1)
		if st.Indeterminate {
			phase := statusIndeterminatePhase(time.Now().UnixMilli())
			segX, segW := statusIndeterminateSegment(trackW, phase, p.reduceMotion, dpi)
			segL := inner.L + segX
			fill(dc, uiRect{segL, inner.T, min(inner.R, segL+segW), inner.B}, blend(cSurface, cAccentFill, 0.5))
		} else {
			fillW := int32(math.Round(float64(trackW) * st.Progress))
			if fillW > 0 {
				fill(dc, uiRect{inner.L, inner.T, min(inner.R, inner.L+fillW), inner.B}, blend(cSurface, cAccentFill, 0.72))
			}
		}
		gdi.NewProc("RestoreDC").Call(dc, saved)
		gdi.NewProc("DeleteObject").Call(region)

		rightText := st.PercentText
		if st.ETAText != "" {
			if rightText != "" {
				rightText += " · "
			}
			rightText += st.ETAText
		}
		rf := monoFontOnce()
		if rf == 0 {
			rf = smallFont
		}
		measure := func(s string) int32 { return captionWidthWithFont(dc, s, rf) }
		lt, rt := statusProgressTextRects(tasteRect{bar.L, bar.T, bar.R, bar.B}, rightText, dpi(12), dpi(12), measure, dpi)
		leftBox, rightBox := uiRect{lt.L, lt.T, lt.R, lt.B}, uiRect{rt.L, rt.T, rt.R, rt.B}
		label(dc, st.Text, &leftBox, smallFont, cInk, 0x24|0x8000)
		if rightText != "" && rightBox.R > rightBox.L+dpi(8) {
			label(dc, rightText, &rightBox, rf, cInk, 0x26|0x8000)
		}
		return
	}

	if st.Kind == "issue" {
		borderCol := blend(cCoralSoft, cCoralFill, 0.35)
		roundedBorder(dc, bar, cCoralSoft, borderCol, dpi(10), dpi(1))
		ix := bar.L + dpi(10)
		iconBox := uiRect{ix, cy - dpi(6), ix + dpi(13), cy + dpi(7)}
		iconName := st.Icon
		if iconName == "" {
			iconName = "circle-alert"
		}
		drawKubaiIconColorOr(dc, iconName, cCoralInk, iconBox, func() {
			drawWarnIcon(dc, ix+dpi(6), cy, cCoralInk)
		})
		tr := uiRect{iconBox.R + dpi(6), bar.T, max(iconBox.R+dpi(6), bar.R-dpi(10)), bar.B}
		label(dc, st.Text, &tr, smallFont, cCoralInk, 0x24|0x8000)
		return
	}

	if !p.joined {
		fill(dc, r, bg)
		label(dc, st.Text, &r, smallFont, cSecondary, 0x24|0x8000)
		return
	}

	rounded(dc, bar, blend(bg, cRaised, 0.72), dpi(10))
	textL := bar.L + dpi(10)
	if st.Icon != "" {
		ib := uiRect{bar.L + dpi(10), cy - dpi(6), bar.L + dpi(23), cy + dpi(7)}
		drawKubaiIconColorOr(dc, st.Icon, cAccentText, ib, func() {
			drawScopeIcon(dc, (ib.L+ib.R)/2, cy, cAccentText)
		})
		textL = ib.R + dpi(7)
	} else if st.Dot {
		dotColor := cOnline
		if !st.DotOnline {
			dotColor = cSecondary
		}
		drawCircle(dc, bar.L+dpi(11), cy-dpi(3), dpi(7), dotColor, cSurface, dpi(1))
		textL = bar.L + dpi(25)
	}
	tr := uiRect{textL, bar.T, max(textL, bar.R-dpi(8)), bar.B}
	label(dc, st.Text, &tr, smallFont, cInk, 0x24|0x8000)
}

func (p *panel) currentEmptySpecAndLayout(area uiRect) (emptyStateSpec, emptyStateLayout) {
	kind := p.tab
	if kind != "comments" && kind != "activity" {
		kind = "chat"
	}
	canvasOK := p.cvs != nil && p.cvs.available && !p.spectator
	spec := buildEmptyState(kind, "", p.spectator, canvasOK)
	if p.thread > 0 {
		spec = threadReplyTailSpec(0)
	}
	l := emptyStateRects(area.R-area.L, area.B-area.T, spec, dpi)
	if spec.Kind == "row" {
		l.Badge, l.Icon, l.Primary, l.Secondary = tasteRect{}, tasteRect{}, tasteRect{}, tasteRect{}
		left := dpi(16)
		l.Title = tasteRect{left, dpi(10), max(left, area.R-area.L-dpi(16)), dpi(32)}
	}
	_, dy := emptyEntranceSample(time.Since(p.emptySince).Seconds(), p.reduceMotion)
	l = shiftEmptyLayout(l, 0, int32(math.Round(dy*float64(dpi(12))/12.0)))
	return spec, shiftEmptyLayout(l, area.L, area.T)
}

func drawEmptyIconFallback(dc uintptr, name string, r uiRect) {
	cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
	switch name {
	case "search", "crosshair":
		drawScopeIcon(dc, cx, cy, cAccentText)
	default:
		drawLayersIcon(dc, cx, cy, cAccentText)
	}
}

func (p *panel) drawEmptyState(dc uintptr, area uiRect) {
	spec, l := p.currentEmptySpecAndLayout(area)
	alpha := 1.0
	if !p.emptySince.IsZero() {
		alpha, _ = emptyEntranceSample(time.Since(p.emptySince).Seconds(), p.reduceMotion)
	}
	fade := func(c uint32) uint32 { return blend(bg, c, alpha) }
	if spec.Kind == "row" {
		tr := uiRect{l.Title.L, l.Title.T, l.Title.R, l.Title.B}
		label(dc, spec.Title, &tr, smallFont, fade(cSecondary), 0x24|0x8000)
		return
	}
	tileFill := blend(bg, cAccentFill, 0.3)
	radius := dpi(18)
	if spec.Compact {
		radius = dpi(14)
	}
	badgeBox := tasteToUIRect(l.Badge)
	roundedBorder(dc, badgeBox, fade(tileFill), fade(cHairline), radius, dpi(1))
	iconBox := tasteToUIRect(l.Icon)
	tint := "accent"
	if spec.Icon != "" {
		drawKubaiOr(dc, spec.Icon, tint, iconBox, func() { drawEmptyIconFallback(dc, spec.Icon, iconBox) })
	}
	tf := macCachedFont(14, 600)
	if spec.Compact {
		tf = macCachedFont(13, 600)
	}
	descFont := macCachedFont(12, 400)
	btnFont := macCachedFont(12, 600)
	tr := uiRect{l.Title.L, l.Title.T, l.Title.R, l.Title.B}
	label(dc, spec.Title, &tr, tf, fade(cInk), 0x25|0x8000)
	if l.Desc.B > l.Desc.T {
		dr := uiRect{l.Desc.L, l.Desc.T, l.Desc.R, l.Desc.B}
		label(dc, spec.Desc, &dr, descFont, fade(cSecondary), 0x10|0x01)
	}
	if spec.PrimaryLabel != "" && l.Primary.R > l.Primary.L {
		br := uiRect{l.Primary.L, l.Primary.T, l.Primary.R, l.Primary.B}
		if spec.PrimaryEnabled {
			rounded(dc, br, fade(cAccentFill), (br.B-br.T)/2)
			label(dc, spec.PrimaryLabel, &br, btnFont, fade(cInk), 0x25)
		} else {
			roundedBorder(dc, br, fade(cRaised), fade(cHairline), (br.B-br.T)/2, dpi(1))
			label(dc, spec.PrimaryLabel, &br, btnFont, fade(cSecondary), 0x25)
		}
	}
	if spec.SecondaryLabel != "" && l.Secondary.R > l.Secondary.L {
		br := uiRect{l.Secondary.L, l.Secondary.T, l.Secondary.R, l.Secondary.B}
		label(dc, spec.SecondaryLabel, &br, descFont, fade(cAccentText), 0x25)
	}
}

func (p *panel) handleEmptyAction(action string) {
	switch action {
	case "place-comment":
		if p.cvs != nil {
			p.cvs.placeComment()
			p.refresh()
		}
	case "switch-chat":
		p.switchToChatKeepingDraft()
	case "switch-comments":
		p.action(commentsID)
	case "focus-draft":
		if h := p.controls[draftID]; h != 0 {
			ui32.NewProc("SetFocus").Call(h)
		}
	}
}
