package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoundStatusModelConnectedAlignedSpectatorAndIssue(t *testing.T) {
	connected := computeStatusBar(statusInput{Joined: true, Ready: true, StateLoaded: true, OnlineCount: 3})
	if connected.Kind != "idle" || connected.Text != "已连接 · 3 人在线" || !connected.Dot {
		t.Fatalf("unexpected connected status: %+v", connected)
	}
	aligned := computeStatusBar(statusInput{Joined: true, Ready: true, StateLoaded: true, Aligned: true, OnlineCount: 2})
	if aligned.Kind != "idle" || aligned.Text != "已对齐 · 2 人在线" {
		t.Fatalf("unexpected aligned status: %+v", aligned)
	}
	spec := computeStatusBar(statusInput{Joined: true, Ready: true, StateLoaded: true, Spectator: true})
	if spec.Kind != "idle" || spec.Text != "仅聊天 · 文档不同" || spec.Icon != "message-circle" || !isKubaiIconName(spec.Icon) {
		t.Fatalf("unexpected spectator status: %+v", spec)
	}
	paused := computeStatusBar(statusInput{Joined: true, Ready: true, StateLoaded: true, PausedStatus: "文档已被房主暂停同步"})
	if paused.Kind != "issue" || !paused.ShowRecover || paused.RecoverLabel != "恢复" || paused.Icon != "circle-alert" ||
		paused.Text != "画布同步已暂停" || !strings.Contains(paused.Detail, "房主暂停同步") {
		t.Fatalf("paused status must offer coral recover row: %+v", paused)
	}
	issue := computeStatusBar(statusInput{Joined: true, Ready: true, StateLoaded: true, Issue: "无法写入文档到临时目录"})
	if issue.Kind != "issue" || !issue.ShowRecover || issue.Detail == "" || issue.Text != "操作未完成" {
		t.Fatalf("unmatched in-room error must map to 操作未完成 with detail: %+v", issue)
	}
	closed := computeStatusBar(statusInput{Joined: true, Closed: true})
	if closed.Kind != "issue" || closed.ShowRecover || closed.Detail != "房主已结束这个房间。已有讨论仍可查看，离开房间后可加入新房间。" {
		t.Fatalf("closed room must not show recover button and must use Mac detail: %+v", closed)
	}
	postErr := computeStatusBar(statusInput{Joined: true, StateLoaded: true, PostError: "消息无效", PausedStatus: "paused"})
	if postErr.RecoverLabel != "重试" || !postErr.ShowRecover {
		t.Fatalf("post failure should route to retry first: %+v", postErr)
	}
	for _, pair := range [][2]uint32{{cCoralInk, cCoralSoft}, {cInk, cAccentFill}, {cInk, cRaised}, {cInk, cSurface}} {
		if contrastRatio(pair[0], pair[1]) < 4.5 {
			t.Fatalf("status bar text contrast below 4.5: %08x on %08x", pair[0], pair[1])
		}
	}
}

