package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestVFParseAndTitles(t *testing.T) {
	if _, ok := vfParseTarget(map[string]any{"spread": true, "zoom": 41.0, "cx": 1.0, "cy": 2.0}); ok {
		t.Fatal("bool must not parse")
	}
	if _, ok := vfParseTarget(map[string]any{"spread": 1.5, "zoom": 41.0, "cx": 1.0, "cy": 2.0}); ok {
		t.Fatal("fractional spread must fail")
	}
	if _, ok := vfParseTarget(map[string]any{"spread": 0.0, "zoom": 9.9, "cx": 0.0, "cy": 0.0}); ok {
		t.Fatal("zoom < 10 must fail")
	}
	if tgt, ok := vfParseTarget(map[string]any{"spread": 2.0, "zoom": 41.25, "cx": 10.0, "cy": -5.0}); !ok || tgt.Spread != 2 || tgt.Zoom != 41.25 {
		t.Fatalf("valid target: %+v %v", tgt, ok)
	}
	for _, c := range []struct {
		in string
		v  float64
		ok bool
	}{
		{"doc.afphoto @ 41%", 41, true},
		{"doc.afphoto @ 41.25%", 41.25, true},
		{"海报 @ 5%", 0, false},
		{"海报 @ 9999%", 0, false},
		{"Affinity Photo", 0, false},
		{"doc.afphoto - Affinity Photo 2 @ 66.7%", 66.7, true},
		{"doc.afphoto @ 100% - Affinity Photo 2", 100, true},
	} {
		v, ok := vfParseZoomPercent(c.in)
		if ok != c.ok || (ok && math.Abs(v-c.v) > 1e-6) {
			t.Fatalf("zoom(%q)=%v,%v", c.in, v, ok)
		}
	}
	if got := vfDocumentToken("poster.afphoto @ 41%"); got != "poster.afphoto" {
		t.Fatalf("token %q", got)
	}
	if got := vfDocumentToken("poster.afphoto - Affinity Photo 2"); got != "poster.afphoto" {
		t.Fatalf("win token %q", got)
	}
}

func TestVFFitZoomPanMatrix(t *testing.T) {
	canvas := vfRect{0, 0, 1000, 800}
	bounds := vfRect{0, 0, 2000, 1000}
	rect, z, ok := vfFitMapping(canvas, bounds, 25)
	if !ok || z != 25 || math.Abs(rect.W-500) > 1e-6 || math.Abs(rect.X-250) > 1e-6 {
		t.Fatalf("fit: %+v %v %v", rect, z, ok)
	}
	if _, z2, _ := vfFitMapping(canvas, bounds, 100); math.Abs(z2-50) > 1e-6 {
		t.Fatalf("clamp zoom %v", z2)
	}
	if vfZoomDelta(50, 51) != 0 {
		t.Fatal("within 2% should not move")
	}
	if vfZoomDelta(50, 400) > vfMaxZoomNotchesPerTick || vfZoomDelta(50, 50.5) != 0 {
		t.Fatal("zoom bounds")
	}
	// anti-oscillation: a single step that barely helps is rejected
	if n := vfZoomDelta(100, 102.4); n != 0 {
		t.Fatalf("expected 0 near threshold, got %d", n)
	}
	pan := vfPanDeltaPixels(vfPoint{0, 0}, vfPoint{10000, 0}, 100, 120)
	if math.Abs(pan.X-120) > 1e-6 || pan.Y != 0 {
		t.Fatalf("pan clamp %+v", pan)
	}
	m := vfMapping{Spread: 0, Zoom: 100, Center: vfPoint{500, 500}}
	st := vfMatrixStep(m, vfTarget{Spread: 1, Zoom: 200, CX: 900, CY: 900}, canvas)
	if st.ZoomNotches != 0 || st.PanPixels != (vfPoint{}) {
		t.Fatalf("cross-spread must no-op: %+v", st)
	}
	st2 := vfMatrixStep(m, vfTarget{Spread: 0, Zoom: 200, CX: 600, CY: 500, FromSelect: true}, canvas)
	if st2.ZoomNotches != 0 || st2.Next.Zoom != 100 || st2.PanPixels.X <= 0 {
		t.Fatalf("selection fallback pans only: %+v", st2)
	}
	if pt, ok := vfSelectionCenter(map[string]any{"x": 0.5, "y": 0.0, "w": 1.0, "h": 0.5}, vfRect{10, 20, 200, 100}); !ok || pt.X != 210 || pt.Y != 45 {
		t.Fatalf("sel center %+v %v", pt, ok)
	}
}

