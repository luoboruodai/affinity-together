package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// Pure cross-platform model shared by emoji picker and panel (no Win32 types).

type emojiItem struct {
	Emoji string
	Name  string
}

type emojiCategory struct {
	ID    string
	Label string
	Icon  string
	Items []emojiItem
}

type emojiEntry struct {
	Emoji    string
	Name     string
	Category int
	CatLabel string
}

type emojiRect struct {
	L, T, R, B int32
}

const spectatorOnlyChatText = "仅聊天（文档不同）"
const hotboxCopyFolder = "Affinity Together Hotbox"

// Virtual-key codes duplicated as plain ints for pure cross-platform tests.
const (
	emojiVKLeft   = 0x25
	emojiVKUp     = 0x26
	emojiVKRight  = 0x27
	emojiVKDown   = 0x28
	emojiVKReturn = 0x0D
	emojiVKEsc    = 0x1B
)

func parseEmojiCatalog(data []byte) ([]emojiCategory, error) {
	var raw []struct {
		ID    string     `json:"id"`
		Label string     `json:"label"`
		Icon  string     `json:"icon"`
		Items [][]string `json:"items"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	cats := make([]emojiCategory, 0, len(raw))
	for _, r := range raw {
		if strings.TrimSpace(r.ID) == "" {
			continue
		}
		c := emojiCategory{ID: r.ID, Label: r.Label, Icon: r.Icon}
		for _, pair := range r.Items {
			if len(pair) == 0 || strings.TrimSpace(pair[0]) == "" {
				continue
			}
			name := ""
			if len(pair) > 1 {
				name = strings.TrimSpace(pair[1])
			}
			c.Items = append(c.Items, emojiItem{Emoji: pair[0], Name: name})
		}
		if len(c.Items) == 0 {
			continue
		}
		if c.Icon == "" {
			c.Icon = c.Items[0].Emoji
		}
		cats = append(cats, c)
	}
	if len(cats) == 0 {
		return nil, errors.New("emoji catalog has no usable categories")
	}
	return cats, nil
}

func fallbackEmojiCatalog(symbols []string) []emojiCategory {
	c := emojiCategory{ID: "common", Label: "常用", Icon: "😀"}
	for _, s := range symbols {
		if strings.TrimSpace(s) != "" {
			c.Items = append(c.Items, emojiItem{Emoji: s, Name: ""})
		}
	}
	if c.Icon == "" {
		c.Icon = "😀"
	}
	return []emojiCategory{c}
}

func emojiCatalogCandidates(exePath string) []string {
	raw := []string{
		"resources/core/emoji-catalog.json",
		"core/emoji-catalog.json",
	}
	if exePath != "" {
		dir := filepath.Dir(exePath)
		raw = append(raw,
			filepath.Join(dir, "resources", "core", "emoji-catalog.json"),
			filepath.Join(dir, "core", "emoji-catalog.json"),
		)
	}
	raw = append(raw, filepath.Join("..", "core", "emoji-catalog.json"))
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func loadEmojiCatalog() ([]emojiCategory, string, error) {
	exe, _ := os.Executable()
	var lastErr error
	for _, path := range emojiCatalogCandidates(exe) {
		data, err := os.ReadFile(path)
		if err != nil {
			lastErr = err
			continue
		}
		cats, err := parseEmojiCatalog(data)
		if err != nil {
			lastErr = err
			continue
		}
		return cats, path, nil
	}
	if lastErr == nil {
		lastErr = errors.New("emoji catalog not found")
	}
	return nil, "", lastErr
}

// emojiCategoryZh mirrors EmojiCatalog.zhLabels in EmojiPicker.swift:21-25.
func emojiCategoryZh(id string) string {
	switch id {
	case "smileys":
		return "笑脸"
	case "people":
		return "人物手势"
	case "nature":
		return "动物自然"
	case "food":
		return "美食饮品"
	case "activity":
		return "活动运动"
	case "travel":
		return "旅行交通"
	case "objects":
		return "物品生活"
	case "symbols":
		return "符号爱心"
	case "recent":
		return "最近使用"
	case "results":
		return "搜索结果"
	}
	return ""
}

// emojiCategorySearchAliases keeps colloquial category words searchable even
// when the visible section header uses Mac's full zh label (e.g. 笑脸 / 表情).
func emojiCategorySearchAliases(id string) string {
	switch id {
	case "smileys":
		return "表情 笑脸 情绪"
	case "people":
		return "人物 手势 身体"
	case "nature":
		return "自然 动物 植物"
	case "food":
		return "美食 食物 饮品 水果"
	case "activity":
		return "活动 运动 游戏"
	case "travel":
		return "旅行 交通 出行 地点"
	case "objects":
		return "物品 生活 日常"
	case "symbols":
		return "符号 爱心 标志"
	}
	return ""
}

func emojiCategoryShortLabel(c emojiCategory) string {
	if zh := emojiCategoryZh(c.ID); zh != "" {
		return zh
	}
	if c.Label != "" {
		return c.Label
	}
	return c.ID
}

var emojiChineseKeywords = map[string]string{
	"笑":  "smile grin happy laugh joy",
	"开心": "happy smile grin joy laugh",
	"快乐": "happy joy smile",
	"大笑": "laugh grinning joy laughing",
	"哭":  "cry tear sob sad",
	"伤心": "sad cry broken",
	"生气": "angry rage mad pouting",
	"怒":  "angry rage pouting",
	"爱":  "love heart",
	"心":  "heart",
	"喜欢": "love heart",
	"赞":  "thumbs up clap",
	"棒":  "thumbs up clap",
	"鼓掌": "clap",
	"拍手": "clap",
	"谢谢": "folded hands pray",
	"感谢": "folded hands bow",
	"拜托": "folded hands please",
	"抱":  "hug",
	"想":  "thinking",
	"思考": "thinking",
	"困":  "sleeping sleepy",
	"睡":  "sleeping",
	"看":  "eyes",
	"眼":  "eyes",
	"星":  "star sparkling",
	"花":  "flower rose blossom",
	"猫":  "cat",
	"狗":  "dog",
	"火":  "fire",
	"庆祝": "party tada",
	"派对": "party",
	"礼物": "gift",
	"咖啡": "coffee hot beverage",
	"茶":  "tea teacup",
	"飞机": "airplane",
	"车":  "car automobile",
	"好":  "ok hand thumbs up check",
	"OK": "ok hand",
	"对":  "check mark",
	// Remaining EmojiPicker.swift:27-39 zhKeywords not already covered above.
	"心形": "heart",
	"爱心": "heart love",
	"哭泣": "cry sob tears",
	"兔子": "rabbit bunny",
	"兔":  "rabbit bunny",
	"熊":  "bear",
	"草":  "plant herb leaf",
	"水":  "water drop",
	"雨":  "rain umbrella cloud",
	"雪":  "snow snowman",
	"吃":  "apple burger food pizza cake",
	"喝":  "coffee tea beer drink",
	"耶":  "victory hand",
	"握":  "handshake",
	"亲":  "kiss",
	"家":  "house home",
	"太阳": "sun",
	"月亮": "moon",
	"生日": "birthday cake gift",
	"礼":  "gift present",
	"叉":  "cross x mark",
	"惊":  "scream astonished wow",
	"累":  "tired weary sleepy",
}

// emojiZhKeywordTerms expands all Chinese keyword keys contained in q (Mac
// EmojiPicker.swift:70 substring rule), with deterministic longest-first order.
func emojiZhKeywordTerms(q string) []string {
	keys := make([]string, 0, len(emojiChineseKeywords))
	for k := range emojiChineseKeywords {
		if k != "" && strings.Contains(q, k) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len([]rune(keys[i])) != len([]rune(keys[j])) {
			return len([]rune(keys[i])) > len([]rune(keys[j]))
		}
		return keys[i] < keys[j]
	})
	seen := map[string]bool{}
	terms := []string{}
	for _, k := range keys {
		for _, t := range strings.Fields(emojiChineseKeywords[k]) {
			if t != "" && !seen[t] {
				seen[t] = true
				terms = append(terms, t)
			}
		}
	}
	return terms
}

func normalizeEmojiQuery(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func compactEmojiName(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_':
			return -1
		}
		return r
	}, strings.ToLower(s))
}

func emojiEntryRank(e emojiEntry, q, compactQ string, extraTerms []string) int {
	name := normalizeEmojiQuery(e.Name)
	compactName := compactEmojiName(e.Name)
	switch {
	case q != "" && (name == q || compactName == compactQ || e.Emoji == q):
		return 0
	case strings.HasPrefix(name, q+" ") || strings.HasPrefix(compactName, compactQ):
		return 1
	case q != "" && strings.Contains(name, q):
		return 2
	}
	for _, t := range extraTerms {
		if strings.Contains(name, t) || strings.Contains(e.CatLabel, t) {
			return 3
		}
	}
	return -1
}

// filterEmoji returns items of the selected category when query is empty;
// when query is non-empty it searches across all categories with ranked matches.
func filterEmoji(cats []emojiCategory, catIndex int, query string) []emojiEntry {
	q := normalizeEmojiQuery(query)
	if q == "" {
		if catIndex >= 0 && catIndex < len(cats) {
			out := make([]emojiEntry, 0, len(cats[catIndex].Items))
			label := emojiCategoryShortLabel(cats[catIndex])
			for _, it := range cats[catIndex].Items {
				out = append(out, emojiEntry{Emoji: it.Emoji, Name: it.Name, Category: catIndex, CatLabel: label})
			}
			return out
		}
		out := []emojiEntry{}
		for ci, c := range cats {
			label := emojiCategoryShortLabel(c)
			for _, it := range c.Items {
				out = append(out, emojiEntry{Emoji: it.Emoji, Name: it.Name, Category: ci, CatLabel: label})
			}
		}
		return out
	}
	compactQ := compactEmojiName(q)
	terms := emojiZhKeywordTerms(q)
	if upper, ok := emojiChineseKeywords[strings.ToUpper(query)]; ok {
		terms = append(terms, strings.Fields(upper)...)
	}
	terms = append(terms, compactQ)
	type scored struct {
		entry emojiEntry
		rank  int
		order int
	}
	matches := []scored{}
	seenEmoji := map[string]bool{} // Mac EmojiCatalog.search dedupes by emoji (line 71).
	order := 0
	for ci, c := range cats {
		label := emojiCategoryShortLabel(c)
		catText := strings.ToLower(c.Label + " " + c.ID + " " + label + " " + emojiCategorySearchAliases(c.ID))
		for _, it := range c.Items {
			if seenEmoji[it.Emoji] {
				continue
			}
			e := emojiEntry{Emoji: it.Emoji, Name: it.Name, Category: ci, CatLabel: label}
			rank := emojiEntryRank(e, q, compactQ, terms)
			if rank < 0 && q != "" && (strings.Contains(e.Emoji, q) || strings.Contains(catText, q)) {
				rank = 4
			}
			if rank >= 0 {
				matches = append(matches, scored{e, rank, order})
				seenEmoji[it.Emoji] = true
			}
			order++
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		return matches[i].order < matches[j].order
	})
	out := make([]emojiEntry, len(matches))
	for i, m := range matches {
		out[i] = m.entry
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// moveEmojiIndex handles VK_LEFT/UP/RIGHT/DOWN movement with grid clamping.
func moveEmojiIndex(current, count, cols, vk int) int {
	if count <= 0 {
		return -1
	}
	if cols < 1 {
		cols = 1
	}
	cur := clampInt(current, 0, count-1)
	switch vk {
	case emojiVKLeft:
		return max(0, cur-1)
	case emojiVKRight:
		return min(count-1, cur+1)
	case emojiVKUp:
		return max(0, cur-cols)
	case emojiVKDown:
		return min(count-1, cur+cols)
	}
	return cur
}

// clampEmojiScroll keeps [scroll, scroll+visibleRows) covering selected.
func clampEmojiScroll(scroll, selected, visibleRows, cols, count int) int {
	if count <= 0 || visibleRows < 1 || cols < 1 {
		return 0
	}
	totalRows := (count + cols - 1) / cols
	maxScroll := max(0, totalRows-visibleRows)
	s := clampInt(scroll, 0, maxScroll)
	if selected >= 0 && selected < count {
		selRow := selected / cols
		if selRow < s {
			s = selRow
		} else if selRow >= s+visibleRows {
			s = selRow - visibleRows + 1
		}
	}
	return clampInt(s, 0, maxScroll)
}

// emojiCellAt maps a click point in the grid viewport to an item index (-1 on miss).
func emojiCellAt(x, y int32, grid emojiRect, cols int, cellW, cellH int32, startIndex, totalCount int) int {
	if cols < 1 || cellW <= 0 || cellH <= 0 || x < grid.L || x >= grid.R || y < grid.T || y >= grid.B {
		return -1
	}
	col := int((x - grid.L) / cellW)
	row := int((y - grid.T) / cellH)
	if col >= cols {
		return -1
	}
	idx := startIndex + row*cols + col
	if idx < 0 || idx >= totalCount {
		return -1
	}
	return idx
}

// emojiTabAt maps a click x to one of the bottom category buttons (-1 on miss).
func emojiTabAt(x, y int32, bar emojiRect, tabs int) int {
	if tabs <= 0 || x < bar.L || x >= bar.R || y < bar.T || y >= bar.B {
		return -1
	}
	w := (bar.R - bar.L) / int32(tabs)
	if w <= 0 {
		return -1
	}
	i := int((x - bar.L) / w)
	if i >= tabs {
		return tabs - 1
	}
	return i
}

// emojiPickerPlacement places the popup near the trigger inside the work area rect.
// workW/workH are true widths (R-L) and heights (B-T); workL/workT may be negative
// on multi-monitor setups where a secondary display sits left of the primary.
func emojiPickerPlacement(triggerL, triggerT, triggerR, triggerB, winW, winH, workL, workT, workW, workH int32) (int32, int32) {
	margin := int32(8)
	minX := workL + margin
	minY := workT + margin
	maxX := max(minX, workL+workW-winW-margin)
	maxY := max(minY, workT+workH-winH-margin)
	x := triggerR - winW
	y := triggerB + 6
	if y+winH > workT+workH-margin && triggerT-winH-6 >= minY {
		y = triggerT - winH - 6
	}
	if x < minX {
		x = minX
	}
	if x > maxX {
		x = maxX
	}
	if y < minY {
		y = minY
	}
	if y > maxY {
		y = maxY
	}
	return x, y
}

// shouldReopenAfterDeactivate returns false only when a trigger-button click lands
// within 300ms of a WA_INACTIVE dismissal (that click caused the deactivation, so the
// already-closed picker must stay closed instead of reopening).
func shouldReopenAfterDeactivate(lastCloseTick, nowTick int64, fromTrigger bool) bool {
	if lastCloseTick <= 0 || !fromTrigger {
		return true
	}
	dt := nowTick - lastCloseTick
	return dt < 0 || dt >= 300
}

// shouldDialogFilterMessage restricts IsDialogMessageW to the main panel root only.
func shouldDialogFilterMessage(msgRoot, panelHwnd uintptr) bool {
	return panelHwnd != 0 && msgRoot == panelHwnd
}

func emojiQuickBarVisible(mode string) bool {
	return normalizeEmojiPickerMode(mode) == "react"
}

func emojiModeBannerText(mode string) string {
	if emojiQuickBarVisible(mode) {
		return ""
	}
	return "插入到输入框 · 点击表情或按 Enter"
}

func emojiSearchHint(mode string) string {
	// Exact TextField placeholders from EmojiPicker.swift:247.
	if emojiQuickBarVisible(mode) {
		return "回应这条消息：搜索表情…"
	}
	return "插入到输入框：搜索表情…"
}

// emojiPickerPreviewHint returns the Chinese action label for a valid selected item.
// With no results (or out-of-range selection) the preview block is completely hidden.
func emojiPickerPreviewHint(mode string, items []emojiEntry, selected int) (string, bool) {
	if len(items) == 0 || selected < 0 || selected >= len(items) {
		return "", false
	}
	if normalizeEmojiPickerMode(mode) == "react" {
		return "回应此表情", true
	}
	return "插入此表情", true
}

func emojiQuickAtMode(mode string, x, y int32, bar emojiRect, count int) int {
	if !emojiQuickBarVisible(mode) {
		return -1
	}
	return emojiQuickAt(x, y, bar, count)
}

// ---- Panel status & version pure model ----

func spectatorStatusText(spectator bool) string {
	if spectator {
		return spectatorOnlyChatText
	}
	return ""
}

func mapText(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return s
}

func peerAffinityVersionText(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		if ver := strings.TrimSpace(mapText(t, "version")); ver != "" {
			return ver
		}
		return strings.TrimSpace(mapText(t, "build"))
	}
	return ""
}

func localVersionFromPeers(peers []map[string]any, selfID string) string {
	if selfID == "" {
		return ""
	}
	for _, p := range peers {
		if mapText(p, "id") == selfID {
			return peerAffinityVersionText(p["affinityVersion"])
		}
	}
	return ""
}

// versionMismatchWarning summarizes distinct Affinity versions when members disagree.
// Returns "" when versions match, are all absent, or only one distinct version exists.
func versionMismatchWarning(localVersion string, peers []map[string]any, selfID string) string {
	if localVersion == "" {
		localVersion = localVersionFromPeers(peers, selfID)
	}
	versions := []string{}
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			versions = append(versions, v)
		}
	}
	if localVersion != "" {
		add(localVersion)
	}
	for _, p := range peers {
		add(peerAffinityVersionText(p["affinityVersion"]))
	}
	if len(versions) < 2 {
		return ""
	}
	return "Affinity 版本不同：" + strings.Join(versions, " / ")
}

// ---- Hotbox copy-folder isolation marker (pure part) ----

func hotboxMarkerPath(exePath string) string {
	return filepath.Join(filepath.Dir(exePath), "resources", "hotbox-v6")
}

// detectHotboxCopyFolder returns hotboxCopyFolder only when the marker file exists.
func detectHotboxCopyFolder(exePath string, stat func(string) (os.FileInfo, error)) string {
	if exePath == "" || stat == nil {
		return ""
	}
	if _, err := stat(hotboxMarkerPath(exePath)); err == nil {
		return hotboxCopyFolder
	}
	return ""
}

// Chat and comment pure layout/color model.

type tasteRect struct{ L, T, R, B int32 }

func colorRef(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

func blendColorRef(a, b uint32, t float64) uint32 {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	mix := func(shift uint) uint32 {
		av, bv := float64(a>>shift&255), float64(b>>shift&255)
		return uint32(math.Round(av + (bv-av)*t))
	}
	return colorRef(mix(0), mix(8), mix(16))
}

func sRGBLum(c uint32) float64 {
	f := func(v uint32) float64 {
		x := float64(v&255) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c) + 0.7152*f(c>>8) + 0.0722*f(c>>16)
}

func contrastRatio(a, b uint32) float64 {
	la, lb := sRGBLum(a), sRGBLum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// colorFromSRGB converts an sRGB 0xRRGGBB literal to Win32 COLORREF 0x00BBGGRR
// so nobody hand-writes BGR hex bytes.
func colorFromSRGB(srgb uint32) uint32 {
	return (srgb&0xFF)<<16 | srgb&0xFF00 | srgb>>16&0xFF
}

// Unified warm-cream + sage design tokens from CONTRACT.md.
var (
	cCanvas     = colorFromSRGB(0xF5F2E9)
	cSurface    = colorFromSRGB(0xFCFBF7)
	cRaised     = colorFromSRGB(0xECE9DF)
	cTint       = colorFromSRGB(0xE4E1D5)
	cHairline   = colorFromSRGB(0xD8D6CA)
	cInk        = colorFromSRGB(0x1D332A)
	cSecondary  = colorFromSRGB(0x4B5C53)
	cMuted      = colorFromSRGB(0x5C6C63)
	cAccentFill = colorFromSRGB(0xCDE098)
	cAccentText = colorFromSRGB(0x3B5A24)
	cCoralFill  = colorFromSRGB(0xE8855A)
	cCoralSoft  = colorFromSRGB(0xF7E2D6)
	cCoralInk   = colorFromSRGB(0xA63A15)
	cMineChip   = colorFromSRGB(0xF1F5EA)
	cOnline     = colorFromSRGB(0x3E8E62)
)

// Low-saturation warm avatar halo rings (mint, cream yellow, warm apricot, peach; no purple).
var pastelAvatarRings = []uint32{
	colorFromSRGB(0xDDF2E1),
	colorFromSRGB(0xF4ECC8),
	colorFromSRGB(0xF4E3CE),
	colorFromSRGB(0xF6E0D4),
}

func pastelRingFor(name string) uint32 {
	if len(pastelAvatarRings) == 0 {
		return cRaised
	}
	h := uint32(0)
	for _, r := range []byte(name) {
		h = h*31 + uint32(r)
	}
	return pastelAvatarRings[int(h)%len(pastelAvatarRings)]
}

// sageBubbleFill is accentFill #CDE098 (ink on it is 9.44:1).
func sageBubbleFill() uint32 { return cAccentFill }

// Peer bubble: 8% member-color warm wash over surface (or plain surface when color=0).
func peerBubbleFill(memberColor uint32) uint32 {
	if memberColor == 0 {
		return cSurface
	}
	return blendColorRef(cSurface, memberColor, 0.08)
}

// mentionAccentOn returns accentText #3B5A24 keeping >=4.5:1 on the bubble fill.
func mentionAccentOn(fill uint32) uint32 {
	if contrastRatio(cAccentText, fill) >= 4.5 {
		return cAccentText
	}
	return cInk
}

func mapBool(m map[string]any, k string) bool {
	v, _ := m[k].(bool)
	return v
}

// sameAuthorGroup reports consecutive chat/reply entries by the same non-empty author.
func sameAuthorGroup(prev, cur map[string]any) bool {
	if prev == nil || cur == nil {
		return false
	}
	a := mapText(prev, "authorId")
	if a == "" || a != mapText(cur, "authorId") {
		return false
	}
	k := mapText(cur, "kind")
	return k != "" && k != "event" && k == mapText(prev, "kind")
}

func chatRowGapLogical(sameGroup bool) int32 {
	if sameGroup {
		return 4
	}
	return 12
}

type textSpan struct{ Start, End int } // byte offsets in original string
type richToken struct {
	Text    string
	Mention bool
}

func isMentionDelim(r rune) bool {
	if unicode.IsSpace(r) || r == '@' {
		return true
	}
	return strings.ContainsRune(",，。.!！?？:：;；、()（）[]【】{}<>《》\"'`|/\\", r)
}

// mentionHighlightRanges finds @成员 (known names preferred, generic @token fallback).
// Read-only over text: offsets index the original UTF-8 string without mutation.
func mentionHighlightRanges(text string, names []string) []textSpan {
	runes := []rune(text)
	bytePos := make([]int, 0, len(runes)+1)
	for byteIdx := range text {
		bytePos = append(bytePos, byteIdx)
	}
	bytePos = append(bytePos, len(text))

	cleanNames := []string{}
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" && !seen[strings.ToLower(n)] {
			seen[strings.ToLower(n)] = true
			cleanNames = append(cleanNames, n)
		}
	}
	sort.SliceStable(cleanNames, func(i, j int) bool {
		return len([]rune(cleanNames[i])) > len([]rune(cleanNames[j]))
	})

	spans := []textSpan{}
	for i := 0; i < len(runes); i++ {
		if runes[i] != '@' || i > 0 && isASCIIWordRune(runes[i-1]) {
			continue
		}
		matchedEnd := -1
		for _, name := range cleanNames {
			nr := []rune(name)
			if i+1+len(nr) > len(runes) {
				continue
			}
			if !strings.EqualFold(string(runes[i+1:i+1+len(nr)]), name) {
				continue
			}
			end := i + 1 + len(nr)
			if end < len(runes) && isASCIIAlnum(runes[end]) {
				continue
			}
			matchedEnd = end
			break
		}
		if matchedEnd < 0 {
			j := i + 1
			for j < len(runes) && !isMentionDelim(runes[j]) {
				j++
			}
			if j == i+1 {
				continue
			}
			matchedEnd = j
		}
		spans = append(spans, textSpan{bytePos[i], bytePos[matchedEnd]})
		i = matchedEnd - 1
	}
	return spans
}

func isASCIIAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

func isASCIIWordRune(r rune) bool {
	return isASCIIAlnum(r) || r == '_' || r == '-'
}

// splitWrapTokens splits plain text into wrap-friendly pieces preserving exact bytes.
func splitWrapTokens(s string) []string {
	out := []string{}
	runes := []rune(s)
	bytePos := make([]int, 0, len(runes)+1)
	for b := range s {
		bytePos = append(bytePos, b)
	}
	bytePos = append(bytePos, len(s))
	for i := 0; i < len(runes); {
		if isASCIIWordRune(runes[i]) {
			j := i + 1
			for j < len(runes) && isASCIIWordRune(runes[j]) {
				j++
			}
			for j < len(runes) && unicode.IsSpace(runes[j]) {
				j++
			}
			out = append(out, s[bytePos[i]:bytePos[j]])
			i = j
			continue
		}
		j := i + 1
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		out = append(out, s[bytePos[i]:bytePos[j]])
		i = j
	}
	return out
}

// tokenizeMentions partitions [0,len(text)) so concatenating Token.Text == text.
func tokenizeMentions(text string, spans []textSpan) []richToken {
	out := []richToken{}
	pos := 0
	for _, sp := range spans {
		if sp.Start < pos || sp.End > len(text) || sp.Start >= sp.End {
			continue
		}
		for _, piece := range splitWrapTokens(text[pos:sp.Start]) {
			out = append(out, richToken{Text: piece})
		}
		out = append(out, richToken{Text: text[sp.Start:sp.End], Mention: true})
		pos = sp.End
	}
	for _, piece := range splitWrapTokens(text[pos:]) {
		out = append(out, richToken{Text: piece})
	}
	return out
}

