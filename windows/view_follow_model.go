package main

// Pure view-follow / canvas auto-align model ported from native/ViewFollow.swift.
// This file intentionally avoids OS-specific APIs and must not reference the
// panel/canvas Windows runtime helpers so it compiles and runs on every GOOS.
//
// Coordinate convention: all screen rectangles here are top-left origin (Win32
// client/screen coordinates and macOS AX coordinates). Unlike macOS we never
// convert to AppKit (bottom-left) coordinates.

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type vfRect struct {
	X, Y, W, H float64
}

func (r vfRect) midX() float64 { return r.X + r.W/2 }
func (r vfRect) midY() float64 { return r.Y + r.H/2 }

type vfPoint struct{ X, Y float64 }

type vfContext struct {
	PID           uint32
	Window        vfRect
	Canvas        vfRect
	Zoom          float64 // percent, 0 when unknown
	HasZoom       bool
	DocumentToken string
	// CanvasIsEstimate is true when Canvas comes from the host client area
	// rather than a native accessibility canvas element (Windows has no UIA read here).
	CanvasIsEstimate bool
}

type vfTarget struct {
	Spread     int
	Zoom       float64
	CX, CY     float64
	Approx     bool
	FromSelect bool // derived from peer selection fallback (pan only, keep local zoom)
}

func (t vfTarget) key() string {
	return fmt.Sprintf("%d|%s|%s|%s|%v", t.Spread,
		strconv.FormatFloat(t.Zoom, 'g', -1, 64),
		strconv.FormatFloat(t.CX, 'g', -1, 64),
		strconv.FormatFloat(t.CY, 'g', -1, 64), t.FromSelect)
}

func vfNumber(raw any) (float64, bool) {
	switch v := raw.(type) {
	case nil, bool:
		return 0, false
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v, true
		}
	case float32:
		f := float64(v)
		if !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	}
	return 0, false
}

func vfString(raw any) string {
	s, _ := raw.(string)
	return s
}

func vfParseTarget(dict map[string]any) (vfTarget, bool) {
	if dict == nil {
		return vfTarget{}, false
	}
	spread, ok1 := vfNumber(dict["spread"])
	zoom, ok2 := vfNumber(dict["zoom"])
	cx, ok3 := vfNumber(dict["cx"])
	cy, ok4 := vfNumber(dict["cy"])
	if !(ok1 && ok2 && ok3 && ok4) ||
		math.Trunc(spread) != spread || spread < 0 || spread > 100000 ||
		zoom < 10 || zoom > 2000 ||
		math.Abs(cx) > 1e7 || math.Abs(cy) > 1e7 {
		return vfTarget{}, false
	}
	return vfTarget{Spread: int(spread), Zoom: zoom, CX: cx, CY: cy, Approx: rawBool(dict["approximate"])}, true
}

func rawBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func vfSpreadRect(raw any) (vfRect, bool) {
	dict, ok := raw.(map[string]any)
	if !ok {
		return vfRect{}, false
	}
	x, ok1 := vfNumber(dict["x"])
	y, ok2 := vfNumber(dict["y"])
	w, ok3 := vfNumber(dict["width"])
	h, ok4 := vfNumber(dict["height"])
	if !(ok1 && ok2 && ok3 && ok4) || w <= 1 || h <= 1 ||
		math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return vfRect{}, false
	}
	return vfRect{X: x, Y: y, W: w, H: h}, true
}

var (
	vfZoomSuffixRe    = regexp.MustCompile(`@\s*(\d+(?:\.\d+)?)%\s*$`)
	vfZoomSuffixStrip = regexp.MustCompile(`\s*@\s*\d+(?:\.\d+)?%\s*$`)
)

// vfParseZoomPercent reads a trailing "@ 41%" / "@ 41.25%" title suffix (Mac parity),
// plus parenthesised/labelled Windows-style variants such as "doc @ 100% - Affinity Photo 2"
// or "(41%)", clamped to the same 10…2000% bounds.
var vfZoomWindowsRe = regexp.MustCompile(`(?:@\s*|\bzoom\s*[:=]\s*|\(\s*)(\d+(?:\.\d+)?)%\s*\)?(?:\s*[-–—|:]\s*[^-–—|]+)?\s*$`)