func TestRoundStatusProgressCapsuleAndETA(t *testing.T) {
	lobby := computeStatusBar(statusInput{
		Joined: false, Busy: true, Stage: "downloadingDocument",
		TransferLoaded: 25, TransferTotal: 100, TransferETA: 42,
	})
	if lobby.Kind != "progress" || lobby.Indeterminate || lobby.Progress != 0.25 ||
		lobby.PercentText != "25%" || lobby.ETAText != "约 42 秒" || lobby.Text != "正在下载文档" ||
		!strings.Contains(lobby.Detail, "取消") {
		t.Fatalf("lobby transfer capsule wrong: %+v", lobby)
	}
	lobbyRead := computeStatusBar(statusInput{Joined: false, Busy: true, Stage: "readingDocument"})
	if lobbyRead.Kind != "progress" || !lobbyRead.Indeterminate || lobbyRead.Text != "正在读取文档" {
		t.Fatalf("lobby reading stage must show indeterminate progress: %+v", lobbyRead)
	}
	roomSync := computeStatusBar(statusInput{Joined: true, Stage: "正在重新对齐画布"})
	if roomSync.Kind != "progress" || roomSync.Text != "正在重新对齐画布" {
		t.Fatalf("in-room realign progress missing: %+v", roomSync)
	}
	roomXfer := computeStatusBar(statusInput{Joined: true, Busy: true, Stage: "sharingDocument", TransferLoaded: 10, TransferTotal: 20, TransferETA: 0})
	if roomXfer.PercentText != "50%" || roomXfer.ETAText != "估算中" {
		t.Fatalf("in-room transfer percentage/eta wrong: %+v", roomXfer)
	}
	roomDone := computeStatusBar(statusInput{Joined: true, Busy: true, Stage: "sharingDocument", TransferLoaded: 20, TransferTotal: 20, TransferETA: 0})
	if roomDone.PercentText != "100%" || roomDone.ETAText != "即将完成" || strings.Contains(roomDone.Detail, "估算中") {
		t.Fatalf("completed transfer ETA = %+v", roomDone)
	}
	if got := formatStatusETA(0); got != "估算中" {
		t.Fatalf("eta 0: %q", got)
	}
	if got := formatStatusETA(59); got != "约 59 秒" {
		t.Fatalf("eta 59: %q", got)
	}
	if got := formatStatusETA(3599); got != "约 59 分 59 秒" {
		t.Fatalf("eta 3599 must match Mac minutes+seconds format: %q", got)
	}
	if got := formatStatusETA(60); got != "约 1 分" {
		t.Fatalf("eta 60 must match Mac whole-minute format: %q", got)
	}
	for _, scaleVal := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleVal }
		for _, w := range []int32{220, 280, 366, 420} {
			r := tasteRect{0, 0, scale(w), scale(24)}
			measure := func(s string) int32 { return int32(len([]rune(s))) * scale(6) }
			lt, rt := statusProgressTextRects(r, "100% · 约 59 秒", scale(12), scale(10), measure, scale)
			if lt.R > rt.L || lt.L < r.L || rt.R > r.R || lt.R <= lt.L {
				t.Fatalf("progress text rects overlap at w=%d scale=%d: lt=%+v rt=%+v", w, scaleVal, lt, rt)
			}
		}
	}
}

func TestRoundLobbyStatusBoundsAndCancel(t *testing.T) {
	for _, scaleVal := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleVal }
		for _, w := range []int32{240, 310, 366, 500} {
			for _, joining := range []bool{false, true} {
				for _, busy := range []bool{false, true} {
					st, cancel := lobbyStatusBounds(scale(w), joining, busy, scale)
					if st.L < 0 || st.R > scale(w) || st.R <= st.L || cancel.R > scale(w) || cancel.L >= cancel.R {
						t.Fatalf("lobby status escaped width: st=%+v cancel=%+v", st, cancel)
					}
					if cancel.B-cancel.T < scale(28) {
						t.Fatalf("cancel button too short: %+v", cancel)
					}
					if busy && st.R > cancel.L {
						t.Fatalf("busy lobby progress overlaps cancel: st=%+v cancel=%+v", st, cancel)
					}
				}
			}
		}
	}
}