// layoutRichLines greedily packs tokens into lines of width <= maxWidth where possible.
func layoutRichLines(tokens []richToken, maxWidth int32, measure func(string) int32) [][]richToken {
	if maxWidth < 1 {
		maxWidth = 1
	}
	lines := [][]richToken{}
	cur := []richToken{}
	var curW int32
	for _, t := range tokens {
		w := measure(t.Text)
		if len(cur) > 0 && curW+w > maxWidth {
			lines = append(lines, cur)
			cur = []richToken{}
			curW = 0
		}
		cur = append(cur, t)
		curW += w
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	return lines
}

// chipRowsHeightPx converts a chip row count into exact pixel block height (0 for 0 rows).
func chipRowsHeightPx(rows, chipH, rowGap int32) int32 {
	if rows <= 0 {
		return 0
	}
	return rows*chipH + (rows-1)*rowGap
}

// chipBlockBottom returns chipsTop unchanged when there are no rows (zero-height slot).
func chipBlockBottom(chipsTop, rows, chipH, rowGap int32) int32 {
	if rows <= 0 {
		return chipsTop
	}
	return chipsTop + chipRowsHeightPx(rows, chipH, rowGap)
}

// chipLayoutPositions places chip widths into greedy rows. Returns relative x and
// zero-based row index per chip so drawing, hit-testing and row counting share one math.
func chipLayoutPositions(widths []int32, maxWidth, gap int32) (xs, rows []int32) {
	xs = make([]int32, len(widths))
	rows = make([]int32, len(widths))
	if maxWidth < 1 {
		maxWidth = 1
	}
	curX, row := int32(0), int32(0)
	started := false
	for i, cw := range widths {
		if cw < 1 {
			cw = 1
		}
		need := cw
		if started {
			need += gap
		}
		if started && curX+need > maxWidth {
			curX = 0
			row++
		} else if started {
			curX += gap
		}
		xs[i], rows[i] = curX, row
		curX += cw
		started = true
	}
	return xs, rows
}

// wrapChipRows computes how many rows chip widths occupy (shared by draw & measure).
func wrapChipRows(widths []int32, maxWidth, gap int32) int32 {
	if len(widths) == 0 || maxWidth <= 0 {
		return 0
	}
	_, rows := chipLayoutPositions(widths, maxWidth, gap)
	return rows[len(rows)-1] + 1
}

func chatChipAvailWidth(left, right int32) int32 {
	return max(0, right-left)
}

// ---- Inline reply binding & composer geometry ----

func composerPlaceholder(tab string, thread, replyTarget int, replyAuthor string) string {
	if thread > 0 {
		return "写回复…"
	}
	if replyTarget > 0 {
		if replyAuthor != "" {
			return "回复 " + replyAuthor + "…"
		}
		return fmt.Sprintf("回复 #%d…", replyTarget)
	}
	if tab == "comments" {
		return "写评论…"
	}
	return "向房间发言…"
}

func replyBoundChipText(target int, author string) string {
	if author != "" {
		return fmt.Sprintf("回复 #%d · %s", target, author)
	}
	return fmt.Sprintf("回复 #%d", target)
}

// inlineReplyBinding returns the target root id and whether navigation is allowed.
// Always jump=false: inline reply binds the bottom composer without opening a subpage.
func inlineReplyBinding(tab string, thread, rootID int) (int, bool) {
	if tab != "comments" || thread != 0 || rootID <= 0 {
		return 0, false
	}
	return rootID, false
}

// peerActivityText summarizes peers with real actionActive=true (excludes stale action strings).
func peerActivityText(peers []map[string]any, selfID string) string {
	names := []string{}
	seen := map[string]bool{}
	for _, p := range peers {
		if !mapBool(p, "actionActive") {
			continue
		}
		if mapBool(p, "spectator") || mapBool(p, "relaxed") {
			continue
		}
		id := mapText(p, "id")
		if id == "" || id == selfID {
			continue
		}
		name := strings.TrimSpace(mapText(p, "name"))
		if name == "" {
			name = "协作者"
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		names = append(names, name)
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0] + " 正在操作…"
	case 2:
		return names[0] + "、" + names[1] + " 正在操作…"
	default:
		return fmt.Sprintf("%s 等 %d 人正在操作…", names[0], len(names))
	}
}

type composerBoxes struct {
	Reaction, Capsule, Edit, Send tasteRect
}

func computeComposerBoxes(w, top, barH, gap, leftW, sendW, editH, padX int32) composerBoxes {
	// Compress side buttons only when extreme narrowness would starve the capsule.
	budget := w - 2*gap
	if budget < 0 {
		budget = 0
	}
	sideTotal := leftW + sendW + 2*gap
	minCap := editH + 2*padX
	if sideTotal+minCap > budget && sideTotal > 0 {
		availSide := budget - minCap
		if availSide < 0 {
			availSide = 0
		}
		leftW = leftW * availSide / sideTotal
		sendW = availSide - leftW
		if sendW < 0 {
			sendW = 0
		}
	}
	r := tasteRect{gap, top, gap + leftW, top + barH}
	s := tasteRect{w - gap - sendW, top, w - gap, top + barH}
	if s.L < r.R {
		s.L = r.R
	}
	cl, cr := r.R+gap, s.L-gap
	if cr < cl {
		cr = cl
	}
	caps := tasteRect{cl, top, cr, top + barH}
	eTop := top + (barH-editH)/2
	if eTop < top {
		eTop = top
	}
	eL, eR := cl+padX, cr-padX
	e := tasteRect{min(max(eL, cl), cr), eTop, min(max(eR, eL), cr), eTop + editH}
	if e.R < e.L {
		e.R = e.L
	}
	return composerBoxes{r, caps, e, s}
}

type bottomStackRects struct {
	ListBottom         int32
	Activity, Status   tasteRect
	ReplyStrip, Cancel tasteRect
	ReplyText          tasteRect
	BarTop             int32
	Composer           composerBoxes
}

func computeBottomStack(w, h int32, tab string, thread, replyTarget int, hasActivity bool, scale func(int32) int32) bottomStackRects {
	if tab == "activity" {
		lb := h - scale(38)
		st := tasteRect{scale(12), lb + scale(7), w - scale(12), lb + scale(31)}
		return bottomStackRects{ListBottom: lb, Status: st}
	}
	barTop := h - scale(48)
	y := barTop - scale(6)
	var replyStrip, replyText, replyCancel tasteRect
	if tab == "comments" && thread == 0 && replyTarget > 0 {
		replyStrip = tasteRect{scale(16), y - scale(24), w - scale(16), y}
		cancelL := replyStrip.R - scale(6) - scale(44)
		replyCancel = tasteRect{cancelL, replyStrip.T + scale(3), replyStrip.R - scale(6), replyStrip.B - scale(3)}
		replyText = tasteRect{replyStrip.L + scale(10), replyStrip.T, cancelL - scale(6), replyStrip.B}
		if replyText.R < replyText.L {
			replyText.R = replyText.L
		}
		y = replyStrip.T - scale(4)
	}
	status := tasteRect{scale(12), y - scale(24), w - scale(12), y}
	y = status.T - scale(4)
	var activity tasteRect
	if hasActivity {
		activity = tasteRect{scale(16), y - scale(20), w - scale(16), y}
		y = activity.T - scale(2)
	}
	boxes := computeComposerBoxes(w, barTop, scale(36), scale(12), scale(36), scale(36), scale(22), scale(12))
	return bottomStackRects{
		ListBottom: y, Activity: activity, Status: status,
		ReplyStrip: replyStrip, ReplyText: replyText, Cancel: replyCancel,
		BarTop: barTop, Composer: boxes,
	}
}

func computeComposerTop(winH int32, tab string, thread, replyTarget int, hasActivity bool, scale func(int32) int32) int32 {
	return computeBottomStack(400, winH, tab, thread, replyTarget, hasActivity, scale).ListBottom
}

// commentRootFrames shares exact vertical slots between measurement and painting.
type commentRootFrames struct {
	Header, Body, Chips, ReplyHit, ReplyAvatar, ReplyText, ReactBtn tasteRect
	Height                                                          int32
}

func computeCommentRootFrames(rowL, rowT, rowW, bodyH, chipRows int32, scale func(int32) int32) commentRootFrames {
	contentL := rowL + scale(50)
	contentR := rowL + rowW - scale(16)
	header := tasteRect{contentL, rowT + scale(9), contentR, rowT + scale(27)}
	bodyTop := rowT + scale(31)
	bh := max(scale(18), bodyH)
	body := tasteRect{contentL, bodyTop, contentR, bodyTop + bh}
	cursor := body.B
	chips := tasteRect{contentL, cursor, contentR, cursor}
	if chipRows > 0 {
		chipsTop := cursor + scale(6)
		chipsBottom := chipBlockBottom(chipsTop, chipRows, scale(22), scale(4))
		chips = tasteRect{contentL, chipsTop, contentR, chipsBottom}
		cursor = chipsBottom
	}
	replyTop := cursor + scale(6)
	replyH := scale(24)
	replyHit := tasteRect{rowL, replyTop, rowL + rowW, replyTop + replyH}
	av := tasteRect{contentL, replyTop + scale(5), contentL + scale(14), replyTop + scale(5) + scale(14)}
	// Always-visible reaction entry on the right of the inline reply strip.
	reactBtn := tasteRect{replyHit.R - scale(46), replyTop + scale(2), replyHit.R - scale(16), replyTop + replyH - scale(2)}
	rt := tasteRect{av.R + scale(6), replyTop, reactBtn.L - scale(8), replyTop + replyH}
	if rt.R < rt.L {
		rt.R = rt.L
	}
	return commentRootFrames{
		Header: header, Body: body, Chips: chips, ReplyHit: replyHit,
		ReplyAvatar: av, ReplyText: rt, ReactBtn: reactBtn,
		Height: replyHit.B - rowT + scale(2),
	}
}

func pointInTasteRect(x, y int32, r tasteRect) bool {
	return x >= r.L && x < r.R && y >= r.T && y < r.B
}

func normalizeEmojiPickerMode(mode string) string {
	if mode == "react" {
		return "react"
	}
	return "insert"
}

type emojiPickRoute struct {
	Action string
	Emoji  string
	Target int
}

func routeEmojiPick(mode, emoji string, targetID int) emojiPickRoute {
	if strings.TrimSpace(emoji) == "" {
		return emojiPickRoute{}
	}
	if normalizeEmojiPickerMode(mode) == "react" {
		if targetID <= 0 {
			// Never degrade an invalid react target into a draft insertion.
			return emojiPickRoute{}
		}
		return emojiPickRoute{Action: "reaction", Emoji: emoji, Target: targetID}
	}
	return emojiPickRoute{Action: "insert", Emoji: emoji}
}

func quickReactionEmojis() []string {
	return []string{"👍", "❤️", "🎉", "👀", "✅"}
}

func emojiRectContains(x, y int32, r emojiRect) bool {
	return x >= r.L && x < r.R && y >= r.T && y < r.B
}

func emojiQuickAt(x, y int32, bar emojiRect, count int) int {
	if count <= 0 || !emojiRectContains(x, y, bar) || bar.R <= bar.L {
		return -1
	}
	cellW := (bar.R - bar.L) / int32(count)
	if cellW <= 0 {
		return -1
	}
	idx := int((x - bar.L) / cellW)
	if idx < 0 || idx >= count {
		return -1
	}
	return idx
}

// Empty-result tile & clear pill fit inside Mac's minimum 112pt viewport
// (EmojiPicker.swift:156,171) while keeping badge strictly above clear button.
func emojiClearSearchRect(grid emojiRect, scale func(int32) int32) emojiRect {
	cx := (grid.L + grid.R) / 2
	half := scale(44)
	return emojiRect{cx - half, grid.T + scale(82), cx + half, grid.T + scale(108)}
}

func emojiSearchBadgeRect(grid emojiRect, scale func(int32) int32) emojiRect {
	cx := (grid.L + grid.R) / 2
	half := scale(18)
	return emojiRect{cx - half, grid.T + scale(14), cx + half, grid.T + scale(50)}
}

func presenceStackMetrics(count int) (avatarSide, haloPad, step, total int32) {
	avatarSide, haloPad = 22, 2
	if count <= 0 {
		return avatarSide, haloPad, 0, 0
	}
	if count > 4 {
		count = 4
	}
	step = 19
	return avatarSide, haloPad, step, int32(count-1)*step + avatarSide + 2*haloPad
}

// Shared chip strip geometry + hit model. Drawing, row measurement and click
// routing all consume chipStripBoxes built on chipLayoutPositions so wrapped rows,
// right-aligned own chips and trailing ghost cells map to identical rects.
type chipStripLayout struct {
	Chips    []tasteRect
	Ghost    tasteRect
	HasGhost bool
	Rows     int32
	Bottom   int32
}

func chipStripBoxes(widths []int32, chipCount int, originX, originY, maxRight, chipH, rowGap, colGap int32, alignRight bool) chipStripLayout {
	if chipCount < 0 {
		chipCount = 0
	}
	if chipCount > len(widths) {
		chipCount = len(widths)
	}
	out := chipStripLayout{Chips: []tasteRect{}}
	if len(widths) == 0 {
		out.Bottom = originY
		return out
	}
	avail := max(int32(0), maxRight-originX)
	layoutW := max(int32(1), avail)
	xs, rows := chipLayoutPositions(widths, layoutW, colGap)
	rowCount := rows[len(rows)-1] + 1
	rowEnds := make([]int32, rowCount)
	for i, w := range widths {
		end := xs[i] + max(int32(1), w)
		if end > rowEnds[rows[i]] {
			rowEnds[rows[i]] = end
		}
	}
	rects := make([]tasteRect, len(widths))
	for i, w := range widths {
		cw := max(int32(1), w)
		x := xs[i]
		if alignRight {
			if shift := avail - rowEnds[rows[i]]; shift > 0 {
				x += shift
			}
		}
		l := originX + x
		r := min(maxRight, l+cw)
		if r < l {
			r = l
		}
		t := originY + rows[i]*(chipH+rowGap)
		rects[i] = tasteRect{l, t, r, t + chipH}
	}
	out.Chips = append(out.Chips, rects[:chipCount]...)
	if chipCount < len(widths) {
		out.HasGhost = true
		out.Ghost = rects[chipCount]
	}
	out.Rows = rowCount
	out.Bottom = chipBlockBottom(originY, rowCount, chipH, rowGap)
	return out
}

type chatReactionGeom struct {
	RowL, RowTVisual, RowR int32
	BubbleTVisual          int32
	ChipsTopVisual         int32
	BubbleL, BubbleR       int32
	Own, Grouped           bool
}

// chatAddButtonRect places the independent smile entry where it never covers a bubble.
func chatAddButtonRect(g chatReactionGeom, scale func(int32) int32) tasteRect {
	if !g.Grouped {
		return tasteRect{g.RowR - scale(40), g.RowTVisual + scale(1), g.RowR - scale(14), g.RowTVisual + scale(25)}
	}
	if g.Own {
		return tasteRect{g.RowL + scale(4), g.BubbleTVisual + scale(1), g.RowL + scale(30), g.BubbleTVisual + scale(25)}
	}
	return tasteRect{g.RowR - scale(30), g.BubbleTVisual + scale(1), g.RowR - scale(4), g.BubbleTVisual + scale(25)}
}

// splitReactionStripLayout splits raw reactionChipTextsAndWidths output using the true
// reaction count (never len(rawTexts), which already counts the trailing ghost).
// Returned texts has chipCount labels; returned widths holds chipCount chip widths plus
// one trailing ghost width iff includeGhost && chipCount > 0.
func splitReactionStripLayout(rawTexts []string, rawWidths []int32, chipCount int, includeGhost bool) (int, []string, []int32) {
	if chipCount < 0 {
		chipCount = 0
	}
	if chipCount > len(rawTexts) {
		chipCount = len(rawTexts)
	}
	if chipCount > len(rawWidths) {
		chipCount = len(rawWidths)
	}
	texts := append([]string(nil), rawTexts[:chipCount]...)
	widths := append([]int32(nil), rawWidths[:chipCount]...)
	if includeGhost && chipCount > 0 && chipCount < len(rawWidths) {
		widths = append(widths, rawWidths[chipCount])
	}
	return chipCount, texts, widths
}

// reactionTargets combines existing chip boxes, optional trailing ghost (full picker)
// and an optional standalone add button. Exactly one picker entry is active per row.
type reactionTargets struct {
	Strip  chipStripLayout
	Add    tasteRect
	HasAdd bool
}

func chatReactionTargetsForWidths(widths []int32, chipCount int, g chatReactionGeom, chipH, rowGap, colGap int32, scale func(int32) int32) reactionTargets {
	strip := chipStripBoxes(widths, chipCount, g.BubbleL, g.ChipsTopVisual, g.BubbleR, chipH, rowGap, colGap, g.Own)
	t := reactionTargets{Strip: strip}
	if chipCount <= 0 {
		t.Add = chatAddButtonRect(g, scale)
		t.HasAdd = true
	}
	return t
}

func commentRootTargetsForWidths(widths []int32, f commentRootFrames, chipH, rowGap, colGap int32) reactionTargets {
	strip := chipStripBoxes(widths, len(widths), f.Chips.L, f.Chips.T, f.Chips.R, chipH, rowGap, colGap, false)
	return reactionTargets{Strip: strip, Add: f.ReactBtn, HasAdd: true}
}

const (
	chipHitNone = iota
	chipHitReaction
	chipHitGhost
	chipHitAdd
)

type chipHit struct {
	Kind  int
	Index int
}

func hitReactionTargets(x, y int32, t reactionTargets) chipHit {
	for i, r := range t.Strip.Chips {
		if pointInTasteRect(x, y, r) {
			return chipHit{Kind: chipHitReaction, Index: i}
		}
	}
	if t.Strip.HasGhost && pointInTasteRect(x, y, t.Strip.Ghost) {
		return chipHit{Kind: chipHitGhost, Index: -1}
	}
	if t.HasAdd && pointInTasteRect(x, y, t.Add) {
		return chipHit{Kind: chipHitAdd, Index: -1}
	}
	return chipHit{Kind: chipHitNone, Index: -1}
}

// reactionHitAction maps a hit to "toggle" (sendReaction on chip emoji), "picker"
// (open full react picker for ghost/add button) or "" (no reaction action).
func reactionEmojisOf(reactions []map[string]any) []string {
	out := make([]string, 0, len(reactions))
	for _, r := range reactions {
		out = append(out, mapText(r, "emoji"))
	}
	return out
}

func reactionHitAction(hit chipHit, emojis []string) (string, string) {
	switch hit.Kind {
	case chipHitReaction:
		if hit.Index >= 0 && hit.Index < len(emojis) && strings.TrimSpace(emojis[hit.Index]) != "" {
			return "toggle", emojis[hit.Index]
		}
	case chipHitGhost, chipHitAdd:
		return "picker", ""
	}
	return "", ""
}

// ---- Draft key isolation and sent cleanup pure model (P1-5) ----

func draftKeyFor(tab string, thread, replyTarget int) string {
	if thread > 0 {
		return fmt.Sprintf("thread-%d", thread)
	}
	if tab == "comments" && replyTarget > 0 {
		return fmt.Sprintf("inline-%d", replyTarget)
	}
	return tab
}

// applyInlineTarget saves currentEdit under oldTarget's draft key and returns the
// stored draft text belonging to newTarget (empty string when never typed).
func applyInlineTarget(drafts map[string]string, tab string, thread, oldTarget, newTarget int, currentEdit string) string {
	newKey := draftKeyFor(tab, thread, newTarget)
	if drafts != nil {
		drafts[draftKeyFor(tab, thread, oldTarget)] = currentEdit
	}
	return drafts[newKey]
}

type sentDecision struct {
	ClearDraft   bool
	ClearPoint   bool
	ClearInline  bool
	SwitchEditor bool
}

// decideSentCleanup only clears the draft/inline binding when the item still
// belongs to the currently active composer key and its draft text is unchanged.
func decideSentCleanup(itemKey, itemKind, itemText string, itemTargetNum int, currentKey, currentStoredDraft string, currentReplyTarget int) sentDecision {
	if itemKey != currentKey || strings.TrimSpace(currentStoredDraft) != itemText {
		return sentDecision{}
	}
	d := sentDecision{ClearDraft: true, SwitchEditor: true}
	d.ClearPoint = itemKey == "comments"
	if itemKind == "reply" && itemTargetNum > 0 && itemTargetNum == currentReplyTarget {
		d.ClearInline = true
	}
	return d
}
