package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testLoadRealCatalog(t *testing.T) []emojiCategory {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "core", "emoji-catalog.json"))
	if err != nil {
		t.Fatalf("read real emoji catalog: %v", err)
	}
	cats, err := parseEmojiCatalog(data)
	if err != nil {
		t.Fatalf("parse real emoji catalog: %v", err)
	}
	return cats
}

func TestEmojiCatalogParsesRealCatalogAndShape(t *testing.T) {
	cats := testLoadRealCatalog(t)
	if len(cats) != 8 {
		t.Fatalf("want 8 uispace categories, got %d", len(cats))
	}
	total := 0
	for _, c := range cats {
		if c.ID == "" || c.Label == "" || c.Icon == "" || len(c.Items) == 0 {
			t.Fatalf("incomplete category: %+v", c)
		}
		total += len(c.Items)
	}
	if total != 355 {
		t.Fatalf("want 355 emoji entries, got %d", total)
	}
}

func TestEmojiCatalogRejectsInvalidAndSkipsBadItems(t *testing.T) {
	if _, err := parseEmojiCatalog([]byte("not json")); err == nil {
		t.Fatal("invalid JSON must return error")
	}
	if _, err := parseEmojiCatalog([]byte(`[]`)); err == nil {
		t.Fatal("empty catalog must return error")
	}
	data := []byte(`[{"id":"a","label":"A","items":[["",""],["😀","grin"],["🎉"]]}]`)
	cats, err := parseEmojiCatalog(data)
	if err != nil || len(cats) != 1 || len(cats[0].Items) != 2 || cats[0].Icon != "😀" {
		t.Fatalf("expected malformed items skipped and icon fallback: %#v %v", cats, err)
	}
	fb := fallbackEmojiCatalog([]string{"😀", "", "🎉"})
	if len(fb) != 1 || len(fb[0].Items) != 2 || fb[0].Icon == "" {
		t.Fatalf("fallback catalog wrong: %#v", fb)
	}
}