func TestVFPeerFallbackAndRetract(t *testing.T) {
	bounds := vfRect{0, 0, 1000, 1000}
	boxes := []any{map[string]any{"x": 0.2, "y": 0.4, "w": 0.1, "h": 0.1}}
	_, has, ret := vfPeerTargetFromState(map[string]any{"boxes": boxes}, bounds, 3, 80)
	if !has || ret {
		t.Fatal("selection fallback expected")
	}
	tgt, _, _ := vfPeerTargetFromState(map[string]any{"boxes": boxes}, bounds, 3, 80)
	if !tgt.FromSelect || tgt.Spread != 3 || tgt.Zoom != 80 || tgt.CX != 250 || tgt.CY != 450 {
		t.Fatalf("fallback %+v", tgt)
	}
	if _, has, ret := vfPeerTargetFromState(map[string]any{}, bounds, 0, 80); has || !ret {
		t.Fatal("empty peer (no view/boxes) means retracted (K3.1 P1-1)")
	}
	if _, has, ret := vfPeerTargetFromState(map[string]any{"view": nil}, bounds, 0, 80); has || !ret {
		t.Fatal("explicit retract")
	}
}

func TestVFZoomGuard(t *testing.T) {
	g := &vfZoomGuard{}
	for i := 0; i < 2; i++ {
		g.recordCommand(2, 100, 200)
		g.evaluate(92, 200)
	}
	if !g.Blocked {
		t.Fatal("expected anti-runaway block")
	}
	g.resetTarget()
	if !g.Blocked {
		t.Fatal("target reset must keep latch")
	}
	g.resetSession()
	if g.Blocked {
		t.Fatal("session reset clears latch")
	}
	g.observeStall(100, false) // baseline reading
	for i := 0; i < vfZoomStallLimit; i++ {
		g.observeStall(100, true)
	}
	if !g.Suspended {
		t.Fatal("expected stall suspension")
	}
}

type vfFake struct {
	frontPID   uint32
	ctx        vfContext
	userActive bool
	fits       int
	zoomCmds   []int
	panCmds    []vfPoint
	sent       []map[string]any
	reporting  []bool
	applied    []vfRect
	available  bool
	fitFail    bool
}

func (f *vfFake) runtime() vfRuntime {
	return vfRuntime{
		IsTrusted:     func() bool { return true },
		Available:     func() bool { return f.available },
		HostPID:       func() (uint32, bool) { return 7, f.ctx.PID != 0 },
		FrontmostPID:  func() (uint32, bool) { return f.frontPID, true },
		AllowExplicit: func(pid uint32) bool { return f.frontPID == pid },
		ReadContext:   func(uint32) (vfContext, bool) { return f.ctx, f.ctx.PID != 0 },
		PerformFit: func(vfContext) vfFitTrigger {
			f.fits++
			if f.fitFail {
				return vfFitFailed
			}
			return vfFitShortcut
		},
		PostZoomNotches: func(n int, _ vfContext) int {
			f.zoomCmds = append(f.zoomCmds, n)
			f.ctx.Zoom = math.Min(2000, math.Max(10, f.ctx.Zoom*math.Pow(vfWheelZoomFactor, float64(n))))
			return n
		},
		PostPanPixels: func(p vfPoint, _ vfContext) (float64, float64) {
			f.panCmds = append(f.panCmds, p)
			return p.X, p.Y
		},
		UserInteracting: func() bool { return f.userActive },
		SendLocalView:   func(v map[string]any) { f.sent = append(f.sent, v) },
		SetViewReporting: func(on bool) {
			f.reporting = append(f.reporting, on)
		},
		ApplyFitMapping: func(r vfRect, _ float64) bool { f.applied = append(f.applied, r); return true },
	}
}

func newFake() *vfFake {
	return &vfFake{
		frontPID:  7,
		available: true,
		ctx: vfContext{
			PID: 7, Window: vfRect{0, 0, 1200, 900}, Canvas: vfRect{100, 100, 900, 700},
			Zoom: 50, HasZoom: true, DocumentToken: "poster.afphoto",
		},
	}
}

