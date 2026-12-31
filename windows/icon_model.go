package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const kubaiIconPixelSize = 48

var kubaiIconNameSet = map[string]bool{
	"search": true, "smile": true, "send": true, "bell": true, "more-horizontal": true,
	"plus": true, "x": true, "check": true, "arrow-up": true, "crosshair": true,
	"message-circle": true, "message-square": true, "reply": true, "corner-up-left": true,
	"users": true, "user": true, "pin": true, "sliders": true, "settings": true,
	"clock": true, "sparkles": true, "heart": true, "eye": true, "chevron-left": true,
	"chevron-right": true, "chevron-down": true, "loader-circle": true, "rotate-cw": true,
	"circle-alert": true, "info": true, "wifi-off": true, "palette": true, "cursor": true,
}

func isKubaiIconName(name string) bool { return kubaiIconNameSet[name] }

func isKubaiIconTint(tint string) bool {
	switch tint {
	case "ink", "accent", "muted", "light":
		return true
	default:
		return false
	}
}

func normalizeKubaiTint(tint string) string {
	switch tint {
	case "ink", "accent", "muted", "light":
		return tint
	default:
		return "ink"
	}
}

func kubaiIconFileName(name, tint string) (string, bool) {
	if !isKubaiIconName(name) || !isKubaiIconTint(tint) {
		return "", false
	}
	return name + "-" + tint + ".png", true
}

