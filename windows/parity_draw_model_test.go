package main

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"
)

func parityRectOverlap(a, b parityRect) bool {
	return a.L < b.R && b.L < a.R && a.T < b.B && b.T < a.B
}

func parityTasteOverlap(a, b tasteRect) bool {
	return a.L < b.R && b.L < a.R && a.T < b.B && b.T < a.B
}

func parityConcatTokens(lines [][]richToken) string {
	var b strings.Builder
	for _, line := range lines {
		for _, t := range line {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func TestParityDrawPaletteAvatarContrastAndBubbles(t *testing.T) {
	if macMemberColor("") != colorFromSRGB(0x7163DB) || macMemberColor("bad") != colorFromSRGB(0x7163DB) ||
		macMemberColor("#85d4ba") != colorFromSRGB(0x85D4BA) {
		t.Fatalf("memberColor fallback or hex parsing diverged from Overlay.swift: %x", macMemberColor("bad"))
	}
	for _, raw := range []string{"#CDE098", "#FFFFFF", "#000000", "#7163DB", "#7862F4", "#85D4BA", "#F07878", "bad",
		// full core/room-state.mjs member palette (K3.1 P1-3)
		"#087C88", "#C15823", "#BF4283", "#4172CD", "#599448", "#AD573B", "#7D55A2"} {
		m := macMemberColor(raw)
		inkCol := macAvatarInkColor(m)
		white := colorFromSRGB(0xFFFFFF)
		if got := contrastRatio(m, inkCol); got < 4.5 {
			t.Fatalf("avatar initial contrast %.2f < 4.5 on member %s (%x, ink %x)", got, raw, m, inkCol)
		}
		wantWhite := contrastRatio(m, white) >= contrastRatio(m, cInk)
		if contrastRatio(m, white) >= 4.5 || contrastRatio(m, cInk) >= 4.5 {
			if wantWhite != (inkCol == white) {
				t.Fatalf("avatar defaultInk did not choose higher-contrast option on %s", raw)
			}
		} else if inkCol == white {
			t.Fatalf("mid-tone avatar must not fall back to failing white on %s", raw)
		}
		halo := macAvatarHaloColor(m)
		tr, tg, tb := macColorChannels(m)
		br, bgc, bb := macColorChannels(cCanvas)
		hr, hg, hb := macColorChannels(halo)
		if math.Abs(float64(hr)-float64(tr)*0.24-float64(br)*0.76) > 1 ||
			math.Abs(float64(hg)-float64(tg)*0.24-float64(bgc)*0.76) > 1 ||
			math.Abs(float64(hb)-float64(tb)*0.24-float64(bb)*0.76) > 1 {
			t.Fatalf("halo must be member 24%% over canvas, got %x from %x", halo, m)
		}
		peer := macBubbleFillColor(false, m)
		pr, pg, pb := macColorChannels(peer)
		sr, sg, sb := macColorChannels(cSurface)
		if math.Abs(float64(pr)-float64(tr)*0.06-float64(sr)*0.94) > 1 ||
			math.Abs(float64(pg)-float64(tg)*0.06-float64(sg)*0.94) > 1 ||
			math.Abs(float64(pb)-float64(tb)*0.06-float64(sb)*0.94) > 1 {
			t.Fatalf("peer bubble must be member 6%% over surface, got %x for member %x", peer, m)
		}
		if contrastRatio(peer, cInk) < 4.5 || contrastRatio(peer, mentionAccentOn(peer)) < 4.5 {
			t.Fatalf("peer bubble text/mention contrast failed on member %s", raw)
		}
	}
	if macBubbleFillColor(true, 0) != cAccentFill || macBubbleFillColor(false, colorFromSRGB(0x7163DB)) != macPeerBubbleColor(macMemberColor("#7163DB")) {
		t.Fatal("bubble fill token mismatch")
	}
	if macInsetRadius(12, 4) != 8 || macInsetRadius(8, 4) != 4 || macInsetRadius(4, 4) != 4 {
		t.Fatal("PanelGeometry insetRadius rules broken")
	}
}

func TestParityDrawWCAGContrastTable(t *testing.T) {
	ghostPending := macChipVisual(false, true, false, true)
	ghostHover := macChipVisual(false, true, true, false)
	pairs := [][3]any{
		{"ink/canvas", cInk, cCanvas},
		{"ink/surface", cInk, cSurface},
		{"ink/raised", cInk, cRaised},
		{"ink/accentFill", cInk, cAccentFill},
		{"ink/mineChip", cInk, cMineChip},
		{"accentText/canvas", cAccentText, cCanvas},
		{"accentText/surface", cAccentText, cSurface},
		{"accentText/accentFill", cAccentText, cAccentFill},
		{"accentText/mineChip", cAccentText, cMineChip},
		{"secondary/canvas", cSecondary, cCanvas},
		{"secondary/surface", cSecondary, cSurface},
		{"secondary/raised", cSecondary, cRaised},
		{"secondary/mineChip", cSecondary, cMineChip},
		{"secondary/ghostPending", cSecondary, ghostPending.Fill},
		{"secondary/ghostHover", cSecondary, ghostHover.Fill},
		{"muted/canvas", cMuted, cCanvas},
		{"muted/surface", cMuted, cSurface},
		{"coralInk/coralSoft", cCoralInk, cCoralSoft},
		{"coralInk/surface", cCoralInk, cSurface},
		{"ink/progressTrackSurface", cInk, macStatusVisual("progress").BarFill},
		{"ink/normalRaisedBlend", cInk, macStatusVisual("normal").BarFill},
	}
	for _, row := range pairs {
		name := row[0].(string)
		fg, bgCol := row[1].(uint32), row[2].(uint32)
		cr := contrastRatio(fg, bgCol)
		srgb := func(c uint32) uint32 { r, g, b := macColorChannels(c); return r<<16 | g<<8 | b }
		t.Logf("WCAG %-28s fg=#%06X bg=#%06X ratio=%.2f:1", name, srgb(fg), srgb(bgCol), cr)
		if cr < 4.5 {
			t.Fatalf("contrast %s = %.3f < 4.5", name, cr)
		}
	}
	if contrastRatio(colorFromSRGB(0xFFFFFF), cAccentFill) >= 4.5 || contrastRatio(cMuted, cAccentFill) >= 4.5 {
		t.Fatal("counterexamples on sage accentFill must stay below 4.5 (white/muted forbidden)")
	}
}

func TestParityDrawGeometryAndDPI(t *testing.T) {
	for _, scale := range []int32{1, 2, 3} {
		sc := func(v int32) int32 { return v * scale }
		q := sc(4)
		col := macBubbleColumnWidth(sc(400), sc(24), sc(316), sc(100), q)
		if col != sc(316) {
			t.Fatalf("scale %d max column = %d want %d", scale, col, sc(316))
		}
		col2 := macBubbleColumnWidth(sc(250), sc(24), sc(316), sc(100), q)
		// floor((250-48)/4)*4 = floor(202/4)*4 = 200
		if col2 != sc(200) || col2%q != 0 {
			t.Fatalf("scale %d snapped column = %d want %d", scale, col2, sc(200))
		}
		bw := macBubbleWidth(sc(30), col2, sc(12), sc(32), q)
		if bw != sc(56) { // (30+24)=54 -> ceil/4 = 56
			t.Fatalf("bubble width 4pt snap got %d want %d", bw, sc(56))
		}
		if minW := macBubbleWidth(0, col2, sc(12), sc(32), q); minW != sc(32) {
			t.Fatalf("minimum bubble width = %d want %d", minW, sc(32))
		}

		// Grouped single reaction entry sits outside the bubble on the correct side.
		ownAdd := macChatAddRect(sc(60), sc(20), sc(180), sc(240), sc(0), true, true, sc)
		peerAdd := macChatAddRect(sc(24), sc(20), sc(144), sc(192), sc(0), false, true, sc)
		if ownAdd.R > sc(60) || parityRectOverlap(ownAdd, parityRect{sc(60), sc(20), sc(180), sc(52)}) {
			t.Fatalf("own grouped add overlaps bubble: %+v", ownAdd)
		}
		if peerAdd.L < sc(144) || parityRectOverlap(peerAdd, parityRect{sc(24), sc(20), sc(144), sc(52)}) {
			t.Fatalf("peer grouped add overlaps bubble: %+v", peerAdd)
		}
		metaAdd := macChatAddRect(sc(24), sc(28), sc(80), sc(192), sc(0), false, false, sc)
		if metaAdd.L != sc(168) || metaAdd.R != sc(192) || metaAdd.B-metaAdd.T != sc(24) {
			t.Fatalf("metadata add rect wrong: %+v", metaAdd)
		}

		// Root comment frames after layer-meta insertion preserve vertical slot order and no overlap with header action.
		base := computeCommentRootFrames(sc(10), sc(20), sc(300), sc(38), 1, sc)
		f := macCommentRootFrames(base, sc(10), sc(20), sc(20), sc)
		meta := macCommentMetaRect(f, sc(20), sc)
		if meta.B > f.Header.T || f.Header.B > f.Body.T || f.Body.B > f.ReplyHit.T || f.Chips.B > f.ReplyHit.T {
			t.Fatalf("scale %d shifted comment slots overlap: meta=%+v f=%+v", scale, meta, f)
		}
		if f.Header.L != sc(65) || f.ReplyAvatar.R-f.ReplyAvatar.L != sc(16) {
			t.Fatalf("scale %d content indent/inline avatar wrong: %+v", scale, f)
		}
		if parityTasteOverlap(f.ReplyText, f.ReactBtn) || parityTasteOverlap(f.Body, f.ReactBtn) {
			t.Fatalf("header reaction button overlaps body/reply text: btn=%+v", f.ReactBtn)
		}
		unreadAdd := macRootActionRect(f.Header.R, f.Header.T, f.Header.B, true, sc)
		readAdd := macRootActionRect(f.Header.R, f.Header.T, f.Header.B, false, sc)
		if unreadAdd.R != readAdd.R-sc(12) || unreadAdd.R-unreadAdd.L != sc(24) {
			t.Fatalf("unread reserve around root action wrong: %+v vs %+v", unreadAdd, readAdd)
		}
		vr := macViewRepliesRect(f, sc(36), sc(78), sc)
		inlineLabelEnd := f.ReplyText.L + sc(36)
		if vr.L < inlineLabelEnd+sc(14) || vr.R < vr.L {
			t.Fatalf("view replies link overlaps inline reply label: vr=%+v labelEnd=%d", vr, inlineLabelEnd)
		}
	}

	if !macSameChatAuthor(map[string]any{"authorId": "u", "kind": "chat"}, map[string]any{"authorId": "u", "kind": "reply"}) ||
		macSameChatAuthor(map[string]any{"authorId": "u", "kind": "reaction"}, map[string]any{"authorId": "u", "kind": "chat"}) ||
		macSameChatAuthor(map[string]any{"authorId": "", "kind": "chat"}, map[string]any{"authorId": "", "kind": "chat"}) {
		t.Fatal("GradientChatSnapshot grouping semantics wrong")
	}

	// Pure target model: exactly one picker entry whether chips exist or not.
	g := chatReactionGeom{RowL: 0, RowTVisual: 0, RowR: 300, BubbleTVisual: 28, ChipsTopVisual: 70, BubbleL: 24, BubbleR: 160}
	noChips := chatReactionTargetsForWidths(nil, 0, g, 22, 4, 4, func(v int32) int32 { return v })
	withChips := chatReactionTargetsForWidths([]int32{48, 24}, 1, g, 22, 4, 4, func(v int32) int32 { return v })
	if !noChips.HasAdd || noChips.Strip.HasGhost || withChips.HasAdd != !withChips.Strip.HasGhost {
		t.Fatalf("picker entry exclusivity broken: no=%+v yes=%+v", noChips, withChips)
	}
}

func TestParityDrawStatusProgressAndReduceMotion(t *testing.T) {
	if _, w, ok := macDeterminateProgress(100, 0); ok || w != 0 {
		t.Fatalf("zero progress must not paint, got w=%d ok=%v", w, ok)
	}
	if _, w, ok := macDeterminateProgress(100, 0.001); ok || w != 0 {
		t.Fatalf("subpixel <0.5px progress must not be forced to min-4px fill: w=%d ok=%v", w, ok)
	}
	if x, w, ok := macDeterminateProgress(101, 0.5); !ok || x != 0 || w != 51 {
		t.Fatalf("50%% of 101 expected w=51, got x=%d w=%d ok=%v", x, w, ok)
	}
	if _, w, ok := macDeterminateProgress(100, 2); !ok || w != 100 {
		t.Fatal("progress >1 must clamp to full track")
	}
	// Indeterminate stays inside track and reduce motion is centered.
	x0, seg := macIndeterminateSegment(200, 0, func(v int32) int32 { return v })
	x1, seg1 := macIndeterminateSegment(200, 1, func(v int32) int32 { return v })
	xc, segc := macIndeterminateSegment(200, macIndeterminatePhase(123456, true), func(v int32) int32 { return v })
	if x0 != 0 || seg != 64 || x1 != 136 || seg1 != 64 {
		t.Fatalf("indeterminate segment bounds wrong: x0=%d seg=%d x1=%d seg1=%d", x0, seg, x1, seg1)
	}
	if xc != (200-segc)/2 || xc < 0 || xc+segc > 200 {
		t.Fatalf("reduce motion indeterminate segment must be centered inside track: x=%d seg=%d", xc, segc)
	}
	for _, ms := range []int64{0, 275, 550, 1100, 1650, 2200, 3300, -550} {
		p := macIndeterminatePhase(ms, false)
		if p < 0 || p > 1 {
			t.Fatalf("indeterminate phase out of range at %d: %f", ms, p)
		}
	}
	prog := macStatusVisual("progress")
	if !prog.DrawBorder || prog.Radius != 14 || prog.DeterminateFill == prog.IndeterminateFill {
		t.Fatalf("progress capsule spec mismatch: %+v", prog)
	}
	normal := macStatusVisual("normal")
	if normal.DrawBorder || normal.Radius != 10 || normal.IconSize != 13 || normal.DotSize != 7 {
		t.Fatalf("normal status bar spec mismatch: %+v", normal)
	}
	issue := macStatusVisual("issue")
	if issue.IconColor != cCoralInk || issue.TextColor != cCoralInk || issue.Radius != 10 {
		t.Fatalf("issue status bar must use coralInk icon/text: %+v", issue)
	}

	emptyPanel := macEmptyVisual("chat", true)
	emptyFailed := macEmptyVisual("failed", false)
	if emptyPanel.TileSide != 60 || emptyPanel.IconSide != 26 || emptyPanel.TileRadius != 18 || emptyPanel.TitleFont != 14 ||
		emptyFailed.TileSide != 48 || emptyFailed.TileRadius != 14 || emptyFailed.IconTint != cCoralInk {
		t.Fatalf("empty state tile specs diverge from Mac: %+v %+v", emptyPanel, emptyFailed)
	}

	bluePin := macCanvasCardStyle("pin", true)
	tip := macCanvasCardStyle("tooltip", false)
	act := macCanvasCardStyle("activity", false)
	if bluePin.Fill != cAccentFill || bluePin.Border != cHairline || bluePin.Detail != cInk || bluePin.Radius != 16 ||
		tip.Fill != cSurface || tip.Text != cInk || tip.Radius != 16 || act.Radius != 4 {
		t.Fatalf("canvas card specs still allow legacy blue/dark styling: %+v %+v %+v", bluePin, tip, act)
	}
}

func TestParityDrawChipsPendingAndArrival(t *testing.T) {
	for _, st := range []macChipVisualSpec{
		macChipVisual(false, false, false, false),
		macChipVisual(false, false, true, false),
		macChipVisual(true, false, false, false),
		macChipVisual(true, false, true, false),
		macChipVisual(false, true, false, false),
		macChipVisual(false, true, true, true),
	} {
		if st.BorderWidth != 1 || contrastRatio(st.Text, st.Fill) < 4.5 {
			t.Fatalf("chip visual contrast/width failed: %+v ratio=%.2f", st, contrastRatio(st.Text, st.Fill))
		}
	}
	mine := macChipVisual(true, false, false, false)
	if mine.Fill != cMineChip || mine.Border != cAccentText || mine.Text != cInk {
		t.Fatalf("mine chip tokens wrong: %+v", mine)
	}
	base := time.UnixMilli(100000)
	if macPendingGlyphVisible(false, base, base.Add(time.Second)) ||
		macPendingGlyphVisible(true, time.Time{}, base.Add(time.Second)) ||
		macPendingGlyphVisible(true, base, base.Add(299*time.Millisecond)) ||
		macPendingGlyphVisible(true, base.Add(time.Second), base) ||
		!macPendingGlyphVisible(true, base, base.Add(300*time.Millisecond)) {
		t.Fatal("PendingGlyph 300ms delay rule wrong")
	}

	a0, off0 := macChatArrival(0, false)
	a1, off1 := macChatArrival(1, false)
	if a0 != 0 || math.Abs(off0+8) > 1e-9 || a1 != 1 || off1 != 0 {
		t.Fatalf("Mac entrance endpoints wrong: (%v,%v) -> (%v,%v)", a0, off0, a1, off1)
	}
	prevA := -1.0
	for i := 0; i <= 20; i++ {
		a, off := macChatArrival(float64(i)*0.28/20, false)
		if a < prevA-1e-9 || off < -8.001 || off > 0.001 {
			t.Fatalf("arrival not monotonic at step %d: a=%v off=%v", i, a, off)
		}
		prevA = a
	}
	_, roff := macChatArrival(0.05, true)
	if roff != 0 {
		t.Fatalf("reduceMotion entrance must have zero Y offset, got %v", roff)
	}
}

func TestParityDrawTypographyBreaksPreserveText(t *testing.T) {
	measure := func(s string) int32 { return int32(len([]rune(s))) * 10 }

	// Explicit newline paragraphs, including blank and trailing newline.
	paras := macLayoutMentionParagraphs("第一行\n\n第二行\n", nil, 200, 0, measure)
	if len(paras) != 4 || len(paras[1]) != 0 || len(paras[3]) != 0 {
		t.Fatalf("explicit newline paragraphs not preserved: count=%d paras=%v", len(paras), paras)
	}
	gotText := strings.ReplaceAll(parityConcatTokens(paras), "\n", "")
	if gotText != "第一行第二行" {
		t.Fatalf("newline wrapping mutated source text: %q", gotText)
	}

	// Kinsoku: closing punctuation never starts a wrapped line; opening never left at line end.
	src := "这是一个「关于排版」的测试，包含闭合标点。再补一句「短」引号！避免行首。"
	lines := macWrapParagraphTokens(tokenizeMentions(src, nil), 50, 0, measure)
	for i, line := range lines {
		txt := parityConcatTokens([][]richToken{line})
		first, last := rune(0), rune(0)
		for _, r := range txt {
			if !unicode.IsSpace(r) {
				if first == 0 {
					first = r
				}
				last = r
			}
		}
		if first != 0 && macIsNoStartRune(first) {
			t.Fatalf("line %d starts with forbidden closing punctuation %c: %q", i, first, txt)
		}
		if last != 0 && macIsNoEndRune(last) {
			t.Fatalf("line %d ends with forbidden opening bracket %c: %q", i, last, txt)
		}
	}
	if parityConcatTokens(lines) != src {
		t.Fatal("kinsoku wrapping changed original text bytes")
	}

	// Orphan single Han on last line gets pulled back without changing line count.
	orphanSrc := "一二三四五"
	ol := macWrapParagraphTokens(tokenizeMentions(orphanSrc, nil), 40, 0, measure)
	if len(ol) != 2 || macLineIsLoneHan(ol[len(ol)-1]) || parityConcatTokens(ol) != orphanSrc {
		t.Fatalf("orphan pull-back failed: lines=%d val=%q", len(ol), parityConcatTokens(ol))
	}

	// Overlong mention / Latin word splits cleanly, keeps mention flag and source bytes.
	longMention := "前缀@Supercalifragilistic后缀"
	ml := macLayoutMentionParagraphs(longMention, []string{"Supercalifragilistic"}, 50, 0, measure)
	for i, line := range ml {
		if w := macRichLineWidth(line, 0, measure); w > 50 {
			t.Fatalf("line %d exceeds narrow width without token split: %d text=%q", i, w, parityConcatTokens([][]richToken{line}))
		}
	}
	foundMention := false
	for _, line := range ml {
		for _, tok := range line {
			if tok.Mention {
				foundMention = true
			}
		}
	}
	if !foundMention || parityConcatTokens(ml) != longMention {
		t.Fatal("overlong mention lost styling or source bytes")
	}

	if !macNeedsScriptKern("中", "A") || !macNeedsScriptKern("B2", "中") || macNeedsScriptKern("中", " A") || macNeedsScriptKern("中", "。") {
		t.Fatal("CJK-Latin script kern boundary rules wrong")
	}
	if w := macRichLineWidth([]richToken{{Text: "中"}, {Text: "A"}}, 2, measure); w != 22 {
		t.Fatalf("rich width must include 2px script kern once: got %d", w)
	}

	// Protected connected groups (12 px and em-dash group) must not split across lines.
	groupSrc := "宽度 12 px 保持不变 — next 结束"
	gl := macLayoutMentionParagraphs(groupSrc, nil, 90, 0, measure)
	for i, line := range gl {
		txt := parityConcatTokens([][]richToken{line})
		if strings.Contains(txt, "12") && !strings.Contains(txt, "12 px") {
			t.Fatalf("line %d split protected 12 px group: %q", i, txt)
		}
		trimmed := strings.TrimSpace(txt)
		if strings.HasSuffix(trimmed, "—") || strings.HasPrefix(trimmed, "px") {
			t.Fatalf("line %d broke protected dash/unit boundary: %q", i, txt)
		}
	}
}

func TestParityDrawRecoloredIconPixels(t *testing.T) {
	img := image.NewNRGBA(image.Rect(5, 7, 7, 8))
	img.SetNRGBA(5, 7, color.NRGBA{R: 250, G: 120, B: 80, A: 0})
	img.SetNRGBA(6, 7, color.NRGBA{R: 200, G: 40, B: 100, A: 128})
	w, h, stride, data := premultipliedBGRATinted(img, cCoralInk)
	tr, tg, tb := macColorChannels(cCoralInk)
	if w != 2 || h != 1 || stride != 8 || data[0] != 0 || data[1] != 0 || data[2] != 0 || data[3] != 0 {
		t.Fatalf("tinted transparent pixel must be zeroed BGRA: %v", data)
	}
	wantB := byte((tb*128 + 127) / 255)
	wantG := byte((tg*128 + 127) / 255)
	wantR := byte((tr*128 + 127) / 255)
	if data[4] != wantB || data[5] != wantG || data[6] != wantR || data[7] != 128 {
		t.Fatalf("tinted premultiplied pixel got %v want BGRA [%d %d %d 128]", data[4:], wantB, wantG, wantR)
	}
	if macIconTintAllowed(colorFromSRGB(0x0A99FF)) || macIconTintAllowed(colorFromSRGB(0xE8855A)) {
		t.Fatal("non-palette icon tint leaked into bounded tint cache")
	}
	for _, tint := range []uint32{cInk, cSecondary, cMuted, cAccentText, cCoralInk, cOnline, cSurface} {
		if !macIconTintAllowed(tint) || !isKubaiIconTint(kubaiFallbackTintName(tint)) {
			t.Fatalf("palette tint %x not allowed or fallback name invalid", tint)
		}
	}

	raw, err := os.ReadFile("assets/kubai-icons/smile-ink.png")
	if err != nil {
		t.Fatalf("read real Kubai PNG: %v", err)
	}
	dec, err := decodeKubaiIconPNG(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	w, h, stride, pixels := premultipliedBGRATinted(dec, cSecondary)
	if w != 48 || h != 48 || stride != 192 {
		t.Fatalf("real icon tinted dimensions wrong: %dx%d stride=%d", w, h, stride)
	}
	checkedOpaque := 0
	sr, sg, sb := macColorChannels(cSecondary)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*stride + x*4
			a := uint32(pixels[i+3])
			if a == 255 {
				checkedOpaque++
				if pixels[i] != byte(sb) || pixels[i+1] != byte(sg) || pixels[i+2] != byte(sr) {
					t.Fatalf("opaque recolored pixel got BGR %v want %d,%d,%d", pixels[i:i+3], sb, sg, sr)
				}
			}
		}
	}
	if checkedOpaque == 0 {
		t.Fatal("real Kubai smile asset has no fully opaque stroke pixels")
	}
}