func TestRoundEmptyStateVariantsAndLayout(t *testing.T) {
	cases := []struct {
		name, kind, query string
		spectator, canvas bool
	}{
		{"chat-first", "chat", "", false, true},
		{"comment-first", "comments", "", false, true},
		{"comment-canvas-unavailable", "comments", "", false, false},
		{"comment-spectator", "comments", "", true, false},
		{"activity", "activity", "", false, true},
		{"search-hit-none", "search-empty", "zzzz", false, true},
	}
	specs := map[string]emptyStateSpec{}
	for _, tc := range cases {
		s := buildEmptyState(tc.kind, tc.query, tc.spectator, tc.canvas)
		specs[tc.name] = s
		if s.Title == "" || s.Desc == "" || !isKubaiIconName(s.Icon) {
			t.Fatalf("%s incomplete or uses non-Kubai icon: %+v", tc.name, s)
		}
		for _, scaleVal := range []int32{1, 2} {
			scale := func(v int32) int32 { return v * scaleVal }
			for _, w := range []int32{200, 240, 310, 380} {
				areaW, areaH := scale(w), scale(280)
				l := emptyStateRects(areaW, areaH, s, scale)
				if l.Badge.R <= l.Badge.L || l.Icon.L < l.Badge.L || l.Icon.R > l.Badge.R {
					t.Fatalf("%s badge/icon geometry wrong: %+v", tc.name, l)
				}
				if l.Title.L < scale(8) || l.Title.R > areaW-scale(8) || l.Desc.L < scale(8) || l.Desc.R > areaW-scale(8) {
					t.Fatalf("%s text outside area: %+v", tc.name, l)
				}
				if l.Primary.R > l.Primary.L {
					if l.Primary.L < 0 || l.Primary.R > areaW {
						t.Fatalf("%s primary escaped: %+v", tc.name, l.Primary)
					}
					wantPrimary := s.PrimaryAction
					if !s.PrimaryEnabled {
						wantPrimary = ""
					}
					if got := emptyStateActionAt((l.Primary.L+l.Primary.R)/2, (l.Primary.T+l.Primary.B)/2, l, s); got != wantPrimary {
						t.Fatalf("%s primary hit got %q want %q (enabled=%v)", tc.name, got, wantPrimary, s.PrimaryEnabled)
					}
				}
				if l.Secondary.R > l.Secondary.L {
					if l.Secondary.L < 0 || l.Secondary.R > areaW {
						t.Fatalf("%s secondary escaped: %+v", tc.name, l.Secondary)
					}
					if got := emptyStateActionAt((l.Secondary.L+l.Secondary.R)/2, (l.Secondary.T+l.Secondary.B)/2, l, s); got != s.SecondaryAction {
						t.Fatalf("%s secondary hit got %q want %q", tc.name, got, s.SecondaryAction)
					}
				}
				if l.Primary.R > l.Primary.L && l.Secondary.R > l.Secondary.L &&
					!(l.Primary.B <= l.Secondary.T || l.Primary.R <= l.Secondary.L) {
					t.Fatalf("%s primary overlaps secondary: %+v", tc.name, l)
				}
				shifted := shiftEmptyLayout(l, scale(15), scale(23))
				if s.PrimaryAction != "" && s.PrimaryEnabled {
					sl := shifted.Primary
					if got := emptyStateActionAt((sl.L+sl.R)/2, (sl.T+sl.B)/2, shifted, s); got != s.PrimaryAction {
						t.Fatalf("shifted layout hit mismatch: %q", got)
					}
				}
			}
		}
	}
	if specs["comment-first"].PrimaryAction != "place-comment" || specs["comment-first"].PrimaryLabel != "画布选点" {
		t.Fatalf("comment empty must guide canvas pick: %+v", specs["comment-first"])
	}
	if specs["comment-canvas-unavailable"].PrimaryEnabled || specs["comment-canvas-unavailable"].PrimaryLabel != "画布选点" {
		t.Fatalf("unavailable canvas must show disabled pick button: %+v", specs["comment-canvas-unavailable"])
	}
	if specs["activity"].PrimaryAction != "" || specs["activity"].SecondaryAction != "" {
		t.Fatal("activity empty should be calm without buttons")
	}
	if specs["comment-spectator"].PrimaryAction != "switch-chat" || specs["comment-spectator"].SecondaryAction != "" {
		t.Fatalf("spectator empty must offer Mac primary switch-chat action: %+v", specs["comment-spectator"])
	}
	if specs["search-hit-none"].PrimaryLabel != "清空搜索" || specs["search-hit-none"].PrimaryAction != "clear-search" {
		t.Fatalf("search empty must offer clear search: %+v", specs["search-hit-none"])
	}
	if got := emptySearchTitle(strings.Repeat("猫", 40)); !strings.Contains(got, "…") || len([]rune(got)) > 22 {
		t.Fatalf("long query title must truncate cleanly: %q", got)
	}
	if got := buildEmptyState("search-empty", "", false, true); got.PrimaryAction != "" {
		t.Fatalf("empty query has nothing to clear: %+v", got)
	}
}

