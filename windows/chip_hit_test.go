package main

import (
	"strings"
	"testing"
)

func TestS3ClosedPriorityAndRecoverActionGuard(t *testing.T) {
	combos := map[string]statusInput{
		"Closed+PostError":       {Joined: true, Ready: true, Closed: true, PostError: "消息无效"},
		"Closed+PausedStatus":    {Joined: true, Ready: true, Closed: true, PausedStatus: "房主暂停同步"},
		"Closed+Issue":           {Joined: true, Ready: true, Closed: true, Issue: "画布连接断开"},
		"Closed+BusyTransfer":    {Joined: true, Ready: true, Closed: true, Busy: true, Stage: "sharingDocument", TransferLoaded: 62, TransferTotal: 100, TransferETA: 30},
		"Closed+Indeterminate":   {Joined: true, Ready: true, Closed: true, Busy: true, Stage: "syncing"},
		"Closed+Recovering":      {Joined: true, Ready: true, Closed: true, Recovering: true},
		"Closed+AllStaleSignals": {Joined: true, Ready: true, Closed: true, Busy: true, PostError: "err", PausedStatus: "pause", Issue: "issue", Recovering: true, TransferLoaded: 3, TransferTotal: 10},
	}
	for name, in := range combos {
		st := computeStatusBar(in)
		if st.Kind != "issue" || st.Text != "房间已结束" || st.ShowRecover || st.RecoverLabel != "" ||
			st.Indeterminate || st.Progress != 0 || st.PercentText != "" || st.ETAText != "" {
			t.Fatalf("%s must render clean closed issue with no recover/progress remnants: %+v", name, st)
		}
		if statusRecoverActionAllowed(in) {
			t.Fatalf("%s must not allow status recover action", name)
		}
		flags := computeStatusRowActionFlags(in, "comments", 0)
		if flags.ShowRecover || flags.ShowAlign || flags.ShowMark {
			t.Fatalf("%s closed status row must hide recover/align/mark actions: %+v", name, flags)
		}
	}
	// Non-closed counterparts still expose recover so closed priority never kills real recovery.
	openCases := []statusInput{
		{Joined: true, Ready: true, StateLoaded: true, PostError: "网络错误"},
		{Joined: true, Ready: true, StateLoaded: true, PausedStatus: "同步暂停"},
		{Joined: true, Ready: true, StateLoaded: true, Issue: "连接异常"},
	}
	for i, in := range openCases {
		if !computeStatusBar(in).ShowRecover || !statusRecoverActionAllowed(in) {
			t.Fatalf("open recoverable case %d must still allow recover: %+v", i, computeStatusBar(in))
		}
	}
	// Real crosshair is exposed on normal joined bars and hidden for spectator/progress.
	normalFlags := computeStatusRowActionFlags(statusInput{Joined: true, Ready: true, StateLoaded: true, OnlineCount: 3}, "chat", 0)
	if !normalFlags.ShowAlign || normalFlags.ShowMark || normalFlags.ShowRecover {
		t.Fatalf("normal chat bar must show crosshair without extra buttons: %+v", normalFlags)
	}
	if !computeStatusRowActionFlags(statusInput{Joined: true, Ready: true, StateLoaded: true}, "comments", 0).ShowMark {
		t.Fatal("comment root normal bar keeps canvas point pin")
	}
	if computeStatusRowActionFlags(statusInput{Joined: true, Ready: true, StateLoaded: true, Spectator: true}, "chat", 0).ShowAlign {
		t.Fatal("spectator must not get align crosshair")
	}
	if computeStatusRowActionFlags(statusInput{Joined: true, Ready: true, Stage: "syncing"}, "chat", 0).ShowAlign {
		t.Fatal("progress bar must not get align crosshair overlay")
	}
}

