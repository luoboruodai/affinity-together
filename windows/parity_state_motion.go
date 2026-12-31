package main

import (
	"math"
	"time"
)

// Pure motion models (no build tag, filename has no _windows suffix) so macOS go test runs them.

type delayedFlag struct {
	active    bool
	visible   bool
	startedAt time.Time
	shownAt   time.Time
}

// update implements Mac PendingGlyph 300ms delay + 500ms minimum visibility rule.
func (f *delayedFlag) update(active bool, now time.Time) bool {
	if active {
		if !f.active {
			f.active = true
			f.startedAt = now
		}
		if !f.visible && now.Sub(f.startedAt) >= 300*time.Millisecond {
			f.visible = true
			f.shownAt = now
		}
		return f.visible
	}
	f.active = false
	if f.visible && now.Sub(f.shownAt) >= 500*time.Millisecond {
		f.visible = false
	}
	return f.visible
}

// seedDelayedFlag anchors a delayedFlag to an actually observed start time
// (e.g. when a reaction request was sent). If the flag was already active the
// earliest observed start wins; future/implausible timestamps are ignored so
// first-seen pending never back-dates to an immediate spinner.
func seedDelayedFlag(f *delayedFlag, startedAt, now time.Time) {
	if f == nil || startedAt.IsZero() || startedAt.After(now) || now.Sub(startedAt) > 2*time.Second {
		return
	}
	if !f.active || f.startedAt.IsZero() || startedAt.Before(f.startedAt) {
		f.startedAt = startedAt
		f.active = true
	}
}

// reactionSpinnerState advances a per-target delayedFlag (300ms delay, 500ms
// minimum dwell, same model as send/resume). earliestSent, when known, seeds
// the first observation instead of back-dating.
func reactionSpinnerState(f *delayedFlag, pending bool, earliestSent time.Time, now time.Time) (visible bool, evict bool) {
	if f == nil {
		return false, !pending
	}
	if pending && !f.active && !earliestSent.IsZero() {
		seedDelayedFlag(f, earliestSent, now)
	}
	visible = f.update(pending, now)
	evict = !pending && !f.active && !visible
	return visible, evict
}

// advanceReactionSpinners advances/evicts every per-target flag centrally (e.g.
// on the UI timer) regardless of row visibility (K3.1 P2-6). pendingSent maps
// active targets to their earliest known send time (zero if unknown).
// Returns whether animation continues (any pending request or visible glyph
// still inside its minimum dwell) and whether any target's spinner visibility changed.
func advanceReactionSpinners(flags map[int]*delayedFlag, pendingSent map[int]time.Time, hasPending bool, now time.Time) (animating, changed bool) {
	animating = hasPending
	for target, earliest := range pendingSent {
		f := flags[target]
		if f == nil {
			f = &delayedFlag{}
			flags[target] = f
		}
		before := f.visible
		vis, _ := reactionSpinnerState(f, true, earliest, now)
		changed = changed || vis != before
	}
	for target, f := range flags {
		if _, pending := pendingSent[target]; pending {
			continue
		}
		if f == nil {
			delete(flags, target)
			continue
		}
		before := f.visible
		vis, evict := reactionSpinnerState(f, false, time.Time{}, now)
		changed = changed || vis != before
		if evict {
			delete(flags, target)
		}
		if vis {
			animating = true
		}
	}
	return animating, changed
}

func easeOutCubic(t float64) float64 {
	t = math.Max(0, math.Min(1, t))
	u := 1 - t
	return 1 - u*u*u
}

type motionSpec struct {
	enter, exit, offset, squash, damping, stagger float64
}

func motionSpecFor(kind string) motionSpec {
	switch kind {
	case "popover":
		return motionSpec{0.36, 0.15, 6, 0.86, 28, 0.025}
	case "navigation":
		return motionSpec{0.24, 0.12, 8, 1, 32, 0.03}
	case "toast":
		return motionSpec{0.26, 0.14, 12, 0.96, 30, 0}
	case "notice":
		return motionSpec{0.28, 0.16, 12, 0.96, 30, 0.03}
	case "activity", "mark":
		return motionSpec{0.16, 0.14, 4, 0.97, 30, 0}
	case "preview":
		return motionSpec{0.14, 0.12, 4, 0.97, 30, 0}
	}
	return motionSpecFor("navigation")
}

func motionDurationSec(kind string, reduceMotion, exiting bool) float64 {
	if reduceMotion {
		return 0.15
	}
	v := motionSpecFor(kind)
	if exiting {
		return v.exit
	}
	return v.enter
}

func motionOffsetPx(kind string, reduceMotion bool) float64 {
	if reduceMotion {
		return 0
	}
	return motionSpecFor(kind).offset
}

// feedbackLifeAlpha ports CanvasFeedback.swift FeedbackLife.alpha.
func feedbackLifeAlpha(now, start, end float64, hasEnd bool, exitAlpha float64, kind string, reduceMotion bool) float64 {
	span := motionDurationSec(kind, reduceMotion, hasEnd)
	if span <= 0 {
		return 0
	}
	ref := start
	if hasEnd {
		ref = end
	}
	t := math.Max(0, math.Min(1, (now-ref)/span))
	if !hasEnd {
		return 1 - math.Pow(1-t, 3)
	}
	return math.Max(0, math.Min(1, exitAlpha*(1-t)))
}

func previewEntranceSample(elapsedSec float64, reduceMotion bool) (alpha, dy, scale float64) {
	dur := motionDurationSec("preview", reduceMotion, false)
	alphaDur := math.Max(0.08, dur*0.72)
	ta := math.Max(0, math.Min(1, elapsedSec/alphaDur))
	alpha = easeOutCubic(ta)
	if reduceMotion {
		return alpha, 0, 1
	}
	tm := math.Max(0, math.Min(1, elapsedSec/dur))
	e := easeOutCubic(tm)
	dy = motionOffsetPx("preview", false) * (1 - e)
	scale = motionSpecFor("preview").squash + (1-motionSpecFor("preview").squash)*e
	return alpha, dy, scale
}

func emptyEntranceSample(elapsedSec float64, reduceMotion bool) (alpha, dy float64) {
	dur := 0.3
	if reduceMotion {
		dur = 0.15
	}
	t := math.Max(0, math.Min(1, elapsedSec/dur))
	e := easeOutCubic(t)
	if reduceMotion {
		return e, 0
	}
	return e, 6 * (1 - e)
}
