package main

import (
	"os"
	"strings"
	"testing"
)

func TestR1InlineDraftKeyIsolationAndSwitching(t *testing.T) {
	if draftKeyFor("comments", 0, 0) != "comments" ||
		draftKeyFor("comments", 0, 42) != "inline-42" ||
		draftKeyFor("comments", 0, 99) != "inline-99" ||
		draftKeyFor("comments", 7, 42) != "thread-7" ||
		draftKeyFor("chat", 0, 0) != "chat" {
		t.Fatal("draftKeyFor mapping wrong")
	}

	drafts := map[string]string{}
	// Write comment draft A, then click inline reply on #42: loads independent (empty) draft.
	got := applyInlineTarget(drafts, "comments", 0, 0, 42, "普通评论草稿A")
	if got != "" || drafts["comments"] != "普通评论草稿A" {
		t.Fatalf("comment draft leaked into inline reply: got=%q drafts=%v", got, drafts)
	}
	// Type reply42 into inline-42, switch to #99: #42 draft stays under inline-42, #99 starts empty.
	drafts["inline-42"] = "给42的回复"
	got99 := applyInlineTarget(drafts, "comments", 0, 42, 99, "给42的回复")
	if got99 != "" || drafts["inline-42"] != "给42的回复" {
		t.Fatalf("inline-42 draft lost or leaked to #99: got=%q drafts=%v", got99, drafts)
	}
	// Switch back to #42 restores its own draft; #99 draft stays under inline-99.
	back42 := applyInlineTarget(drafts, "comments", 0, 99, 42, "给99的回复")
	if back42 != "给42的回复" || drafts["inline-99"] != "给99的回复" {
		t.Fatalf("switching back to #42 did not restore its draft: got=%q drafts=%v", back42, drafts)
	}
	// Cancel inline reply restores normal comment draft A and keeps inline draft cached.
	cancelled := applyInlineTarget(drafts, "comments", 0, 42, 0, "给42的回复")
	if cancelled != "普通评论草稿A" || drafts["inline-42"] != "给42的回复" {
		t.Fatalf("clearInlineReply did not restore comment draft A: got=%q drafts=%v", cancelled, drafts)
	}
}

func TestR1SentCleanupNeverClearsNewTargetOrDraft(t *testing.T) {
	// Sent reply for #42 returns while user already moved to #99 and typed new text.
	d := decideSentCleanup("inline-42", "reply", "你好", 42, "inline-99", "99的新草稿", 99)
	if d.ClearDraft || d.ClearInline || d.SwitchEditor || d.ClearPoint {
		t.Fatalf("in-flight sent for #42 must not touch #99 state: %+v", d)
	}
	// User cancelled inline binding back to comments before sent arrives.
	d2 := decideSentCleanup("inline-42", "reply", "你好", 42, "comments", "", 0)
	if d2.ClearDraft || d2.ClearInline || d2.SwitchEditor {
		t.Fatalf("sent after cancelling inline must not clear composer: %+v", d2)
	}
	// User still on #42 but typed extra characters while sending: keep draft.
	d3 := decideSentCleanup("inline-42", "reply", "你好", 42, "inline-42", "你好，再补充", 42)
	if d3.ClearDraft || d3.ClearInline || d3.SwitchEditor {
		t.Fatalf("modified draft after send must not be wiped: %+v", d3)
	}
	// Exact matching active inline reply: clears draft, inline target and refreshes editor.
	d4 := decideSentCleanup("inline-42", "reply", "你好", 42, "inline-42", "你好", 42)
	if !d4.ClearDraft || !d4.ClearInline || !d4.SwitchEditor {
		t.Fatalf("matching sent reply should clear its own binding: %+v", d4)
	}
	// Whitespace-padded stored draft equal after TrimSpace also matches (post() trims).
	d5 := decideSentCleanup("inline-42", "reply", "你好", 42, "inline-42", " 你好 \n", 42)
	if !d5.ClearDraft {
		t.Fatal("trimmed equality should match")
	}
}

