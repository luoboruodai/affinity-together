package main

import (
	"math"
	"testing"
	"time"
)

// K3.1 R3 regression tests (cross-platform pure model + controller with fake runtime).

func TestVFR3ClampWheelAndOwnInputTag(t *testing.T) {
	if vfClampWheelDelta(900, vfMaxWheelDeltaPerAxis) != vfMaxWheelDeltaPerAxis || vfClampWheelDelta(-900, vfMaxWheelDeltaPerAxis) != -vfMaxWheelDeltaPerAxis {
		t.Fatal("wheel clamp")
	}
	if vfClampWheelDelta(60, 480) != 60 || vfClampWheelDelta(-900, -480) != -480 {
		t.Fatal("wheel clamp bounds")
	}
	// 4 notches per axis at 120 delta == 480 == 4 * vfMaxPanPixelsPerTick? (kept bounded)
	tag := vfOwnInputTag(42)
	if tag == 0 || !vfIsOwnInput(tag, 42) {
		t.Fatal("own input identity")
	}
	if vfIsOwnInput(0, 42) || vfIsOwnInput(tag, 43) || vfIsOwnInput(uintptr(1), 42) {
		t.Fatal("foreign/unmarked events must not be classified as own")
	}
}

func TestVFR3MenuSegmentAndClip(t *testing.T) {
	if got := vfMenuBaseAbove(2301, 2000, 5); got != 2301 {
		t.Fatalf("start %d", got)
	}
	got := vfMenuBaseAbove(2301, 2000, 400)
	if got <= 2000+399 || got <= 2299 {
		t.Fatalf("must stay above alt tokens and member-stop id: %d", got)
	}
	if got := vfMenuBaseAbove(2301, 2000, 0); got != 2301 {
		t.Fatalf("zero count %d", got)
	}
	a := vfRect{X: -200, Y: 50, W: 400, H: 200}
	b := vfRect{X: 0, Y: 0, W: 500, H: 120}
	clip, ok := vfClipRect(a, b)
	if !ok || clip != (vfRect{X: 0, Y: 50, W: 200, H: 70}) {
		t.Fatalf("clip %+v %v", clip, ok)
	}
	if _, ok := vfClipRect(vfRect{X: 0, Y: 0, W: 10, H: 10}, vfRect{X: 50, Y: 0, W: 10, H: 10}); ok {
		t.Fatal("disjoint must report false")
	}
}

func TestVFR3AppliedZoomPanHelpers(t *testing.T) {
	m := vfMapping{Spread: 0, Zoom: 100, Center: vfPoint{10, 10}}
	if got := vfAlignMappingToLiveZoom(m, 250, true); got.Zoom != 250 {
		t.Fatalf("live zoom %v", got.Zoom)
	}
	if got := vfAlignMappingToLiveZoom(m, math.NaN(), true); got.Zoom != 100 {
		t.Fatalf("nan zoom ignored %v", got.Zoom)
	}
	if got := vfAppliedZoom(100, 1); math.Abs(got-100*vfWheelZoomFactor) > 1e-9 {
		t.Fatalf("applied zoom %v", got)
	}
	c := vfCenterForAppliedPan(vfPoint{10, 20}, 50, 0, 100)
	if c.X != 60 || c.Y != 20 {
		t.Fatalf("per-axis pan %+v", c)
	}
	// A failed horizontal axis (0) must not advance X.
	c2 := vfCenterForAppliedPan(vfPoint{10, 20}, 0, 40, 200)
	if c2.X != 10 || c2.Y != 40 {
		t.Fatalf("per-axis pan at 200%% %+v", c2)
	}
	if vfDocumentToken("a.afphoto @ 200%") != "a.afphoto" || vfDocumentToken("poster @ 41%") != "poster" {
		t.Fatal("token strip")
	}
}

func TestVFR3ControllerOwnBoxesSpectatorAndHaltSilent(t *testing.T) {
	f := newFake()
	c := newVFController(f.runtime())
	c.setSession(0, vfRect{0, 0, 1000, 1000}, true)
	c.setMe("self")
	myBox := map[string]any{"x": 0.4, "y": 0.2, "w": 0.1, "h": 0.1}
	c.shareActive = true
	c.HandleState(map[string]any{
		"peers": []any{
			map[string]any{"id": "self", "name": "Me", "boxes": []any{myBox}},
			map[string]any{"id": "spec", "name": "S", "spectator": true},
			map[string]any{"id": "p1", "name": "P1", "boxes": []any{myBox}},
		},
		"selectionBoxes": []any{map[string]any{"x": 0.0, "y": 0.0, "w": 1.0, "h": 1.0}},
	})
	if c.shareSel == nil || math.Abs(c.shareSel.X-450) > 1e-6 || math.Abs(c.shareSel.Y-250) > 1e-6 {
		t.Fatalf("own row boxes must feed share focus (K3.1 P2-1): %+v", c.shareSel)
	}
	// Explicit me in payload updates controller identity.
	c.HandleState(map[string]any{"me": "other", "peers": []any{map[string]any{"id": "p1", "name": "P1"}}})
	if c.me != "other" {
		t.Fatalf("me=%q", c.me)
	}
	// Peer with no view/boxes is retracted (target cleared).
	if _, ok := c.peerTargets["p1"]; ok {
		t.Fatal("empty peer must be retracted (K3.1 P1-1)")
	}
	// Spectator cannot be followed.
	c.HandleState(map[string]any{"me": "self", "peers": []any{
		map[string]any{"id": "self", "name": "Me"},
		map[string]any{"id": "spec", "name": "S", "spectator": true, "boxes": []any{myBox}},
		map[string]any{"id": "p1", "name": "P1", "boxes": []any{myBox}},
	}})
	c.StartFollowing("spec", time.Now())
	if _, ok := c.following(); ok {
		t.Fatal("spectator must not be followed")
	}
	// haltSilent emits no reporting/view callbacks.
	c.shareActive = true
	c.reporting = true
	c.followingID = "p1"
	beforeSent, beforeRep := len(f.sent), len(f.reporting)
	c.haltSilent("quit")
	if len(f.sent) != beforeSent || len(f.reporting) != beforeRep {
		t.Fatal("haltSilent must not call runtime callbacks")
	}
	if _, ok := c.following(); ok || c.ShareActive() || c.reporting {
		t.Fatal("haltSilent must clear state")
	}
}

func TestVFR3AdvanceReactionSpinnersWithoutDraw(t *testing.T) {
	t0 := time.Now()
	flags := map[int]*delayedFlag{}
	// Scrolled-out target 9 is pending; 40ms timer advances it without any draw.
	advanceReactionSpinners(flags, map[int]time.Time{9: t0}, true, t0)
	anim, changed := advanceReactionSpinners(flags, map[int]time.Time{9: t0}, true, t0.Add(301*time.Millisecond))
	if !anim || !changed || !flags[9].visible {
		t.Fatalf("visible via timer anim=%v changed=%v", anim, changed)
	}
	// Request clears; spinner keeps its 500ms dwell, then is evicted centrally.
	anim, changed = advanceReactionSpinners(flags, nil, false, t0.Add(320*time.Millisecond))
	if !anim || changed || !flags[9].visible {
		t.Fatalf("dwell anim=%v changed=%v", anim, changed)
	}
	_, changed = advanceReactionSpinners(flags, nil, false, t0.Add(810*time.Millisecond))
	if !changed || len(flags) != 0 {
		t.Fatalf("evicted changed=%v len=%d", changed, len(flags))
	}
}