func TestVFAutoAlignAndShare(t *testing.T) {
	f := newFake()
	c := newVFController(f.runtime())
	c.setSession(0, vfRect{0, 0, 1000, 800}, true)
	t0 := time.Now()
	if !c.AutoAlign(vfRect{0, 0, 1000, 800}, true, true, t0) {
		t.Fatalf("align failed: %s", c.Status())
	}
	c.Tick(t0.Add(400 * time.Millisecond))
	if len(f.applied) != 1 || !c.ShareActive() || len(f.sent) == 0 || f.sent[len(f.sent)-1] == nil {
		t.Fatalf("align/share: applied=%d share=%v sent=%d status=%s", len(f.applied), c.ShareActive(), len(f.sent), c.Status())
	}
	before := len(f.sent)
	c.Tick(t0.Add(900 * time.Millisecond)) // unchanged view → dedupe
	if len(f.sent) != before {
		t.Fatal("duplicate share frame")
	}
	f.ctx.Zoom = 60
	c.Tick(t0.Add(1400 * time.Millisecond))
	if len(f.sent) != before+1 || f.sent[len(f.sent)-1]["zoom"] != 60.0 {
		t.Fatal("expected updated share frame")
	}
	f.frontPID = 99 // focus loss retracts
	c.Tick(t0.Add(1900 * time.Millisecond))
	if c.ShareActive() || f.sent[len(f.sent)-1] != nil {
		t.Fatalf("expected retract on focus loss: %s", c.Status())
	}
	// missing zoom refuses auto-align honestly
	c2 := newVFController(f.runtime())
	f.frontPID = 7
	f.ctx.HasZoom = false
	c2.AutoAlign(vfRect{0, 0, 1000, 800}, true, false, t0)
	c2.Tick(t0.Add(400 * time.Millisecond))
	if c2.Status() != vfStatusNoZoomTitle {
		t.Fatalf("status=%q", c2.Status())
	}
}

func TestVFFollowLifecycle(t *testing.T) {
	f := newFake()
	c := newVFController(f.runtime())
	c.setSession(0, vfRect{0, 0, 1000, 1000}, true)
	state := map[string]any{"peers": []any{
		map[string]any{"id": "me", "name": "我"},
		map[string]any{"id": "u2", "name": "林青", "view": map[string]any{"spread": 0.0, "zoom": 100.0, "cx": 900.0, "cy": 500.0}},
	}}
	c.HandleState(state)
	t0 := time.Now()
	c.StartFollowing("u2", t0)
	if id, _ := c.following(); id != "u2" || len(f.reporting) == 0 || !f.reporting[len(f.reporting)-1] {
		t.Fatalf("follow start %s %v", id, f.reporting)
	}
	c.Tick(t0.Add(400 * time.Millisecond))
	c.Tick(t0.Add(500 * time.Millisecond))
	if len(f.zoomCmds) == 0 || len(f.panCmds) == 0 || c.Status() != vfStatusFollowing {
		t.Fatalf("drive: zoom=%v pan=%v status=%q", f.zoomCmds, f.panCmds, c.Status())
	}
	f.frontPID = 1
	c.Tick(t0.Add(800 * time.Millisecond))
	if c.Status() != vfStatusPausedFront {
		t.Fatalf("pause %q", c.Status())
	}
	f.frontPID = 7
	f.userActive = true
	c.Tick(t0.Add(1100 * time.Millisecond))
	if _, on := c.following(); on || !strings.Contains(c.Status(), "手动操作") {
		t.Fatalf("manual interrupt %q", c.Status())
	}
	if f.reporting[len(f.reporting)-1] {
		t.Fatal("reporting must be disabled on exit")
	}
	// offline exit
	f.userActive = false
	c.StartFollowing("u2", t0.Add(2000*time.Millisecond))
	c.Tick(t0.Add(2400 * time.Millisecond))
	c.HandleState(map[string]any{"peers": []any{map[string]any{"id": "me", "name": "我"}}})
	if !strings.Contains(c.Status(), "已离线") {
		t.Fatalf("offline %q", c.Status())
	}
}

