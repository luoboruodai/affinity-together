package main

import (
	"strings"
	"testing"
)

func TestContractCreamPaletteAndColorFromSRGBExact(t *testing.T) {
	// Verify COLORREF (0x00BBGGRR) byte layout — no reversed BGR literals.
	exact := map[uint32]uint32{
		0xF5F2E9: 0x00E9F2F5, // canvas
		0xFCFBF7: 0x00F7FBFC, // surface
		0xECE9DF: 0x00DFE9EC, // raised
		0xE4E1D5: 0x00D5E1E4, // tint
		0xD8D6CA: 0x00CAD6D8, // hairline
		0x1D332A: 0x002A331D, // ink
		0x4B5C53: 0x00535C4B, // secondary
		0x5C6C63: 0x00636C5C, // muted
		0xCDE098: 0x0098E0CD, // accentFill
		0x3B5A24: 0x00245A3B, // accentText
		0xE8855A: 0x005A85E8, // coralFill
		0xF7E2D6: 0x00D6E2F7, // coralSoft
		0xA63A15: 0x00153AA6, // coralInk
	}
	for srgb, cref := range exact {
		if got := colorFromSRGB(srgb); got != cref {
			t.Fatalf("colorFromSRGB(%06x) = %08x, want %08x", srgb, got, cref)
		}
	}

	type pair struct {
		name   string
		fg, bg uint32
	}
	for _, p := range []pair{
		{"ink/canvas", cInk, cCanvas}, {"ink/surface", cInk, cSurface}, {"ink/raised", cInk, cRaised},
		{"ink/accentFill", cInk, cAccentFill}, {"ink/coralFill", cInk, cCoralFill}, {"ink/coralSoft", cInk, cCoralSoft},
		{"accentText/canvas", cAccentText, cCanvas}, {"accentText/surface", cAccentText, cSurface},
		{"accentText/accentFill", cAccentText, cAccentFill}, {"accentText/mineChip", cAccentText, cMineChip},
		{"secondary/canvas", cSecondary, cCanvas}, {"secondary/surface", cSecondary, cSurface}, {"secondary/raised", cSecondary, cRaised},
		{"muted/canvas", cMuted, cCanvas}, {"muted/surface", cMuted, cSurface}, {"muted/raised", cMuted, cRaised},
		{"coralInk/coralSoft", cCoralInk, cCoralSoft}, {"coralInk/canvas", cCoralInk, cCanvas},
		{"ink/mineChip", cInk, cMineChip},
	} {
		if cr := contrastRatio(p.fg, p.bg); cr < 4.5 {
			t.Fatalf("contract pair %s contrast %.2f < 4.5", p.name, cr)
		}
	}
	// Counterexamples from contract: white on coralFill is 2.65:1; muted on accentFill is 3.89:1.
	if cr := contrastRatio(colorFromSRGB(0xFFFFFF), cCoralFill); cr >= 4.5 {
		t.Fatalf("counterexample white on coralFill unexpectedly passed: %.2f", cr)
	}
	if cr := contrastRatio(cMuted, cAccentFill); cr >= 4.5 {
		t.Fatalf("counterexample muted on accentFill unexpectedly passed: %.2f", cr)
	}

	// Bubble & mention combinations across diverse member colors.
	if sageBubbleFill() != cAccentFill {
		t.Fatal("own bubble must be accentFill")
	}
	if cr := contrastRatio(sageBubbleFill(), cInk); cr < 4.5 {
		t.Fatalf("sage own bubble ink contrast %.2f", cr)
	}
	memberColors := []uint32{
		colorFromSRGB(0xF07878), colorFromSRGB(0xF0C850), colorFromSRGB(0x7862F4),
		cAccentText, colorFromSRGB(0x50A0F0), colorFromSRGB(0xFF50C8),
		colorFromSRGB(0xFFFFFF), colorFromSRGB(0x000000), colorFromSRGB(0x783C1E),
	}
	for _, mc := range memberColors {
		pf := peerBubbleFill(mc)
		if cr := contrastRatio(pf, cInk); cr < 4.5 {
			t.Fatalf("peer wash ink contrast %.2f < 4.5", cr)
		}
		if cr := contrastRatio(pf, mentionAccentOn(pf)); cr < 4.5 {
			t.Fatalf("peer wash mention contrast %.2f < 4.5", cr)
		}
	}
	// Deterministic pastel halo ring selection.
	if pastelRingFor("林青") == 0 || pastelRingFor("林青") != pastelRingFor("林青") {
		t.Fatal("pastelRingFor must be deterministic and non-zero")
	}
}

