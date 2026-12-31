package main

// Pure Mac-parity model for the Windows emoji picker (no Win32 types, no build tag).
// Mirrors EmojiPicker.swift sections / recent / flatItems / keyboard / preview and
// Panel.swift draft-only insertion semantics.

import (
	"encoding/json"
	"math"
	"strings"
	"unicode/utf16"
)

const (
	emojiModelCols      = 8
	emojiRecentLimit    = 16
	emojiScrollAnimMs   = 160
	emojiRecentFileName = "recent-emoji.json"
)

const (
	emojiVKTab   = 0x09
	emojiVKHome  = 0x24
	emojiVKEnd   = 0x23
	emojiVKPrior = 0x21
	emojiVKNext  = 0x22
)

// ---- Recent emoji (EmojiPicker.swift:96,109,118-128,325-332) ----

func sanitizeRecentEmoji(recent []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, min(len(recent), emojiRecentLimit))
	for _, s := range recent {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= emojiRecentLimit {
			break
		}
	}
	return out
}

// recordRecentEmoji prepends the picked emoji, removes older duplicates and caps at 16.
func recordRecentEmoji(recent []string, emoji string) []string {
	symbol := strings.TrimSpace(emoji)
	clean := sanitizeRecentEmoji(recent)
	if symbol == "" {
		return clean
	}
	out := make([]string, 0, min(len(clean)+1, emojiRecentLimit))
	out = append(out, symbol)
	for _, s := range clean {
		if s == symbol {
			continue
		}
		out = append(out, s)
		if len(out) >= emojiRecentLimit {
			break
		}
	}
	return out
}

func recentEmojiItems(cats []emojiCategory, recent []string) []emojiItem {
	bySymbol := make(map[string]emojiItem, 355)
	for _, c := range cats {
		for _, it := range c.Items {
			if _, ok := bySymbol[it.Emoji]; !ok {
				bySymbol[it.Emoji] = it
			}
		}
	}
	out := []emojiItem{}
	for _, sym := range sanitizeRecentEmoji(recent) {
		// Mac compactMap skips symbols absent from the catalog (line 119).
		if it, ok := bySymbol[sym]; ok {
			out = append(out, it)
		}
	}
	return out
}

func parseRecentEmojiJSON(data []byte) []string {
	var raw []string
	if len(data) == 0 || json.Unmarshal(data, &raw) != nil {
		return []string{}
	}
	return sanitizeRecentEmoji(raw)
}

func marshalRecentEmojiJSON(recent []string) ([]byte, error) {
	return json.Marshal(sanitizeRecentEmoji(recent))
}

// emojiPickerSections mirrors EmojiPickerView.sections (lines 122-133): recent +
// all categories when query is blank, single "搜索结果" section when non-blank.
func emojiPickerSections(cats []emojiCategory, query string, recent []string) []emojiCategory {
	if strings.TrimSpace(query) != "" {
		hits := filterEmoji(cats, 0, query)
		items := make([]emojiItem, 0, len(hits))
		for _, h := range hits {
			items = append(items, emojiItem{Emoji: h.Emoji, Name: h.Name})
		}
		return []emojiCategory{{ID: "results", Label: emojiCategoryZh("results"), Icon: "🔍", Items: items}}
	}
	out := make([]emojiCategory, 0, len(cats)+1)
	if items := recentEmojiItems(cats, recent); len(items) > 0 {
		out = append(out, emojiCategory{ID: "recent", Label: emojiCategoryZh("recent"), Icon: "🕘", Items: items})
	}
	for _, c := range cats {
		label := emojiCategoryZh(c.ID)
		if label == "" {
			label = c.Label
		}
		out = append(out, emojiCategory{ID: c.ID, Label: label, Icon: c.Icon, Items: c.Items})
	}
	return out
}

