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