// kubaiIconCandidates returns deduplicated candidate paths in trust order:
// 1. exe-adjacent packaged resources (<exeDir>/resources/assets/kubai-icons),
// 2. other exe-adjacent asset folders,
// 3. development relative paths (never preferred over the installed bundle's assets).
func kubaiIconCandidates(exePath, name, tint string) []string {
	file, ok := kubaiIconFileName(name, tint)
	if !ok {
		return nil
	}
	raw := make([]string, 0, 5)
	if exePath != "" {
		dir := filepath.Dir(exePath)
		raw = append(raw,
			filepath.Join(dir, "resources", "assets", "kubai-icons", file),
			filepath.Join(dir, "assets", "kubai-icons", file),
		)
	}
	raw = append(raw,
		filepath.Join("resources", "assets", "kubai-icons", file),
		filepath.Join("assets", "kubai-icons", file),
		filepath.Join("windows", "assets", "kubai-icons", file),
	)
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

// decodeKubaiIconPNG checks the IHDR dimensions via DecodeConfig before decoding
// pixel data, so malformed or oversized PNG headers cannot trigger large allocations.
func decodeKubaiIconPNG(rs io.ReadSeeker) (image.Image, error) {
	if rs == nil {
		return nil, fmt.Errorf("nil png reader")
	}
	cfg, err := png.DecodeConfig(rs)
	if err != nil {
		return nil, err
	}
	if cfg.Width != kubaiIconPixelSize || cfg.Height != kubaiIconPixelSize {
		return nil, fmt.Errorf("unexpected kubai icon size %dx%d (want %dx%d)", cfg.Width, cfg.Height, kubaiIconPixelSize, kubaiIconPixelSize)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, err := png.Decode(rs)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() != kubaiIconPixelSize || b.Dy() != kubaiIconPixelSize {
		return nil, fmt.Errorf("decoded kubai icon bounds %v mismatch", b)
	}
	return img, nil
}

// premultipliedBGRA converts straight-alpha image pixels into top-down BGRA bytes
// suitable for a 32bpp CreateDIBSection (biHeight negative) drawn via AlphaBlend.
func premultipliedBGRA(img image.Image) (width, height, stride int, data []byte) {
	if img == nil {
		return 0, 0, 0, nil
	}
	b := img.Bounds()
	width, height = b.Dx(), b.Dy()
	if width <= 0 || height <= 0 {
		return 0, 0, 0, nil
	}
	const maxInt = int(^uint(0) >> 1)
	if width > maxInt/4 {
		return 0, 0, 0, nil
	}
	stride = width * 4
	if height > maxInt/stride {
		return 0, 0, 0, nil
	}
	data = make([]byte, stride*height)
	for y := 0; y < height; y++ {
		row := y * stride
		for x := 0; x < width; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			a := uint32(c.A)
			i := row + x*4
			data[i+0] = byte((uint32(c.B)*a + 127) / 255)
			data[i+1] = byte((uint32(c.G)*a + 127) / 255)
			data[i+2] = byte((uint32(c.R)*a + 127) / 255)
			data[i+3] = c.A
		}
	}
	return width, height, stride, data
}

// --- Mac visual/typography parity model (pure Go, shared with macOS tests) ---
// Source: native/PanelPalette.swift, PanelGeometry.swift, GradientChat.swift,
// StatusBarView.swift, EmptyStateView.swift, Panel.swift, CommentPins.swift, Overlay.swift.

const (
	macUnitLogical            = 4
	macSurfaceRadiusLogical   = 12
	macControlRadiusLogical   = 8
	macBadgeRadiusLogical     = 4
	macBubbleRadiusLogical    = 15
	macBubblePadXLogical      = 12
	macBubblePadYLogical      = 8
	macBubbleSideInsetLogical = 24
	macBodyLineHeightLogical  = 19
)

type parityRect struct{ L, T, R, B int32 }

func macInsetRadius(radius, unit int32) int32 { return max(unit, radius-unit) }

func macColorChannels(c uint32) (r, g, b uint32) { return c & 255, c >> 8 & 255, c >> 16 & 255 }

// macMemberColor mirrors Overlay.swift memberColor(_:) including #7163DB fallback.
func macMemberColor(raw string) uint32 {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(s) != 6 {
		return colorFromSRGB(0x7163DB)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return colorFromSRGB(0x7163DB)
	}
	return colorFromSRGB(uint32(v))
}

// Panel.swift Avatar pastelRing: member color 24% over PanelPalette.background (canvas).
func macAvatarHaloColor(member uint32) uint32 { return blendColorRef(cCanvas, member, 0.24) }

// Panel.swift Avatar defaultInk: white or ink, whichever has higher WCAG contrast.
// If both fall below 4.5 (mid-luminance hues such as #7862F4), deepen ink toward
// black just enough to satisfy the 4.5:1 small-text floor rather than shipping 4.33:1.
func macAvatarInkColor(member uint32) uint32 {
	white := colorFromSRGB(0xFFFFFF)
	chosen := cInk
	if contrastRatio(member, white) >= contrastRatio(member, cInk) {
		chosen = white
	}
	if contrastRatio(member, chosen) >= 4.5 {
		return chosen
	}
	black := colorFromSRGB(0x000000)
	for step := 1; step <= 32; step++ {
		cand := blendColorRef(cInk, black, float64(step)/32)
		if contrastRatio(member, cand) >= 4.5 {
			return cand
		}
	}
	return black
}

// GradientChatStyle.theirsFill: member tint 6% over surface. COLORREF 0 is a valid
// black member color; callers handle absent color separately (chatRowLayout does).
func macPeerBubbleColor(member uint32) uint32 { return blendColorRef(cSurface, member, 0.06) }

func macBubbleFillColor(mine bool, member uint32) uint32 {
	if mine {
		return cAccentFill
	}
	return macPeerBubbleColor(member)
}

// Exact palette tints permitted for cached recolored Kubai PNGs (bounds cache keys).
func macIconTintAllowed(tint uint32) bool {
	switch tint {
	case cInk, cSecondary, cMuted, cAccentText, cCoralInk, cOnline, cSurface:
		return true
	default:
		return false
	}
}

func kubaiFallbackTintName(tint uint32) string {
	switch tint {
	case cAccentText:
		return "accent"
	case cMuted:
		return "muted"
	case cSurface:
		return "light"
	default:
		return "ink"
	}
}

// premultipliedBGRATinted recolors a template-like PNG by its alpha channel while
// preserving antialiasing and zeroing RGB on fully transparent pixels.
func premultipliedBGRATinted(img image.Image, target uint32) (width, height, stride int, data []byte) {
	if img == nil {
		return 0, 0, 0, nil
	}
	tr, tg, tb := macColorChannels(target)
	b := img.Bounds()
	width, height = b.Dx(), b.Dy()
	if width <= 0 || height <= 0 || width > int(^uint(0)>>1)/4 {
		return 0, 0, 0, nil
	}
	stride = width * 4
	if height > int(^uint(0)>>1)/stride {
		return 0, 0, 0, nil
	}
	data = make([]byte, stride*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			a := uint32(c.A)
			i := y*stride + x*4
			data[i+0] = byte((tb*a + 127) / 255)
			data[i+1] = byte((tg*a + 127) / 255)
			data[i+2] = byte((tr*a + 127) / 255)
			data[i+3] = c.A
		}
	}
	return width, height, stride, data
}