func TestSameAuthorGroupingAndRhythm(t *testing.T) {
	a1 := map[string]any{"authorId": "u1", "kind": "chat"}
	a2 := map[string]any{"authorId": "u1", "kind": "chat"}
	b1 := map[string]any{"authorId": "u2", "kind": "chat"}
	reply := map[string]any{"authorId": "u1", "kind": "reply"}
	noAuthor1 := map[string]any{"authorId": "", "kind": "chat"}
	noAuthor2 := map[string]any{"authorId": "", "kind": "chat"}

	if !sameAuthorGroup(a1, a2) || sameAuthorGroup(a1, b1) || sameAuthorGroup(a1, reply) || sameAuthorGroup(noAuthor1, noAuthor2) || sameAuthorGroup(nil, a1) {
		t.Fatal("sameAuthorGroup grouping rules wrong")
	}
	if g := chatRowGapLogical(true); g < 2 || g > 4 {
		t.Fatalf("same-author gap %d outside 2..4", g)
	}
	if g := chatRowGapLogical(false); g < 10 || g > 14 {
		t.Fatalf("cross-author gap %d outside 10..14", g)
	}
}

func TestMentionHighlightNeverMutatesOriginalText(t *testing.T) {
	orig := "hi @林青 请看一下，@Alex.Lee 和 @陌生人 也看看 a@b.com"
	snapshot := orig
	names := []string{"林青", "Alex.Lee"}
	spans := mentionHighlightRanges(orig, names)
	gotMentions := []string{}
	for _, sp := range spans {
		gotMentions = append(gotMentions, orig[sp.Start:sp.End])
	}
	want := "@林青 @Alex.Lee @陌生人"
	if strings.Join(gotMentions, " ") != want {
		t.Fatalf("mention spans wrong: got %v want %s", gotMentions, want)
	}
	// Email a@b.com must not produce an extra mention span.
	for _, s := range gotMentions {
		if strings.Contains(s, "b.com") {
			t.Fatalf("email treated as mention: %q", s)
		}
	}

	tokens := tokenizeMentions(orig, spans)
	rebuilt := ""
	mentionTexts := []string{}
	for _, tok := range tokens {
		rebuilt += tok.Text
		if tok.Mention {
			mentionTexts = append(mentionTexts, tok.Text)
		}
	}
	if rebuilt != orig || orig != snapshot {
		t.Fatalf("tokenize changed original text: rebuilt=%q", rebuilt)
	}
	if strings.Join(mentionTexts, " ") != want {
		t.Fatalf("mention token flags wrong: %v", mentionTexts)
	}

	// Layout wrapping preserves order and full text, and respects line width budget.
	lines := layoutRichLines(tokens, 90, func(s string) int32 { return int32(len([]rune(s))) * 10 })
	rebuiltLines := ""
	for _, line := range lines {
		w := int32(0)
		for _, tok := range line {
			w += int32(len([]rune(tok.Text))) * 10
		}
		if w > 90 {
			t.Fatalf("line exceeded max width: %d", w)
		}
		for _, tok := range line {
			rebuiltLines += tok.Text
		}
	}
	if rebuiltLines != orig {
		t.Fatalf("laid-out text differs from original: %q", rebuiltLines)
	}

	// Known name prefix must not swallow longer ASCII word (@Ann inside @Anna).
	if sp := mentionHighlightRanges("@Anna", []string{"Ann"}); len(sp) != 1 || int(sp[0].End-sp[0].Start) != len("@Anna") {
		t.Fatalf("known name @Ann must not produce partial span inside @Anna: %+v", sp)
	}
	if sp := mentionHighlightRanges("@Annabelle", []string{"Ann"}); len(sp) != 1 || int(sp[0].End-sp[0].Start) != len("@Annabelle") {
		t.Fatalf("short name @Ann must not clip @Annabelle to a partial span: %+v", sp)
	}
}