func vfParseZoomPercent(title string) (float64, bool) {
	if m := vfZoomSuffixRe.FindStringSubmatch(title); len(m) >= 2 {
		return vfCheckZoom(m[1])
	}
	if m := vfZoomWindowsRe.FindStringSubmatch(title); len(m) >= 2 {
		return vfCheckZoom(m[1])
	}
	return 0, false
}

func vfCheckZoom(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 10 || v > 2000 {
		return 0, false
	}
	return v, true
}

var vfZoomInlineStrip = regexp.MustCompile(`\s*(?:@\s*\d+(?:\.\d+)?%|\(\s*\d+(?:\.\d+)?%\s*\)|\bzoom\s*[:=]\s*\d+(?:\.\d+)?%)\s*$`)

// vfDocumentToken derives a zoom-independent document identity: first drop a trailing
// " - Affinity …" application suffix (Windows titles may place zoom before the app name,
// e.g. "doc.afphoto @ 100% - Affinity Photo 2"), then strip trailing zoom forms (K3.1 P1-3).
func vfDocumentToken(title string) string {
	doc := strings.TrimSpace(title)
	if i := strings.LastIndex(doc, " - "); i > 0 {
		// Keep "doc.afphoto - Affinity Photo 2" → "doc.afphoto"; ignore pure app names.
		if head := strings.TrimSpace(doc[:i]); head != "" {
			doc = head
		}
	}
	for {
		next := strings.TrimSpace(vfZoomInlineStrip.ReplaceAllString(vfZoomSuffixStrip.ReplaceAllString(doc, ""), ""))
		if next == doc || next == "" {
			break
		}
		doc = next
	}
	return doc
}

func vfSameWindow(a, b vfContext) bool {
	return a.PID == b.PID && a.DocumentToken != "" && a.DocumentToken == b.DocumentToken
}

const (
	vfWheelZoomFactor       = 1.12
	vfMaxZoomNotchesPerTick = 5
	vfMaxPanPixelsPerTick   = 120.0
	vfFollowTickInterval    = 220 * time.Millisecond
	vfLocalShareInterval    = 400 * time.Millisecond
	vfZoomStallLimit        = 4
)

// vfFitMapping places the spread centered inside the canvas using the reported
// zoom (clamped to the visible area, Mac fitMapping parity). Returns the screen
// rect (top-left origin) and effective zoom percent.
func vfFitMapping(canvas, bounds vfRect, zoomPercent float64) (vfRect, float64, bool) {
	if !(canvas.W > 20 && canvas.H > 20) ||
		math.IsNaN(bounds.W) || math.IsNaN(bounds.H) ||
		math.IsNaN(bounds.X) || math.IsNaN(bounds.Y) ||
		math.IsInf(bounds.W, 0) || math.IsInf(bounds.H, 0) ||
		!(bounds.W > 1 && bounds.H > 1) ||
		math.IsNaN(zoomPercent) || math.IsInf(zoomPercent, 0) ||
		zoomPercent < 10 || zoomPercent > 2000 {
		return vfRect{}, 0, false
	}
	rawScale := zoomPercent / 100
	maxScale := math.Min(canvas.W/bounds.W, canvas.H/bounds.H)
	scale := math.Min(rawScale, maxScale)
	if scale <= 0 {
		return vfRect{}, 0, false
	}
	w, h := bounds.W*scale, bounds.H*scale
	rect := vfRect{X: canvas.midX() - w/2, Y: canvas.midY() - h/2, W: w, H: h}
	effZoom := math.Round(scale*10000) / 100
	return rect, effZoom, true
}

func vfZoomDelta(current, target float64) int {
	if math.IsNaN(current) || math.IsNaN(target) || math.IsInf(current, 0) || math.IsInf(target, 0) ||
		current <= 0 || target <= 0 {
		return 0
	}
	curErr := math.Abs(math.Log(current / target))
	if curErr <= math.Log(1.02) {
		return 0
	}
	raw := math.Log(target/current) / math.Log(vfWheelZoomFactor)
	steps := int(math.Round(raw))
	if steps > vfMaxZoomNotchesPerTick {
		steps = vfMaxZoomNotchesPerTick
	} else if steps < -vfMaxZoomNotchesPerTick {
		steps = -vfMaxZoomNotchesPerTick
	}
	if steps == 0 {
		return 0
	}
	cand := current * math.Pow(vfWheelZoomFactor, float64(steps))
	candErr := math.Abs(math.Log(cand / target))
	if candErr > curErr*0.85 {
		return 0
	}
	return steps
}