func TestR1MainLoopRoutingAndSourceOrder(t *testing.T) {
	if !shouldDialogFilterMessage(123, 123) || shouldDialogFilterMessage(456, 123) || shouldDialogFilterMessage(0, 123) || shouldDialogFilterMessage(123, 0) {
		t.Fatal("shouldDialogFilterMessage guard wrong")
	}
	pw, err := os.ReadFile("panel_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(pw)
	mStart := strings.Index(src, "func main() {")
	if mStart < 0 {
		t.Fatal("main() not found")
	}
	mBody := stripLineComments(src[mStart:])
	if idx := strings.Index(mBody, "\nfunc "); idx >= 0 {
		mBody = mBody[:idx]
	}
	pickerIdx := strings.Index(mBody, "isEmojiPickerWindow(m.Wnd)")
	escIdx := strings.Index(mBody, "m.W == 27")
	backIdx := strings.Index(mBody, "ui.action(backID)")
	guardIdx := strings.Index(mBody, "shouldDialogFilterMessage(")
	dialogIdx := strings.Index(mBody, "IsDialogMessageW")
	if pickerIdx < 0 || escIdx < 0 || backIdx < 0 || guardIdx < 0 || dialogIdx < 0 {
		t.Fatalf("expected loop markers missing: %d %d %d %d %d", pickerIdx, escIdx, backIdx, guardIdx, dialogIdx)
	}
	if !(pickerIdx < escIdx && pickerIdx < backIdx && pickerIdx < guardIdx && guardIdx < dialogIdx) {
		t.Fatalf("picker bypass or dialog guard ordering wrong: picker=%d esc=%d back=%d guard=%d dialog=%d", pickerIdx, escIdx, backIdx, guardIdx, dialogIdx)
	}

	epSrc, _ := os.ReadFile("emoji_picker_windows.go")
	estr := string(epSrc)
	isIdx := strings.Index(estr, "func isEmojiPickerWindow(")
	if isIdx < 0 {
		t.Fatal("isEmojiPickerWindow helper missing")
	}
	isBody := estr[isIdx:]
	if end := strings.Index(isBody, "\nfunc "); end >= 0 {
		isBody = isBody[:end]
	}
	for _, token := range []string{"hwnd == ep.hwnd", "hwnd == ep.search", "GetAncestor"} {
		if !strings.Contains(isBody, token) {
			t.Fatalf("isEmojiPickerWindow missing coverage %q", token)
		}
	}
}

func TestR1EditSubclassNcDestroyOrdering(t *testing.T) {
	b, err := os.ReadFile("emoji_picker_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := strings.Index(src, "func emojiSearchEditProc(")
	end := indexFrom(src, "func emojiPickerWndProc(", start)
	if start < 0 || end <= start {
		t.Fatal("emojiSearchEditProc not found")
	}
	body := stripLineComments(src[start:end])
	ncIdx := strings.Index(body, "if msg == wmNcDestroy")
	closedIdx := strings.Index(body, "ep.closed")
	if ncIdx < 0 || closedIdx < 0 || ncIdx > closedIdx {
		t.Fatalf("WM_NCDESTROY branch must precede ep.closed check: nc=%d closed=%d", ncIdx, closedIdx)
	}
	ncBlock := body[ncIdx:closedIdx]
	for _, token := range []string{"ep.origEdit = 0", "ep.search = 0", "procSetWindowLongPtrW", "procCallWindowProcW"} {
		if !strings.Contains(ncBlock, token) {
			t.Fatalf("NC_DESTROY cleanup missing %q", token)
		}
	}
	if strings.Index(ncBlock, "procSetWindowLongPtrW") > strings.Index(ncBlock, "procCallWindowProcW") {
		t.Fatal("must restore WndProc before forwarding WM_NCDESTROY via CallWindowProcW")
	}
	cStart := strings.Index(src, "func (ep *emojiPickerWindow) cleanup()")
	cEnd := indexFrom(src, "\nfunc ", cStart+10)
	cBody := src[cStart:cEnd]
	if !strings.Contains(cBody, "IsWindow") || !strings.Contains(cBody, "ep.origEdit = 0") {
		t.Fatal("cleanup fallback must guard SetWindowLongPtr with IsWindow and zero origEdit")
	}
}

func TestR1DeactivateSuppressionAndNegativeWorkArea(t *testing.T) {
	if !shouldReopenAfterDeactivate(0, 1000, true) ||
		!shouldReopenAfterDeactivate(1000, 1100, false) ||
		shouldReopenAfterDeactivate(1000, 1100, true) ||
		shouldReopenAfterDeactivate(1000, 1299, true) ||
		!shouldReopenAfterDeactivate(1000, 1300, true) {
		t.Fatal("shouldReopenAfterDeactivate suppression window wrong")
	}
	// Left secondary monitor with negative X origin (-1920..0).
	workL, workT, workW, workH := int32(-1920), int32(0), int32(1920), int32(1040)
	// Trigger near bottom-right of left monitor.
	x, y := emojiPickerPlacement(-60, 980, -16, 1012, 336, 384, workL, workT, workW, workH)
	minX, maxX := workL+8, workL+workW-336-8
	minY, maxY := workT+8, workT+workH-384-8
	if x < minX || x > maxX || y < minY || y > maxY {
		t.Fatalf("placement escaped negative-X work area: (%d,%d) outside x[%d,%d] y[%d,%d]", x, y, minX, maxX, minY, maxY)
	}
	if x+336 > -8 {
		t.Fatalf("popup crossed left monitor right edge: x=%d right=%d", x, x+336)
	}
	// Trigger near top-left of negative monitor clamps to workL+margin (not +8 in global coords).
	x, _ = emojiPickerPlacement(-1910, 20, -1880, 50, 336, 384, workL, workT, workW, workH)
	if x != workL+8 {
		t.Fatalf("expected negative monitor left margin %d, got %d", workL+8, x)
	}

	b, _ := os.ReadFile("emoji_picker_windows.go")
	s := string(b)
	if !strings.Contains(s, "work.R-work.L, work.B-work.T") || !strings.Contains(s, "workL, workT = work.L, work.T") {
		t.Fatal("SPI_GETWORKAREA must compute true width/height from L/T and pass origin")
	}
}

func TestR1ChipEmptyAndBubbleWidthConsistency(t *testing.T) {
	if wrapChipRows(nil, 120, 6) != 0 || chipRowsHeightPx(0, 22, 4) != 0 || chipBlockBottom(100, 0, 22, 4) != 100 {
		t.Fatal("zero reactions must produce zero chip rows and zero block height")
	}
	// Non-empty rows: positions, row count and block height all agree.
	for _, maxW := range []int32{70, 120, 260, 400} {
		widths := []int32{44, 52, 38, 60, 46}
		xs, rows := chipLayoutPositions(widths, maxW, 6)
		rowCount := wrapChipRows(widths, maxW, 6)
		if rowCount != rows[len(rows)-1]+1 {
			t.Fatal("wrapChipRows disagrees with chipLayoutPositions")
		}
		wantBottom := int32(50) + rowCount*22 + (rowCount-1)*4
		if got := chipBlockBottom(50, rowCount, 22, 4); got != wantBottom {
			t.Fatalf("chip block bottom %d != expected %d", got, wantBottom)
		}
		// Boxes on the same row must not overlap horizontally and must stay inside maxW.
		for i := range widths {
			r := xs[i] + widths[i]
			if r > maxW {
				t.Fatalf("chip %d right %d exceeded maxW %d", i, r, maxW)
			}
			for j := i + 1; j < len(widths); j++ {
				if rows[j] == rows[i] && xs[j] < r {
					t.Fatalf("chips %d and %d overlap on row %d: xs %v", i, j, rows[i], xs)
				}
			}
		}
	}
	// Bubble-width chip area helper matches bubble span exactly (own right-aligned bubble).
	bubbleL, bubbleR := int32(100), int32(148) // bw = 48
	if got := chatChipAvailWidth(bubbleL, bubbleR); got != 48 {
		t.Fatalf("chatChipAvailWidth must equal bubble width 48, got %d", got)
	}

	b, _ := os.ReadFile("panel_drawing_windows.go")
	s := string(b)
	rIdx := strings.Index(s, "func (p *panel) reactionChipTextsAndWidths(")
	rEnd := indexFrom(s, "\nfunc ", rIdx+10)
	rBody := s[rIdx:rEnd]
	if !(strings.Index(rBody, "if len(reactions) == 0") < strings.Index(rBody, `texts = append(texts, "+")`)) {
		t.Fatal("reactionChipTextsAndWidths must return empty before appending ghost chip")
	}
	if !strings.Contains(s, "chipRows = p.reactionChipRows(dc, e, chipAvail, true)") ||
		!strings.Contains(s, "chipAvail := chatChipAvailWidth(bubble.L, bubble.R)") ||
		!strings.Contains(s, "p.chatReactionTargets(dc, e, cf, r, offset)") {
		t.Fatal("chatRowLayout measurement and draw must share exact bubble-width chip bounds")
	}
	// Behavioral parity: strip Bottom from chipStripBoxes equals measured chip block bottom.
	widths := []int32{48, 54, 42, 60}
	chipRows := wrapChipRows(widths, 120, 6)
	strip := chipStripBoxes(widths, 4, 10, 70, 130, 22, 4, 6, false)
	if strip.Bottom != chipBlockBottom(70, chipRows, 22, 4) || strip.Rows != chipRows || strip.HasGhost {
		t.Fatalf("chipStripBoxes bottom/rows diverge from measurement: strip=%+v rows=%d", strip, chipRows)
	}
}

func indexFrom(s, sub string, from int) int {
	if from < 0 || from > len(s) {
		return -1
	}
	idx := strings.Index(s[from:], sub)
	if idx < 0 {
		return -1
	}
	return from + idx
}

func stripLineComments(src string) string {
	out := []string{}
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
