package main

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestParityEmojiCategoryLabelsMatchMac(t *testing.T) {
	want := map[string]string{
		"smileys": "笑脸", "people": "人物手势", "nature": "动物自然", "food": "美食饮品",
		"activity": "活动运动", "travel": "旅行交通", "objects": "物品生活", "symbols": "符号爱心",
		"recent": "最近使用", "results": "搜索结果",
	}
	for id, zh := range want {
		if got := emojiCategoryZh(id); got != zh {
			t.Fatalf("category %s label = %q, want Mac %q", id, got, zh)
		}
	}
}

func TestParityEmojiSearchDedupChineseSubstringsAndAliases(t *testing.T) {
	cats := testLoadRealCatalog(t)
	// Duplicate item in another category must be deduped in search.
	catsCopy := append([]emojiCategory(nil), cats...)
	extraItem := cats[0].Items[0]
	catsCopy[1].Items = append([]emojiItem{extraItem}, cats[1].Items...)
	hits := filterEmoji(catsCopy, 0, extraItem.Emoji)
	count := 0
	for _, h := range hits {
		if h.Emoji == extraItem.Emoji {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("search must dedupe emoji across categories, got %d", count)
	}
	// Substring Chinese keyword inside a longer phrase (Mac q.contains(zh)).
	if got := filterEmoji(cats, 0, "我想笑一下"); len(got) == 0 {
		t.Fatal("query containing 笑 inside phrase must expand to smile/grin terms")
	}
	if got := filterEmoji(cats, 0, "生气猫咪"); len(got) == 0 {
		t.Fatal("multi-keyword Chinese query must match terms")
	}
	// Category Chinese aliases and English keywords still work.
	if got := filterEmoji(cats, 0, "笑脸"); len(got) == 0 {
		t.Fatal("Chinese category label 笑脸 should match smileys")
	}
	if got := filterEmoji(cats, 0, "tears of joy"); len(got) == 0 {
		t.Fatal("English multi-word search should match")
	}
}

func TestParityEmojiRecentMRUAndSections(t *testing.T) {
	cats := testLoadRealCatalog(t)
	recent := []string{"🎉", "👍"}
	if got := recordRecentEmoji(recent, "👍"); !reflect.DeepEqual(got[:2], []string{"👍", "🎉"}) {
		t.Fatalf("MRU must move duplicate to front: %v", got)
	}
	if recent[0] != "🎉" {
		t.Fatal("recordRecentEmoji must not mutate input slice")
	}
	large := make([]string, 25)
	for i := range large {
		large[i] = string(rune(0x1F600 + i))
	}
	if got := recordRecentEmoji(large, "🔥"); len(got) != emojiRecentLimit || got[0] != "🔥" {
		t.Fatalf("recent must cap at 16: len=%d", len(got))
	}
	if got := recordRecentEmoji(nil, "   "); len(got) != 0 {
		t.Fatal("blank emoji must not enter recent")
	}
	if got := parseRecentEmojiJSON([]byte(`["👍","","👍","❤️"]`)); !reflect.DeepEqual(got, []string{"👍", "❤️"}) {
		t.Fatalf("recent JSON sanitize failed: %v", got)
	}
	if got := parseRecentEmojiJSON([]byte(`{bad`)); len(got) != 0 {
		t.Fatal("bad recent JSON must yield empty slice")
	}
	data, err := marshalRecentEmojiJSON(recent)
	if err != nil {
		t.Fatal(err)
	}
	data, err = marshalRecentEmojiJSON([]string{"👍", "👍", "❤️"})
	if err != nil || !reflect.DeepEqual(parseRecentEmojiJSON(data), []string{"👍", "❤️"}) {
		t.Fatalf("recent JSON roundtrip failed: %s %v", data, err)
	}
	// Unknown symbol is skipped in recent section like Mac compactMap.
	recentItems := recentEmojiItems(cats, []string{"👍", "not-an-emoji", "👍"})
	if len(recentItems) != 1 || recentItems[0].Emoji != "👍" {
		t.Fatalf("recent items must resolve catalog entries and dedupe: %+v", recentItems)
	}
	sections := emojiPickerSections(cats, "", []string{"👍"})
	if len(sections) != len(cats)+1 || sections[0].ID != "recent" || sections[0].Label != "最近使用" || sections[1].Label != "笑脸" {
		t.Fatalf("empty-query sections wrong: first=%+v count=%d", sections[0], len(sections))
	}
	searchSections := emojiPickerSections(cats, "  cat  ", []string{"👍"})
	if len(searchSections) != 1 || searchSections[0].ID != "results" || searchSections[0].Label != "搜索结果" {
		t.Fatalf("search sections wrong: %+v", searchSections)
	}
	tab, catIdx := emojiPickerActiveTabForQuery("  ", cats)
	if tab != "smileys" || catIdx < 0 || cats[catIdx].ID != "smileys" {
		t.Fatalf("blank query active tab wrong: %s %d", tab, catIdx)
	}
	tab, catIdx = emojiPickerActiveTabForQuery("cat", cats)
	if tab != "results" || catIdx != -1 {
		t.Fatalf("search active tab must be results (no bottom category highlighted), got %s %d", tab, catIdx)
	}
}

func TestParityEmojiListLayoutIndicesHeadersAndHitTest(t *testing.T) {
	sections := []emojiCategory{
		{ID: "recent", Label: "最近使用", Items: []emojiItem{{Emoji: "👍", Name: "thumbs up"}, {Emoji: "😀", Name: "grinning"}}},
		{ID: "a", Label: "笑脸", Items: []emojiItem{{Emoji: "😀", Name: "grinning"}, {Emoji: "😃", Name: "smiley"}}},
	}
	for _, mul := range []int32{1, 2} {
		scale := func(v int32) int32 { return v * mul }
		viewportW := scale(280)
		layout := buildEmojiListLayout(sections, "", viewportW, scale)
		if len(layout.Items) != 4 {
			t.Fatalf("flat items must include recent + categories (4): %d", len(layout.Items))
		}
		// Item 2 (😀 inside category a) must map to its own row, NOT recent row 0.
		if layout.ItemRow[1] == layout.ItemRow[2] {
			t.Fatal("duplicate emoji in recent and category must occupy distinct rows")
		}
		if layout.ItemCol[3] != 1 {
			t.Fatalf("item 3 col = %d, want 1", layout.ItemCol[3])
		}
		var headers []string
		for _, r := range layout.Rows {
			if r.Kind == emojiRowHeader {
				headers = append(headers, r.Label)
			}
		}
		if !reflect.DeepEqual(headers, []string{"最近使用", "笑脸"}) {
			t.Fatalf("section headers wrong: %v", headers)
		}
		// Viewport smaller than content: hit test respects clipping and scrollY.
		vp := emojiRect{L: scale(10), T: scale(50), R: scale(290), B: scale(50 + 90)}
		cells := emojiVisibleCells(layout, vp, 0)
		if len(cells) == 0 {
			t.Fatal("expected visible cells at top")
		}
		// Click below viewport bottom must miss even if a cell extends past it.
		if got := emojiHitCellAt(layout, vp, 0, vp.L+scale(14), vp.B+scale(2)); got != -1 {
			t.Fatalf("point outside viewport must miss, got %d", got)
		}
		// Point in header band must not hit a grid cell.
		if got := emojiHitCellAt(layout, vp, 0, vp.L+scale(10), vp.T+1); got != -1 {
			t.Fatalf("section header area must not hit emoji cell, got %d", got)
		}
		// Scroll to last item brings it inside viewport and makes it clickable.
		s := ensureEmojiListSelectionVisible(layout, 3, vp.B-vp.T, 0)
		lastRectFound := false
		for _, vc := range emojiVisibleCells(layout, vp, s) {
			if vc.Index == 3 && vc.Rect.T >= vp.T && vc.Rect.B <= vp.B {
				lastRectFound = true
				if got := emojiHitCellAt(layout, vp, s, (vc.Rect.L+vc.Rect.R)/2, (vc.Rect.T+vc.Rect.B)/2); got != 3 {
					t.Fatalf("scrolled last item hit = %d, want 3", got)
				}
			}
		}
		if !lastRectFound {
			t.Fatalf("ensureVisible did not bring last item fully into viewport (scroll=%d)", s)
		}
	}

	// Empty search results: one 112-high empty row, no items, header hidden, preview hidden.
	emptySecs := emojiPickerSections(testLoadRealCatalog(t), "zzzz-nothing-zzz", nil)
	scale := func(v int32) int32 { return v }
	el := buildEmojiListLayout(emptySecs, "zzzz-nothing-zzz", 280, scale)
	if len(el.Items) != 0 || len(el.Rows) != 1 || el.Rows[0].Kind != emojiRowEmpty || el.Rows[0].Height != 112 {
		t.Fatalf("empty result layout wrong: items=%d rows=%+v", len(el.Items), el.Rows)
	}
	chrome := computeEmojiPickerChrome("insert", 300, el.TotalH, len(el.Items) > 0, true, scale)
	if chrome.HasPreview || chrome.WindowH <= chrome.Viewport.B {
		t.Fatalf("empty results must hide preview and still close window padding: %+v", chrome)
	}
}

func TestParityEmojiChromeTabsQuickAndScrollbar(t *testing.T) {
	scale := func(v int32) int32 { return v }
	insertC := computeEmojiPickerChrome("insert", 300, 200, true, false, scale)
	reactC := computeEmojiPickerChrome("react", 300, 200, true, true, scale)
	if insertC.HasQuick || insertC.Quick != (emojiRect{}) {
		t.Fatal("insert mode must omit quick reaction row like Mac (isReactMode)")
	}
	if !reactC.HasQuick || reactC.Quick.T < reactC.Search.B || !reactC.HasSearchClear {
		t.Fatalf("react chrome quick/search clear missing: %+v", reactC)
	}
	// Chrome spacing chain: search -> quick -> viewport -> divider -> category bar -> preview.
	if reactC.Quick.T-reactC.Search.B != 8 || reactC.Viewport.T-reactC.Quick.B != 8 ||
		reactC.Divider.T-reactC.Viewport.B != 8 || reactC.CategoryBar.T-reactC.Divider.B != 8 ||
		reactC.Preview.T-reactC.CategoryBar.B != 8 {
		t.Fatalf("Mac VStack spacing 8 broken: %+v", reactC)
	}
	if insertC.WindowW != 300 {
		t.Fatalf("logical width 300 scaled 1x must be 300, got %d", insertC.WindowW)
	}

	tabs := emojiCategoryTabRects(reactC.CategoryBar, 8, 2)
	if len(tabs) != 8 {
		t.Fatalf("want 8 category tabs, got %d", len(tabs))
	}
	for i, r := range tabs {
		cx, cy := (r.L+r.R)/2, (r.T+r.B)/2
		if got := emojiCategoryTabAt(cx, cy, tabs); got != i {
			t.Fatalf("tab %d center hit got %d", i, got)
		}
	}
	if emojiCategoryTabAt(tabs[0].R+1, tabs[0].T+1, tabs) == 0 {
		t.Fatal("gap between category tabs must not hit tab 0")
	}
	if emojiCategoryTabAt(tabs[0].L-1, tabs[0].T+1, tabs) != -1 || emojiCategoryTabAt(tabs[0].L, reactC.CategoryBar.B, tabs) != -1 {
		t.Fatal("outside category bar must miss")
	}

	qRects := emojiQuickButtonRects(reactC.Quick, 5, 3, 4)
	if len(qRects) != 5 {
		t.Fatalf("want 5 quick cells, got %d", len(qRects))
	}
	for i, r := range qRects {
		if r.T != reactC.QuickInner.T || r.B != reactC.QuickInner.B || emojiQuickButtonAt((r.L+r.R)/2, (r.T+r.B)/2, qRects) != i {
			t.Fatalf("quick cell %d rect/hit mismatch: %+v", i, r)
		}
	}
	if emojiQuickButtonAt(qRects[0].L-1, (qRects[0].T+qRects[0].B)/2, qRects) != -1 {
		t.Fatal("quick row outer padding must not hit quick button")
	}

	vp := reactC.Viewport
	thumbTop, ok := emojiScrollbarThumb(vp, 1000, 0, scale)
	if !ok || thumbTop.T != vp.T {
		t.Fatalf("top thumb wrong: %+v %v", thumbTop, ok)
	}
	thumbBot, _ := emojiScrollbarThumb(vp, 1000, 800, scale)
	if thumbBot.B > vp.B || thumbBot.T < vp.T || thumbBot.B-thumbBot.T < 20 {
		t.Fatalf("bottom thumb escaped viewport: %+v", thumbBot)
	}
	if _, ok := emojiScrollbarThumb(vp, vp.B-vp.T, 0, scale); ok {
		t.Fatal("no scrollbar needed when content fits viewport")
	}
}

func TestParityEmojiKeyboardFocusIMEAndPreviewIndex(t *testing.T) {
	if got := emojiMoveIndexKey(5, 100, 8, 4, emojiVKHome); got != 0 {
		t.Fatalf("Home = %d, want 0", got)
	}
	if got := emojiMoveIndexKey(5, 100, 8, 4, emojiVKEnd); got != 99 {
		t.Fatalf("End = %d, want 99", got)
	}
	if got := emojiMoveIndexKey(50, 100, 8, 4, emojiVKPrior); got != 18 {
		t.Fatalf("PageUp = %d, want 18", got)
	}
	if got := emojiMoveIndexKey(50, 100, 8, 4, emojiVKNext); got != 82 {
		t.Fatalf("PageDown = %d, want 82", got)
	}
	if got := emojiMoveIndexKey(0, 0, 8, 4, emojiVKEnd); got != -1 {
		t.Fatalf("empty list key nav must return -1, got %d", got)
	}
	for _, vk := range []int{emojiVKReturn, emojiVKEsc, emojiVKUp, emojiVKDown, emojiVKLeft, emojiVKRight, emojiVKTab} {
		if emojiKeyAllowed(true, vk) {
			t.Fatalf("IME composition must block vk=%x", vk)
		}
		if !emojiKeyAllowed(false, vk) {
			t.Fatalf("non-composing must allow vk=%x", vk)
		}
	}
	if got := emojiPreviewIndex(-1, 0, 5); got != 0 {
		t.Fatalf("preview fallback must use selected/first, got %d", got)
	}
	if got := emojiPreviewIndex(3, 1, 5); got != 3 {
		t.Fatalf("preview must prefer hover, got %d", got)
	}
	if got := emojiPreviewIndex(0, 0, 0); got != -1 {
		t.Fatalf("empty items preview index must be -1, got %d", got)
	}
}

func TestParityEmojiPlacementMultiMonitorFlipAndClamp(t *testing.T) {
	workL, workT, workW, workH := int32(-1280), int32(0), int32(1280), int32(720)
	if x, y := emojiPickerAnchoredPlacement(-1200, 600, -1100, 632, 300, 380, workL, workT, workW, workH, true); x < -1280+8 || y != 600-380-6 {
		t.Fatalf("above placement on negative monitor wrong: %d,%d", x, y)
	}
	if _, y := emojiPickerAnchoredPlacement(200, 100, 240, 132, 300, 380, 0, 0, 1920, 1080, false); y != 138 {
		t.Fatalf("below y = %d, want 138", y)
	}
	if _, y := emojiPickerAnchoredPlacement(100, 500, 150, 532, 300, 380, 0, 0, 1280, 800, true); y != 114 {
		t.Fatalf("preferAbove y = %d, want 114", y)
	}
	x, y := emojiPickerAnchoredPlacement(10, 10, 30, 40, 500, 900, 0, 0, 400, 600, true)
	if x != 8 || y != 8 {
		t.Fatalf("oversized popup must pin to work margin 8, got %d,%d", x, y)
	}
	if emojiPickerPreferAbove(100, 500, 200, 532, 300, 380, 0, 0, 1280, 800) != true ||
		emojiPickerPreferAbove(100, 50, 200, 82, 300, 380, 0, 0, 1280, 800) != false {
		t.Fatal("preferAbove decision wrong")
	}
}

func TestParityEmojiReduceMotionAndScrollTargets(t *testing.T) {
	if emojiTabScrollDurationMs(true) != 0 || emojiTabScrollDurationMs(false) != 160 {
		t.Fatal("tab scroll duration must be 0 under reduce motion and 160ms otherwise")
	}
	if pos, done := emojiScrollAnimFrame(0, 200, 80, 160, true); !done || pos != 200 {
		t.Fatalf("reduce motion must jump immediately to target: %d %v", pos, done)
	}
	if pos, done := emojiScrollAnimFrame(0, 200, 0, 160, false); done || pos != 0 {
		t.Fatalf("animation at t=0 must start at from: %d %v", pos, done)
	}
	if pos, done := emojiScrollAnimFrame(0, 200, 160, 160, false); !done || pos != 200 {
		t.Fatalf("animation must finish exactly at target: %d %v", pos, done)
	}
	prev := int32(-1)
	for _, ms := range []int64{0, 40, 80, 120, 160} {
		p, _ := emojiScrollAnimFrame(0, 200, ms, 160, false)
		if p < prev || p > 200 {
			t.Fatalf("non-monotonic scroll animation at %dms: %d", ms, p)
		}
		prev = p
	}

	sections := []emojiCategory{
		{ID: "smileys", Label: "笑脸", Items: []emojiItem{{Emoji: "😀"}, {Emoji: "😃"}}},
		{ID: "food", Label: "美食饮品", Items: []emojiItem{{Emoji: "🍎"}, {Emoji: "🍐"}}},
	}
	l := buildEmojiListLayout(sections, "", 280, func(v int32) int32 { return v })
	sy, ok := emojiScrollYForSection(l, "food", 40)
	wantSectionTop := l.SectionTops["food"] - l.InnerPad
	if !ok || sy != wantSectionTop || sy > emojiMaxScrollY(l.TotalH, 40) {
		t.Fatalf("section scroll must anchor section header at top within maxScrollY: got %d want %d (max %d)", sy, wantSectionTop, emojiMaxScrollY(l.TotalH, 40))
	}
	if _, ok := emojiScrollYForSection(l, "missing-section", 40); ok {
		t.Fatal("missing section must report ok=false")
	}
}

func TestParityEmojiInsertionAtSelectionUTF16AndContrast(t *testing.T) {
	got, caret := insertEmojiAtSelectionUTF16("你好世界", 2, 2, "🎉")
	if got != "你好🎉世界" {
		t.Fatalf("cursor insert text wrong: %q", got)
	}
	wantCaret := len(utf16.Encode([]rune("你好🎉")))
	if caret != wantCaret {
		t.Fatalf("caret UTF-16 offset = %d, want %d", caret, wantCaret)
	}
	selStart := 2 // after "ab"
	selEnd := selStart + 2
	replaced, newCaret := insertEmojiAtSelectionUTF16("ab🚀cd", selStart, selEnd, "❤️")
	if replaced != "ab❤️cd" || newCaret != selStart+len(utf16.Encode([]rune("❤️"))) {
		t.Fatalf("replace selection wrong: %q caret=%d", replaced, newCaret)
	}
	// Caret beyond end clamps to end and inserts; selection covering whole string replaces it.
	clamped, _ := insertEmojiAtSelectionUTF16("abc", 99, 99, "😀")
	if clamped != "abc😀" {
		t.Fatalf("end-caret clamped insert wrong: %q", clamped)
	}
	whole, wholeCaret := insertEmojiAtSelectionUTF16("abc", -5, 99, "😀")
	if whole != "😀" || wholeCaret != len(utf16.Encode([]rune("😀"))) {
		t.Fatalf("whole-selection replace wrong: %q caret=%d", whole, wholeCaret)
	}
	if r := routeEmojiPick("insert", "😀", 99); r.Action != "insert" || r.Target != 0 {
		t.Fatalf("insert route must never send reaction: %+v", r)
	}

	type pair struct {
		name string
		fg   uint32
		bg   uint32
	}
	pairs := []pair{
		{"ink/surface popup", cInk, cSurface},
		{"ink/raised search+preview", cInk, cRaised},
		{"secondary/surface headers", cSecondary, cSurface},
		{"secondary/raised preview caption", cSecondary, cRaised},
		{"secondary/surface empty title", cSecondary, cSurface},
		{"accentText/accentFill selected", cAccentText, cAccentFill},
		{"ink/accentFill active tab sage", cInk, cAccentFill},
		{"accentText/empty clear pill tint", cAccentText, blendColorRef(cSurface, cAccentFill, 0.38)},
		{"ink/surface cell emoji text", cInk, cSurface},
	}
	for _, p := range pairs {
		if cr := contrastRatio(p.fg, p.bg); cr < 4.5 {
			t.Fatalf("%s contrast = %.2f < 4.5", p.name, cr)
		}
	}
	if !strings.Contains(emojiSearchHint("insert"), "插入到输入框") || !strings.Contains(emojiSearchHint("react"), "回应这条消息") {
		t.Fatal("Mac search placeholder copy mismatch")
	}
}