func TestWrapChipRowsAndCommentRowNonOverlapGeometry(t *testing.T) {
	if got := wrapChipRows([]int32{50, 50, 50}, 120, 6); got != 2 {
		t.Fatalf("expected 2 chip rows at max 120, got %d", got)
	}
	if got := wrapChipRows([]int32{50, 50, 50}, 170, 6); got != 1 {
		t.Fatalf("expected 1 chip row at max 170, got %d", got)
	}
	if got := wrapChipRows(nil, 100, 6); got != 0 {
		t.Fatalf("no chips should yield 0 rows, got %d", got)
	}
	for _, scaleVal := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleVal }
		for _, width := range []int32{260, 280, 310, 350, 424, 600} {
			for _, chips := range []int32{0, 1, 3} {
				f := computeCommentRootFrames(0, 10, width, scale(38), chips, scale)
				top := int32(10)
				if f.Header.T < top || f.Header.B > f.Body.T {
					t.Fatalf("header overlaps body: %+v", f)
				}
				if f.Body.B > f.ReplyHit.T {
					t.Fatalf("body overlaps inline reply strip: %+v", f)
				}
				if f.Chips.B > f.Chips.T {
					if f.Body.B > f.Chips.T || f.Chips.B > f.ReplyHit.T {
						t.Fatalf("chips overlap body or reply strip: %+v", f)
					}
				}
				if f.ReplyHit.B > top+f.Height || f.ReplyAvatar.L < f.Header.L || f.ReplyText.R > f.ReplyHit.R {
					t.Fatalf("reply strip geometry escapes bounds: %+v", f)
				}
				if f.ReactBtn.R <= f.ReactBtn.L || f.ReactBtn.L < f.ReplyText.R || !pointInTasteRect((f.ReactBtn.L+f.ReactBtn.R)/2, (f.ReactBtn.T+f.ReactBtn.B)/2, f.ReplyHit) {
					t.Fatalf("visible react button overlaps reply text or escapes reply strip: btn=%+v text=%+v", f.ReactBtn, f.ReplyText)
				}
				chipCount := int(chips)
				cw := max(scale(10), (f.Chips.R-f.Chips.L-scale(6)*int32(chipCount-1))/max(int32(1), int32(chipCount)))
				widths := make([]int32, chipCount)
				for i := range widths {
					widths[i] = cw
				}
				targets := commentRootTargetsForWidths(widths, f, scale(22), scale(4), scale(6))
				// Reply text outside the react button stays inline reply (not picker).
				rtx, rty := f.ReplyText.L+1, (f.ReplyText.T+f.ReplyText.B)/2
				if h := hitReactionTargets(rtx, rty, targets); h.Kind != chipHitNone || !pointInTasteRect(rtx, rty, f.ReplyHit) {
					t.Fatalf("reply text hit leaked into reaction targets: %+v", h)
				}
				if h := hitReactionTargets((f.ReactBtn.L+f.ReactBtn.R)/2, (f.ReactBtn.T+f.ReactBtn.B)/2, targets); h.Kind != chipHitAdd {
					t.Fatalf("visible comment react button did not hit add target: %+v", h)
				}
				if chips > 0 && len(targets.Strip.Chips) > 0 {
					rc := targets.Strip.Chips[0]
					if h := hitReactionTargets((rc.L+rc.R)/2, (rc.T+rc.B)/2, targets); h.Kind != chipHitReaction || h.Index != 0 {
						t.Fatalf("chip hit returned wrong reaction index: %+v", h)
					}
				}
				if h := hitReactionTargets(f.Body.L+1, f.Body.T+1, targets); h.Kind != chipHitNone {
					t.Fatal("click on body hit a reaction target")
				}
			}
		}
	}
}

func TestInlineReplyBindingPlaceholderAndTarget(t *testing.T) {
	if target, jump := inlineReplyBinding("comments", 0, 42); target != 42 || jump {
		t.Fatalf("inline reply must bind 42 with jump=false: %d %v", target, jump)
	}
	for _, tc := range [][3]int{{0, 3, 5}, {0, 0, 0}} {
		if target, jump := inlineReplyBinding("comments", tc[1], tc[2]); target != 0 || jump {
			t.Fatalf("invalid inline binding should reject without jump: %d %v", target, jump)
		}
	}
	if target, jump := inlineReplyBinding("chat", 0, 9); target != 0 || jump {
		t.Fatal("chat rows must never produce inline reply target")
	}
	if p := composerPlaceholder("comments", 0, 42, "林青"); p != "回复 林青…" {
		t.Fatalf("inline reply placeholder wrong: %q", p)
	}
	if p := composerPlaceholder("comments", 0, 0, ""); p != "写评论…" {
		t.Fatalf("comment placeholder wrong: %q", p)
	}
	if p := composerPlaceholder("chat", 0, 0, ""); p != "向房间发言…" {
		t.Fatalf("chat placeholder wrong: %q", p)
	}
	if s := replyBoundChipText(42, "林青"); s != "回复 #42 · 林青" {
		t.Fatalf("bound chip text wrong: %q", s)
	}
}

func TestPeerActivityTextUsesOnlyRealActionActive(t *testing.T) {
	peers := []map[string]any{
		{"id": "me", "name": "我", "actionActive": true},
		{"id": "p1", "name": "林青", "action": "已加入（仅聊天）", "actionActive": false}, // stale action, not active
		{"id": "p2", "name": "阿哲", "actionActive": true},
		{"id": "p2", "name": "阿哲", "actionActive": true}, // duplicate id deduped
	}
	if got := peerActivityText(peers, "me"); got != "阿哲 正在操作…" {
		t.Fatalf("expected only real active non-self peer, got %q", got)
	}
	if got := peerActivityText(peers[:2], "me"); got != "" {
		t.Fatalf("inactive/stale action peers must not show typing line: %q", got)
	}
	three := append(peers[2:3], map[string]any{"id": "p3", "name": "Mira", "actionActive": true}, map[string]any{"id": "p4", "name": "K", "actionActive": true})
	if got := peerActivityText(three, "me"); !strings.Contains(got, "3 人") {
		t.Fatalf("multi-active summary wrong: %q", got)
	}
	spectator := []map[string]any{
		{"id": "s1", "name": "旁观", "actionActive": true, "spectator": true},
		{"id": "r1", "name": "松弛", "actionActive": true, "relaxed": true},
	}
	if got := peerActivityText(spectator, "me"); got != "" {
		t.Fatalf("spectator/relaxed peers must not surface in activity text: %q", got)
	}
}