func vfPanDeltaPixels(currentCenter, targetCenter vfPoint, zoom, maxPixels float64) vfPoint {
	if math.IsNaN(zoom) || math.IsInf(zoom, 0) || zoom <= 0 || maxPixels <= 0 {
		return vfPoint{}
	}
	scale := zoom / 100
	dx := (targetCenter.X - currentCenter.X) * scale
	dy := (targetCenter.Y - currentCenter.Y) * scale
	if math.IsNaN(dx) || math.IsNaN(dy) || math.IsInf(dx, 0) || math.IsInf(dy, 0) {
		return vfPoint{}
	}
	dist := math.Hypot(dx, dy)
	if dist < 4 {
		return vfPoint{}
	}
	if dist > maxPixels {
		k := maxPixels / dist
		dx, dy = dx*k, dy*k
	}
	return vfPoint{dx, dy}
}

// vfWheelDelta converts pixel pan to wheel deltas (Mac parity; sign is unverified on Windows hosts).
func vfWheelDelta(pan vfPoint) (vertical, horizontal int32) {
	return int32(math.Round(-pan.Y)), int32(math.Round(-pan.X))
}

// vfMaxWheelDeltaPerAxis caps the injected wheel delta on each axis (4 notches);
// pan steps from the model (±vfMaxPanPixelsPerTick) stay well within it.
const vfMaxWheelDeltaPerAxis = 4 * 120

// vfClampWheelDelta clamps a wheel delta to [-limit, limit] (limit >= 0).
func vfClampWheelDelta(v int32, limit int32) int32 {
	if limit < 0 {
		limit = -limit
	}
	if v > limit {
		return limit
	}
	if v < -limit {
		return -limit
	}
	return v
}

// vfOwnInputMagic is the high-half marker stamped into SendInput dwExtraInfo so the
// low-level mouse hook can identify our own injected events by identity rather than
// by a timing window (which could swallow a real user wheel right after injection).
const vfOwnInputMagic uint64 = 0xAFF17E5E00000000

// vfOwnInputTag returns the per-process dwExtraInfo tag for injected input.
func vfOwnInputTag(pid uint32) uintptr {
	if pid == 0 {
		pid = 0xFFFFFFFF
	}
	return uintptr(vfOwnInputMagic | uint64(pid))
}

// vfIsOwnInput reports whether a hook event's dwExtraInfo was produced by us.
func vfIsOwnInput(extra uintptr, pid uint32) bool {
	return extra != 0 && extra == vfOwnInputTag(pid)
}

type vfMapping struct {
	Spread int
	Zoom   float64
	Center vfPoint
	Canvas vfRect
}

type vfStep struct {
	Next        vfMapping
	ZoomNotches int
	PanPixels   vfPoint
}

// vfProjectSpreadRect projects spreadBounds onto screen space under mapping m.
// Top-left convention matching vfFitMapping: when m.Center is the bounds center
// (reference fit), the spread is centered in m.Canvas.
func vfProjectSpreadRect(m vfMapping, bounds vfRect) (vfRect, bool) {
	if !(m.Canvas.W > 20 && m.Canvas.H > 20) || !(bounds.W > 1 && bounds.H > 1) ||
		m.Zoom <= 0 || math.IsNaN(m.Zoom) || math.IsInf(m.Zoom, 0) {
		return vfRect{}, false
	}
	scale := m.Zoom / 100
	x := m.Canvas.midX() + (bounds.X-m.Center.X)*scale
	y := m.Canvas.midY() + (bounds.Y-m.Center.Y)*scale
	w, h := bounds.W*scale, bounds.H*scale
	if w < 1 || h < 1 || w > 1e6 || h > 1e6 {
		return vfRect{}, false
	}
	return vfRect{X: x, Y: y, W: w, H: h}, true
}