func TestEmojiCatalogCandidatesIncludePackagedAndExePaths(t *testing.T) {
	got := emojiCatalogCandidates(filepath.Join("/opt/Together", "Together.exe"))
	joined := strings.Join(got, "|")
	if !strings.Contains(joined, filepath.Clean("resources/core/emoji-catalog.json")) {
		t.Fatalf("missing relative resources path: %v", got)
	}
	wantExe := filepath.Join("/opt/Together", "resources", "core", "emoji-catalog.json")
	found := false
	for _, p := range got {
		if p == wantExe {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing exe-relative resources path %s in %v", wantExe, got)
	}
	if len(got) != len(strings.Split(joined, "|")) {
		t.Fatalf("candidates should not contain duplicates: %v", got)
	}
}

func TestFilterEmojiCategorySearchChineseAndEmoji(t *testing.T) {
	cats := testLoadRealCatalog(t)
	// Empty query restricted to selected category.
	food := filterEmoji(cats, 3, "")
	if len(food) != len(cats[3].Items) {
		t.Fatalf("category filter length mismatch: %d vs %d", len(food), len(cats[3].Items))
	}
	for _, e := range food {
		if e.Category != 3 {
			t.Fatalf("category leak in unfiltered view: %+v", e)
		}
	}
	// Exact English name ranks first.
	catHits := filterEmoji(cats, 0, "  CAT ")
	if len(catHits) == 0 || catHits[0].Emoji != "🐱" || catHits[0].Name != "cat" {
		t.Fatalf("query cat should rank 🐱 cat first: %+v", catHits[:min(3, len(catHits))])
	}
	upHits := filterEmoji(cats, 0, "thumbs up")
	if len(upHits) == 0 || upHits[0].Emoji != "👍" {
		t.Fatalf("thumbs up search failed: %+v", upHits)
	}
	// Emoji glyph search and cross-category search from a different tab.
	emojiHits := filterEmoji(cats, 3, "🐶")
	if len(emojiHits) == 0 || emojiHits[0].Emoji != "🐶" {
		t.Fatalf("emoji glyph query failed: %+v", emojiHits)
	}
	// Chinese keywords and Chinese category labels.
	if got := filterEmoji(cats, 0, "猫"); len(got) == 0 || got[0].Emoji != "🐱" {
		t.Fatalf("Chinese query 猫 should find 🐱: %+v", got[:min(3, len(got))])
	}
	if got := filterEmoji(cats, 0, "笑"); len(got) == 0 {
		t.Fatal("Chinese query 笑 returned nothing")
	}
	if got := filterEmoji(cats, 0, "庆祝"); len(got) == 0 {
		t.Fatal("Chinese query 庆祝 returned nothing")
	}
	if got := filterEmoji(cats, 0, "表情"); len(got) == 0 {
		t.Fatal("Chinese category label 表情 should match smileys")
	}
	empty := filterEmoji(cats, 0, "zzzz-no-such-emoji-zzzz")
	if len(empty) != 0 {
		t.Fatalf("expected empty search state: %#v", empty)
	}
	if hint, show := emojiPickerPreviewHint("insert", empty, 0); show || hint != "" {
		t.Fatalf("empty results must hide preview completely: %q %v", hint, show)
	}
}

func TestEmojiCategoryLabelsAndPreview(t *testing.T) {
	cats := testLoadRealCatalog(t)
	for _, c := range cats {
		if emojiCategoryZh(c.ID) == "" || emojiCategoryShortLabel(c) == "" {
			t.Fatalf("missing Chinese tab label for %s", c.ID)
		}
	}
	if emojiCategoryShortLabel(emojiCategory{ID: "custom", Label: "Custom"}) != "Custom" {
		t.Fatal("unknown category should fall back to English label")
	}
	items := []emojiEntry{{Emoji: "😀", Name: "grinning"}, {Emoji: "🎉"}}
	if got, show := emojiPickerPreviewHint("insert", items, 0); !show || got != "插入此表情" || strings.Contains(got, "grinning") {
		t.Fatalf("insert preview must be Chinese action without English key: %q %v", got, show)
	}
	if got, show := emojiPickerPreviewHint("react", items, 1); !show || got != "回应此表情" {
		t.Fatalf("react preview action wrong: %q %v", got, show)
	}
	for _, mode := range []string{"insert", "react"} {
		if hint, show := emojiPickerPreviewHint(mode, items, 9); show || hint != "" {
			t.Fatalf("out-of-range selection must hide preview (%s): %q %v", mode, hint, show)
		}
		if hint, show := emojiPickerPreviewHint(mode, items, -1); show || hint != "" {
			t.Fatalf("negative selection must hide preview (%s): %q %v", mode, hint, show)
		}
	}
}

func TestMoveEmojiIndexKeyboardNavigation(t *testing.T) {
	const count, cols = 20, 8
	if moveEmojiIndex(0, 0, cols, emojiVKRight) != -1 {
		t.Fatal("empty list must yield -1")
	}
	if moveEmojiIndex(0, count, cols, emojiVKLeft) != 0 || moveEmojiIndex(2, count, cols, emojiVKUp) != 0 {
		t.Fatal("up/left at top-left must clamp to 0")
	}
	if moveEmojiIndex(19, count, cols, emojiVKRight) != 19 || moveEmojiIndex(18, count, cols, emojiVKDown) != 19 {
		t.Fatal("right/down at bottom-right must clamp to last index")
	}
	if moveEmojiIndex(5, count, cols, emojiVKRight) != 6 ||
		moveEmojiIndex(5, count, cols, emojiVKLeft) != 4 ||
		moveEmojiIndex(10, count, cols, emojiVKUp) != 2 ||
		moveEmojiIndex(3, count, cols, emojiVKDown) != 11 {
		t.Fatal("grid directional delta wrong")
	}
	if moveEmojiIndex(-5, count, cols, emojiVKDown) != 8 {
		t.Fatal("negative current index must clamp before moving")
	}
}

func TestClampEmojiScrollKeepsSelectionVisible(t *testing.T) {
	// 50 items, 8 cols -> 7 rows, 3 visible rows -> maxScroll = 4.
	if got := clampEmojiScroll(0, 49, 3, 8, 50); got != 4 {
		t.Fatalf("selected last row should push scroll to max 4, got %d", got)
	}
	if got := clampEmojiScroll(0, 40, 3, 8, 50); got != 3 {
		t.Fatalf("selected row 5 with 3 visible rows should give scroll 3, got %d", got)
	}
	if got := clampEmojiScroll(4, 1, 3, 8, 50); got != 0 {
		t.Fatalf("selected row 0 should pull scroll back to 0, got %d", got)
	}
	if got := clampEmojiScroll(99, -1, 3, 8, 50); got != 4 {
		t.Fatalf("overscroll without selection must clamp to maxScroll, got %d", got)
	}
	if got := clampEmojiScroll(99, 2, 3, 8, 50); got != 0 {
		t.Fatalf("overscroll must still keep selected row 0 visible (scroll 0), got %d", got)
	}
	if got := clampEmojiScroll(2, 10, 3, 8, 10); got != 0 {
		t.Fatalf("short single-page grid must stay at scroll 0, got %d", got)
	}
}

func TestEmojiHitTestingAndPlacement(t *testing.T) {
	grid := emojiRect{L: 10, T: 20, R: 10 + 8*30, B: 20 + 3*30}
	if got := emojiCellAt(10+35, 20+5, grid, 8, 30, 30, 8, 40); got != 9 {
		t.Fatalf("expected item 9 (row1 col1 of startIndex 8), got %d", got)
	}
	// startIndex 8 + 2 rows*8 + 7 = 31; col beyond grid right is rejected.
	if got := emojiCellAt(grid.R-1, grid.T+65, grid, 8, 30, 30, 8, 40); got != 31 {
		t.Fatalf("expected item 31, got %d", got)
	}
	if got := emojiCellAt(grid.L, grid.T, grid, 8, 30, 30, 40, 40); got != -1 {
		t.Fatalf("index beyond totalCount must miss, got %d", got)
	}
	if emojiCellAt(grid.L-1, grid.T+5, grid, 8, 30, 30, 0, 40) != -1 ||
		emojiCellAt(grid.L+5, grid.B, grid, 8, 30, 30, 0, 40) != -1 {
		t.Fatal("clicks outside grid must miss")
	}
	bar := emojiRect{L: 0, T: 100, R: 320, B: 140}
	if emojiTabAt(5, 110, bar, 8) != 0 || emojiTabAt(315, 110, bar, 8) != 7 || emojiTabAt(5, 150, bar, 8) != -1 {
		t.Fatal("bottom category tab hit test wrong")
	}

	// Normal placement below trigger, aligned to trigger right edge.
	x, y := emojiPickerPlacement(400, 100, 500, 132, 336, 384, 0, 0, 1280, 800)
	if x != 500-336 || y != 132+6 {
		t.Fatalf("unexpected default placement: %d,%d", x, y)
	}
	if x, _ := emojiPickerPlacement(100, 100, 200, 132, 336, 384, 0, 0, 1280, 800); x != 8 {
		t.Fatalf("narrow left trigger should clamp popup left edge to margin 8, got %d", x)
	}
	// Near bottom: flips above trigger.
	_, y = emojiPickerPlacement(100, 500, 200, 532, 336, 384, 0, 0, 1280, 800)
	if y != 500-384-6 {
		t.Fatalf("popup near screen bottom should open above trigger: %d", y)
	}
	// Off left/right edges clamps into work area.
	x, y = emojiPickerPlacement(10, 10, 30, 40, 336, 384, 0, 0, 800, 600)
	if x < 8 || x+336 > 800 || y < 8 {
		t.Fatalf("placement escaped work area: %d,%d", x, y)
	}
}

func TestSpectatorStatusAndVersionWarningModel(t *testing.T) {
	if spectatorStatusText(true) != "仅聊天（文档不同）" || spectatorStatusText(false) != "" {
		t.Fatal("spectator lightweight label mismatch")
	}
	if peerAffinityVersionText(map[string]any{"version": "2.6.0", "build": "123"}) != "2.6.0" ||
		peerAffinityVersionText(map[string]any{"version": "", "build": "123"}) != "123" ||
		peerAffinityVersionText("2.5.1") != "2.5.1" ||
		peerAffinityVersionText(nil) != "" {
		t.Fatal("peerAffinityVersionText handling wrong")
	}
	same := []map[string]any{
		{"id": "me", "affinityVersion": map[string]any{"version": "2.6.0"}},
		{"id": "p2", "affinityVersion": map[string]any{"version": "2.6.0"}},
	}
	if got := versionMismatchWarning("", same, "me"); got != "" {
		t.Fatalf("matching versions must not warn: %q", got)
	}
	diff := []map[string]any{
		{"id": "me", "affinityVersion": map[string]any{"version": "2.6.0"}},
		{"id": "p2", "name": "对象", "affinityVersion": map[string]any{"version": "2.5.1"}},
	}
	warn := versionMismatchWarning("", diff, "me")
	if warn == "" || !strings.Contains(warn, "2.6.0") || !strings.Contains(warn, "2.5.1") {
		t.Fatalf("expected version mismatch summary containing both versions, got %q", warn)
	}
	// S1 v5 cleaning also passes string affinityVersion defensively.
	if versionMismatchWarning("2.6.0", []map[string]any{{"id": "p2", "affinityVersion": "2.6.0"}}, "me") != "" {
		t.Fatal("string-form equal version should not warn")
	}
	oneKnown := []map[string]any{{"id": "me", "affinityVersion": map[string]any{"version": "2.6.0"}}, {"id": "p2"}}
	if versionMismatchWarning("", oneKnown, "me") != "" {
		t.Fatal("single known version should not produce false mismatch")
	}
}

func TestHotboxMarkerIsolationAndProxyEnvPassthrough(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Together.exe")
	if err := os.MkdirAll(filepath.Join(dir, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if detectHotboxCopyFolder(exe, os.Stat) != "" {
		t.Fatal("without resources/hotbox-v6 marker isolation must stay off")
	}
	marker := hotboxMarkerPath(exe)
	if filepath.Base(marker) != "hotbox-v6" || filepath.Base(filepath.Dir(marker)) != "resources" {
		t.Fatalf("unexpected marker path: %s", marker)
	}
	if err := os.WriteFile(marker, []byte("hotbox v6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectHotboxCopyFolder(exe, os.Stat); got != "Affinity Together Hotbox" {
		t.Fatalf("marker present should select hotbox copy folder, got %q", got)
	}
	// Simulate os.Setenv -> os.Environ() -> bridge buildProxyEnv chain before Node spawn.
	t.Setenv("TOGETHER_COPY_FOLDER", detectHotboxCopyFolder(exe, os.Stat))
	env := buildProxyEnv([]string{"TOGETHER_COPY_FOLDER=" + hotboxCopyFolder}, proxySettings{enabled: true, server: "127.0.0.1:7890"})
	foundFolder, foundProxy := false, false
	for _, kv := range env {
		if kv == "TOGETHER_COPY_FOLDER=Affinity Together Hotbox" {
			foundFolder = true
		}
		if strings.HasPrefix(strings.ToLower(kv), "https_proxy=") {
			foundProxy = true
		}
	}
	if !foundFolder || !foundProxy {
		t.Fatalf("buildProxyEnv dropped TOGETHER_COPY_FOLDER or proxy: %v", env)
	}
}