// macBubbleColumnWidth matches GradientChatStyle.bubbleWidth available measure:
// max(100, floor(min(316, viewport - 2*24)/4)*4).
func macBubbleColumnWidth(viewportW, sideInset, maxCol, minCol, quantum int32) int32 {
	q := max(int32(1), quantum)
	inner := max(int32(0), viewportW-2*sideInset)
	snapped := (min(maxCol, inner) / q) * q
	return max(minCol, snapped)
}

// macBubbleWidth snaps measured content width up to the 4pt grid and clamps to column.
func macBubbleWidth(textW, colW, padX, minW, quantum int32) int32 {
	q := max(int32(1), quantum)
	content := max(int32(0), textW) + 2*padX
	snapped := ((content + q - 1) / q) * q
	return min(colW, max(minW, snapped))
}

// macChatAddRect places the single reaction picker entry per Mac GradientChatRow:
// metadata rows put the 24x24 action at the end of the metadata frame; grouped rows
// overlay it outside the bubble (mine left, peer right) at y+4.
// GradientChatSnapshot.showsMetadata/startsGroup: same non-empty authorID and neither side is reaction.
func macSameChatAuthor(prev, cur map[string]any) bool {
	if prev == nil || cur == nil {
		return false
	}
	a := mapText(prev, "authorId")
	if a == "" || a != mapText(cur, "authorId") {
		return false
	}
	return mapText(prev, "kind") != "reaction" && mapText(cur, "kind") != "reaction"
}

// macViewRepliesRect sits after "回复…" inside the inline action band and never overlaps
// the inline reply label or the header reaction target (which is in Header's Y band).
func macViewRepliesRect(f commentRootFrames, replyLabelW, linkLabelW int32, sc func(int32) int32) tasteRect {
	l := f.ReplyText.L + max(int32(0), replyLabelW) + sc(14)
	r := min(f.ReplyHit.R-sc(12), l+max(int32(0), linkLabelW)+sc(4))
	if r <= l {
		return tasteRect{l, f.ReplyHit.T, l, f.ReplyHit.B}
	}
	return tasteRect{l, f.ReplyHit.T, r, f.ReplyHit.B}
}

func macChatAddRect(bubbleL, bubbleT, bubbleR, metaR, metaT int32, own, grouped bool, sc func(int32) int32) parityRect {
	if !grouped {
		l := metaR - sc(24)
		t := metaT
		return parityRect{l, t, l + sc(24), t + sc(24)}
	}
	if own {
		l := bubbleL - sc(26)
		t := bubbleT + sc(4)
		return parityRect{l, t, l + sc(24), t + sc(24)}
	}
	l := bubbleR + sc(2)
	t := bubbleT + sc(4)
	return parityRect{l, t, l + sc(24), t + sc(24)}
}

func macRootActionRect(headerRight, headerT, headerB int32, unread bool, sc func(int32) int32) parityRect {
	right := headerRight
	if unread {
		right -= sc(12) // room for the 6pt unread dot trailing the reaction button
	}
	side := sc(24)
	t := headerT + (headerB-headerT-side)/2
	return parityRect{right - side, t, right, t + side}
}