func TestS3GhostCountSplitAndChatTargetActions(t *testing.T) {
	// Regression for P1-A: raw texts/widths already append trailing ghost ("+").
	rawTexts := []string{"👍 2", "🎉 1", "+"}
	rawWidths := []int32{54, 62, 24}
	emojis := []string{"👍", "🎉"}

	chipCount, texts, widths := splitReactionStripLayout(rawTexts, rawWidths, 2, true)
	if chipCount != 2 || len(texts) != 2 || len(widths) != 3 || widths[2] != 24 {
		t.Fatalf("split with ghost wrong: count=%d texts=%v widths=%v", chipCount, texts, widths)
	}
	g := chatReactionGeom{RowL: 0, RowTVisual: 0, RowR: 300, BubbleTVisual: 26, ChipsTopVisual: 60, BubbleL: 16, BubbleR: 286}
	targets := chatReactionTargetsForWidths(widths, chipCount, g, 22, 4, 6, func(v int32) int32 { return v })
	if len(targets.Strip.Chips) != 2 || !targets.Strip.HasGhost || targets.HasAdd {
		t.Fatalf("chat strip must have exactly 2 real chips plus ghost, got %+v", targets)
	}
	for i, wantEmoji := range emojis {
		rc := targets.Strip.Chips[i]
		act, emoji := reactionHitAction(hitReactionTargets((rc.L+rc.R)/2, (rc.T+rc.B)/2, targets), emojis)
		if act != "toggle" || emoji != wantEmoji {
			t.Fatalf("chip %d must toggle %s, got %s/%s", i, wantEmoji, act, emoji)
		}
	}
	gr := targets.Strip.Ghost
	ghit := hitReactionTargets((gr.L+gr.R)/2, (gr.T+gr.B)/2, targets)
	if ghit.Kind != chipHitGhost {
		t.Fatalf("ghost rect must hit chipHitGhost, got %+v", ghit)
	}
	if act, _ := reactionHitAction(ghit, emojis); act != "picker" {
		t.Fatalf("ghost click must open picker, got action %q", act)
	}

	// Without ghost (comment root/detail): widths has exactly chipCount entries, no ghost.
	c0, _, w0 := splitReactionStripLayout(rawTexts, rawWidths, 2, false)
	if c0 != 2 || len(w0) != 2 {
		t.Fatalf("no-ghost split wrong: count=%d widths=%v", c0, w0)
	}
	// Zero reactions: no ghost, standalone Add shown.
	cz, _, wz := splitReactionStripLayout(nil, nil, 0, true)
	if cz != 0 || len(wz) != 0 {
		t.Fatalf("zero-chip split must be empty: count=%d widths=%v", cz, wz)
	}
	emptyT := chatReactionTargetsForWidths(wz, cz, g, 22, 4, 6, func(v int32) int32 { return v })
	if emptyT.Strip.HasGhost || !emptyT.HasAdd {
		t.Fatalf("zero-chip chat must show standalone Add without ghost: %+v", emptyT)
	}
}

func TestS3ChipStripSharedHitToggleGhostAndGaps(t *testing.T) {
	emojis := []string{"👍", "🎉", "❤️", "👀"}
	widths := []int32{54, 62, 48, 58}
	for _, alignRight := range []bool{false, true} {
		for _, maxW := range []int32{260, 96} { // wide single row and narrow multi-row
			originX, originY := int32(20), int32(40)
			maxRight := originX + maxW
			// Append ghost width (index 4).
			fullW := append(append([]int32{}, widths...), 26)
			strip := chipStripBoxes(fullW, len(widths), originX, originY, maxRight, 22, 4, 6, alignRight)
			if len(strip.Chips) != len(emojis) || !strip.HasGhost || strip.Rows < 1 {
				t.Fatalf("strip chip/ghost shape wrong: %+v", strip)
			}
			if strip.Rows != wrapChipRows(fullW, maxW, 6) || strip.Bottom != chipBlockBottom(originY, strip.Rows, 22, 4) {
				t.Fatalf("strip rows/bottom diverge from chipLayoutPositions: %+v", strip)
			}
			allRects := append(append([]tasteRect{}, strip.Chips...), strip.Ghost)
			for i, r := range allRects {
				if r.L < originX || r.R > maxRight || r.B-r.T != 22 {
					t.Fatalf("rect %d escaped strip bounds: %+v", i, r)
				}
			}
			// Hit each existing chip center: exact index + toggle emoji, never picker.
			for i, r := range strip.Chips {
				hit := hitReactionTargets((r.L+r.R)/2, (r.T+r.B)/2, reactionTargets{Strip: strip})
				if hit.Kind != chipHitReaction || hit.Index != i {
					t.Fatalf("chip %d center hit got %+v (alignRight=%v maxW=%d)", i, hit, alignRight, maxW)
				}
				act, emoji := reactionHitAction(hit, emojis)
				if act != "toggle" || emoji != emojis[i] {
					t.Fatalf("chip %d must toggle %s directly, got %s/%s", i, emojis[i], act, emoji)
				}
			}
			// Ghost center opens full picker, not toggle.
			gh := reactionTargets{Strip: strip}
			gHit := hitReactionTargets((strip.Ghost.L+strip.Ghost.R)/2, (strip.Ghost.T+strip.Ghost.B)/2, gh)
			if act, _ := reactionHitAction(gHit, emojis); gHit.Kind != chipHitGhost || act != "picker" {
				t.Fatalf("ghost must open picker: hit=%+v act=%s", gHit, act)
			}
			// Right-aligned rows extend exactly to maxRight (own bubbles).
			if alignRight {
				for row := int32(0); row < strip.Rows; row++ {
					wantY := originY + row*(22+4)
					maxR := int32(-1)
					for _, r := range allRects {
						if r.T == wantY && r.R > maxR {
							maxR = r.R
						}
					}
					if maxR != maxRight {
						t.Fatalf("own row %d right edge %d != maxRight %d (alignRight ignored)", row, maxR, maxRight)
					}
				}
			}
		}
	}

	// Invisible band between chips must NOT trigger picker (old chatReactionZoneHit did).
	strip := chipStripBoxes([]int32{40, 40, 20}, 2, 0, 0, 200, 22, 4, 10, false)
	c0, c1 := strip.Chips[0], strip.Chips[1]
	if c0.T == c1.T && c1.L-c0.R >= 6 {
		if hit := hitReactionTargets(c0.R+2, (c0.T+c0.B)/2, reactionTargets{Strip: strip}); hit.Kind != chipHitNone {
			t.Fatalf("gap between chips must be dead space, got %+v", hit)
		}
	}
}

