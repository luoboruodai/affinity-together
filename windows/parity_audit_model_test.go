package main

import (
	"os"
	"strings"
	"sync"
	"testing"
)

func TestW4MacPaletteContrastAndSageDarkInk(t *testing.T) {
	fgs := []struct {
		name string
		c    uint32
	}{{"ink", cInk}, {"secondary", cSecondary}, {"muted", cMuted}, {"accentText", cAccentText}}
	bgs := []struct {
		name string
		c    uint32
	}{{"canvas", cCanvas}, {"surface", cSurface}, {"raised", cRaised}, {"mineChip", cMineChip}}
	for _, fg := range fgs {
		for _, bg := range bgs {
			r := parityAuditContrastColorRef(fg.c, bg.c)
			if r < 4.5 {
				t.Errorf("text %s on %s contrast = %.2f, want >= 4.5", fg.name, bg.name, r)
			}
		}
		// Sage accentFill must only pair with dark ink/accentText (>=4.5).
		rSage := parityAuditContrastColorRef(fg.c, cAccentFill)
		t.Logf("contrast %-10s on accentFill(#CDE098) = %.2f:1", fg.name, rSage)
	}
	if r := parityAuditContrastColorRef(cInk, cAccentFill); r < 4.5 {
		t.Errorf("ink on sage accentFill = %.2f < 4.5", r)
	}
	if r := parityAuditContrastColorRef(cAccentText, cAccentFill); r < 4.5 {
		t.Errorf("accentText on sage accentFill = %.2f < 4.5", r)
	}
	white := colorFromSRGB(0xFFFFFF)
	if r := parityAuditContrastColorRef(white, cAccentFill); r >= 4.5 {
		t.Errorf("counter-evidence broken: white on sage unexpectedly >=4.5 (%.2f)", r)
	}
	for _, pair := range [][2]uint32{{cCoralInk, cCoralSoft}, {cCoralInk, cSurface}, {cCoralInk, cCanvas}} {
		if r := parityAuditContrastColorRef(pair[0], pair[1]); r < 4.5 {
			t.Errorf("coralInk on %08x contrast = %.2f < 4.5", pair[1], r)
		}
	}
}

func TestW4AvatarInitialInkChoosesHigherContrast(t *testing.T) {
	for _, hex := range []uint32{0xCDE098, 0xF5F2E9, 0xECE9DF, 0xDDF2E1, 0xF4ECC8, 0x7163DB, 0x1D332A, 0x3B5A24, 0xE8855A} {
		member := colorFromSRGB(hex)
		picked := parityAuditAvatarInk(member)
		white := colorFromSRGB(0xFFFFFF)
		rPick := parityAuditContrastColorRef(picked, member)
		rWhite := parityAuditContrastColorRef(white, member)
		rInk := parityAuditContrastColorRef(cInk, member)
		if rPick < max(rWhite, rInk)-0.001 {
			t.Errorf("member #%06X picked lower-contrast ink (%.2f vs white %.2f / ink %.2f)", hex, rPick, rWhite, rInk)
		}
	}
	sage := colorFromSRGB(0xCDE098)
	if parityAuditAvatarInk(sage) != cInk {
		t.Errorf("light sage avatar should use dark cInk initial, white would be %.2f:1", parityAuditContrastColorRef(colorFromSRGB(0xFFFFFF), sage))
	}
}