// macCommentRootFrames keeps computeCommentRootFrames' shared slots while adding
// the Mac rootRow layer-label row above byline and a 55pt content indent (16 + 27 + 12).
func macCommentRootFrames(base commentRootFrames, rowL, rowT int32, shiftDown int32, sc func(int32) int32) commentRootFrames {
	f := base
	f.Header.T += shiftDown
	f.Header.B += shiftDown
	f.Body.T += shiftDown
	f.Body.B += shiftDown
	f.Chips.T += shiftDown
	f.Chips.B += shiftDown
	f.ReplyHit.T += shiftDown
	f.ReplyHit.B += shiftDown
	f.ReplyAvatar.T += shiftDown
	f.ReplyAvatar.B += shiftDown
	f.ReplyText.T += shiftDown
	f.ReplyText.B += shiftDown
	f.Height += shiftDown
	contentL := rowL + sc(55)
	f.Header.L, f.Body.L, f.Chips.L = contentL, contentL, contentL
	avSide := sc(16) // Panel.swift inlineReplyButton Avatar size: 16, color #CDE098, ink initial
	f.ReplyAvatar.L, f.ReplyAvatar.R = contentL, contentL+avSide
	f.ReplyAvatar.T = f.ReplyHit.T + max(sc(1), (f.ReplyHit.B-f.ReplyHit.T-avSide)/2)
	f.ReplyAvatar.B = f.ReplyAvatar.T + avSide
	f.ReplyText.L = f.ReplyAvatar.R + sc(6)
	add := macRootActionRect(f.Header.R, f.Header.T, f.Header.B, false, sc)
	f.ReactBtn = tasteRect{add.L, add.T, add.R, add.B}
	f.ReplyText.R = min(f.ReplyHit.R-sc(12), f.ReactBtn.L-sc(8))
	if f.ReplyText.R < f.ReplyText.L {
		f.ReplyText.R = f.ReplyText.L
	}
	_ = rowT
	return f
}

func macCommentMetaRect(f commentRootFrames, rowT int32, sc func(int32) int32) tasteRect {
	return tasteRect{f.Header.L, rowT + sc(8), f.Header.R, rowT + sc(26)}
}

type macStatusVisualSpec struct {
	Kind                                 string
	BarFill, BarBorder                   uint32
	TextColor, SecondaryColor, IconColor uint32
	DeterminateFill, IndeterminateFill   uint32
	DotColor                             uint32
	Height, Radius, IconSize, DotSize    int32
	DrawBorder                           bool
}

func macStatusVisual(kind string) macStatusVisualSpec {
	switch kind {
	case "progress":
		return macStatusVisualSpec{
			Kind: kind, BarFill: cSurface, BarBorder: cHairline, DrawBorder: true,
			TextColor: cInk, SecondaryColor: cSecondary, IconColor: cAccentText,
			DeterminateFill:   blendColorRef(cSurface, cAccentFill, 0.72),
			IndeterminateFill: blendColorRef(cSurface, cAccentFill, 0.50),
			Height:            28, Radius: 14, IconSize: 13,
		}
	case "issue":
		return macStatusVisualSpec{
			Kind: kind, BarFill: cCoralSoft, BarBorder: blendColorRef(cCoralSoft, cCoralFill, 0.35), DrawBorder: true,
			TextColor: cCoralInk, SecondaryColor: cCoralInk, IconColor: cCoralInk,
			Height: 28, Radius: 10, IconSize: 13,
		}
	default: // normal / idle: StatusBarView normalBar raised 0.72 fill, 10pt radius, no border.
		return macStatusVisualSpec{
			Kind: kind, BarFill: blendColorRef(cCanvas, cRaised, 0.72), BarBorder: cHairline, DrawBorder: false,
			TextColor: cInk, SecondaryColor: cSecondary, IconColor: cAccentText, DotColor: cOnline,
			Height: 28, Radius: 10, IconSize: 13, DotSize: 7,
		}
	}
}

// Determinate progress fills only when the true pixel width is > 0 (no minimum-width bump).
func macDeterminateProgress(trackW int32, fraction float64) (x, w int32, visible bool) {
	clamped := math.Max(0, math.Min(1, fraction))
	w = int32(math.Round(float64(max(int32(0), trackW)) * clamped))
	return 0, w, w > 0
}