func emojiCategoryIndexByID(cats []emojiCategory, id string) int {
	for i, c := range cats {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// emojiPickerActiveTabForQuery matches onChange(of: query) (lines 184-188).
func emojiPickerActiveTabForQuery(query string, cats []emojiCategory) (string, int) {
	if strings.TrimSpace(query) != "" {
		return "results", -1
	}
	idx := emojiCategoryIndexByID(cats, "smileys")
	if idx < 0 && len(cats) > 0 {
		idx = 0
		return cats[idx].ID, idx
	}
	return "smileys", idx
}

// ---- Sectioned virtual list layout ----

const (
	emojiRowGrid = iota
	emojiRowHeader
	emojiRowEmpty
)

type emojiListRow struct {
	Kind        int
	SectionID   string
	Label       string
	ItemIndices []int // flat index into layout.Items
	ItemCols    []int // column number parallel to ItemIndices
	Top         int32 // scaled content coordinate
	Height      int32
}

type emojiListLayout struct {
	Items       []emojiEntry
	Rows        []emojiListRow
	ItemRow     []int // flat item index -> index into Rows
	ItemCol     []int // flat item index -> column number
	SectionTops map[string]int32
	SectionIDs  []string
	SlotW       int32
	CellSize    int32
	InnerPad    int32
	ColGap      int32
	TotalH      int32
}

// buildEmojiListLayout lays out section headers and 8-column grids in scaled
// content pixels. Global item indices are assigned per cell (never firstIndex(of:)
// which collides when a recent emoji also appears in its original category).
func buildEmojiListLayout(sections []emojiCategory, query string, viewportW int32, scale func(int32) int32) emojiListLayout {
	if scale == nil {
		scale = func(v int32) int32 { return v }
	}
	const cols = emojiModelCols
	innerPad := scale(2)
	colGap := scale(2)
	rowPitch := scale(30) // 28pt cell + 2pt LazyVGrid spacing (line 95, 274)
	cellSize := scale(28)
	headerH := scale(20) // 11pt header + spacing 4
	sectionGap := scale(10)
	emptyH := scale(112) // line 156 minHeight: 112

	innerW := max(int32(1), viewportW-2*innerPad)
	slotW := max(int32(1), (innerW-int32(cols-1)*colGap)/int32(cols))
	if cellSize > slotW {
		cellSize = slotW
	}
	out := emojiListLayout{
		SectionTops: map[string]int32{},
		SlotW:       slotW,
		CellSize:    cellSize,
		InnerPad:    innerPad,
		ColGap:      colGap,
	}
	queryBlank := strings.TrimSpace(query) == ""
	curY := innerPad
	for si, sec := range sections {
		if si > 0 {
			curY += sectionGap
		}
		if _, ok := out.SectionTops[sec.ID]; !ok {
			out.SectionTops[sec.ID] = curY
			out.SectionIDs = append(out.SectionIDs, sec.ID)
		}
		// Line 145: hide results header only when there are zero hits.
		if len(sec.Items) > 0 || queryBlank {
			out.Rows = append(out.Rows, emojiListRow{
				Kind: emojiRowHeader, SectionID: sec.ID, Label: sec.Label, Top: curY, Height: headerH,
			})
			curY += headerH
		}
		if len(sec.Items) == 0 {
			out.Rows = append(out.Rows, emojiListRow{
				Kind: emojiRowEmpty, SectionID: sec.ID, Top: curY, Height: emptyH,
			})
			curY += emptyH
			continue
		}
		for start := 0; start < len(sec.Items); start += cols {
			row := emojiListRow{Kind: emojiRowGrid, SectionID: sec.ID, Top: curY, Height: rowPitch}
			end := min(start+cols, len(sec.Items))
			for i := start; i < end; i++ {
				it := sec.Items[i]
				flatIdx := len(out.Items)
				out.Items = append(out.Items, emojiEntry{
					Emoji: it.Emoji, Name: it.Name, Category: -1, CatLabel: sec.Label,
				})
				row.ItemIndices = append(row.ItemIndices, flatIdx)
				row.ItemCols = append(row.ItemCols, i-start)
				out.ItemRow = append(out.ItemRow, len(out.Rows))
				out.ItemCol = append(out.ItemCol, i-start)
			}
			out.Rows = append(out.Rows, row)
			curY += rowPitch
		}
	}
	out.TotalH = curY + innerPad
	return out
}

type emojiVisibleCell struct {
	Index int
	Rect  emojiRect
}

type emojiVisibleHeader struct {
	Label string
	Rect  emojiRect
}

func emojiVisibleCells(layout emojiListLayout, viewport emojiRect, scrollY int32) []emojiVisibleCell {
	if viewport.B <= viewport.T {
		return nil
	}
	cellSize := layout.CellSize
	out := []emojiVisibleCell{}
	for _, row := range layout.Rows {
		if row.Kind != emojiRowGrid {
			continue
		}
		screenT := viewport.T + (row.Top - scrollY)
		screenB := screenT + row.Height
		if screenB <= viewport.T || screenT >= viewport.B {
			continue
		}
		for pos, flatIdx := range row.ItemIndices {
			col := row.ItemCols[pos]
			slotL := viewport.L + layout.InnerPad + int32(col)*(layout.SlotW+layout.ColGap)
			cellL := slotL + (layout.SlotW-cellSize)/2
			cellT := screenT + (row.Height-cellSize)/2
			r := emojiRect{cellL, cellT, cellL + cellSize, cellT + cellSize}
			if r.B <= viewport.T || r.T >= viewport.B {
				continue
			}
			out = append(out, emojiVisibleCell{Index: flatIdx, Rect: r})
		}
	}
	return out
}

func emojiVisibleHeaders(layout emojiListLayout, viewport emojiRect, scrollY int32) []emojiVisibleHeader {
	if viewport.B <= viewport.T {
		return nil
	}
	out := []emojiVisibleHeader{}
	for _, row := range layout.Rows {
		if row.Kind != emojiRowHeader {
			continue
		}
		t := viewport.T + (row.Top - scrollY)
		b := t + row.Height
		if b <= viewport.T || t >= viewport.B {
			continue
		}
		out = append(out, emojiVisibleHeader{Label: row.Label, Rect: emojiRect{viewport.L, t, viewport.R, b}})
	}
	return out
}

// emojiHitCellAt requires the point inside BOTH the scroll viewport and the 28pt
// visual cell (so partially clipped cells never receive clicks outside viewport).
func emojiHitCellAt(layout emojiListLayout, viewport emojiRect, scrollY, x, y int32) int {
	if !emojiRectContains(x, y, viewport) || layout.CellSize <= 0 {
		return -1
	}
	for _, row := range layout.Rows {
		if row.Kind != emojiRowGrid {
			continue
		}
		screenT := viewport.T + (row.Top - scrollY)
		screenB := screenT + row.Height
		if y < screenT || y >= screenB {
			continue
		}
		for pos, flatIdx := range row.ItemIndices {
			col := row.ItemCols[pos]
			slotL := viewport.L + layout.InnerPad + int32(col)*(layout.SlotW+layout.ColGap)
			cellL := slotL + (layout.SlotW-layout.CellSize)/2
			cellT := screenT + (row.Height-layout.CellSize)/2
			r := emojiRect{cellL, cellT, cellL + layout.CellSize, cellT + layout.CellSize}
			if emojiRectContains(x, y, r) {
				return flatIdx
			}
		}
	}
	return -1
}

// ---- Chrome geometry (search / quick row / viewport / divider / category bar / preview) ----

type emojiChrome struct {
	WindowW, WindowH int32
	Search           emojiRect
	SearchIcon       emojiRect
	SearchEdit       emojiRect
	SearchClear      emojiRect
	HasSearchClear   bool
	Quick            emojiRect
	QuickInner       emojiRect
	HasQuick         bool
	Viewport         emojiRect
	Divider          emojiRect
	CategoryBar      emojiRect
	Preview          emojiRect
	HasPreview       bool
}

func emojiPickerWidthLogical(panelLogicalW int32) int32 {
	// EmojiPicker.swift:115 min(300, max(272, panelSize.width - 16)).
	return min(int32(300), max(int32(272), panelLogicalW-16))
}

func emojiPickerMaxGridLogical(panelLogicalH int32) int32 {
	// EmojiPicker.swift:116 min(200, max(148, panelSize.height - 320)).
	return min(int32(200), max(int32(148), panelLogicalH-320))
}

func emojiPickerViewportH(contentH, maxGridLogical int32, scale func(int32) int32) int32 {
	if scale == nil {
		scale = func(v int32) int32 { return v }
	}
	maxH := max(scale(112), scale(maxGridLogical))
	return min(max(contentH, scale(112)), maxH)
}

func computeEmojiPickerChrome(mode string, widthLogical, viewportH int32, hasPreview, hasQuery bool, scale func(int32) int32) emojiChrome {
	if scale == nil {
		scale = func(v int32) int32 { return v }
	}
	w := scale(widthLogical)
	pad, gap := scale(10), scale(8) // VStack(spacing: 8), .padding(10) (lines 136, 214)
	c := emojiChrome{}
	c.Search = emojiRect{pad, pad, w - pad, pad + scale(32)} // line 263 height 32
	c.SearchIcon = emojiRect{c.Search.L + scale(8), c.Search.T + scale(10), c.Search.L + scale(21), c.Search.T + scale(23)}
	editRight := c.Search.R - scale(8)
	if hasQuery {
		c.HasSearchClear = true
		c.SearchClear = emojiRect{c.Search.R - scale(28), c.Search.T + scale(4), c.Search.R - scale(4), c.Search.B - scale(4)} // 24x24 line 258
		editRight = c.SearchClear.L - scale(2)
	}
	c.SearchEdit = emojiRect{c.Search.L + scale(27), c.Search.T + scale(5), max(c.Search.L+scale(28), editRight), c.Search.B - scale(5)}

	y := c.Search.B + gap
	c.HasQuick = emojiQuickBarVisible(mode)
	if c.HasQuick {
		// quickRow height 32 + 6 vertical padding (lines 227, 237).
		c.Quick = emojiRect{pad, y, w - pad, y + scale(38)}
		c.QuickInner = emojiRect{c.Quick.L + scale(3), c.Quick.T + scale(3), c.Quick.R - scale(3), c.Quick.B - scale(3)}
		y = c.Quick.B + gap
	}
	c.Viewport = emojiRect{pad, y, w - pad, y + max(viewportH, scale(1))}
	y = c.Viewport.B + gap
	c.Divider = emojiRect{pad, y, w - pad, y + max(int32(1), scale(1))}
	y = c.Divider.B + gap
	c.CategoryBar = emojiRect{pad, y, w - pad, y + scale(26)} // minHeight 24 + top padding 2 (lines 306, 309)
	y = c.CategoryBar.B
	c.HasPreview = hasPreview
	if hasPreview {
		y += gap
		c.Preview = emojiRect{pad, y, w - pad, y + scale(28)} // line 208 height 28
		y = c.Preview.B
	}
	c.WindowW = w
	c.WindowH = y + pad
	return c
}

func emojiCategoryTabRects(bar emojiRect, tabs int, gap int32) []emojiRect {
	if tabs <= 0 || bar.R <= bar.L || bar.B <= bar.T {
		return nil
	}
	avail := bar.R - bar.L - int32(tabs-1)*gap
	if avail < int32(tabs) {
		gap = 0
		avail = bar.R - bar.L
	}
	slotW := max(int32(1), avail/int32(tabs))
	out := make([]emojiRect, 0, tabs)
	for i := 0; i < tabs; i++ {
		l := bar.L + int32(i)*(slotW+gap)
		r := l + slotW
		if i == tabs-1 || r > bar.R {
			r = bar.R
		}
		out = append(out, emojiRect{l, bar.T, r, bar.B})
	}
	return out
}

func emojiCategoryTabAt(x, y int32, rects []emojiRect) int {
	for i, r := range rects {
		if emojiRectContains(x, y, r) {
			return i
		}
	}
	return -1
}

func emojiQuickButtonRects(quickBar emojiRect, count int, pad, gap int32) []emojiRect {
	if count <= 0 {
		return nil
	}
	innerL, innerR := quickBar.L+pad, quickBar.R-pad
	innerT, innerB := quickBar.T+pad, quickBar.B-pad
	if innerR <= innerL || innerB <= innerT {
		return nil
	}
	avail := innerR - innerL - int32(count-1)*gap
	if avail < int32(count) {
		gap = 0
		avail = innerR - innerL
	}
	slotW := max(int32(1), avail/int32(count))
	out := make([]emojiRect, 0, count)
	for i := 0; i < count; i++ {
		l := innerL + int32(i)*(slotW+gap)
		r := l + slotW
		if i == count-1 || r > innerR {
			r = innerR
		}
		out = append(out, emojiRect{l, innerT, r, innerB})
	}
	return out
}

func emojiQuickButtonAt(x, y int32, rects []emojiRect) int {
	for i, r := range rects {
		if emojiRectContains(x, y, r) {
			return i
		}
	}
	return -1
}

func emojiScrollbarThumb(viewport emojiRect, totalH, scrollY int32, scale func(int32) int32) (emojiRect, bool) {
	if scale == nil {
		scale = func(v int32) int32 { return v }
	}
	vpH := viewport.B - viewport.T
	if totalH <= vpH || vpH <= 0 {
		return emojiRect{}, false
	}
	thumbH := min(vpH, max(scale(20), vpH*vpH/max(totalH, 1)))
	maxScroll := max(int32(1), totalH-vpH)
	clamped := min(max(scrollY, 0), maxScroll)
	track := vpH - thumbH
	t := viewport.T + track*clamped/maxScroll
	w := max(int32(2), scale(4))
	return emojiRect{viewport.R - w - scale(2), t, viewport.R - scale(2), t + thumbH}, true
}

// ---- Placement & scroll anchoring ----

func emojiPickerPreferAbove(triggerL, triggerT, triggerR, triggerB, winW, winH, workL, workT, workW, workH int32) bool {
	const margin, gap = int32(8), int32(6)
	belowBottom := triggerB + gap + winH
	aboveTop := triggerT - gap - winH
	return belowBottom > workT+workH-margin && aboveTop >= workT+margin
}

func emojiPickerAnchoredPlacement(triggerL, triggerT, triggerR, triggerB, winW, winH, workL, workT, workW, workH int32, preferAbove bool) (int32, int32) {
	const margin, gap = int32(8), int32(6)
	minX, minY := workL+margin, workT+margin
	maxX := max(minX, workL+workW-winW-margin)
	maxY := max(minY, workT+workH-winH-margin)
	x := min(max(triggerR-winW, minX), maxX)
	y := triggerB + gap
	if preferAbove {
		y = triggerT - winH - gap
	}
	return x, min(max(y, minY), maxY)
}

func emojiMaxScrollY(contentH, viewportH int32) int32 {
	return max(int32(0), contentH-viewportH)
}

func clampEmojiListScrollY(scrollY, contentH, viewportH int32) int32 {
	return min(max(scrollY, 0), emojiMaxScrollY(contentH, viewportH))
}

func ensureEmojiListSelectionVisible(layout emojiListLayout, selected int, viewportH, scrollY int32) int32 {
	if selected >= 0 && selected < len(layout.ItemRow) {
		row := layout.Rows[layout.ItemRow[selected]]
		if row.Top < scrollY {
			scrollY = row.Top - layout.InnerPad
		} else if row.Top+row.Height > scrollY+viewportH {
			scrollY = row.Top + row.Height - viewportH + layout.InnerPad
		}
	}
	return clampEmojiListScrollY(scrollY, layout.TotalH, viewportH)
}

func emojiScrollYForSection(layout emojiListLayout, sectionID string, viewportH int32) (int32, bool) {
	top, ok := layout.SectionTops[sectionID]
	if !ok {
		return 0, false
	}
	return clampEmojiListScrollY(max(int32(0), top-layout.InnerPad), layout.TotalH, viewportH), true
}

// ---- Keyboard, focus, IME, preview & reduce-motion animation ----

func emojiMoveIndexKey(current, count, cols, visibleRows, vk int) int {
	if count <= 0 {
		return -1
	}
	if cols < 1 {
		cols = 1
	}
	if visibleRows < 1 {
		visibleRows = 1
	}
	cur := clampInt(current, 0, count-1)
	switch vk {
	case emojiVKHome:
		return 0
	case emojiVKEnd:
		return count - 1
	case emojiVKPrior:
		return max(0, cur-cols*visibleRows)
	case emojiVKNext:
		return min(count-1, cur+cols*visibleRows)
	}
	return moveEmojiIndex(cur, count, cols, vk)
}

// emojiKeyAllowed blocks picker navigation/submit/dismiss keys during IME composition.
func emojiKeyAllowed(composing bool, vk int) bool {
	if !composing {
		return true
	}
	switch vk {
	case emojiVKReturn, emojiVKEsc, emojiVKLeft, emojiVKUp, emojiVKRight, emojiVKDown,
		emojiVKHome, emojiVKEnd, emojiVKPrior, emojiVKNext, emojiVKTab:
		return false
	}
	return true
}

// emojiPreviewIndex mirrors `hovered ?? flatItems.first` (line 201).
func emojiPreviewIndex(hover, selected, count int) int {
	if count <= 0 {
		return -1
	}
	if hover >= 0 && hover < count {
		return hover
	}
	if selected >= 0 && selected < count {
		return selected
	}
	return 0
}

func emojiTabScrollDurationMs(reduceMotion bool) int64 {
	if reduceMotion {
		return 0
	}
	return emojiScrollAnimMs
}

func emojiEaseOutCubic(t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	u := 1 - t
	return 1 - u*u*u
}

func emojiScrollAnimFrame(from, to int32, elapsedMs, durationMs int64, reduceMotion bool) (int32, bool) {
	if reduceMotion || durationMs <= 0 || from == to {
		return to, true
	}
	if elapsedMs <= 0 {
		return from, false
	}
	if elapsedMs >= durationMs {
		return to, true
	}
	k := emojiEaseOutCubic(float64(elapsedMs) / float64(durationMs))
	return from + int32(math.Round(float64(to-from)*k)), false
}

// ---- Cursor/selection insertion into UTF-16 draft (Win32 EDIT semantics) ----

func insertEmojiAtSelectionUTF16(draft string, selStart, selEnd int, emoji string) (string, int) {
	units := utf16.Encode([]rune(draft))
	n := len(units)
	start := clampInt(selStart, 0, n)
	end := clampInt(selEnd, 0, n)
	if end < start {
		end = start
	}
	ins := utf16.Encode([]rune(emoji))
	out := make([]uint16, 0, start+len(ins)+(n-end))
	out = append(out, units[:start]...)
	out = append(out, ins...)
	out = append(out, units[end:]...)
	return string(utf16.Decode(out)), start + len(ins)
}