func TestW4RoomAndLobbyErrorCopyParity(t *testing.T) {
	cases := []struct {
		raw      string
		lobby    string
		room     string
		reassure string
	}{
		{"read ECONNRESET", "连接断开了", "连接断开了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"socket hang up", "连接断开了", "连接断开了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"本地协作服务已退出", "连接断开了", "连接断开了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"connect ETIMEDOUT", "连接超时了", "连接超时了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"请求超时", "连接超时了", "连接超时了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"getaddrinfo ENOTFOUND relay", "网络连接不可用", "网络连接不可用", "检查网络或系统代理后重试，本地输入的草稿还在。"},
		{"网络连接失败", "网络连接不可用", "网络连接不可用", "检查网络或系统代理后重试，本地输入的草稿还在。"},
		{"需要 Node.js 22", "协作服务未就绪", "协作服务未就绪", "需要本机安装 Node.js 22 或更新版本，安装后重新打开面板。"},
		{"房间令牌无效", "房间令牌有问题", "房间令牌有问题", "核对一下 10 位房间令牌，或让房主重新发一次。"},
		{"房间不存在", "房间令牌有问题", "房间令牌有问题", "核对一下 10 位房间令牌，或让房主重新发一次。"},
		// Unmatched failure: lobby says 暂时连不上房间, in-room must say 操作未完成 (red line).
		{"EACCES: permission denied open /tmp/x.afpackage", "暂时连不上房间", "操作未完成", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"写入图层失败", "暂时连不上房间", "操作未完成", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		// Raw 断开/重连/offline that don't trip errorTitle still map to 连接断开了 in room.
		{"连接断开，正在重连", "暂时连不上房间", "连接断开了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
		{"peer offline", "暂时连不上房间", "连接断开了", "连接恢复后会自动重新同步，本地输入的草稿还在。"},
	}
	for _, tc := range cases {
		if got := parityAuditErrorTitle(tc.raw); got != tc.lobby {
			t.Errorf("errorTitle(%q) = %q, want %q", tc.raw, got, tc.lobby)
		}
		if got := parityAuditRoomErrorTitle(tc.raw); got != tc.room {
			t.Errorf("roomErrorTitle(%q) = %q, want %q", tc.raw, got, tc.room)
		}
		if got := parityAuditErrorReassurance(tc.raw); got != tc.reassure {
			t.Errorf("errorReassurance(%q) = %q, want %q", tc.raw, got, tc.reassure)
		}
	}

	// Cross-source guard: verify expected literals still exist verbatim in Mac Swift truth source.
	// Skip ONLY when the sibling native tree is absent (standalone Windows package host).
	if swift, err := os.ReadFile("../native/EmptyStateView.swift"); err == nil {
		text := string(swift)
		for _, s := range []string{"连接断开了", "连接超时了", "网络连接不可用", "协作服务未就绪", "房间令牌有问题", "暂时连不上房间", "操作未完成"} {
			if !strings.Contains(text, `"`+s+`"`) {
				t.Errorf("Mac EmptyStateView.swift missing literal %q — parity table may have drifted", s)
			}
		}
	} else {
		t.Logf("native/EmptyStateView.swift not beside windows/ (%v); checked built-in reference table only", err)
	}
}

func TestW4PauseStatusErrorStayDistinct(t *testing.T) {
	if title, resume := parityAuditWarningPresentation("文档写入被暂停", "网络波动", "旧错误"); title != "画布同步已暂停" || !resume {
		t.Errorf("pause branch = (%q, %v), want (画布同步已暂停, true)", title, resume)
	}
	if title, resume := parityAuditWarningPresentation("", "连接已断开，正在重连…", ""); title != "连接中断，正在重连" || resume {
		t.Errorf("disconnect status branch = (%q, %v), want (连接中断，正在重连, false)", title, resume)
	}
	if title, resume := parityAuditWarningPresentation("", "Peer offline timeout", ""); title != "连接中断，正在重连" || resume {
		t.Errorf("offline status branch = (%q, %v), want (连接中断，正在重连, false)", title, resume)
	}
	if title, resume := parityAuditWarningPresentation("", "同步服务响应慢", ""); title != "网络连接有波动" || resume {
		t.Errorf("generic status branch = (%q, %v), want (网络连接有波动, false)", title, resume)
	}
	if title, resume := parityAuditWarningPresentation("", "", "写入临时文件失败"); title != "操作未完成" || resume {
		t.Errorf("in-room error branch = (%q, %v), want (操作未完成, false)", title, resume)
	}
}

func TestW4StartProgressStageLocalizationParity(t *testing.T) {
	cases := []struct {
		stage string
		total int
		want  string
	}{
		{"resolvingInvite", 0, "正在查找房间"},
		{"sharingDocument", 0, "正在准备共享文档"},
		{"sharingDocument", 4096, "正在上传房间文档"},
		{"downloadingDocument", 0, "正在下载房主文档"},
		{"openingDocument", 0, "正在打开协作文档"},
		{"readingDocument", 0, "正在读取 Affinity 文档"},
		{"creatingRoom", 0, "正在创建房间"},
		{"joiningRoom", 0, "正在核对文档并加入房间"},
	}
	for _, tc := range cases {
		got, ok := parityAuditStartStageTitle(tc.stage, tc.total)
		if !ok || got != tc.want {
			t.Errorf("stage %q total %d -> (%q, %v), want %q", tc.stage, tc.total, got, ok, tc.want)
		}
	}
	if got, ok := parityAuditStartStageTitle("complete", 0); ok || got != "" {
		t.Errorf("unmapped complete stage should keep prior stage, got (%q, %v)", got, ok)
	}
}

func TestW4IndeterminateReduceMotionCenteredNotLeftAnchored(t *testing.T) {
	const trackW = int32(240)
	firstX, segW := parityAuditIndeterminateSegment(trackW, true, 0)
	center := firstX + segW/2
	if center < trackW/2-1 || center > trackW/2+1 {
		t.Errorf("reduceMotion segment center = %d (x=%d w=%d), want ~%d (Mac offsetX=travel*0.5)", center, firstX, segW, trackW/2)
	}
	for _, phase := range []float64{0, 0.25, 0.5, 0.75, 1} {
		if x, w := parityAuditIndeterminateSegment(trackW, true, phase); x != firstX || w != segW {
			t.Errorf("reduceMotion segment moved with phase %.2f: x=%d w=%d", phase, x, w)
		}
	}
	if x0, _ := parityAuditIndeterminateSegment(trackW, false, 0); x0 != 0 {
		t.Errorf("animated phase 0 offsetX = %d, want 0", x0)
	}
	if x1, w := parityAuditIndeterminateSegment(trackW, false, 1); x1 != trackW-w {
		t.Errorf("animated phase 1 offsetX = %d, want travel %d", x1, trackW-w)
	}
	// Narrow track smaller than minimum 44px segment must never produce negative travel.
	for _, w := range []int32{1, 10, 30, 44, 45, 1000} {
		for _, rm := range []bool{true, false} {
			x, sw := parityAuditIndeterminateSegment(w, rm, 0.5)
			if sw < 1 || sw > w || x < 0 || x+sw > w {
				t.Errorf("trackW=%d rm=%v invalid segment x=%d w=%d", w, rm, x, sw)
			}
		}
	}
}

func TestW4MultiMonitorWorkAreaDPIAndDocking(t *testing.T) {
	// Secondary monitor left of primary, negative X work area (taskbar at bottom 40px).
	const wl, wt, wr, wb = int32(-1920), int32(0), int32(0), int32(1040)
	// Off-screen far right rect must be pulled fully inside work area.
	x, y, w, h := parityAuditFitRectToWorkArea(500, -300, 366, 610, wl, wt, wr, wb)
	if x < wl || y < wt || x+w > wr || y+h > wb {
		t.Fatalf("off-screen rect not clamped to work area: (%d,%d %dx%d)", x, y, w, h)
	}
	// Oversized window must shrink to work area and remain contained.
	x, y, w, h = parityAuditFitRectToWorkArea(-5000, 5000, 4000, 3000, wl, wt, wr, wb)
	if x != wl || y != wt || w != wr-wl || h != wb-wt {
		t.Fatalf("oversized rect expected to fill work area: (%d,%d %dx%d)", x, y, w, h)
	}
	// Docking to host top-right on secondary negative-X monitor.
	for _, host := range [][4]int32{{-1800, 20, -200, 1000}, {-500, 10, 300, 900}} {
		dx, dy := parityAuditDockTopRight(host[0], host[1], host[2], host[3], wl, wt, wr, wb, 350, 570)
		if dx < wl || dy < wt || dx+350 > wr || dy+570 > wb {
			t.Errorf("docked panel outside work area: (%d,%d) for host %v", dx, dy, host)
		}
	}
	// DPI conversion: 96 -> 144 (150%), 144 -> 96 round-trip, invalid DPI falls back to 96.
	if got := parityAuditScaleForDPI(366, 96, 144); got != 549 {
		t.Errorf("366px @96dpi -> 144dpi = %d, want 549", got)
	}
	if got := parityAuditScaleForDPI(parityAuditScaleForDPI(610, 96, 144), 144, 96); got < 609 || got > 611 {
		t.Errorf("DPI round trip 610 -> %d", got)
	}
	if got := parityAuditScaleForDPI(100, 0, 0); got != 100 {
		t.Errorf("zero DPI fallback expected identity, got %d", got)
	}
}

func TestW4BridgeQueueCoalescingDrainAndConcurrency(t *testing.T) {
	var q parityAuditBridgeQueue
	firstCount := 0
	for i := 0; i < 50; i++ {
		if q.push(map[string]any{"seq": i}) {
			firstCount++
		}
	}
	if firstCount != 1 {
		t.Fatalf("50-burst push produced %d wake-up signals, want exactly 1", firstCount)
	}
	batch := q.drain()
	if len(batch) != 50 || q.len() != 0 {
		t.Fatalf("drain got %d items, remaining %d", len(batch), q.len())
	}
	for i, m := range batch {
		if v, _ := m["seq"].(int); v != i {
			t.Fatalf("queue order broken at %d: seq=%v", i, m["seq"])
		}
	}
	if !q.push(map[string]any{"seq": 50}) {
		t.Fatal("push after drain must report non-empty transition (wake-up needed)")
	}
	q.drain()

	// Concurrent producers + consumer: zero message loss, zero panic, zero race.
	var cq parityAuditBridgeQueue
	const producers, perProducer = 4, 150
	done := make(chan struct{})
	var received sync.Map
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		for {
			select {
			case <-done:
				for _, m := range cq.drain() {
					received.Store(m["id"].(int), true)
				}
				return
			default:
			}
			for _, m := range cq.drain() {
				received.Store(m["id"].(int), true)
			}
		}
	}()
	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; i < perProducer; i++ {
				cq.push(map[string]any{"id": p*perProducer + i})
			}
		}(p)
	}
	wg.Wait()
	close(done)
	<-consumerDone
	seen := 0
	received.Range(func(_, _ any) bool { seen++; return true })
	if seen != producers*perProducer {
		t.Fatalf("concurrent queue lost messages: unique=%d want=%d", seen, producers*perProducer)
	}
}