func vfMatrixStep(cur vfMapping, target vfTarget, canvas vfRect) vfStep {
	safe := canvas
	if !(safe.W > 0 && safe.H > 0) {
		safe = cur.Canvas
	}
	if target.Spread != cur.Spread {
		return vfStep{Next: vfMapping{Spread: cur.Spread, Zoom: cur.Zoom, Center: cur.Center, Canvas: safe}}
	}
	targetZoom := math.Min(2000, math.Max(10, target.Zoom))
	notches := 0
	if !target.FromSelect {
		// Selection fallback pans only and never overrides local zoom (Mac parity).
		notches = vfZoomDelta(cur.Zoom, targetZoom)
	}
	nextZoom := cur.Zoom
	if !target.FromSelect {
		nextZoom = math.Min(2000, math.Max(10, cur.Zoom*math.Pow(vfWheelZoomFactor, float64(notches))))
	}
	pan := vfPanDeltaPixels(cur.Center, vfPoint{target.CX, target.CY}, cur.Zoom, vfMaxPanPixelsPerTick)
	scale := cur.Zoom / 100
	nextCenter := vfPoint{cur.Center.X + pan.X/scale, cur.Center.Y + pan.Y/scale}
	return vfStep{
		Next:        vfMapping{Spread: cur.Spread, Zoom: nextZoom, Center: nextCenter, Canvas: safe},
		ZoomNotches: notches,
		PanPixels:   pan,
	}
}

// vfSelectionCenter converts a normalized (0…1) peer selection box into spread point coordinates.
func vfSelectionCenter(box map[string]any, bounds vfRect) (vfPoint, bool) {
	if !(bounds.W > 0 && bounds.H > 0) || box == nil {
		return vfPoint{}, false
	}
	x, ok1 := vfNumber(box["x"])
	y, ok2 := vfNumber(box["y"])
	w, ok3 := vfNumber(box["w"])
	h, ok4 := vfNumber(box["h"])
	if !(ok1 && ok2 && ok3 && ok4) ||
		x < -0.5 || y < -0.5 || x > 1.5 || y > 1.5 ||
		w < 0 || h < 0 || w > 2 || h > 2 {
		return vfPoint{}, false
	}
	return vfPoint{
		X: bounds.X + (x+w/2)*bounds.W,
		Y: bounds.Y + (y+h/2)*bounds.H,
	}, true
}

