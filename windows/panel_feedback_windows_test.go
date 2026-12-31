//go:build windows

package main

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func discussionEntry(id int, author, kind string, root int) map[string]any {
	e := map[string]any{"id": float64(id), "authorId": author, "name": author, "kind": kind, "body": "核对标题留白", "color": "#7862F4"}
	if root > 0 {
		e["rootId"] = float64(root)
	}
	return e
}
func TestRepliesMatchSnapshotReadDismissAndOwnRootRules(t *testing.T) {
	var inbox replyInbox
	rows := []map[string]any{discussionEntry(1, "me", "chat", 0), discussionEntry(2, "other", "comment", 0)}
	inbox.receive(rows, "me", 0)
	rows = append(rows, discussionEntry(3, "other", "reply", 1), discussionEntry(4, "third", "reply", 2), discussionEntry(5, "me", "reply", 1))
	inbox.receive(rows, "me", 0)
	inbox.receive(rows, "me", 0)
	if inbox.unread() != 1 || len(inbox.history) != 1 || inbox.cards()[0].id != 3 {
		t.Fatalf("wrong recipient baseline %#v", inbox)
	}
	inbox.dismiss(3)
	if len(inbox.cards()) != 0 || inbox.unread() != 1 || len(inbox.history) != 1 {
		t.Fatal("dismiss should preserve unread history")
	}
	inbox.read(1)
	if inbox.unread() != 0 {
		t.Fatal("opening own discussion should clear its unread reply")
	}
	rows = append(rows, discussionEntry(6, "other", "reply", 1))
	inbox.receive(rows, "me", 1)
	if inbox.unread() != 0 || len(inbox.history) != 2 {
		t.Fatal("visible-thread reply should arrive read")
	}
}
func TestChatColorsUseMacGradientStops(t *testing.T) {
	if chatColor(0) != colorFromSRGB(0xDCEAB8) || chatColor(.28) != colorFromSRGB(0xD4E4A6) || chatColor(.6) != cAccentFill || chatColor(1) != colorFromSRGB(0xC7DC8F) {
		t.Fatal("chat palette diverges from warm sage tokens")
	}
	for _, x := range []float64{0, .28, .6, 1} {
		if contrastRatio(chatColor(x), cInk) < 4.5 {
			t.Fatal("sage chat color fails 4.5:1 contrast with ink")
		}
	}
	if blend(bg, ink, 0) != bg || blend(bg, ink, 1) != ink {
		t.Fatal("arrival fading changes final colors")
	}
}
func TestNativePanelParityControlsAndDiscussionReadState(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	saved := ui
	defer func() { ui = saved }()
	appInstance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	name := ptr("TogetherPanelParityTest")
	classBg, _, _ := gdi.NewProc("CreateSolidBrush").Call(uintptr(bg))
	wc := uiClass{Proc: syscall.NewCallback(panelProc), Instance: appInstance, Background: classBg, Name: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	ui32.NewProc("RegisterClassExW").Call(addr(&wc))
	panelFont = makeFont(13, 400)
	panelBoldFont = makeFont(13, 600)
	smallFont = makeFont(11, 400)
	smallBoldFont = makeFont(12, 600)
	microFont = makeFont(10, 400)
	headingFont = makeFont(25, 600)
	titleFont = makeFont(15, 600)
	h, _, _ := createWnd.Call(0, addr(name), addr(ptr("Together panel regression")), 0x02cf0000, 0, 0, 400, 640, 0, 0, appInstance, 0)
	if h == 0 {
		t.Fatal("native regression panel unavailable")
	}
	ui = panel{h: h, joining: true, tab: "comments", controls: map[int]uintptr{}, drafts: map[string]string{}, failures: map[string]*postIntent{}, errors: map[string]string{}, reactions: map[string]map[string]any{}}
	ui.init()
	defer func() {
		ui.cvs.close()
		ui32.NewProc("DestroyWindow").Call(h)
		ui32.NewProc("UnregisterClassW").Call(addr(name), appInstance)
	}()
	ui.ready = true
	ui.issue = ""
	ui.update(map[string]any{"type": "joined", "id": "me", "title": "协作回归"})
	rows := []map[string]any{discussionEntry(1, "me", "chat", 0)}
	state := map[string]any{"type": "state", "entries": []any{rows[0]}, "peers": []any{map[string]any{"id": "me", "name": "林青", "color": "#7862F4"}}, "calibratable": false}
	ui.update(state)
	rows = append(rows, discussionEntry(2, "other", "reply", 1))
	state["entries"] = []any{rows[0], rows[1]}
	ui.update(state)
	if ui.inbox.unread() != 1 {
		t.Fatal("reply notification missing")
	}
	for _, width := range []int32{310, 350, 424} {
		ui32.NewProc("SetWindowPos").Call(h, 0, 0, 0, signed(dpi(width+16)), signed(dpi(610)), 0x16)
		ui.render(true)
		var countBox, alignBox uiRect
		ui32.NewProc("GetWindowRect").Call(ui.controls[onlineCountID], addr(&countBox))
		ui32.NewProc("GetWindowRect").Call(ui.controls[alignID], addr(&alignBox))
		if countBox.R > alignBox.L {
			t.Fatalf("members overlap alignment at %d", width)
		}
		for _, id := range []int{historyID, roomMenuID, inviteID, onlineCountID, alignID, sendID} {
			if ui.controls[id] == 0 {
				t.Fatalf("missing native control %d", id)
			}
			var r uiRect
			ui32.NewProc("GetWindowRect").Call(ui.controls[id], addr(&r))
			if r.R <= r.L || r.B <= r.T {
				t.Fatalf("collapsed control %d at width %d", id, width)
			}
		}
	}
	ui.historyOpen = true
	ui.historyRows()
	ui.layoutFeedback()
	if int(send(ui.controls[historyListID], 0x18b, 0, 0)) != 1 {
		t.Fatal("history does not contain actual reply")
	}
	ui.openThread(1)
	if ui.historyOpen || ui.thread != 1 || ui.inbox.unread() != 1 {
		t.Fatal("hidden panel must keep unread replies until revealed")
	}
	ui32.NewProc("ShowWindow").Call(h, 4)
	ui.noteRead()
	if ui.inbox.unread() != 0 || ui.unread(1) {
		t.Fatal("visible discussion did not mark read")
	}
	ui.tell("已复制房间令牌")
	if time.Until(ui.noticeUntil) < 2*time.Second || ui.noticeStarted.IsZero() {
		t.Fatal("copy feedback has no stable lifetime")
	}
}

func TestMessageBylineKeepsAvatarNameAndClockIndependent(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	defer gdi.NewProc("DeleteDC").Call(dc)
	priorFont := smallFont
	priorBold := smallBoldFont
	smallFont = makeFont(11, 400)
	smallBoldFont = makeFont(12, 600)
	defer func() {
		gdi.NewProc("DeleteObject").Call(smallFont)
		gdi.NewProc("DeleteObject").Call(smallBoldFont)
		smallFont = priorFont
		smallBoldFont = priorBold
	}()
	truncated := false
	for _, width := range []int32{278, 318, 392} {
		for _, mine := range []bool{false, true} {
			row := uiRect{0, 4, dpi(width), dpi(24)}
			for _, name := range []string{"Windows CI", "林青", "A very long collaborator name that should truncate at the end"} {
				got := layoutMessageByline(dc, row, name, "15:04", mine)
				if got.avatar.L < row.L+dpi(8) || got.avatar.R+dpi(6) > got.name.L || got.name.R+dpi(8) > got.clock.L {
					t.Fatalf("overlapping byline at %d/%t: %#v", width, mine, got)
				}
				if got.clock.R-got.clock.L < captionWidth(dc, "15:04") {
					t.Fatalf("clock was clipped: %#v", got)
				}
				if len(name) < 20 && got.name.R-got.name.L < captionWidthWithFont(dc, name, smallBoldFont) {
					t.Fatalf("normal name lost its prefix: %q %#v", name, got)
				}
				expectedRight := row.R - dpi(8)
				if mine && got.clock.R != expectedRight {
					t.Fatalf("own metadata is not right aligned: %#v", got)
				}
				if !mine && got.clock.R > expectedRight-dpi(24) {
					t.Fatalf("remote metadata overlaps message action: %#v", got)
				}
				if len(name) > 20 && got.name.R-got.name.L < captionWidthWithFont(dc, name, smallBoldFont) {
					truncated = true
				}
			}
		}
	}
	if !truncated {
		t.Fatal("long-name fixture did not exercise the ellipsis boundary")
	}
}

func TestWindowsPaletteAndAvatarsMatchCreamSpec(t *testing.T) {
	if bg != colorFromSRGB(0xF5F2E9) || fieldBg != colorFromSRGB(0xFCFBF7) || inputBg != colorFromSRGB(0xFCFBF7) || accent != colorFromSRGB(0x3B5A24) || ink != colorFromSRGB(0x1D332A) {
		t.Fatal("panel palette diverges from warm-cream CONTRACT tokens")
	}
	if contrastRatio(ink, bg) < 4.5 || contrastRatio(ink, fieldBg) < 4.5 || contrastRatio(accent, bg) < 4.5 {
		t.Fatal("rebound palette text contrast below 4.5:1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	defer gdi.NewProc("DeleteDC").Call(dc)
	header := struct {
		Size                   uint32
		Width, Height          int32
		Planes, BitCount       uint16
		Compression, SizeImage uint32
		XPels, YPels           int32
		Colors, Important      uint32
	}{Size: 40, Width: 32, Height: 32, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, addr(&header), 0, addr(&bits), 0, 0)
	if bmp == 0 || bits == nil {
		t.Fatal("DIB unavailable")
	}
	old, _, _ := selectGDI.Call(dc, bmp)
	if old == 0 {
		t.Fatal("SelectObject(DIB) failed")
	}
	defer func() { selectGDI.Call(dc, old); gdi.NewProc("DeleteObject").Call(bmp) }()
	priorSmallBold := smallBoldFont
	priorPanelBold := panelBoldFont
	smallBoldFont = makeFont(12, 600)
	panelBoldFont = makeFont(13, 600)
	defer func() {
		gdi.NewProc("DeleteObject").Call(smallBoldFont)
		gdi.NewProc("DeleteObject").Call(panelBoldFont)
		smallBoldFont = priorSmallBold
		panelBoldFont = priorPanelBold
	}()
	fill(dc, uiRect{0, 0, 32, 32}, bg)
	gdi.NewProc("GdiFlush").Call()
	bgPx, _, _ := gdi.NewProc("GetPixel").Call(dc, 0, 0)
	if uint32(bgPx) != bg {
		t.Fatalf("fill did not paint bg on DIB: got %x want %x", bgPx, bg)
	}
	drawAvatar(dc, map[string]any{"name": "林青", "color": "#7862F4"}, 4, 4, 24, 0, 0)
	gdi.NewProc("GdiFlush").Call()
	px, _, _ := gdi.NewProc("GetPixel").Call(dc, 3, 16)
	if uint32(px) != bg {
		t.Fatalf("panel avatar drew unexpected outer ring pixel: %x (want bg %x)", px, bg)
	}
	inner, _, _ := gdi.NewProc("GetPixel").Call(dc, 6, 16)
	if uint32(inner) == rgb(255, 255, 255) || uint32(inner) == bg {
		t.Fatalf("panel avatar did not fill member color: %x", inner)
	}
	rounded(dc, uiRect{2, 2, 30, 30}, fieldBg, 8)
	gdi.NewProc("GdiFlush").Call()
	edge, _, _ := gdi.NewProc("GetPixel").Call(dc, 16, 2)
	if uint32(edge) != fieldBg {
		t.Fatalf("rounded rect drew unexpected border pixel: %x (want %x)", edge, fieldBg)
	}
}

func TestDelayedFlagSpringAndOptimisticReactions(t *testing.T) {
	var flag delayedFlag
	start := time.Now()
	if flag.update(true, start) {
		t.Fatal("delayedFlag must stay hidden before 300ms")
	}
	if flag.update(true, start.Add(290*time.Millisecond)) {
		t.Fatal("delayedFlag appeared too early")
	}
	if !flag.update(true, start.Add(310*time.Millisecond)) {
		t.Fatal("delayedFlag did not appear after 300ms")
	}
	if !flag.update(false, start.Add(500*time.Millisecond)) {
		t.Fatal("delayedFlag dismissed before 500ms minimum")
	}
	if flag.update(false, start.Add(820*time.Millisecond)) {
		t.Fatal("delayedFlag did not dismiss after 500ms minimum")
	}
	if p := springProgress(0.18, 30); p <= 0.8 || p > 1.25 {
		t.Fatalf("unexpected spring progress at 180ms: %v", p)
	}
	p := panel{optimisticReactions: map[int]map[string]bool{7: {"👍": true}}}
	entry := map[string]any{"id": float64(7), "reactions": []any{}}
	got := p.effectiveReactions(entry)
	if len(got) != 1 || str(got[0], "emoji") != "👍" || num(got[0], "count") != 1 || !yes(got[0], "mine") {
		t.Fatalf("optimistic reaction failed: %#v", got)
	}
	p.optimisticReactions[7]["👍"] = false
	entry["reactions"] = []any{map[string]any{"emoji": "👍", "count": float64(1), "mine": true}}
	if len(p.effectiveReactions(entry)) != 0 {
		t.Fatal("optimistic reaction withdrawal did not remove single count")
	}
}

func TestWindowsClosedRetryButtonBlockedNatively(t *testing.T) {
	commands := make(chan map[string]any, 8)
	done := make(chan struct{})
	defer close(done)
	p := panel{
		joined: true, ready: true, closed: true, tab: "chat", status: "同步暂停", issue: "连接异常",
		errors:          map[string]string{"chat": "消息发送失败"},
		reactions:       map[string]map[string]any{"req-keep": {"requestId": "req-keep"}},
		failedReactions: map[string]map[string]any{"fail-keep": {"requestId": "fail-keep"}},
		reactionFail:    map[string]any{"requestId": "r-fail", "text": "👍", "target": float64(7)},
		bridge:          coreBridge{commands: commands, done: done},
	}
	p.action(retryID)
	if len(commands) != 0 || p.reactionFail == nil || len(p.reactions) != 1 || len(p.failedReactions) != 1 || p.recovering || p.pending != nil {
		t.Fatalf("closed room retry button must not resend or consume failures: cmds=%d pending=%v recovering=%v", len(commands), p.pending != nil, p.recovering)
	}
	if statusRecoverActionAllowed(p.statusBarInput()) || p.currentStatusBar().ShowRecover {
		t.Fatal("closed panel status must never expose ShowRecover")
	}
}

func TestWindowsNativePickerInvalidReactEscAndNcDestroy(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	appInstance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	draftEdit, _, _ := createWnd.Call(0, addr(ptr("EDIT")), addr(ptr("")), 0, signed(-10000), signed(-10000), signed(240), signed(30), 0, 0, appInstance, 0)
	searchEdit, _, _ := createWnd.Call(0, addr(ptr("EDIT")), addr(ptr("")), 0, signed(-10000), signed(-10000), signed(240), signed(30), 0, 0, appInstance, 0)
	if draftEdit == 0 || searchEdit == 0 {
		t.Fatal("native EDIT controls unavailable")
	}
	defer ui32.NewProc("DestroyWindow").Call(draftEdit)
	defer func() {
		if v, _, _ := ui32.NewProc("IsWindow").Call(searchEdit); v != 0 {
			ui32.NewProc("DestroyWindow").Call(searchEdit)
		}
	}()
	setText(draftEdit, "草稿保留")
	owner := &panel{controls: map[int]uintptr{draftID: draftEdit, listID: draftEdit}, reactions: map[string]map[string]any{}, failedReactions: map[string]map[string]any{}}

	// Invalid react targets (0 and negative) must neither insert into draft nor close picker.
	for _, badTarget := range []int{0, -5} {
		ep := &emojiPickerWindow{owner: owner, mode: "react", targetID: badTarget}
		ep.pickText("👍")
		if ep.closed || getText(draftEdit) != "草稿保留" {
			t.Fatalf("invalid react target %d touched draft or closed picker: closed=%v text=%q", badTarget, ep.closed, getText(draftEdit))
		}
	}

	// Real subclass on search EDIT: non-IME arrows navigate, Esc closes react picker without draft write,
	// and WM_NCDESTROY restores original WndProc before forwarding.
	items := make([]emojiEntry, 24)
	for i := range items {
		items[i] = emojiEntry{Emoji: "😀", Name: "grinning"}
	}
	ep := &emojiPickerWindow{owner: owner, hwnd: 0, search: searchEdit, mode: "react", targetID: 42, items: items, selected: 0, emojiFont: makePickerFont(dpi(20), 400, "Segoe UI Emoji")}
	savedActive := activeEmojiPicker
	activeEmojiPicker = ep
	defer func() { activeEmojiPicker = savedActive }()

	if emojiSearchCallback == 0 {
		emojiSearchCallback = syscall.NewCallback(emojiSearchEditProc)
	}
	orig, _, _ := procSetWindowLongPtrW.Call(searchEdit, signed(gwlpWndProc), emojiSearchCallback)
	ep.origEdit = orig

	// Fresh EDIT has no active IME composition string -> arrow right navigates selection.
	emojiSearchEditProc(searchEdit, wmKeyDown, emojiVKRight, 0)
	if ep.selected != 1 || ep.closed {
		t.Fatalf("non-composing arrow should navigate grid: selected=%d closed=%v", ep.selected, ep.closed)
	}
	// Esc in non-composing react picker closes picker and leaves draft untouched.
	emojiSearchEditProc(searchEdit, wmKeyDown, 27, 0)
	if !ep.closed || getText(draftEdit) != "草稿保留" {
		t.Fatalf("Esc did not close picker cleanly or touched draft: closed=%v text=%q", ep.closed, getText(draftEdit))
	}

	// Destroy search EDIT: WM_NCDESTROY subclass branch restores orig and zeroes fields.
	ui32.NewProc("DestroyWindow").Call(searchEdit)
	if ep.origEdit != 0 || ep.search != 0 {
		t.Fatalf("WM_NCDESTROY did not clear subclass fields: orig=%x search=%x", ep.origEdit, ep.search)
	}
	ep.cleanup() // fallback must be idempotent and release picker font
	if ep.emojiFont != 0 || activeEmojiPicker == ep {
		t.Fatal("cleanup must release picker font and active singleton")
	}
}

func TestWindowsProductionChatReactionTargetsGhostRouting(t *testing.T) {
	// Runs on Windows CI: calls production chatReactionTargets directly (not just pure model).
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal("memory DC unavailable")
	}
	defer gdi.NewProc("DeleteDC").Call(dc)

	prevSmall, prevPanel, prevBold := smallFont, panelFont, smallBoldFont
	smallFont = makeFont(11, 400)
	panelFont = makeFont(13, 400)
	smallBoldFont = makeFont(12, 600)
	defer func() {
		for _, f := range []uintptr{smallFont, panelFont, smallBoldFont} {
			gdi.NewProc("DeleteObject").Call(f)
		}
		smallFont, panelFont, smallBoldFont = prevSmall, prevPanel, prevBold
	}()

	entry := map[string]any{
		"id": float64(7), "authorId": "peer-1", "name": "林青", "body": "核对这两个位置",
		"reactions": []any{
			map[string]any{"emoji": "👍", "count": float64(2), "mine": false},
			map[string]any{"emoji": "🎉", "count": float64(1), "mine": true},
		},
	}
	p := panel{me: "me", tab: "chat", thread: 0, display: []map[string]any{entry}}
	row := uiRect{0, 0, dpi(320), dpi(120)}
	cf := p.chatRowLayout(dc, row.L, row.T, row.R-row.L, 0, entry)

	targets, texts := p.chatReactionTargets(dc, entry, cf, row, 0)
	if len(texts) != 2 || len(targets.Strip.Chips) != 2 || !targets.Strip.HasGhost || targets.HasAdd {
		t.Fatalf("production chatReactionTargets must return 2 chips + ghost: texts=%v targets=%+v", texts, targets)
	}
	emojis := reactionEmojisOf(p.effectiveReactions(entry))
	for i, want := range []string{"👍", "🎉"} {
		rc := targets.Strip.Chips[i]
		act, emoji := reactionHitAction(hitReactionTargets((rc.L+rc.R)/2, (rc.T+rc.B)/2, targets), emojis)
		if act != "toggle" || emoji != want {
			t.Fatalf("production chip %d click got %s/%s want toggle %s", i, act, emoji, want)
		}
	}
	gr := targets.Strip.Ghost
	ghit := hitReactionTargets((gr.L+gr.R)/2, (gr.T+gr.B)/2, targets)
	if act, _ := reactionHitAction(ghit, emojis); ghit.Kind != chipHitGhost || act != "picker" {
		t.Fatalf("production ghost click must open picker: hit=%+v act=%q", ghit, act)
	}

	// Root & detail builders also keep exact 2 real chips without ghost-as-chip.
	f := p.commentRootLayout(dc, 0, 0, dpi(320), entry)
	rt, _ := p.commentRootReactionTargets(dc, entry, f)
	if len(rt.Strip.Chips) != 2 || rt.Strip.HasGhost || !rt.HasAdd {
		t.Fatalf("comment root reaction targets wrong: %+v", rt)
	}
	dt, _ := p.commentDetailReactionTargets(dc, entry, row)
	if len(dt.Strip.Chips) != 2 || dt.Strip.HasGhost || !dt.HasAdd {
		t.Fatalf("comment detail reaction targets wrong: %+v", dt)
	}
}

func TestWindowsChipDrawingPixelsAndGDIHandleBound(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal("memory DC unavailable")
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	header := struct {
		Size                   uint32
		Width, Height          int32
		Planes, BitCount       uint16
		Compression, SizeImage uint32
		XPels, YPels           int32
		Colors, Important      uint32
	}{Size: 40, Width: 240, Height: 120, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, addr(&header), 0, addr(&bits), 0, 0)
	if bmp == 0 || bits == nil {
		t.Fatal("DIB unavailable")
	}
	old, _, _ := selectGDI.Call(dc, bmp)
	defer func() { selectGDI.Call(dc, old); gdi.NewProc("DeleteObject").Call(bmp) }()

	priorSmall := smallFont
	if priorSmall == 0 {
		smallFont = makeFont(11, 400)
		defer gdi.NewProc("DeleteObject").Call(smallFont)
	}
	p := panel{}

	entry := map[string]any{"reactions": []any{
		map[string]any{"emoji": "👍", "count": float64(2), "mine": true},
		map[string]any{"emoji": "🎉", "count": float64(1), "mine": false},
	}}
	texts := []string{"👍 2", "🎉 1"}
	drawOnce := func() chipStripLayout {
		fill(dc, uiRect{0, 0, 240, 120}, bg)
		strip := chipStripBoxes([]int32{dpi(56), dpi(60), dpi(26)}, 2, dpi(8), dpi(8), dpi(180), dpi(22), dpi(4), dpi(6), false)
		p.drawChipStrip(dc, entry, texts, strip)
		p.drawReactionAddPill(dc, tasteRect{dpi(8), dpi(40), dpi(38), dpi(64)}, 1)
		gdi.NewProc("GdiFlush").Call()
		return strip
	}
	// Warm shared brushes and bounded icon DIB cache before counting handles.
	drawOnce()

	getRes := ui32.NewProc("GetGuiResources")
	curProc, _, _ := kernel.NewProc("GetCurrentProcess").Call()
	before, _, _ := getRes.Call(curProc, 0) // GR_GDI = 0
	for i := 0; i < 80; i++ {
		drawOnce()
	}
	after, _, _ := getRes.Call(curProc, 0)
	if after > before+4 {
		t.Fatalf("GDI handles grew across 80 draws: before=%d after=%d", before, after)
	}

	strip := drawOnce()
	c0, c1 := strip.Chips[0], strip.Chips[1]
	pxMine, _, _ := gdi.NewProc("GetPixel").Call(dc, uintptr((c0.L+c0.R)/2), uintptr(c0.T+2))
	if uint32(pxMine) != cMineChip {
		t.Fatalf("own chip fill pixel got %x want cMineChip %x", pxMine, cMineChip)
	}
	pxPeer, _, _ := gdi.NewProc("GetPixel").Call(dc, uintptr((c1.L+c1.R)/2), uintptr(c1.T+2))
	if uint32(pxPeer) != cSurface {
		t.Fatalf("peer chip fill pixel got %x want cSurface %x", pxPeer, cSurface)
	}
}