func TestVFMenuAndDblClick(t *testing.T) {
	items := vfBuildMenu(true, true, false, true, "u2", false, []vfPeerBrief{
		{ID: "me", Name: "我"}, {ID: "u2", Name: "林青", HasView: true}, {ID: "u3", Name: "阿泽"},
	}, "me")
	var kinds []string
	checked := 0
	for _, it := range items {
		kinds = append(kinds, it.Kind+":"+it.Member)
		if it.Checked {
			checked++
			if it.Member != "u2" {
				t.Fatal("wrong checked")
			}
		}
		if it.Kind == "stop-share" && it.Enabled {
			t.Fatal("stop-share should be disabled")
		}
	}
	if checked != 1 || strings.Contains(strings.Join(kinds, ","), ":me") {
		t.Fatalf("menu %v", kinds)
	}
	if vfShouldDispatchListDblClick(true, false) || !vfShouldDispatchListDblClick(false, true) {
		t.Fatal("dblclick gate")
	}
}

func TestVFProjectSpreadRect(t *testing.T) {
	canvas := vfRect{X: 100, Y: 50, W: 800, H: 600}
	bounds := vfRect{X: 10, Y: 20, W: 400, H: 300}
	m := vfMapping{Spread: 0, Zoom: 100, Center: vfPoint{X: bounds.midX(), Y: bounds.midY()}, Canvas: canvas}
	r, ok := vfProjectSpreadRect(m, bounds)
	if !ok || math.Abs(r.X-(canvas.midX()-200)) > 1e-9 || math.Abs(r.Y-(canvas.midY()-150)) > 1e-9 || r.W != 400 || r.H != 300 {
		t.Fatalf("centered project %+v %v", r, ok)
	}
	// Viewport center moves right/down (pan) and zooms in: spread moves left/up on screen.
	m.Center = vfPoint{X: bounds.midX() + 100, Y: bounds.midY() - 50}
	m.Zoom = 200
	r, ok = vfProjectSpreadRect(m, bounds)
	if !ok || math.Abs(r.X-(canvas.midX()-600)) > 1e-9 || math.Abs(r.Y-(canvas.midY()-200)) > 1e-9 || r.W != 800 || r.H != 600 {
		t.Fatalf("panned/zoomed project %+v %v", r, ok)
	}
	if _, ok := vfProjectSpreadRect(vfMapping{Zoom: 0, Canvas: canvas}, bounds); ok {
		t.Fatal("zero zoom must fail")
	}
}

func TestVFReactionSpinnerState(t *testing.T) {
	t0 := time.Unix(1000, 0)
	var f delayedFlag
	// First-seen pending without a known send time must wait the 300ms delay (no -1s backdating).
	if vis, _ := reactionSpinnerState(&f, true, time.Time{}, t0); vis {
		t.Fatal("first-seen pending must not show spinner immediately")
	}
	if vis, _ := reactionSpinnerState(&f, true, time.Time{}, t0.Add(299*time.Millisecond)); vis {
		t.Fatal("before delay")
	}
	if vis, _ := reactionSpinnerState(&f, true, time.Time{}, t0.Add(300*time.Millisecond)); !vis {
		t.Fatal("after delay")
	}
	// Known send time (450ms ago) seeds honestly so spinner is visible at once.
	var g delayedFlag
	if vis, _ := reactionSpinnerState(&g, true, t0.Add(-450*time.Millisecond), t0); !vis {
		t.Fatal("seeded 450ms ago should be visible")
	}
	// Cleared right away: minimum dwell keeps spinner for 500ms from appearance, then evicts.
	if vis, evict := reactionSpinnerState(&f, false, time.Time{}, t0.Add(600*time.Millisecond)); !vis || evict {
		t.Fatalf("min dwell vis=%v evict=%v", vis, evict)
	}
	if vis, evict := reactionSpinnerState(&f, false, time.Time{}, t0.Add(799*time.Millisecond)); !vis || evict {
		t.Fatalf("min dwell still vis=%v evict=%v", vis, evict)
	}
	if vis, evict := reactionSpinnerState(&f, false, time.Time{}, t0.Add(800*time.Millisecond)); vis || !evict {
		t.Fatalf("after dwell vis=%v evict=%v", vis, evict)
	}
	// Future or implausible seeds ignored.
	var h delayedFlag
	seedDelayedFlag(&h, t0.Add(time.Second), t0)
	if h.active {
		t.Fatal("future seed ignored")
	}
	if vis, evict := reactionSpinnerState(nil, false, time.Time{}, t0); vis || !evict {
		t.Fatal("nil flag")
	}
}