// StatusProgressCapsule indeterminate geometry from StatusBarView.swift lines 252-257.
func macIndeterminateSegment(trackW int32, phase float64, sc func(int32) int32) (x, w int32) {
	trackW = max(int32(0), trackW)
	seg := min(trackW, max(min(sc(44), trackW), int32(math.Round(float64(trackW)*0.32))))
	travel := max(int32(0), trackW-seg)
	phase = math.Max(0, math.Min(1, phase))
	return int32(math.Round(phase * float64(travel))), seg
}

// Mac easeInOut(1.1s).repeatForever(autoreverses:true), static 0.5 when reduced.
func macIndeterminatePhase(elapsedMs int64, reduceMotion bool) float64 {
	if reduceMotion {
		return 0.5
	}
	const half = int64(1100)
	pos := (elapsedMs%(2*half) + 2*half) % (2 * half)
	u := float64(pos) / float64(half)
	if pos > half {
		u = float64(2*half-pos) / float64(half)
	}
	return u * u * (3 - 2*u)
}

type macEmptyVisualSpec struct {
	TileSide, IconSide, TileRadius int32
	TitleFont, DescFont            int32
	IconGap, DescGap, ButtonGap    int32
	TileFill, TileBorder, IconTint uint32
	TitleColor, DescColor          uint32
}

func macEmptyVisual(kind string, panelSize bool) macEmptyVisualSpec {
	tile, icon, radius, titleFont := int32(48), int32(21), int32(14), int32(13)
	if panelSize {
		tile, icon, radius, titleFont = 60, 26, 18, 14
	}
	fill, tint := blendColorRef(cCanvas, cAccentFill, 0.30), cAccentText
	if kind == "failed" || kind == "error" || kind == "issue" {
		fill, tint = cCoralSoft, cCoralInk
	}
	return macEmptyVisualSpec{
		TileSide: tile, IconSide: icon, TileRadius: radius, TitleFont: titleFont, DescFont: 12,
		IconGap: 14, DescGap: 6, ButtonGap: 14,
		TileFill: fill, TileBorder: cHairline, IconTint: tint, TitleColor: cInk, DescColor: cSecondary,
	}
}

type macCanvasCardSpec struct {
	Fill, Border, Text, Detail uint32
	Radius                     int32
}

// Canvas pin/preview/activity/tooltip tokens (replaces legacy blue active and dark tooltip).
func macCanvasCardStyle(kind string, active bool) macCanvasCardSpec {
	switch kind {
	case "pin":
		fill := cSurface
		if active {
			fill = cAccentFill
		}
		detail := cMuted
		if active {
			detail = cInk // muted never sits on accentFill
		}
		return macCanvasCardSpec{Fill: fill, Border: cHairline, Text: cInk, Detail: detail, Radius: 16}
	case "preview":
		fill := cSurface
		if active {
			fill = cAccentFill
		}
		detail := cMuted
		if active {
			detail = cInk
		}
		return macCanvasCardSpec{Fill: fill, Border: cHairline, Text: cInk, Detail: detail, Radius: 16}
	case "activity":
		return macCanvasCardSpec{Fill: cSurface, Border: cHairline, Text: cInk, Detail: cSecondary, Radius: macBadgeRadiusLogical}
	default: // tooltip: Overlay.swift line 412 cornerRadius 16, hairline border, 11pt primary text
		return macCanvasCardSpec{Fill: cSurface, Border: cHairline, Text: cInk, Detail: cSecondary, Radius: 16}
	}
}

type macChipVisualSpec struct {
	Fill, Border, Text uint32
	BorderWidth        int32
}