func TestW4ParityAuditNextCommandStopAndCommands(t *testing.T) {
	commands := make(chan map[string]any, 2)
	stop := make(chan struct{})
	m1 := map[string]any{"op": "cursor", "n": 1}
	commands <- m1
	got, ok := parityAuditNextCommand(commands, stop)
	if !ok || got["n"] != 1 {
		t.Fatalf("expected queued command before stop, got (%v, %v)", got, ok)
	}
	if !parityAuditCanSend(nil, stop) {
		t.Fatal("open done/stop must allow send")
	}
	close(stop)
	// Even with commands still buffered, stop must win so writer exits and closes stdin.
	commands <- map[string]any{"op": "say", "n": 2}
	if _, ok := parityAuditNextCommand(commands, stop); ok {
		t.Fatal("after stop closed, parityAuditNextCommand must return ok=false even when commands buffered")
	}
	if parityAuditCanSend(nil, stop) {
		t.Fatal("closed stop must block new sends")
	}
	doneCh := make(chan struct{})
	close(doneCh)
	if parityAuditCanSend(doneCh, nil) {
		t.Fatal("closed done must block new sends")
	}
}

func TestW4BridgeWindowsSourceContract(t *testing.T) {
	b, err := os.ReadFile("bridge_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{"createNoWindow", "CreationFlags: createNoWindow", "HideWindow: true", "parityAuditNextCommand", "b.stopped"} {
		if !strings.Contains(src, want) {
			t.Errorf("bridge_windows.go missing %q", want)
		}
	}
	for _, banned := range []string{"close(b.commands)", "b.commands = nil"} {
		if strings.Contains(src, banned) {
			t.Errorf("bridge_windows.go must not contain %q (send-on-closed / data race hazard)", banned)
		}
	}
}