func TestRoundEmojiModeRoutingAndQuickRow(t *testing.T) {
	if normalizeEmojiPickerMode("react") != "react" || normalizeEmojiPickerMode("") != "insert" || normalizeEmojiPickerMode("weird") != "insert" {
		t.Fatal("normalizeEmojiPickerMode wrong")
	}
	r := routeEmojiPick("react", "🎨", 42)
	if r.Action != "reaction" || r.Emoji != "🎨" || r.Target != 42 {
		t.Fatalf("react route wrong: %+v", r)
	}
	if r := routeEmojiPick("insert", "🎨", 42); r.Action != "insert" || r.Target != 0 {
		t.Fatalf("insert route must ignore target: %+v", r)
	}
	for _, badTarget := range []int{0, -1, -42} {
		if r := routeEmojiPick("react", "🎨", badTarget); r != (emojiPickRoute{}) {
			t.Fatalf("react with non-positive target must return empty route, never insert draft: %+v", r)
		}
	}
	if r := routeEmojiPick("insert", "   ", 1); r.Action != "" {
		t.Fatalf("blank emoji must produce no route: %+v", r)
	}
	quick := quickReactionEmojis()
	if len(quick) != 5 || quick[0] != "👍" || quick[1] != "❤️" {
		t.Fatalf("quick reactions mismatch: %v", quick)
	}
	bar := emojiRect{L: 10, T: 50, R: 310, B: 82}
	for i := 0; i < 5; i++ {
		midX := bar.L + int32(i)*60 + 20
		if got := emojiQuickAt(midX, 65, bar, 5); got != i {
			t.Fatalf("quick hit %d at x=%d got %d", i, midX, got)
		}
	}
	if emojiQuickAt(bar.R, 65, bar, 5) != -1 || emojiQuickAt(20, 40, bar, 5) != -1 || emojiQuickAt(20, 65, bar, 0) != -1 {
		t.Fatal("quick row out-of-bounds hit should be -1")
	}
	for _, scaleVal := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleVal }
		grid := emojiRect{L: 10 * scaleVal, T: 88 * scaleVal, R: 314 * scaleVal, B: 316 * scaleVal}
		badge := emojiSearchBadgeRect(grid, scale)
		clearR := emojiClearSearchRect(grid, scale)
		if badge.B >= clearR.T || badge.L < grid.L || clearR.R > grid.R {
			t.Fatalf("search empty badge/clear geometry wrong: badge=%+v clear=%+v", badge, clearR)
		}
	}
}

func TestRoundChatReactionZoneAndPresenceStack(t *testing.T) {
	scale := func(v int32) int32 { return v }
	g := chatReactionGeom{RowL: 0, RowTVisual: 0, RowR: 300, BubbleTVisual: 26, ChipsTopVisual: 62, BubbleL: 16, BubbleR: 286}
	noChipTargets := chatReactionTargetsForWidths(nil, 0, g, 22, 4, 6, scale)
	if !noChipTargets.HasAdd || len(noChipTargets.Strip.Chips) != 0 {
		t.Fatal("chat without chips must expose a standalone visible add target")
	}
	if hitReactionTargets(100, 50, noChipTargets).Kind != chipHitNone {
		t.Fatal("body click without chips must not trigger reaction")
	}
	if act, _ := reactionHitAction(hitReactionTargets((noChipTargets.Add.L+noChipTargets.Add.R)/2, (noChipTargets.Add.T+noChipTargets.Add.B)/2, noChipTargets), nil); act != "picker" {
		t.Fatal("visible chat add button click must open picker")
	}
	chipTargets := chatReactionTargetsForWidths([]int32{48, 52, 24}, 2, g, 22, 4, 6, scale)
	emojis := []string{"👍", "🎉"}
	if c0 := chipTargets.Strip.Chips[0]; hitReactionTargets((c0.L+c0.R)/2, (c0.T+c0.B)/2, chipTargets) != (chipHit{Kind: chipHitReaction, Index: 0}) {
		t.Fatal("chip 0 click must resolve reaction index 0")
	} else if act, emoji := reactionHitAction(hitReactionTargets((c0.L+c0.R)/2, (c0.T+c0.B)/2, chipTargets), emojis); act != "toggle" || emoji != "👍" {
		t.Fatalf("chip 0 must toggle emoji, not open picker: %s %s", act, emoji)
	}
	if !chipTargets.Strip.HasGhost || chipTargets.HasAdd {
		t.Fatal("chat with chips uses ghost chip as single add entry")
	}
	if act, _ := reactionHitAction(hitReactionTargets((chipTargets.Strip.Ghost.L+chipTargets.Strip.Ghost.R)/2, (chipTargets.Strip.Ghost.T+chipTargets.Strip.Ghost.B)/2, chipTargets), emojis); act != "picker" {
		t.Fatal("ghost chip click must open full picker")
	}
	if hitReactionTargets(-1, 12, chipTargets).Kind != chipHitNone {
		t.Fatal("point outside row must not trigger reaction")
	}
	_, _, _, total0 := presenceStackMetrics(0)
	_, _, _, total1 := presenceStackMetrics(1)
	_, _, step4, total4 := presenceStackMetrics(4)
	_, _, _, total8 := presenceStackMetrics(8)
	if total0 != 0 || total1 <= 0 || total8 != total4 || step4 >= 22 || total4 >= 4*22 {
		t.Fatalf("presence stack metrics wrong: total0=%d total1=%d total4=%d total8=%d step4=%d", total0, total1, total4, total8, step4)
	}
}