func vfDicts(raw any) []map[string]any {
	switch list := raw.(type) {
	case []map[string]any:
		return list
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

// vfPeerTargetFromState picks the follow target from a peer entry: explicit view
// first, otherwise the first selection box (pan-only fallback). The third result
// reports that the peer has no usable target (view retracted — protocol removes
// the key via delete m.view — and no selection), so the caller must clear stale targets.
func vfPeerTargetFromState(peer map[string]any, bounds vfRect, spread int, localZoom float64) (vfTarget, bool, bool) {
	if view, ok := peer["view"].(map[string]any); ok {
		if t, ok := vfParseTarget(view); ok {
			return t, true, false
		}
	}
	if boxes := vfDicts(peer["boxes"]); len(boxes) > 0 {
		if center, ok := vfSelectionCenter(boxes[0], bounds); ok {
			if !(localZoom >= 10 && localZoom <= 2000) {
				localZoom = 100
			}
			return vfTarget{Spread: spread, Zoom: localZoom, CX: center.X, CY: center.Y, Approx: true, FromSelect: true}, true, false
		}
	}
	return vfTarget{}, false, true
}

func vfLocalViewPayload(ctx vfContext, spread int, bounds vfRect, selection *vfPoint) (map[string]any, bool) {
	if !ctx.HasZoom || ctx.Zoom < 10 || ctx.Zoom > 2000 {
		return nil, false
	}
	center := vfPoint{bounds.midX(), bounds.midY()}
	if selection != nil {
		center = *selection
	}
	return map[string]any{
		"spread":      spread,
		"zoom":        math.Round(ctx.Zoom*100) / 100,
		"cx":          math.Round(center.X*1000) / 1000,
		"cy":          math.Round(center.Y*1000) / 1000,
		"approximate": true,
	}, true
}

// vfPayloadKey dedupes outbound view frames.
func vfPayloadKey(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	spread, _ := vfNumber(payload["spread"])
	zoom, _ := vfNumber(payload["zoom"])
	cx, _ := vfNumber(payload["cx"])
	cy, _ := vfNumber(payload["cy"])
	return fmt.Sprintf("%d|%v|%v|%v", int(spread), zoom, cx, cy)
}

// vfZoomFeedback holds one commanded zoom awaiting observed title zoom.
type vfZoomFeedback struct {
	Notches     int
	BeforeZoom  float64
	TargetZoom  float64
	BeforeError float64
}

type vfZoomGuard struct {
	Pending    *vfZoomFeedback
	BadStreak  int
	Blocked    bool
	PrevZoom   float64
	HasPrev    bool
	StallCount int
	Suspended  bool
}

// resetTarget clears transient stall state only; the session anti-runaway latch stays.
func (g *vfZoomGuard) resetTarget() {
	g.PrevZoom, g.HasPrev, g.StallCount, g.Suspended = 0, false, 0, false
}

func (g *vfZoomGuard) resetSession() {
	g.resetTarget()
	g.Pending, g.BadStreak, g.Blocked = nil, 0, false
}

func (g *vfZoomGuard) evaluate(liveZoom, targetZoom float64) {
	if g.Blocked || g.Pending == nil {
		return
	}
	p := g.Pending
	g.Pending = nil
	delta := liveZoom - p.BeforeZoom
	moved := math.Abs(delta) > 0.05
	opposite := (p.Notches > 0 && delta < -0.05) || (p.Notches < 0 && delta > 0.05)
	sameTarget := math.Abs(p.TargetZoom-targetZoom) < 0.001
	grew := moved && sameTarget && math.Abs(targetZoom-liveZoom) > p.BeforeError+0.05
	if opposite || grew {
		g.BadStreak++
	} else {
		g.BadStreak = 0
	}
	if g.BadStreak >= 2 {
		g.Blocked = true
	}
}

// observeStall counts consecutive ticks without live zoom change after issuing zoom commands.
func (g *vfZoomGuard) observeStall(liveZoom float64, commanded bool) {
	if !commanded {
		g.PrevZoom, g.HasPrev, g.StallCount, g.Suspended = liveZoom, true, 0, false
		return
	}
	if g.HasPrev && math.Abs(liveZoom-g.PrevZoom) < 0.05 {
		g.StallCount++
		if g.StallCount >= vfZoomStallLimit {
			g.Suspended = true
		}
	} else {
		g.StallCount = 0
	}
	g.PrevZoom, g.HasPrev = liveZoom, true
}

func (g *vfZoomGuard) recordCommand(notches int, beforeZoom, targetZoom float64) {
	if g.Blocked || notches == 0 {
		return
	}
	g.Pending = &vfZoomFeedback{
		Notches:     notches,
		BeforeZoom:  beforeZoom,
		TargetZoom:  targetZoom,
		BeforeError: math.Abs(targetZoom - beforeZoom),
	}
}

func (g *vfZoomGuard) canDriveZoom(liveZoom, targetZoom float64) bool {
	return !g.Blocked && !g.Suspended && vfZoomDelta(liveZoom, targetZoom) != 0
}

type vfMenuItem struct {
	ID      int
	Label   string
	Checked bool
	Enabled bool
	Kind    string // follow-member, stop-follow, auto-align, manual-align, align-share, stop-share, separator, header
	Member  string
}

type vfPeerBrief struct {
	ID        string
	Name      string
	Spectator bool
	HasView   bool
}

// vfBuildMenu builds the canvas-align & view-follow menu (Mac StatusBarView followMenuSection parity).
func vfBuildMenu(joined, connected, spectator bool, following bool, followingID string, shareActive bool, peers []vfPeerBrief, me string) []vfMenuItem {
	var items []vfMenuItem
	id := 1
	items = append(items, vfMenuItem{ID: id, Label: "自动识别对齐画布", Kind: "auto-align", Enabled: joined && connected && !spectator})
	id++
	items = append(items, vfMenuItem{ID: id, Label: "手动两点对齐画布", Kind: "manual-align", Enabled: joined && connected && !spectator})
	id++
	items = append(items, vfMenuItem{Kind: "separator"})
	items = append(items, vfMenuItem{ID: id, Label: "对齐并分享视角", Kind: "align-share", Enabled: joined && connected && !spectator})
	id++
	items = append(items, vfMenuItem{ID: id, Label: "停止分享视角", Kind: "stop-share", Enabled: joined && shareActive})
	id++
	items = append(items, vfMenuItem{Kind: "separator"})
	items = append(items, vfMenuItem{Kind: "header", Label: "跟随成员视角"})
	count := 0
	for _, p := range peers {
		if p.ID == "" || p.ID == me || p.Spectator {
			continue // chat-only/spectator members cannot be view-follow targets (Mac filterFollowCandidates parity)
		}
		id++
		label := "跟随 " + p.Name
		if p.HasView {
			label += " · 已分享视角"
		} else {
			label += " · 按选区近似"
		}
		items = append(items, vfMenuItem{
			ID: id, Label: label, Kind: "follow-member", Member: p.ID,
			Checked: following && followingID == p.ID,
			Enabled: joined && connected && !spectator,
		})
		count++
	}
	if count == 0 {
		items = append(items, vfMenuItem{Kind: "header", Label: "暂无可跟随成员"})
	}
	id++
	items = append(items, vfMenuItem{ID: id, Label: "退出跟随", Kind: "stop-follow", Enabled: following})
	return items
}

// vfShouldDispatchListDblClick: discussion rows already open/mark-read on mouse
// up, so a native LBN_DBLCLK must not fire the row action a second time (double
// navigation / stacked open). History list rows have no mouse-up routing and
// still rely on Enter/double-click.
func vfShouldDispatchListDblClick(isDiscussionList, isHistoryList bool) bool {
	return isHistoryList && !isDiscussionList
}

// vfOwnSelectionBoxes extracts this user's own normalized selection boxes from the
// published peers list (core/client.mjs only publishes boxes per peer; K3.1 P2-1).
func vfOwnSelectionBoxes(peers []map[string]any, me string) []map[string]any {
	if me == "" {
		return nil
	}
	for _, p := range peers {
		if vfString(p["id"]) == me {
			return vfDicts(p["boxes"])
		}
	}
	return nil
}

// vfAlignMappingToLiveZoom overwrites the mapping's zoom with a fresh title reading
// when valid (same "live current" idea as Mac) so commanded steps never compound
// stale internal zoom (K3.1 P1-2).
func vfAlignMappingToLiveZoom(m vfMapping, liveZoom float64, hasZoom bool) vfMapping {
	if hasZoom && liveZoom >= 10 && liveZoom <= 2000 && !math.IsNaN(liveZoom) && !math.IsInf(liveZoom, 0) {
		m.Zoom = liveZoom
	}
	return m
}

// vfAppliedZoom projects zoom after `applied` wheel notches actually submitted (0 → unchanged).
func vfAppliedZoom(zoom float64, applied int) float64 {
	if applied == 0 {
		return zoom
	}
	return math.Min(2000, math.Max(10, zoom*math.Pow(vfWheelZoomFactor, float64(applied))))
}

// vfCenterForAppliedPan advances the logical center by only the pan pixels actually
// injected per axis (logical screen pan convention, matching vfMatrixStep).
func vfCenterForAppliedPan(center vfPoint, appliedX, appliedY, zoom float64) vfPoint {
	if zoom < 10 || zoom > 2000 {
		zoom = 100
	}
	scale := zoom / 100
	return vfPoint{X: center.X + appliedX/scale, Y: center.Y + appliedY/scale}
}

// vfMenuBaseAbove allocates a view-follow menu command base guaranteed disjoint from
// [altBase, altBase+altCount) (K3.1 P2-4).
func vfMenuBaseAbove(defaultBase, altBase, altCount int) int {
	base := defaultBase
	if altCount > 0 && altBase+altCount+32 > base {
		base = altBase + altCount + 32
	}
	return base
}

// vfClipRect intersects r with clip; ok=false when the intersection is unusable (K3.1 P2-8).
func vfClipRect(r, clip vfRect) (vfRect, bool) {
	x0, y0 := math.Max(r.X, clip.X), math.Max(r.Y, clip.Y)
	x1, y1 := math.Min(r.X+r.W, clip.X+clip.W), math.Min(r.Y+r.H, clip.Y+clip.H)
	if x1-x0 < 1 || y1-y0 < 1 || !(clip.W > 0 && clip.H > 0) {
		return vfRect{}, false
	}
	return vfRect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

// vfProjectVisibleRegion converts a logical ink rect (width/height) and a visible
// screen rect into window-relative GDI region coordinates (l,t,r,b).
func vfProjectVisibleRegion(logical, visible vfRect) (l, t, r, b int32) {
	return int32(math.Floor(visible.X - logical.X)),
		int32(math.Floor(visible.Y - logical.Y)),
		int32(math.Ceil(visible.X + visible.W - logical.X)),
		int32(math.Ceil(visible.Y + visible.H - logical.Y))
}

// vfReactionSpinnerDelay / MinDwell mirror delayedFlag semantics for reaction pending state.
const (
	vfReactionSpinnerDelay    = 300 * time.Millisecond
	vfReactionSpinnerMinDwell = 500 * time.Millisecond
)
