//go:build windows

package main

import (
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestCanvasRoomClampsEveryEdge(t *testing.T) {
	room := canRect{16, 16, 784, 584}
	for _, r := range []canRect{{-80, -40, 240, 128}, {700, 500, 1020, 668}, {12, 200, 332, 368}} {
		clamped := canInside(r, room)
		if clamped.L < room.L || clamped.T < room.T || clamped.R > room.R || clamped.B > room.B || clamped.width() != 320 || clamped.height() != 168 {
			t.Fatalf("card escaped room: %#v", clamped)
		}
	}
}

func TestCanvasActionFollowsRemoteCompletion(t *testing.T) {
	c := &canvas{activities: map[string]canActivity{}, pins: map[int]uintptr{}, activityWindows: map[string]uintptr{}}
	state := map[string]any{"type": "state", "calibratable": true, "peers": []map[string]any{{"id": "a", "name": "林青", "action": "移动封面", "actionActive": true}}}
	c.update(state)
	before := c.activities["a"]
	before.changed = time.Now().Add(-6 * time.Second)
	c.activities["a"] = before
	c.update(state)
	if !c.activities["a"].active {
		t.Fatal("long operation expired before completion")
	}
	state["peers"].([]map[string]any)[0]["actionActive"] = false
	c.update(state)
	if c.activities["a"].active || c.activities["a"].ended.IsZero() {
		t.Fatal("completion did not start independent label exit")
	}
}

func TestCanvasClearEndsGestureAndPointer(t *testing.T) {
	var sent []map[string]any
	c := &canvas{down: true, pointer: true, aligned: true, send: func(m map[string]any) { sent = append(sent, m) }}
	c.reset("视图已改变")
	if c.aligned || c.down || c.pointer || len(sent) != 2 {
		t.Fatalf("incomplete clear %#v", sent)
	}
	if sent[0]["op"] != "interaction" || sent[0]["active"] != false || sent[1]["reset"] != true {
		t.Fatal("clear did not preserve lifecycle ordering")
	}
}

func TestCanvasPinHasLeftBottomAnchorAndTrueAuthors(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := newCanvas(nil, nil, nil)
	defer c.close()
	c.marks = []map[string]any{{"id": 12, "kind": "comment", "name": "阿岚", "participants": []map[string]any{{"id": "a", "name": "阿岚", "color": "#087C88"}, {"id": "b", "name": "林青", "color": "#7862F4"}}}}
	h := c.makeWindow("pin", 12, false)
	defer canDrop(h)
	canSetPos.Call(h, 0, 0, 0, 60, 40, 0x14)
	dc, _, _ := canGDI.NewProc("CreateCompatibleDC").Call(0)
	defer canGDI.NewProc("DeleteDC").Call(dc)
	header := struct {
		Size                   uint32
		Width, Height          int32
		Planes, BitCount       uint16
		Compression, SizeImage uint32
		XPels, YPels           int32
		Colors, Important      uint32
	}{Size: 40, Width: 60, Height: 40, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	bitmap, _, _ := canGDI.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		t.Fatal("DIB unavailable")
	}
	old, _, _ := canSelect.Call(dc, bitmap)
	c.paint(h, dc, canWindow{c, "pin", 12})
	pixel := canGDI.NewProc("GetPixel")
	lowerLeft, _, _ := pixel.Call(dc, 5, 34)
	upperLeft, _, _ := pixel.Call(dc, 5, 5)
	if lowerLeft != uintptr(cSurface) && lowerLeft != uintptr(cHairline) || upperLeft != canKeyColor {
		t.Fatalf("pin anchor/colors must match Mac surface+hairline with left-bottom anchor, lower=%x upper=%x", lowerLeft, upperLeft)
	}
	// Active thread pin uses accentFill (sage #CDE098), never the old blue highlight.
	c.selected = 12
	c.paint(h, dc, canWindow{c, "pin", 12})
	activePx, _, _ := pixel.Call(dc, 7, 33)
	if activePx != uintptr(cAccentFill) {
		t.Fatalf("active pin must fill accentFill, got %x want %x", activePx, uintptr(cAccentFill))
	}
	canSelect.Call(dc, old)
	canDelete.Call(bitmap)
	if len(canPeople(c.marks[0])) != 2 {
		t.Fatal("thread participants collapsed")
	}
}

func TestCanvasRejoinRestoresViewGestureMonitor(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := newCanvas(nil, nil, nil)
	c.close()
	if canHookTargets[c] {
		t.Fatal("closed canvas retained its mouse monitor")
	}
	c.update(map[string]any{"type": "joined", "id": "local"})
	defer c.close()
	if !canHookTargets[c] {
		t.Fatal("joining a second room failed to restore zoom/pan monitoring")
	}
}

func TestCanvasCoincidentCommentRootsStayReachable(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, point := range []canPoint{{0, 0}, {160, 110}, {320, 220}} {
		c := newCanvas(nil, nil, nil)
		c.rect = canRect{-20000, -20000, -19680, -19780}
		for id := 8; id >= 1; id-- {
			c.marks = append(c.marks, map[string]any{"id": id, "kind": "comment", "x": float64(point.X) / 320, "y": float64(point.Y) / 220, "name": "成员", "body": "独立评论根", "participants": []map[string]any{{"id": "a", "name": "甲"}, {"id": "b", "name": "乙"}}})
		}
		c.layoutPins(canPoint{-30000, -30000})
		prior := map[int]canRect{}
		for id, window := range c.pins {
			r := canWindowRect(window)
			if r.L < c.rect.L || r.R > c.rect.R || r.T < c.rect.T || r.B > c.rect.B {
				t.Fatalf("root %d escaped canvas: %#v", id, r)
			}
			if canWindows[window].comment != id {
				t.Fatalf("pin %d changed its root identity", id)
			}
			for other, box := range prior {
				if r.L < box.R && r.R > box.L && r.T < box.B && r.B > box.T {
					t.Fatalf("roots %d and %d overlap", id, other)
				}
			}
			prior[id] = r
		}
		if len(prior) != 8 {
			t.Fatalf("lost independent comment roots: %d", len(prior))
		}
		for left, right := 0, len(c.marks)-1; left < right; left, right = left+1, right-1 {
			c.marks[left], c.marks[right] = c.marks[right], c.marks[left]
		}
		c.layoutPins(canPoint{-30000, -30000})
		for id, window := range c.pins {
			if canWindowRect(window) != prior[id] {
				t.Fatalf("root %d moved when snapshot ordering changed", id)
			}
		}
		c.close()
	}
}

func TestCanvasPreviewChoosesViableSideAwayFromPanel(t *testing.T) {
	paper := canRect{0, 0, 600, 400}
	panel := canRect{80, 0, 400, 400}
	room := canSafeRoom(paper, paper, &panel, canPoint{70, 80}, 96, 168)
	if !room.valid() || room.width() < 96 || room.height() < 168 {
		t.Fatalf("no usable preview area: %#v", room)
	}
	if room.L < panel.R+16 {
		t.Fatalf("preview chose the narrow anchor strip or overlapped panel: %#v", room)
	}
	screen := canRect{0, 0, 520, 360}
	clipped := canSafeRoom(paper, screen, nil, canPoint{590, 390}, 96, 168)
	if clipped.R > screen.R-16 || clipped.B > screen.B-16 {
		t.Fatalf("preview escaped screen work area: %#v", clipped)
	}
}

func TestCanvasPinProximityHoldAndCrossingGrace(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := newCanvas(nil, nil, nil)
	defer c.close()
	c.rect = canRect{-20000, -20000, -19360, -19520}
	c.marks = []map[string]any{{"id": 12, "kind": "comment", "x": .5, "y": .5, "name": "林青", "body": "核对标题", "replyCount": 1}}
	begin := time.Now()
	c.qaNow = begin
	// Approach from seven pixels outside the native pin, inside its eight-pixel halo.
	near := canPoint{c.rect.L + c.rect.width()/2 - 4 - 7, c.rect.T + c.rect.height()/2 - 16}
	c.layoutPins(near)
	if c.hovered != 12 || c.previewOpen() {
		t.Fatal("approach did not start a cold hover hold")
	}
	c.qaNow = begin.Add(219 * time.Millisecond)
	c.layoutPins(near)
	if c.previewOpen() {
		t.Fatal("preview opened before the 220ms hold")
	}
	c.qaNow = begin.Add(221 * time.Millisecond)
	c.layoutPins(near)
	if !c.previewOpen() {
		t.Fatal("preview did not open after the 220ms hold")
	}
	card := canPoint{c.previewFrame.L + 20, c.previewFrame.T + 80}
	away := canPoint{c.rect.L + 2, c.rect.B - 2}
	c.qaNow = begin.Add(300 * time.Millisecond)
	c.layoutPins(away)
	c.qaNow = begin.Add(549 * time.Millisecond)
	c.layoutPins(away)
	if !c.previewOpen() {
		t.Fatal("preview closed inside the 250ms crossing grace")
	}
	c.qaNow = begin.Add(550 * time.Millisecond)
	c.layoutPins(card)
	c.qaNow = begin.Add(900 * time.Millisecond)
	c.layoutPins(card)
	if !c.previewOpen() || !c.hoverLeft.IsZero() {
		t.Fatal("entering the card failed to cancel pending close")
	}
	c.qaNow = begin.Add(1000 * time.Millisecond)
	c.layoutPins(away)
	c.qaNow = begin.Add(1251 * time.Millisecond)
	c.layoutPins(away)
	if c.previewOpen() || c.hovered != 0 {
		t.Fatal("preview did not close after leaving for 250ms")
	}
}