func TestRoundIconModelAndPremultipliedBGRA(t *testing.T) {
	if !isKubaiIconName("smile") || isKubaiIconName("../smile") || isKubaiIconName("") || isKubaiIconName("heart-solid") {
		t.Fatal("kubai icon name validation failed")
	}
	if normalizeKubaiTint("muted") != "muted" || normalizeKubaiTint("bogus") != "ink" {
		t.Fatal("tint normalization wrong")
	}
	if fn, ok := kubaiIconFileName("arrow-up", "accent"); !ok || fn != "arrow-up-accent.png" {
		t.Fatalf("file name helper wrong: %q %v", fn, ok)
	}
	if _, ok := kubaiIconFileName("../../etc/passwd", "ink"); ok || kubaiIconCandidates("/x/y.exe", "bad", "ink") != nil {
		t.Fatal("invalid icon name must not produce paths")
	}
	exe := filepath.Join(string(filepath.Separator)+"opt", "Together", "Together.exe")
	cands := kubaiIconCandidates(exe, "bell", "ink")
	wantExe := filepath.Join(filepath.Dir(exe), "resources", "assets", "kubai-icons", "bell-ink.png")
	foundExe := false
	seen := map[string]bool{}
	for _, c := range cands {
		if c == wantExe {
			foundExe = true
		}
		if seen[c] {
			t.Fatalf("duplicate candidate %q", c)
		}
		seen[c] = true
	}
	if !foundExe {
		t.Fatalf("missing exe-relative resource path %s in %v", wantExe, cands)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 0})
	img.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 0, B: 128, A: 128})
	w, h, stride, data := premultipliedBGRA(img)
	if w != 2 || h != 1 || stride != 8 || len(data) != 8 {
		t.Fatalf("premultiply shape wrong: %d %d %d %d", w, h, stride, len(data))
	}
	if data[0] != 0 || data[1] != 0 || data[2] != 0 || data[3] != 0 {
		t.Fatalf("fully transparent pixel must have zeroed RGB: %v", data[:4])
	}
	if data[4] != 64 || data[5] != 0 || data[6] != 128 || data[7] != 128 {
		t.Fatalf("half alpha premultiply wrong (want BGRA 64,0,128,128): %v", data[4:])
	}
	if w, h, _, d := premultipliedBGRA(nil); w != 0 || h != 0 || d != nil {
		t.Fatal("nil image must return empty result")
	}

	tints := []string{"ink", "accent", "muted", "light"}
	iconsDir := filepath.Join("assets", "kubai-icons")
	checked := 0
	for name := range kubaiIconNameSet {
		for _, tint := range tints {
			p := filepath.Join(iconsDir, name+"-"+tint+".png")
			raw, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("missing pregenerated icon %s: %v", p, err)
			}
			decoded, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("decode %s: %v", p, err)
			}
			pw, ph, ps, pdata := premultipliedBGRA(decoded)
			if pw != 48 || ph != 48 || ps != 48*4 || len(pdata) != ps*ph {
				t.Fatalf("%s unexpected dimensions: %dx%d", p, pw, ph)
			}
			hasVisible := false
			for i := 0; i < len(pdata); i += 4 {
				if pdata[i+3] == 0 && (pdata[i] != 0 || pdata[i+1] != 0 || pdata[i+2] != 0) {
					t.Fatalf("%s transparent pixel carries unassociated RGB at byte %d", p, i)
				}
				if pdata[i+3] > 0 {
					hasVisible = true
				}
			}
			if !hasVisible {
				t.Fatalf("%s has no visible pixels", p)
			}
			checked++
		}
	}
	if checked != 33*4 {
		t.Fatalf("checked %d PNG variants, want %d", checked, 33*4)
	}
}