func TestBottomStackNoOverlapAcrossNarrowWidthsAndDPI(t *testing.T) {
	for _, scaleVal := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * scaleVal }
		for _, logicalW := range []int32{240, 260, 280, 310, 350, 424, 600} {
			w := scale(logicalW)
			for _, h := range []int32{480, 610, 800} {
				for _, tab := range []string{"comments", "chat", "activity"} {
					for _, thread := range []int{0, 3} {
						for _, replyTarget := range []int{0, 42} {
							for _, hasActivity := range []bool{false, true} {
								bs := computeBottomStack(w, h, tab, thread, replyTarget, hasActivity, scale)
								checkRect := func(name string, r tasteRect) {
									if r.R < r.L || r.B < r.T || r.L < 0 || r.R > w || r.T < 0 || r.B > h {
										t.Fatalf("%s escaped window at w=%d h=%d tab=%s: %+v", name, w, h, tab, r)
									}
								}
								checkRect("status", bs.Status)
								// ListBottom must sit above every bottom control band.
								if tab == "activity" {
									if bs.ListBottom > bs.Status.T {
										t.Fatalf("activity list overlaps status row: %+v", bs)
									}
								} else {
									if bs.Status.B > bs.BarTop || bs.Status.T < bs.ListBottom {
										t.Fatalf("status row overlaps composer or list: %+v", bs)
									}
									if bs.Activity.R > bs.Activity.L {
										checkRect("activity", bs.Activity)
										if bs.Activity.B > bs.Status.T || bs.Activity.T < bs.ListBottom {
											t.Fatalf("activity line overlaps status/list: %+v", bs)
										}
									}
									if bs.ReplyStrip.R > bs.ReplyStrip.L {
										checkRect("replyStrip", bs.ReplyStrip)
										checkRect("cancel", bs.Cancel)
										if bs.ReplyStrip.T < bs.Status.B || bs.ReplyStrip.B > bs.BarTop {
											t.Fatalf("reply strip overlaps status row: %+v", bs)
										}
										if bs.ReplyText.R > bs.Cancel.L {
											t.Fatalf("reply chip text overlaps cancel button: %+v", bs)
										}
										if bs.Cancel.L < bs.ReplyStrip.L || bs.Cancel.R > bs.ReplyStrip.R {
											t.Fatalf("cancel button outside chip: %+v", bs)
										}
									}
									cb := bs.Composer
									if cb.Reaction.R >= cb.Capsule.L || cb.Capsule.R >= cb.Send.L || cb.Send.R > w {
										t.Fatalf("composer controls overlap at w=%d: %+v", w, cb)
									}
									if cb.Reaction.L < 0 || cb.Reaction.R <= cb.Reaction.L || cb.Send.R <= cb.Send.L {
										t.Fatalf("degenerate composer button at w=%d: %+v", w, cb)
									}
									e := cb.Edit
									if e.L < cb.Capsule.L || e.R > cb.Capsule.R || e.T < cb.Capsule.T || e.B > cb.Capsule.B || e.R <= e.L {
										t.Fatalf("edit box escaped capsule at w=%d: %+v", w, cb)
									}
								}
								if got := computeComposerTop(int32(h), tab, thread, replyTarget, hasActivity, scale); got != bs.ListBottom {
									t.Fatalf("computeComposerTop diverged from bottomStack.ListBottom: %d vs %d", got, bs.ListBottom)
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestOldBrightMintBubbleFailsContrastCounterEvidence(t *testing.T) {
	// Old paintChat mine gradient stops with white text failed WCAG 4.5:1.
	oldStops := []uint32{colorRef(11, 127, 134), colorRef(13, 148, 136), colorRef(16, 163, 127), colorRef(31, 191, 143)}
	whiteText := colorRef(255, 255, 255)
	failCount := 0
	for _, c := range oldStops {
		if cr := contrastRatio(c, whiteText); cr < 4.5 {
			failCount++
		}
	}
	if failCount < 3 {
		t.Fatalf("expected old bright mint stops to fail 4.5:1 against white, only %d failed", failCount)
	}
	if cr := contrastRatio(sageBubbleFill(), cInk); cr < 4.5 {
		t.Fatalf("new sage bubble must pass 4.5:1, got %.2f", cr)
	}
}