func macChipVisual(mine, ghost, hover, pending bool) macChipVisualSpec {
	if ghost {
		fill := cSurface
		if hover {
			fill = cRaised
		}
		if pending {
			fill = blendColorRef(cSurface, cAccentFill, 0.28)
		}
		return macChipVisualSpec{Fill: fill, Border: cHairline, Text: cSecondary, BorderWidth: 1}
	}
	if mine {
		fill := cMineChip
		if hover {
			fill = blendColorRef(cMineChip, cAccentFill, 0.25)
		}
		return macChipVisualSpec{Fill: fill, Border: cAccentText, Text: cInk, BorderWidth: 1}
	}
	fill := cSurface
	if hover {
		fill = cRaised
	}
	return macChipVisualSpec{Fill: fill, Border: cHairline, Text: cInk, BorderWidth: 1}
}

// PendingGlyph in TogetherMotion.swift waits 300ms before showing a spinner.
func macPendingGlyphVisible(active bool, since, now time.Time) bool {
	return active && !since.IsZero() && !now.Before(since) && now.Sub(since) >= 300*time.Millisecond
}

// GradientChatEntrance: opacity min(1, progress/0.55), y = -8*(1-progress); reduce motion has no offset.
func macChatArrival(elapsedSec float64, reduceMotion bool) (alpha, offsetLogical float64) {
	if reduceMotion {
		t := math.Max(0, math.Min(1, elapsedSec/0.15))
		return t, 0
	}
	t := math.Max(0, math.Min(1, elapsedSec/0.28))
	if t <= 0 {
		return 0, -8
	}
	if t >= 1 {
		return 1, 0
	}
	// Cubic-bezier(0.22, 1, 0.36, 1) solved for y at x=t via bisection.
	lo, hi := 0.0, 1.0
	const p1x, p2x, p1y, p2y = 0.22, 0.36, 1.0, 1.0
	bx := func(u float64) float64 {
		return 3*(1-u)*(1-u)*u*p1x + 3*(1-u)*u*u*p2x + u*u*u
	}
	by := func(u float64) float64 {
		return 3*(1-u)*(1-u)*u*p1y + 3*(1-u)*u*u*p2y + u*u*u
	}
	for i := 0; i < 20; i++ {
		mid := (lo + hi) / 2
		if bx(mid) < t {
			lo = mid
		} else {
			hi = mid
		}
	}
	progress := by((lo + hi) / 2)
	return math.Min(1, progress/0.55), -8 * (1 - progress)
}

// --- Typography / Chinese line breaking (NativeTypography semantics) ---

func macIsHanRune(r rune) bool {
	return (r >= 0x3400 && r <= 0x9FFF) || (r >= 0xF900 && r <= 0xFAFF) || (r >= 0x20000 && r <= 0x323AF)
}

func macIsLatinOrDigitRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= 0x00C0 && r <= 0x024F && unicode.IsLetter(r)) || unicode.IsDigit(r)
}

func macNeedsScriptKern(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	lr, lw := utf8LastRune(left)
	rr, rw := utf8FirstRune(right)
	if lw == 0 || rw == 0 || unicode.IsSpace(lr) || unicode.IsSpace(rr) {
		return false
	}
	return (macIsHanRune(lr) && macIsLatinOrDigitRune(rr)) || (macIsLatinOrDigitRune(lr) && macIsHanRune(rr))
}

func utf8FirstRune(s string) (rune, int) {
	for _, r := range s {
		return r, 1
	}
	return 0, 0
}

func utf8LastRune(s string) (rune, int) {
	var last rune
	n := 0
	for _, r := range s {
		last = r
		n++
	}
	return last, n
}

func macIsNoStartRune(r rune) bool {
	return strings.ContainsRune("，。！？、：；,.!?;:）)】]》〉」』”’…%‰℃", r)
}

func macIsNoEndRune(r rune) bool {
	return strings.ContainsRune("「『“‘（(【[《〈", r)
}

func macFirstNonSpaceRune(s string) rune {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return r
		}
	}
	return 0
}

func macLastNonSpaceRune(s string) rune {
	var out rune
	for _, r := range s {
		if !unicode.IsSpace(r) {
			out = r
		}
	}
	return out
}

func macAppendTokenList(a []richToken, b ...richToken) []richToken {
	out := make([]richToken, len(a), len(a)+len(b))
	copy(out, a)
	out = append(out, b...)
	return out
}