func TestRoundSourceContractsAndNoRegression(t *testing.T) {
	drawSrc, err := os.ReadFile("panel_drawing_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(drawSrc)
	start := strings.Index(s, "func (p *panel) emojiMenuFor(")
	end := indexFrom(s, "\nfunc ", start+10)
	if start < 0 || end <= start {
		t.Fatal("emojiMenuFor not found")
	}
	menuBody := s[start:end]
	for _, banned := range []string{"CreatePopupMenu", "AppendMenuW", "TrackPopupMenu"} {
		if strings.Contains(menuBody, banned) {
			t.Fatalf("emojiMenuFor must open full picker, not native 5-item menu: found %s", banned)
		}
	}
	if !strings.Contains(menuBody, "openEmojiPickerReact") {
		t.Fatal("emojiMenuFor must route to openEmojiPickerReact")
	}
	rs := strings.Index(s, "func (p *panel) sendReaction(")
	if rs < 0 {
		t.Fatal("sendReaction missing")
	}
	re := indexFrom(s, "\nfunc ", rs+10)
	if re < 0 {
		re = len(s)
	}
	reactionBody := s[rs:re]
	for _, token := range []string{`"kind": "reaction"`, `"requestId"`, `"target"`, "optimisticReactions", "p.bridge.send(packet)"} {
		if !strings.Contains(reactionBody, token) {
			t.Fatalf("sendReaction lost existing reaction semantics: missing %s", token)
		}
	}
	if !strings.Contains(s, "ui.drawEmptyState(w, r)") {
		t.Fatal("list erase background must render designed empty state")
	}

	epSrc, _ := os.ReadFile("emoji_picker_windows.go")
	es := string(epSrc)
	for _, token := range []string{
		"routeEmojiPick(ep.mode, text, ep.targetID)",
		"owner.sendReaction(route.Emoji, route.Target)",
		"owner.insertIntoDraft(route.Emoji)",
		"imeComposing(h)",
		`normalizeEmojiPickerMode(ep.mode) == "react"`,
	} {
		if !strings.Contains(es, token) {
			t.Fatalf("emoji_picker_windows.go missing mode/IME guard token %q", token)
		}
	}
	hs := strings.Index(es, "if ep.handleKey(int(w))")
	ic := strings.LastIndex(es[:max(0, hs)], "if !imeComposing(h)")
	if hs < 0 || ic < 0 || hs-ic > 200 {
		t.Fatalf("handleKey in search edit must remain guarded by !imeComposing(h): hs=%d ic=%d", hs, ic)
	}

	iconWinSrc, _ := os.ReadFile("icon_draw_windows.go")
	iw := string(iconWinSrc)
	if !strings.Contains(iw, "CreateDIBSection") || !strings.Contains(iw, "AlphaBlend") || !strings.Contains(iw, "0x01FF0000") {
		t.Fatal("icon_draw_windows.go must use 32bpp DIB + AlphaBlend")
	}
	if paint := iw[strings.Index(iw, "func drawKubaiIcon("):]; strings.Contains(paint, "DeleteObject") || strings.Contains(paint, "DeleteDC") {
		t.Fatal("cached icon bitmaps/DCs must never be deleted during paint")
	}
	if !strings.Contains(iw, `if prev, _, _ := selectGDI.Call(memDC, bmp); prev == 0 {`) {
		t.Fatal("icon cache load must handle SelectObject failure and release its own uncached bitmap")
	}

	panelSrc, _ := os.ReadFile("panel_windows.go")
	ps := string(panelSrc)
	if !strings.Contains(ps, `drawKubaiOr(dc, "arrow-up"`) || !strings.Contains(ps, `drawKubaiOr(dc, "smile"`) {
		t.Fatal("composer send and reaction keys must draw Kubai icons")
	}
	if strings.Contains(ps, "bs.Status.R-bs.Status.L-dpi(124)") {
		t.Fatal("old compressed status row layout must be removed")
	}
}