func TestS3ChatReactionAnimationOffsetAndGutterAddButton(t *testing.T) {
	scale := func(v int32) int32 { return v }
	widths := []int32{40, 44, 38, 20} // chipCount 3 -> last is ghost
	for _, own := range []bool{true, false} {
		g1 := chatReactionGeom{RowL: 0, RowTVisual: 10, RowR: 200, BubbleTVisual: 36, ChipsTopVisual: 76, BubbleL: 60, BubbleR: 106, Own: own}
		t1 := chatReactionTargetsForWidths(widths, 3, g1, 22, 4, 6, scale)
		if t1.Strip.Rows < 2 || t1.HasAdd {
			t.Fatalf("narrow bubble should wrap multiple chip rows with ghost, got %+v", t1.Strip)
		}
		// Offset by +40px (arrival animation or scroll shift): layout & hit shift together.
		const dy = int32(40)
		g2 := g1
		g2.RowTVisual += dy
		g2.BubbleTVisual += dy
		g2.ChipsTopVisual += dy
		t2 := chatReactionTargetsForWidths(widths, 3, g2, 22, 4, 6, scale)
		for i := range t1.Strip.Chips {
			r1, r2 := t1.Strip.Chips[i], t2.Strip.Chips[i]
			if r2.L != r1.L || r2.R != r1.R || r2.T-r1.T != dy {
				t.Fatalf("chip %d did not shift cleanly with visual offset: r1=%+v r2=%+v", i, r1, r2)
			}
			// Clicking at old (unshifted) screen position misses once offset moved chip away.
			if i == 0 && hitReactionTargets((r1.L+r1.R)/2, (r1.T+r1.B)/2, t2).Kind != chipHitNone {
				t.Fatal("stale unshifted chip rect must not hit after visual offset")
			}
			hit := hitReactionTargets((r2.L+r2.R)/2, (r2.T+r2.B)/2, t2)
			if hit.Kind != chipHitReaction || hit.Index != i {
				t.Fatalf("shifted chip %d visual center missed: %+v", i, hit)
			}
		}
	}

	// Grouped chat without chips places a visible add button in outer gutter, never over bubble.
	for _, scaleVal := range []int32{1, 2} {
		sc := func(v int32) int32 { return v * scaleVal }
		for _, logicalW := range []int32{180, 220, 280, 340} {
			rowL, rowR := sc(8), sc(8+logicalW)
			avail := min(sc(316), max(sc(72), sc(logicalW)-sc(48)))
			bw := avail // widest allowed bubble leaves smallest possible gutter
			for _, own := range []bool{true, false} {
				bx := rowL + sc(16)
				if own {
					bx = rowL + (rowR - rowL) - bw - sc(16)
				}
				g := chatReactionGeom{RowL: rowL, RowTVisual: sc(10), RowR: rowR, BubbleTVisual: sc(10), BubbleL: bx, BubbleR: bx + bw, Own: own, Grouped: true}
				btn := chatAddButtonRect(g, sc)
				if btn.R <= btn.L || btn.B <= btn.T || btn.L < rowL || btn.R > rowR {
					t.Fatalf("grouped add button escaped row: %+v", btn)
				}
				if btn.L < bx+bw && btn.R > bx {
					t.Fatalf("grouped add button overlaps bubble (%v): btn=%+v bubble=[%d,%d]", own, btn, bx, bx+bw)
				}
			}
		}
	}
}