// macRichLineWidth ignores trailing spaces at soft wrap points and includes CJK↔Latin kern.
func macRichLineWidth(tokens []richToken, kern int32, measure func(string) int32) int32 {
	last := -1
	for i, t := range tokens {
		if strings.TrimSpace(t.Text) != "" {
			last = i
		}
	}
	if last < 0 {
		return 0
	}
	var w int32
	for i := 0; i <= last; i++ {
		txt := tokens[i].Text
		if i == last {
			txt = strings.TrimRightFunc(txt, unicode.IsSpace)
		}
		w += measure(txt)
		if i > 0 && macNeedsScriptKern(tokens[i-1].Text, tokens[i].Text) {
			w += kern
		}
	}
	return w
}

func macSplitLongToken(t richToken, maxWidth int32, measure func(string) int32) []richToken {
	if t.Text == "" {
		return nil
	}
	if measure(t.Text) <= maxWidth {
		return []richToken{t}
	}
	var out []richToken
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, richToken{Text: cur.String(), Mention: t.Mention})
			cur.Reset()
		}
	}
	for _, r := range t.Text {
		if cur.Len() > 0 && measure(cur.String()+string(r)) > maxWidth {
			flush()
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

func macPullBackSuffix(cur []richToken) (kept, moved []richToken) {
	idx := len(cur) - 1
	for idx >= 0 && strings.TrimSpace(cur[idx].Text) == "" {
		idx--
	}
	if idx < 0 || idx == 0 {
		return cur, nil
	}
	// Keep everything before the last content unit; move it plus its trailing spaces.
	kept = append([]richToken(nil), cur[:idx]...)
	moved = append([]richToken(nil), cur[idx:]...)
	if len(kept) == 0 {
		return cur, nil
	}
	return kept, moved
}

func macPullOpeningSuffix(cur []richToken) (kept, moved []richToken) {
	cut := -1
	for i := len(cur) - 1; i >= 0; i-- {
		if strings.TrimSpace(cur[i].Text) == "" {
			continue
		}
		if macIsNoEndRune(macLastNonSpaceRune(cur[i].Text)) {
			cut = i
			continue
		}
		break
	}
	if cut <= 0 || cut >= len(cur) {
		return cur, nil
	}
	kept = append([]richToken(nil), cur[:cut]...)
	moved = append([]richToken(nil), cur[cut:]...)
	return kept, moved
}

func macLineIsLoneHan(line []richToken) bool {
	var sig []rune
	for _, t := range line {
		for _, r := range t.Text {
			if unicode.IsSpace(r) || unicode.IsPunct(r) {
				continue
			}
			sig = append(sig, r)
		}
	}
	return len(sig) == 1 && macIsHanRune(sig[0])
}

func macRichLinesMaxWidth(lines [][]richToken, kern int32, measure func(string) int32) int32 {
	var out int32
	for _, line := range lines {
		if w := macRichLineWidth(line, kern, measure); w > out {
			out = w
		}
	}
	return out
}

// macWrapParagraphTokens wraps one paragraph without ever dropping or reordering bytes.
func macWrapParagraphTokens(tokens []richToken, maxWidth, kern int32, measure func(string) int32) [][]richToken {
	maxWidth = max(int32(1), maxWidth)
	var units []richToken
	for _, t := range tokens {
		units = append(units, macSplitLongToken(t, maxWidth, measure)...)
	}
	var lines [][]richToken
	var cur []richToken
	for _, u := range units {
		cand := macAppendTokenList(cur, u)
		if len(cur) > 0 && macRichLineWidth(cand, kern, measure) > maxWidth {
			if strings.TrimSpace(u.Text) == "" {
				// Whitespace stays with the preceding line rather than starting the next.
				lines = append(lines, cand)
				cur = nil
				continue
			}
			if macIsNoStartRune(macFirstNonSpaceRune(u.Text)) {
				base, moved := macPullBackSuffix(cur)
				// Do not expose an opening bracket that preceded the moved character.
				kept, openUnits := macPullOpeningSuffix(base)
				if len(moved) > 0 && (len(base) == 0 || len(kept) > 0) {
					ordered := macAppendTokenList(openUnits, moved...)
					next := macAppendTokenList(ordered, u)
					if macRichLineWidth(next, kern, measure) <= maxWidth {
						lines = append(lines, kept)
						cur = next
						continue
					}
				}
				// Narrow fallback: hang closing punctuation on the current line, never start next line with it.
				lines = append(lines, cand)
				cur = nil
				continue
			}
			if lastOpening := macIsNoEndRune(macLastNonSpaceRune(cur[len(cur)-1].Text)); lastOpening {
				kept, moved := macPullOpeningSuffix(cur)
				next := macAppendTokenList(moved, u)
				if len(moved) > 0 && macRichLineWidth(next, kern, measure) <= maxWidth {
					lines = append(lines, kept)
					cur = next
					continue
				}
			}
			lines = append(lines, cur)
			cur = []richToken{u}
		} else {
			cur = cand
		}
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	// Closing-punctuation pull-back can expose an opening bracket at a line end;
	// move that bracket onto the following line in original order as well.
	for i := 0; i+1 < len(lines); i++ {
		lastR := rune(0)
		for j := len(lines[i]) - 1; j >= 0; j-- {
			if r := macLastNonSpaceRune(lines[i][j].Text); r != 0 {
				lastR = r
				break
			}
		}
		if lastR != 0 && macIsNoEndRune(lastR) {
			kept, openUnits := macPullOpeningSuffix(lines[i])
			if len(kept) > 0 && len(openUnits) > 0 {
				next := macAppendTokenList(append([]richToken(nil), openUnits...), lines[i+1]...)
				if macRichLineWidth(next, kern, measure) <= maxWidth {
					lines[i] = kept
					lines[i+1] = next
				}
			}
		}
	}
	// NativeTypography pushOut orphan repair: avoid a lone Han glyph on the final line.
	if len(lines) > 1 && macLineIsLoneHan(lines[len(lines)-1]) {
		prevIdx := len(lines) - 2
		kept, moved := macPullBackSuffix(lines[prevIdx])
		last := lines[len(lines)-1]
		if len(moved) > 0 && macRichLineWidth(macAppendTokenList(append([]richToken(nil), moved...), last...), kern, measure) <= maxWidth {
			lines[prevIdx] = kept
			lines[len(lines)-1] = macAppendTokenList(moved, last...)
		}
	}
	return lines
}

// macTokenizePhraseMentions uses W2's BudouX phrase splitter (with protected numeric-unit
// and dash groups) for non-mention spans while keeping mention ranges intact.
func macTokenizePhraseMentions(text string, spans []textSpan) []richToken {
	out := []richToken{}
	pos := 0
	for _, sp := range spans {
		if sp.Start < pos || sp.End > len(text) || sp.Start >= sp.End {
			continue
		}
		for _, piece := range splitPhraseWrapTokens(text[pos:sp.Start]) {
			out = append(out, richToken{Text: piece})
		}
		out = append(out, richToken{Text: text[sp.Start:sp.End], Mention: true})
		pos = sp.End
	}
	for _, piece := range splitPhraseWrapTokens(text[pos:]) {
		out = append(out, richToken{Text: piece})
	}
	return out
}

// macLayoutMentionParagraphs preserves explicit newlines and mention styling.
func macLayoutMentionParagraphs(text string, names []string, maxWidth, kern int32, measure func(string) int32) [][]richToken {
	paragraphs := strings.Split(text, "\n")
	out := make([][]richToken, 0, len(paragraphs))
	for _, p := range paragraphs {
		p = strings.TrimSuffix(p, "\r")
		if p == "" {
			out = append(out, []richToken{})
			continue
		}
		toks := macTokenizePhraseMentions(p, mentionHighlightRanges(p, names))
		lines := macWrapParagraphTokens(toks, maxWidth, kern, measure)
		if len(lines) == 0 {
			out = append(out, []richToken{})
		} else {
			out = append(out, lines...)
		}
	}
	return out
}