func TestS3CommentRootAlwaysVisibleReactAndNoInvisibleRightZone(t *testing.T) {
	for _, scaleVal := range []int32{1, 2} {
		sc := func(v int32) int32 { return v * scaleVal }
		for _, logicalW := range []int32{200, 260, 310, 366} {
			w := sc(logicalW)
			for _, chipCount := range []int{0, 2, 5} {
				widths := make([]int32, chipCount)
				emojis := make([]string, chipCount)
				for i := range widths {
					widths[i] = sc(34)
					emojis[i] = []string{"👍", "🎉", "❤️", "👀", "✅"}[i]
				}
				chipRows := wrapChipRows(widths, w-sc(66), sc(6))
				f := computeCommentRootFrames(0, sc(10), w, sc(40), chipRows, sc)
				if f.ReactBtn.R <= f.ReactBtn.L || f.ReactBtn.L < f.ReplyText.R {
					t.Fatalf("comment root visible react button invalid: btn=%+v text=%+v", f.ReactBtn, f.ReplyText)
				}
				targets := commentRootTargetsForWidths(widths, f, sc(22), sc(4), sc(6))
				// Add button works even when chipCount == 0.
				act, _ := reactionHitAction(hitReactionTargets((f.ReactBtn.L+f.ReactBtn.R)/2, (f.ReactBtn.T+f.ReactBtn.B)/2, targets), emojis)
				if act != "picker" {
					t.Fatalf("comment visible react button (chips=%d) must open picker, got %q", chipCount, act)
				}
				for i, rc := range targets.Strip.Chips {
					act, emoji := reactionHitAction(hitReactionTargets((rc.L+rc.R)/2, (rc.T+rc.B)/2, targets), emojis)
					if act != "toggle" || emoji != emojis[i] {
						t.Fatalf("comment chip %d must toggle %s, got %s/%s", i, emojis[i], act, emoji)
					}
				}
				// Right edge of header/body is NOT an invisible reaction zone anymore.
				if h := hitReactionTargets(f.Body.R-sc(2), f.Body.T+sc(2), targets); h.Kind != chipHitNone {
					t.Fatalf("right-edge body point must not open picker/toggle: %+v", h)
				}
				if h := hitReactionTargets(f.Header.R-sc(2), (f.Header.T+f.Header.B)/2, targets); h.Kind != chipHitNone {
					t.Fatalf("right-edge header point must not open picker/toggle: %+v", h)
				}
			}
		}
	}
}

func TestS3EmojiQuickModePreviewAndPastelHalo(t *testing.T) {
	if !emojiQuickBarVisible("react") || emojiQuickBarVisible("insert") || emojiQuickBarVisible("bogus") {
		t.Fatal("quick bar must be visible only in react mode")
	}
	bar := emojiRect{L: 10, T: 50, R: 310, B: 82}
	for i := 0; i < 5; i++ {
		cx := bar.L + int32(i)*60 + 20
		if emojiQuickAtMode("react", cx, 65, bar, 5) != i {
			t.Fatalf("react quick hit %d failed", i)
		}
		if emojiQuickAtMode("insert", cx, 65, bar, 5) != -1 {
			t.Fatalf("insert mode must never route quick row click %d", i)
		}
	}
	if emojiModeBannerText("insert") == "" || !strings.Contains(emojiModeBannerText("insert"), "插入") ||
		!strings.Contains(emojiSearchHint("insert"), "插入") || !strings.Contains(emojiSearchHint("react"), "回应") {
		t.Fatal("mode hints must explain insert/react in Chinese")
	}
	items := []emojiEntry{{Emoji: "😀", Name: "grinning-face"}}
	if h, ok := emojiPickerPreviewHint("insert", items, 0); !ok || h != "插入此表情" || strings.Contains(h, "grinning") {
		t.Fatalf("insert preview hint wrong: %q %v", h, ok)
	}
	if h, ok := emojiPickerPreviewHint("react", items, 0); !ok || h != "回应此表情" {
		t.Fatalf("react preview hint wrong: %q %v", h, ok)
	}
	if h, ok := emojiPickerPreviewHint("insert", nil, 0); ok || h != "" {
		t.Fatalf("no-result insert must hide preview, got %q %v", h, ok)
	}
	if h, ok := emojiPickerPreviewHint("react", nil, -1); ok || h != "" {
		t.Fatalf("no-result react must hide preview, got %q %v", h, ok)
	}

	purple := colorFromSRGB(0xE9E1F8)
	for _, c := range pastelAvatarRings {
		if c == purple {
			t.Fatal("pastelAvatarRings still contains purple #E9E1F8")
		}
	}
	if len(pastelAvatarRings) != 4 || pastelRingFor("阿哲") != pastelRingFor("阿哲") {
		t.Fatal("pastelRingFor must stay deterministic across 4 warm rings")
	}
}
